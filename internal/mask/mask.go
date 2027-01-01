package mask

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const remaskMinLength = 8

var (
	Placeholder     = regexp.MustCompile(`SZ_[A-Z]+_[0-9a-f]{12}`)
	onlyPlaceholder = regexp.MustCompile(`^[^\p{L}\p{N}]*` + Placeholder.String() + `[^\p{L}\p{N}]*$`)
)

type Finding struct {
	Start, End int
	Kind       Kind
	Value      string
	Name       string
}

type Entry struct {
	Token string
	Kind  Kind
	Name  string
	Local bool
	Site  string
}

type Masker struct {
	key   []byte
	cache *findCache
}

func New(key []byte) *Masker {
	return &Masker{key: key, cache: newFindCache(60000)}
}

func (m *Masker) token(kind Kind, value string) string {
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte(value))
	return "SZ_" + string(kind) + "_" + hex.EncodeToString(mac.Sum(nil))[:12]
}

func (m *Masker) find(text string) []Finding {
	found, _ := m.lookup(text)
	return found
}

// lookup dit aussi si le texte est nouveau pour le cache.
func (m *Masker) lookup(text string) (found []Finding, fresh bool) {
	if found, ok := m.cache.get(text); ok {
		return found, false
	}
	found = keep(append(m.scan(text), m.encodedFindings(text)...))
	m.cache.put(text, found)
	return found, len(text) >= cacheMinLength
}

func (m *Masker) scan(text string) []Finding {
	var spans []Finding
	lower, digits := strings.ToLower(text), 0
	for i := range len(text) {
		if text[i] >= '0' && text[i] <= '9' {
			digits++
		}
	}
	for _, r := range rules {
		if !r.possible(lower, digits) {
			continue
		}
		for _, loc := range r.re.FindAllStringSubmatchIndex(text, -1) {
			start, end := loc[2*r.value], loc[2*r.value+1]
			if start < 0 {
				continue
			}
			value := text[start:end]
			if r.bounded && !isolated(text, start, end) || inSeries(r.kind, text, start, end) {
				continue
			}
			if r.valid != nil && !r.valid(value) || r.allow != nil && !r.allow(groups(text, loc)) {
				continue
			}
			f := Finding{Start: start, End: end, Kind: r.kind, Value: value}
			if r.name > 0 {
				f.Name = text[loc[2*r.name]:loc[2*r.name+1]]
			}
			spans = append(spans, f)
		}
	}
	passwords := map[int]bool{}
	for _, f := range spans {
		if f.Kind == Secret && strings.HasPrefix(text[f.End:], "@") {
			passwords[f.End] = true
		}
	}
	spans = append(append(spans, personalFindings(text)...), contactFindings(text, lower)...)
	return slices.DeleteFunc(spans, func(f Finding) bool {
		return f.Kind == Email && passwords[f.Start+strings.LastIndexByte(f.Value, '@')] || f.Kind == Name && exampleName(f.Value) || onlyPlaceholder.MatchString(f.Value) || examplePayment(f.Kind, f.Value) || f.Kind == Secret && exampleSecret(f.Value) || f.Kind == Phone && examplePhone(f.Value)
	})
}

func groups(text string, loc []int) []string {
	out := make([]string, len(loc)/2)
	for i := range out {
		if loc[2*i] >= 0 {
			out[i] = text[loc[2*i]:loc[2*i+1]]
		}
	}
	return out
}

func keep(spans []Finding) []Finding {
	sort.SliceStable(spans, func(a, b int) bool {
		if spans[a].Start != spans[b].Start {
			return spans[a].Start < spans[b].Start
		}
		if la, lb := spans[a].End-spans[a].Start, spans[b].End-spans[b].Start; la != lb {
			return la > lb
		}
		return spans[a].Name != "" && spans[b].Name == ""
	})
	kept := spans[:0]
	end := -1
	for _, s := range spans {
		if s.Start >= end {
			kept = append(kept, s)
			end = s.End
		}
	}
	return kept
}

type Record struct {
	Kind  Kind   `json:"k"`
	Name  string `json:"n,omitempty"`
	Value string `json:"v"`
	Local bool   `json:"l,omitempty"`
	Token string `json:"t,omitempty"`
	Site  string `json:"u,omitempty"`
}

type Table struct {
	m        *Masker
	linked   bool
	sites    bool
	forward  map[string]string
	backward map[string]string
	entries  map[string]Entry
	values   map[string]string
	used     map[string]bool
	order    []string
	added    int
	replacer *strings.Replacer
	names    map[string][]string
	spelled  spellings
	persons  map[string][][]string
	boxes    map[string][]string
	system   bool
	fresh    []string

	// since est le début de la session, choices les décisions du passage en cours (messages, puis système).
	since   int64
	scopes  [2]*Choices
	choices *Choices
	passed  map[string]Kind
}

