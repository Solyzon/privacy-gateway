package gateway

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/doubts"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

const doubtQueue = 4096

// watch cherche les doutes après coup, dans un seul fil : une requête ne l'attend jamais, et une file pleine en oublie.
type watch struct {
	store   *doubts.Store
	key     []byte
	version string
	masker  *mask.Masker
	reader  *vision.Reader
	jobs    chan doubtJob
}

type doubtJob struct {
	session, text string
	known         map[string]bool
	ready         []mask.Doubt
}

func newWatch(home string, key []byte, version string, masker *mask.Masker, reader *vision.Reader) *watch {
	store, err := doubts.Open(home, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "doutes :", err)
		return nil
	}
	w := &watch{store: store, key: key, version: version, masker: masker, reader: reader, jobs: make(chan doubtJob, doubtQueue)}
	go w.run()
	return w
}

func (w *watch) push(job doubtJob) {
	select {
	case w.jobs <- job:
	default:
	}
}

// texts confie les textes nouveaux d'une requête. Une session en bypass n'y passe pas : tout y est en clair par choix.
func (w *watch) texts(session string, table *mask.Table) {
	if w == nil || len(table.Fresh()) == 0 || table.Bypassed() {
		return
	}
	known := map[string]bool{}
	for _, r := range table.Records() {
		if r.Kind == mask.Name || r.Kind == mask.Private {
			known[r.Value] = true
		}
	}
	for _, text := range table.Fresh() {
		w.push(doubtJob{session: session, text: text, known: known, ready: unknownPlaceholders(text, table)})
	}
}

func (w *watch) image(session, data string, found []mask.Doubt) {
	if w != nil && len(found) > 0 {
		w.push(doubtJob{session: session, text: data, ready: found})
	}
}

func (w *watch) run() {
	for job := range w.jobs {
		found, masked := job.ready, 0
		if job.known != nil {
			more := w.masker.Doubts(job.text, func(v string) bool { return job.known[v] }, w.reader.People)
			if found = append(found, more...); len(found) > 0 {
				masked = w.masker.Count(job.text)
			}
		}
		if err := w.store.Add(w.entries(job.session, job.text, found, masked)...); err != nil {
			fmt.Fprintln(os.Stderr, "doutes :", err)
		}
	}
}

func (w *watch) entries(session, text string, found []mask.Doubt, masked int) []doubts.Entry {
	if len(found) == 0 {
		return nil
	}
	where, now := doubts.Where(w.key, text), time.Now().UnixMilli()
	out := make([]doubts.Entry, len(found))
	for i, d := range found {
		out[i] = doubts.Entry{At: now, Version: w.version, Session: session, Where: where, Reason: d.Reason, Kind: string(d.Kind), Label: d.Label, Shape: d.Shape, Sample: d.Sample, Count: d.Count, Masked: masked}
	}
	return out
}

var placeholderLike = regexp.MustCompile(`\bSZ_([A-Z]{3,10})_([0-9a-f]{4,20})\b`)

// unknownPlaceholders relève les repères que cette session n'a jamais reçus : Claude Code n'en renvoie aucun, sauf ceux que le modèle a déformés.
func unknownPlaceholders(text string, table *mask.Table) []mask.Doubt {
	if !strings.Contains(text, "SZ_") {
		return nil
	}
	var out []mask.Doubt
	for _, m := range placeholderLike.FindAllStringSubmatch(text, -1) {
		if table.Gave(m[0]) {
			continue
		}
		shape := fmt.Sprintf("%d hex", len(m[2]))
		if len(out) > 0 && out[len(out)-1].Shape == shape && string(out[len(out)-1].Kind) == m[1] {
			out[len(out)-1].Count++
			continue
		}
		out = append(out, mask.Doubt{Reason: doubts.Unknown, Kind: mask.Kind(m[1]), Shape: shape, Count: 1})
	}
	return out
}
