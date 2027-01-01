package mask

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// KnownPerson est le nom d'une personne de la session retrouvé dans une image. Sure vaut faux quand un mot est lu avec une lettre fausse.
type KnownPerson struct {
	Passage
	Sure bool
}

var nameWord = regexp.MustCompile(`\p{L}[\p{L}'’\-]*`)

// people range les noms complets de la session par mot, sous leur forme commune.
func (t *Table) people() map[string][][]string {
	if t.persons == nil {
		t.persons = map[string][][]string{}
		for v, tok := range t.forward {
			if t.entries[tok].Kind != Name || t.choices.shows(Name, v) || !strings.Contains(v, " ") || exampleName(v) {
				continue
			}
			words := strings.Fields(sameForm(Name, v))
			for _, w := range slices.Compact(slices.Clone(words)) {
				t.persons[w] = append(t.persons[w], words)
			}
		}
	}
	return t.persons
}

// KnownPeople rend les noms complets de la session écrits dans une image, même au milieu d'une phrase. Un mot lu de travers est admis si les autres sont exacts.
func (t *Table) KnownPeople(text string) []KnownPerson {
	people := t.people()
	if len(people) == 0 {
		return nil
	}
	words := nameWord.FindAllStringIndex(text, -1)
	for _, w := range words {
		if r, _ := utf8.DecodeRuneInString(text[w[0]:]); unicode.IsLower(r) {
			w[0] += quoted(text[w[0]:w[1]])
		}
		w[1] = w[0] + len(t.bare(text[w[0]:w[1]]))
	}
	var out []KnownPerson
	for i := 0; i < len(words); i++ {
		best, last := KnownPerson{}, i
		for j := i + 1; j < len(words) && j < i+4 && text[words[j-1][1]:words[j][0]] == " "; j++ {
			v := text[words[i][0]:words[j][1]]
			if !person(v) {
				continue
			}
			if found, sure := closest(people, strings.Fields(sameForm(Name, v))); found && (sure || !best.Sure) {
				best, last = KnownPerson{Passage{words[i][0], words[j][1]}, sure}, j
			}
		}
		if last > i {
			out = append(out, best)
			i = last
		}
	}
	return out
}

// closest cherche des mots parmi les noms connus : tous exacts, ou un seul à une lettre près.
func closest(people map[string][][]string, words []string) (found, sure bool) {
	for _, w := range words {
		for _, known := range people[w] {
			if len(known) != len(words) {
				continue
			}
			if slices.Equal(known, words) {
				return true, true
			}
			read, want := without(words, known), without(known, words)
			if len(read) == 1 && len(want) == 1 && oneLetterAway(read[0], want[0]) {
				found = true
			}
		}
	}
	return found, false
}

func without(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(w string) bool { return slices.Contains(b, w) })
}

func oneLetterAway(read, want string) bool {
	return utf8.RuneCountInString(want) >= 4 && letterGap([]rune(want), []rune(read)) == 1 && !firstNames()[read] && !ordinary[read]
}

// letterGap compte les lettres à changer pour passer d'un mot à l'autre.
func letterGap(want, got []rune) int {
	row := make([]int, len(got)+1)
	for j := range row {
		row[j] = j
	}
	editRow(row, want, got)
	return row[len(got)]
}

// mailboxes range les adresses e-mail connues de la session par nom de boîte, sans ponctuation ni chiffres de fin.
func (t *Table) mailboxes() map[string][]string {
	if t.boxes == nil {
		t.boxes = map[string][]string{}
		for v, tok := range t.forward {
			if local, _, ok := strings.Cut(v, "@"); ok && t.entries[tok].Kind == Email && !t.choices.shows(Email, v) {
				key := strings.TrimRight(sameForm(Private, local), "0123456789")
				t.boxes[key] = append(t.boxes[key], v)
			}
		}
	}
	return t.boxes
}

// ownerOf rend le nom complet qui commence ici quand une adresse e-mail de la session en est faite. Le prompt système n'est pas concerné : le changer en route ferait relire toute la session.
func (t *Table) ownerOf(text string) string {
	if t.system || len(t.mailboxes()) == 0 {
		return ""
	}
	best := ""
	for end, n := wordEnd(text), 1; n < 4 && strings.HasPrefix(text[end:], " "); n++ {
		w := text[end+1:]
		w = w[:wordEnd(w)]
		if r, _ := utf8.DecodeRuneInString(w); !unicode.IsUpper(r) && !particles[w] {
			break
		}
		end += 1 + len(w)
		if v := t.bare(text[:end]); t.ownsMailbox(v) {
			best = v
		}
	}
	return best
}

func (t *Table) ownsMailbox(v string) bool {
	words := strings.Fields(v)
	first, last := words[0], words[len(words)-1]
	a, b := sameForm(Private, first), sameForm(Private, last)
	if a == "" || b == "" {
		return false
	}
	for _, key := range []string{a + b, b + a, a[:1] + b, b + a[:1], initials(first) + b, b + initials(first), b[:1] + a, a + b[:1]} {
		for _, address := range t.mailboxes()[key] {
			local, domain, _ := strings.Cut(address, "@")
			oneWord := (key == a+b || key == b+a) && !strings.ContainsAny(local, "._-")
			if mailboxOf(v, key, domain) && (!oneWord || firstNames()[sameForm(Name, first)] || firstNames()[sameForm(Name, last)]) {
				return true
			}
		}
	}
	return false
}