func (m *Masker) NewTable() *Table {
	return &Table{m: m, forward: map[string]string{}, backward: map[string]string{}, entries: map[string]Entry{}, values: map[string]string{}, used: map[string]bool{}}
}

func (t *Table) store(kind Kind, value, name string, local bool) string {
	return t.keep(t.tokenFor(kind, value), kind, value, name, local)
}

func (t *Table) keep(tok string, kind Kind, value, name string, local bool) string {
	t.forward[value] = tok
	t.backward[tok] = value
	t.entries[tok] = Entry{Token: tok, Kind: kind, Name: name, Local: local}
	t.values[tok] = value
	t.replacer, t.names, t.persons, t.boxes = nil, nil, nil, nil
	return tok
}

func (t *Table) add(kind Kind, value, name string) string {
	tok, ok := t.forward[value]
	if !ok {
		tok = t.store(kind, value, name, kind == Name || kind == Private || commonWord(kind, value))
		t.added++
	}
	if !t.used[tok] {
		t.used[tok] = true
		t.order = append(t.order, tok)
	}
	return tok
}

func (t *Table) Import(records []Record) {
	t.linked = t.linked || slices.ContainsFunc(records, func(r Record) bool { return r.Kind == linkedMark })
	for _, r := range records {
		if r.Kind == linkedMark {
			t.since, _ = strconv.ParseInt(r.Name, 10, 64)
			t.sites = r.Token == siteRule
			continue
		}
		if _, ok := t.forward[r.Value]; ok {
			continue
		}
		tok := r.Token
		if tok == "" {
			tok = t.tokenFor(r.Kind, r.Value)
		}
		t.keep(tok, r.Kind, r.Value, r.Name, r.Local)
		if r.Site != "" {
			e := t.entries[tok]
			e.Site = r.Site
			t.entries[tok] = e
		}
	}
}

func (t *Table) Records() []Record {
	out := make([]Record, 0, len(t.values))
	for tok, v := range t.values {
		e := t.entries[tok]
		r := Record{Kind: e.Kind, Name: e.Name, Value: v, Local: e.Local, Site: e.Site}
		if t.linked {
			r.Token = tok
		}
		out = append(out, r)
	}
	if t.linked {
		mark := Record{Kind: linkedMark, Name: strconv.FormatInt(t.since, 10)}
		if t.sites {
			mark.Token = siteRule
		}
		out = append(out, mark)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Value < out[b].Value })
	return out
}

func (t *Table) Added() int { return t.added }

// Fresh rend les textes que la passerelle lit pour la première fois depuis son démarrage.
func (t *Table) Fresh() []string { return t.fresh }

func (t *Table) Kinds(text string) []Kind {
	if !strings.Contains(text, "SZ_") {
		return nil
	}
	var out []Kind
	for _, tok := range Placeholder.FindAllString(text, -1) {
		if e, ok := t.entries[tok]; ok {
			out = append(out, e.Kind)
		}
	}
	return out
}

func (t *Table) Learn(text string) {
	for _, f := range t.found(text) {
		t.add(f.Kind, f.Value, f.Name)
	}
}

func jsonEscaped(v string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	s := strings.TrimSuffix(b.String(), "\n")
	return s[1 : len(s)-1]
}

func (t *Table) known() *strings.Replacer {
	if t.replacer != nil {
		return t.replacer
	}
	type pair struct{ old, token string }
	var pairs []pair
	for v, tok := range t.forward {
		if len(v) < remaskMinLength || t.entries[tok].Local || t.choices.shows(t.entries[tok].Kind, v) {
			continue
		}
		pairs = append(pairs, pair{v, tok})
		if esc := jsonEscaped(v); esc != v {
			pairs = append(pairs, pair{esc, tok})
		}
	}
	sort.Slice(pairs, func(a, b int) bool {
		if len(pairs[a].old) != len(pairs[b].old) {
			return len(pairs[a].old) > len(pairs[b].old)
		}
		return pairs[a].old < pairs[b].old
	})
	args := make([]string, 0, 2*len(pairs))
	for _, p := range pairs {
		args = append(args, p.old, p.token)
	}
	t.replacer = strings.NewReplacer(args...)
	return t.replacer
}

