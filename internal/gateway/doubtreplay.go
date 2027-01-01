package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/doubts"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

const (
	replayLine = 64 << 20
	pdfStart   = "JVBER"
)

// Replayed dit ce que cette version fait d'un doute noté : corrigé, toujours là, ou texte disparu de l'historique. More compte les passages masqués en plus, à regarder comme de possibles erreurs.
type Replayed struct {
	doubts.Line
	Fixed int `json:"fixed"`
	Still int `json:"still"`
	Gone  int `json:"gone"`
	More  int `json:"more"`
}

// ReplayDoubts relit l'historique de Claude Code aux endroits notés et y repasse la détection de ce binaire.
func ReplayDoubts(ctx context.Context, home, machine string, dirs []string, reader *vision.Reader) ([]Replayed, error) {
	all, err := doubts.Read(home)
	if err != nil {
		return nil, err
	}
	key, err := LoadKey(home)
	if err != nil {
		return nil, err
	}
	kept, err := newTables(filepath.Join(home, "tables"), key)
	if err != nil {
		return nil, err
	}
	places := map[string]map[string][]doubts.Entry{}
	for _, e := range all {
		if e.Where == "" || e.Session == "" {
			continue
		}
		if places[e.Session] == nil {
			places[e.Session] = map[string][]doubts.Entry{}
		}
		places[e.Session][e.Where] = append(places[e.Session][e.Where], e)
	}
	masker := mask.New(key)
	f := &files{reader: reader, current: map[verdictKey]verdict{}}
	var out []Replayed
	note := func(e doubts.Entry, change func(*Replayed)) {
		i := slices.IndexFunc(out, func(r Replayed) bool { return r.Same(e) })
		if i < 0 {
			i, out = len(out), append(out, Replayed{Line: doubts.Line{Entry: e, Machines: []string{machine}}})
		} else {
			out[i].Count += e.Count
		}
		out[i].Places++
		change(&out[i])
	}
	for session, wanted := range places {
		records := kept.Load(session)
		known := map[string]bool{}
		for _, r := range records {
			known[r.Value] = r.Kind == mask.Name || r.Kind == mask.Private
		}
		err := eachText(ctx, transcripts(dirs, session), func(text string) bool {
			where := doubts.Where(key, text)
			entries, ok := wanted[where]
			if !ok {
				return len(wanted) > 0
			}
			delete(wanted, where)
			table := masker.NewTable()
			table.Import(records)
			now, masked := unknownPlaceholders(text, table), 0
			if entries[0].Reason == mask.ImageDoubt {
				kind := "image"
				if strings.HasPrefix(text, pdfStart) {
					kind = "PDF"
				}
				now = f.read(body.File{Kind: kind, Data: text}, table).doubts
			} else {
				now = append(now, masker.Doubts(text, func(v string) bool { return known[v] }, reader.People)...)
				masked = masker.Count(text)
			}
			more := masked - entries[0].Masked
			for _, e := range entries {
				still := slices.ContainsFunc(now, func(d mask.Doubt) bool {
					return e.Same(doubts.Entry{Reason: d.Reason, Kind: string(d.Kind), Label: d.Label, Shape: d.Shape})
				})
				note(e, func(r *Replayed) {
					if still {
						r.Still++
						return
					}
					r.Fixed++
					more -= e.Count
				})
			}
			if more > 0 {
				i := slices.IndexFunc(out, func(r Replayed) bool { return r.Same(entries[0]) })
				out[i].More += more
			}
			return len(wanted) > 0
		})
		if err != nil {
			return nil, err
		}
		for _, entries := range wanted {
			for _, e := range entries {
				note(e, func(r *Replayed) { r.Gone++ })
			}
		}
	}
	return out, nil
}

func transcripts(dirs []string, session string) []string {
	if !accountID.MatchString(session) {
		return nil
	}
	var out []string
	for _, dir := range dirs {
		own, _ := filepath.Glob(filepath.Join(dir, "projects", "*", session+".jsonl"))
		out = append(out, own...)
		folders, _ := filepath.Glob(filepath.Join(dir, "projects", "*", session))
		for _, folder := range folders {
			filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && filepath.Ext(path) == ".jsonl" {
					out = append(out, path)
				}
				return nil
			})
		}
	}
	return out
}

func eachText(ctx context.Context, paths []string, do func(string) bool) error {
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		lines := bufio.NewScanner(file)
		lines.Buffer(nil, replayLine)
		more := true
		for more && lines.Scan() {
			if ctx.Err() != nil {
				file.Close()
				return ctx.Err()
			}
			var v any
			if json.Unmarshal(lines.Bytes(), &v) == nil {
				more = walkText(v, do)
			}
		}
		err = lines.Err()
		file.Close()
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	return nil
}

func walkText(v any, do func(string) bool) bool {
	switch v := v.(type) {
	case string:
		return do(v)
	case []any:
		for _, x := range v {
			if !walkText(x, do) {
				return false
			}
		}
	case map[string]any:
		for _, x := range v {
			if !walkText(x, do) {
				return false
			}
		}
	}
	return true
}
