package mask

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Private est le type d'une valeur que l'utilisateur a demandé de toujours masquer.
const Private Kind = "PRIVATE"

// Choice est une décision de l'utilisateur : une valeur à toujours masquer, ou à ne jamais masquer quand Clear est vrai, ou, sans valeur, une session en bypass. Les dates sont en millisecondes, zéro pour « jamais ».
type Choice struct {
	Value   string `json:"v,omitempty"`
	Clear   bool   `json:"c,omitempty"`
	Session string `json:"s,omitempty"`
	Added   int64  `json:"a"`
	Until   int64  `json:"u,omitempty"`
	Ended   int64  `json:"e,omitempty"`
}

func (c Choice) Bypass() bool { return c.Value == "" }

func (c Choice) Active(at time.Time, session string) bool {
	ms := at.UnixMilli()
	return c.Added <= ms && (c.Until == 0 || ms < c.Until) && (c.Ended == 0 || ms < c.Ended) && (c.Session == "" || c.Session == session)
}

// Choices est un ensemble de décisions prêt à servir. Une valeur nulle ne décide de rien.
type Choices struct {
	id     string
	bypass bool
	hidden *regexp.Regexp
	clear  *regexp.Regexp
	cache  *findCache
}

func NewChoices(list []Choice) *Choices {
	if len(list) == 0 {
		return nil
	}
	raw, _ := json.Marshal(list)
	c := &Choices{id: string(raw), cache: newFindCache(20000)}
	var hidden, clear []string
	for _, choice := range list {
		switch {
		case choice.Bypass():
			c.bypass = true
		case choice.Clear:
			clear = append(clear, anyWriting(choice.Value))
		default:
			hidden = append(hidden, choice.Value)
		}
	}
	if len(clear) > 0 {
		c.clear = regexp.MustCompile(`(?i)^(?:` + strings.Join(clear, "|") + `)$`)
	}
	if len(hidden) > 0 {
		slices.SortFunc(hidden, func(a, b string) int { return len(b) - len(a) })
		for i, v := range hidden {
			hidden[i] = anyWriting(v)
		}
		c.hidden = regexp.MustCompile(`(?i)` + strings.Join(hidden, "|"))
	}
	return c
}

// anyWriting rend une expression qui reconnaît une valeur avec ou sans accents, et avec ses mots séparés par une espace, un tiret, un point ou rien.
func anyWriting(value string) string {
	var out strings.Builder
	words := strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(" \u00a0-_.", r) })
	for i, word := range words {
		if i > 0 {
			out.WriteString(`[ \x{a0}\-_.]?`)
		}
		for _, r := range strings.ToLower(word) {
			if p, ok := plainLetter[r]; ok {
				r = p
			}
			if at := strings.Index(" "+unaccented, " "+string(r)); at >= 0 {
				group, _, _ := strings.Cut(unaccented[at:], " ")
				out.WriteString("[" + group + "]")
			} else {
				out.WriteString(regexp.QuoteMeta(string(r)))
			}
		}
	}
	return out.String()
}

func (c *Choices) find(text string) []Finding {
	if c == nil || c.hidden == nil {
		return nil
	}
	if found, ok := c.cache.get(text); ok {
		return found
	}
	var out []Finding
	for _, at := range c.hidden.FindAllStringIndex(text, -1) {
		if at[1] > at[0] && isolated(text, at[0], at[1]) {
			out = append(out, Finding{Start: at[0], End: at[1], Kind: Private, Value: text[at[0]:at[1]]})
		}
	}
	c.cache.put(text, out)
	return out
}

// shows dit qu'une valeur passe en clair : toutes, en bypass, ou celle que l'utilisateur a dite masquée à tort. Jamais un secret ni ce qu'il veut toujours masquer.
func (c *Choices) shows(kind Kind, value string) bool {
	return c != nil && kind != Secret && kind != Private && (c.bypass || c.clear != nil && c.clear.MatchString(strings.TrimSpace(value)))
}

// Shows dit qu'une décision de l'utilisateur laisse cette valeur lisible.
func (t *Table) Shows(r Record) bool { return t.choices.shows(r.Kind, r.Value) }

// Choose donne les décisions qui valent pour le prompt système et pour les messages. Le système garde celles du début de la session : le changer en route ferait refuser le prochain tour.
func (t *Table) Choose(system, messages *Choices) {
	t.scopes = [2]*Choices{messages, system}
	t.Scope(false)
}

func (t *Table) Scope(system bool) {
	next := t.scopes[0]
	if system {
		next = t.scopes[1]
	}
	if system != t.system {
		t.system, t.names = system, nil
	}
	if next != t.choices {
		t.choices, t.replacer, t.names, t.persons, t.boxes = next, nil, nil, nil, nil
	}
}

// found rend les passages à masquer d'un texte, décisions de l'utilisateur comprises.
func (t *Table) found(text string) []Finding {
	found, fresh := t.m.lookup(text)
	if fresh {
		t.fresh = append(t.fresh, text)
	}
	if t.choices == nil {
		return found
	}
	if extra := t.choices.find(text); len(extra) > 0 {
		found = keep(append(slices.Clone(found), extra...))
	}
	if !t.choices.bypass && t.choices.clear == nil {
		return found
	}
	return slices.DeleteFunc(slices.Clone(found), func(f Finding) bool {
		if !t.choices.shows(f.Kind, f.Value) {
			return false
		}
		if t.choices.bypass {
			t.pass(f.Kind, f.Value)
		}
		return true
	})
}

func (t *Table) pass(kind Kind, value string) {
	if t.passed == nil {
		t.passed = map[string]Kind{}
	}
	t.passed[t.tokenFor(kind, value)] = kind
}

// Bypassed dit que les messages de cette session partent en clair, secrets mis à part.
func (t *Table) Bypassed() bool { return t.choices != nil && t.choices.bypass }

// ChoicesID change dès que les décisions en cours changent : un avis rendu avant ne vaut plus.
func (t *Table) ChoicesID() string {
	if t.choices == nil {
		return ""
	}
	return t.choices.id
}

// Watch rend les valeurs que do laisse passer, pour les compter aussi quand son résultat ressert.
func (t *Table) Watch(do func()) map[string]Kind {
	before := t.passed
	t.passed = nil
	do()
	seen := t.passed
	t.passed = before
	return seen
}

func (t *Table) Pass(seen map[string]Kind) {
	if t.passed == nil {
		t.passed = map[string]Kind{}
	}
	maps.Copy(t.passed, seen)
}

// Passed compte les valeurs parties en clair par décision de l'utilisateur.
func (t *Table) Passed() map[Kind]int {
	if len(t.passed) == 0 {
		return nil
	}
	out := map[Kind]int{}
	for _, kind := range t.passed {
		out[kind]++
	}
	return out
}