func (t *Table) Mask(text string) string {
	found := t.found(text)
	known := t.known()
	rest := func(s string) string { return t.remaskNames(known.Replace(s)) }
	var out strings.Builder
	pos := 0
	for _, f := range found {
		out.WriteString(rest(text[pos:f.Start]))
		out.WriteString(t.add(f.Kind, f.Value, f.Name))
		pos = f.End
	}
	out.WriteString(rest(text[pos:]))
	masked := out.String()
	if strings.Contains(masked, "SZ_") {
		for _, tok := range Placeholder.FindAllString(masked, -1) {
			if _, ok := t.entries[tok]; ok && !t.used[tok] {
				t.used[tok] = true
				t.order = append(t.order, tok)
			}
		}
	}
	return masked
}

// Span est un passage à cacher dans un texte qu'on ne peut pas réécrire, comme celui d'une image.
type Span struct {
	Start, End int
	Token      string
	Record     Record
}

// Spans rend les passages que Mask remplacerait dans ce texte, dans l'ordre, sans rien ajouter à la table : Use retient ceux qui sont cachés.
func (t *Table) Spans(text string) []Span {
	var out []Span
	free := func(start, end int) bool {
		return !slices.ContainsFunc(out, func(s Span) bool { return start < s.End && s.Start < end })
	}
	for _, f := range t.found(text) {
		out = append(out, Span{f.Start, f.End, t.tokenFor(f.Kind, f.Value), Record{Kind: f.Kind, Name: f.Name, Value: f.Value}})
	}
	var held []string
	for v, tok := range t.forward {
		if len(v) >= remaskMinLength && !t.entries[tok].Local && strings.Contains(text, v) && !t.choices.shows(t.entries[tok].Kind, v) {
			held = append(held, v)
		}
	}
	sort.Slice(held, func(a, b int) bool {
		if len(held[a]) != len(held[b]) {
			return len(held[a]) > len(held[b])
		}
		return held[a] < held[b]
	})
	for _, v := range held {
		for at := 0; ; {
			i := strings.Index(text[at:], v)
			if i < 0 {
				break
			}
			if start := at + i; free(start, start+len(v)) {
				e := t.entries[t.forward[v]]
				out = append(out, Span{start, start + len(v), e.Token, Record{Kind: e.Kind, Name: e.Name, Value: v}})
			}
			at += i + len(v)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Start < out[b].Start })
	return out
}

// Knows dit qu'une valeur est déjà dans la table de la session.
func (t *Table) Knows(value string) bool {
	_, ok := t.forward[value]
	return ok
}

// Use compte une valeur déjà connue comme présente dans la requête.
func (t *Table) Use(r Record) { t.add(r.Kind, r.Value, r.Name) }

// Token donne le repère d'une valeur sans l'inscrire dans la table.
func (t *Table) Token(r Record) string { return t.tokenFor(r.Kind, r.Value) }

func plainText(v string) string { return v }

func anyValue(Entry) bool { return true }

func (t *Table) unmask(text string, encode func(string) string, allow func(Entry) bool) string {
	if !strings.Contains(text, "SZ_") {
		return text
	}
	return Placeholder.ReplaceAllStringFunc(text, func(tok string) string {
		if v, ok := t.backward[tok]; ok && allow(t.entries[tok]) {
			return encode(t.unmask(v, plainText, allow))
		}
		return tok
	})
}

func (t *Table) Unmask(text string) string {
	return t.unmask(text, plainText, anyValue)
}

func (t *Table) UnmaskJSON(text string) string {
	return t.unmask(text, jsonEscaped, anyValue)
}

func (t *Table) Entries() []Entry {
	out := make([]Entry, 0, len(t.order))
	for _, tok := range t.order {
		out = append(out, t.entries[tok])
	}
	return out
}

type findCache struct {
	mu       sync.Mutex
	limit    int
	current  map[[32]byte][]Finding
	previous map[[32]byte][]Finding
}

func newFindCache(limit int) *findCache {
	return &findCache{limit: limit, current: map[[32]byte][]Finding{}, previous: map[[32]byte][]Finding{}}
}

const cacheMinLength = 32

func (c *findCache) get(text string) ([]Finding, bool) {
	if len(text) < cacheMinLength {
		return nil, false
	}
	key := sha256.Sum256([]byte(text))
	c.mu.Lock()
	defer c.mu.Unlock()
	if f, ok := c.current[key]; ok {
		return f, true
	}
	if f, ok := c.previous[key]; ok {
		c.current[key] = f
		return f, true
	}
	return nil, false
}

func (c *findCache) has(text string) bool {
	_, ok := c.get(text)
	return ok
}

func (c *findCache) put(text string, found []Finding) {
	if len(text) < cacheMinLength {
		return
	}
	key := sha256.Sum256([]byte(text))
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.current) >= c.limit {
		c.previous, c.current = c.current, map[[32]byte][]Finding{}
	}
	c.current[key] = found
}
