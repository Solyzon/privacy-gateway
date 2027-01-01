package gateway

import (
	"context"
	"crypto/sha256"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

const (
	verdictLimit = 4000
	verdictBytes = 64 << 20
	retryAfter   = 10 * time.Minute
)

type verdict struct {
	checked body.Checked
	values  []mask.Record
	passed  map[string]mask.Kind
	doubts  []mask.Doubt
	hidden  map[mask.Kind]int
	spots   []Spot
	// missed donne l'heure où l'image n'a pas pu être lue, et failures combien de fois le lecteur, prêt, a échoué sur elle.
	missed   time.Time
	failures int
}

// again dit qu'une image partie sans lecture mérite un nouvel essai : tout de suite si le lecteur n'était pas prêt, plus tard s'il échoue sur elle, car un disque plein le fait échouer aussi.
func (v verdict) again(ready bool) bool {
	return !v.missed.IsZero() && ready && (v.failures < 2 || time.Since(v.missed) > retryAfter)
}

type verdictKey = [32]byte

// files garde l'avis rendu sur chaque image d'une session, en mémoire seulement : la même image part avec les mêmes octets à chaque tour.
type files struct {
	reader *vision.Reader
	watch  *watch
	seen   *seen

	mu       sync.Mutex
	current  map[verdictKey]verdict
	previous map[verdictKey]verdict
	size     int
}

func newFiles(home string) *files {
	return &files{reader: vision.New(home), current: map[verdictKey]verdict{}}
}

func (f *files) get(key verdictKey) (verdict, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.current[key]; ok {
		return v, true
	}
	v, ok := f.previous[key]
	if ok {
		f.keep(key, v)
	}
	return v, ok
}

func (f *files) put(key verdictKey, v verdict) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keep(key, v)
}

func (f *files) keep(key verdictKey, v verdict) {
	if len(f.current) >= verdictLimit || f.size+len(v.checked.Data) > verdictBytes {
		f.previous, f.current, f.size = f.current, map[verdictKey]verdict{}, 0
	}
	f.current[key] = v
	f.size += len(v.checked.Data)
}

func (f *files) check(ctx context.Context, session string, table *mask.Table) func(body.File) body.Checked {
	return func(file body.File) body.Checked {
		if file.Kind == "fichier" || !f.reader.Available() {
			return body.Checked{}
		}
		key := sha256.Sum256([]byte(session + "\x00" + table.ChoicesID() + "\x00" + file.Data))
		v, ok := f.get(key)
		if !ok || v.again(f.reader.Ready()) {
			if ctx.Err() != nil {
				return body.Checked{}
			}
			failures := v.failures
			passed := table.Watch(func() { v = f.read(file, table) })
			v.passed = passed
			v.failures += failures
			f.watch.image(session, file.Data, v.doubts)
			f.seen.add(file, v)
			v.spots = nil
			f.put(key, v)
		}
		table.Pass(v.passed)
		for _, r := range v.values {
			table.Use(r)
		}
		return v.checked
	}
}

var (
	evenPhone   = regexp.MustCompile(`^(?:\+\d{1,3} ?\d(?: \d\d){4}|\+\d{9,14}|\d\d(?: \d\d){4}|\d\d(?:\.\d\d){4}|\d\d(?:-\d\d){4})$`)
	phoneLabel  = regexp.MustCompile(`(?i)(?:t[ée]l(?:[ée]phone)?|mobile|portable|phone|fax)[^\n]{0,12}$`)
	wordy       = regexp.MustCompile(`^(?:[A-HJ-NP-Z]?[a-z]{3,}|[A-Z]{3,}|\d+|[^\w\s|])+$`)
	edge        = regexp.MustCompile(`[01][A-Za-z]|(?:^|[^A-Za-z])l`)
	plainHex    = regexp.MustCompile(`^(?:[0-9a-f\-]+|[0-9A-F\-]+)$`)
	mixedEmail  = regexp.MustCompile(`[a-z].*[IO]|[IO].*[a-z]|[a-z]0[a-z]|\|`)
	publicEmail = regexp.MustCompile(`(?i)^(?:contact|hello|bonjour|info|infos|support|help|aide|team|equipe|sales|press|presse|jobs|recrutement|newsletter|no-?reply|ne-?pas-?repondre|admin|billing|votre|your|you|nom|prenom|name|email|user|utilisateur|(?:prenom|first)[._-]?(?:nom|last)|(?:jean|marie)[._-]?(?:dupont|martin|durand)|(?:john|jane)[._-]?(?:doe|smith)|j(?:ohn|ane)|hello[._-]\w+)(?:\+[\w.-]+)?@`)
	postalCode  = regexp.MustCompile(`\b\d{5}\b`)
)

// certain écarte, dans une image, ce que la forme ne prouve pas et ce que la lecture confond (l, I et 1, O et 0) : mieux vaut laisser en clair que cacher autre chose ou remettre une valeur fausse.
// Un PDF qui porte son texte n'a pas ce doute.
func certain(r mask.Record, before string) bool {
	switch r.Kind {
	case mask.Phone:
		return evenPhone.MatchString(r.Value) || len(r.Value) == 10 && !strings.ContainsAny(r.Value, " .-") && phoneLabel.MatchString(before)
	case mask.Address:
		return postalCode.MatchString(r.Value)
	case mask.Email:
		return !mixedEmail.MatchString(r.Value) && !publicEmail.MatchString(r.Value)
	case mask.Name:
		return false
	case mask.Secret:
		return !strings.ContainsAny(r.Value, "lI1|O0o") || wordy.MatchString(r.Value) && !edge.MatchString(r.Value) || plainHex.MatchString(r.Value)
	}
	return true
}

const (
	blindLabel = "SECRET"
	blindNote  = "a secret without placeholder, to ask for as text if it is needed"

	emailLabel = "EMAIL"
	doubtNote  = "a name or an e-mail without placeholder, its spelling being unsure in the picture"

	bandLabel    = "MRZ"
	holderLabel  = "NAME"
	valueLabel   = "HIDDEN"
	identityNote = "the portrait (blurred) and the machine-readable lines of an identity document, hidden on purpose"
)

func (f *files) read(file body.File, table *mask.Table) verdict {
	v := verdict{hidden: map[mask.Kind]int{}}
	type target struct {
		record mask.Record
		sure   bool
		read   bool
		// blind s'écrit à la place du passage quand sa valeur n'est pas certaine.
		blind string
	}
	identity := false
	found := map[vision.Box]target{}
	var readable []Spot
	var all []vision.Text
	data, media, err := f.reader.Redact(file.Data, file.Kind == "PDF", func(texts []vision.Text) vision.Choice {
		var choice vision.Choice
		all = texts
		var names []string
		for _, text := range texts {
			if id, card := mask.ReadIdentity(text.Value); card {
				names = append(names, id.Names...)
			}
		}
		for i, text := range texts {
			if !text.Exact {
				text.Value = letters(text.Value)
			}
			for _, c := range text.Cells {
				readable = append(readable, spots(text, c.Passage, "", text.Value[c.Start:c.End])...)
			}
			add := func(start, end int, label string, t target) {
				if table.Shows(t.record) {
					return
				}
				from := utf8.RuneCountInString(text.Value[:start])
				box := vision.Box{Text: i, Start: from, End: from + utf8.RuneCountInString(text.Value[start:end]), Label: label}
				choice.Boxes, found[box] = append(choice.Boxes, box), t
			}
			var band, holder []mask.Passage
			if id, card := mask.ReadIdentity(text.Value); card && !table.Bypassed() {
				identity, band, holder = true, id.Band, id.Holder(text.Value, names)
				values := id.Values(text.Value, holder)
				choice.Faces = append(choice.Faces, i)
				for _, p := range band {
					add(p.Start, p.End, bandLabel, target{blind: bandLabel})
				}
				for _, p := range holder {
					r := mask.Record{Kind: mask.Name, Value: text.Value[p.Start:p.End]}
					add(p.Start, p.End, table.Token(r), target{record: r, sure: true, read: text.Exact, blind: holderLabel})
				}
				for _, f := range values {
					r := mask.Record{Kind: f.Kind, Value: f.Value}
					add(f.Start, f.End, table.Token(r), target{record: r, sure: true, read: text.Exact, blind: valueLabel})
					holder = append(holder, mask.Passage{Start: f.Start, End: f.End})
				}
			}
			spans := table.Spans(text.Value)
			if !text.Exact && !table.Bypassed() {
				for _, p := range mask.PicturedNames(text.Value) {
					if !slices.ContainsFunc(append(band, holder...), p.Meets) {
						r := mask.Record{Kind: mask.Name, Name: mask.Pictured, Value: text.Value[p.Start:p.End]}
						add(p.Start, p.End, table.Token(r), target{record: r, sure: true})
						holder = append(holder, p)
					}
				}
				for _, p := range table.KnownPeople(text.Value) {
					if slices.ContainsFunc(append(band, holder...), p.Meets) {
						continue
					}
					r := mask.Record{Kind: mask.Name, Name: mask.Pictured, Value: text.Value[p.Start:p.End]}
					blind := ""
					if !p.Sure {
						blind = holderLabel
					}
					add(p.Start, p.End, table.Token(r), target{record: r, sure: p.Sure, blind: blind})
					holder = append(holder, p.Passage)
				}
			}
			if !table.Bypassed() {
				for _, p := range append(mask.ColumnNames(text.Value, text.Cells), mask.StackedNames(text.Value, text.Cells)...) {
					if !slices.ContainsFunc(append(band, holder...), p.Meets) {
						r := mask.Record{Kind: mask.Name, Name: mask.Pictured, Value: text.Value[p.Start:p.End]}
						add(p.Start, p.End, table.Token(r), target{record: r, sure: true, blind: holderLabel})
						holder = append(holder, p)
					}
				}
			}
			reachable := slices.ContainsFunc(spans, func(s mask.Span) bool {
				return (s.Record.Kind == mask.Email || s.Record.Kind == mask.Phone) && certain(s.Record, text.Value[:s.Start])
			})
			for _, s := range spans {
				if slices.ContainsFunc(append(band, holder...), mask.Passage{Start: s.Start, End: s.End}.Meets) {
					continue
				}
				before := text.Value[:s.Start]
				sure := text.Exact || table.Knows(s.Record.Value) || certain(s.Record, before) || s.Record.Kind == mask.Name && reachable
				blind := ""
				if s.Record.Kind == mask.Secret && mask.SensitiveLabel(strings.TrimRight(before, " \t\u00a0:=→*`\"'«")) {
					blind = blindLabel
				}
				if !sure && blind == "" && !(s.Record.Kind == mask.Secret && mask.Unmistakable(s.Record.Value)) {
					v.doubts = append(v.doubts, mask.Doubt{Reason: mask.ImageDoubt, Kind: s.Record.Kind, Shape: mask.Shape(s.Record.Value), Sample: mask.Invented(s.Record.Value), Count: 1})
					continue
				}
				add(s.Start, s.End, s.Token, target{record: s.Record, sure: sure, read: text.Exact, blind: blind})
			}
		}
		return choice
	}, func(box vision.Box, again string) (written string) {
		t := found[box]
		defer func() {
			if written != "" {
				v.spots = append(v.spots, hiddenSpots(all[box.Text], box, t.record)...)
			}
		}()
		if !t.read {
			again = letters(again)
		}
		note, label := box.Label, box.Label
		same, close := mask.Reread(t.record.Value, again)
		switch {
		case t.record.Value != "" && t.sure && strings.Contains(oneLine(again), oneLine(t.record.Value)):
			v.values = append(v.values, t.record)
		case t.sure && t.blind == "" && t.record.Kind == mask.Name && same:
			v.values = append(v.values, t.record)
		case t.sure && t.blind == "" && t.record.Kind == mask.Name && close:
			note, label = doubtNote, holderLabel
		case t.sure && t.blind == "" && t.record.Kind == mask.Email && close:
			note, label = doubtNote, emailLabel
		case t.record.Kind == mask.Secret && mask.Unmistakable(t.record.Value) && mask.Unmistakable(again):
			note, label = blindNote, blindLabel
		case t.blind == blindLabel:
			note, label = blindNote, blindLabel
		case t.blind == bandLabel:
			v.hidden[mask.ID]++
			return t.blind
		case t.blind != "":
			v.hidden[t.record.Kind]++
			return t.blind
		default:
			return ""
		}
		v.hidden[t.record.Kind]++
		if !slices.Contains(v.checked.Tokens, note) {
			v.checked.Tokens = append(v.checked.Tokens, note)
		}
		return label
	})
	if err != nil {
		missed := verdict{missed: time.Now()}
		if !errors.Is(err, vision.ErrUnavailable) {
			missed.failures = 1
		}
		return missed
	}
	if identity && data != "" {
		v.checked.Tokens = append(v.checked.Tokens, identityNote)
	}
	if data != "" {
		v.spots = append(v.spots, readable...)
	}
	v.checked.Read, v.checked.Data, v.checked.Media = true, data, media
	return v
}

var barRun = regexp.MustCompile(`[A-Za-z0-9_]\|+[A-Za-z0-9]`)

// letters rend sa lettre au « | » que la reconnaissance met au milieu d'un mot pour un l ou un I.
func letters(s string) string {
	return barRun.ReplaceAllStringFunc(s, func(m string) string { return strings.ReplaceAll(m, "|", "l") })
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (e *logEntry) addFiles(r body.FileReport) {
	if r.Read > 0 {
		e.Files = map[string]int{"read": r.Read, "hidden": r.Hidden}
		for kind, n := range r.Kinds {
			e.Files[kind] = n
		}
	}
	for _, f := range r.Unread {
		if e.Unmasked == nil {
			e.Unmasked = map[string]int{}
		}
		e.Unmasked[f.Kind]++
	}
}
