package mask

import (
	_ "embed"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Doubt est un passage laissé en clair qui ressemble à une donnée personnelle, décrit sans jamais porter sa valeur.
type Doubt struct {
	Reason string
	Kind   Kind
	Label  string
	Shape  string
	Sample string
	Count  int
}

const (
	ColumnDoubt   = "column"
	CellDoubt     = "cell"
	SentenceDoubt = "sentence"
	ImageDoubt    = "image"
)

// Person est un nom reconnu par le modèle du système dans une phrase, et la confiance qu'il lui donne.
type Person struct {
	Text  int     `json:"text"`
	Value string  `json:"value"`
	Sure  float64 `json:"sure"`
}

const (
	doubtRows     = 3
	doubtSentence = 1000
	doubtSure     = 0.9
)

//go:embed firstnames/names.txt
var firstNameList string

//go:embed surnames/names.txt
var surnameList string

var (
	firstNames = sync.OnceValue(func() map[string]bool { return nameForms(firstNameList) })
	surnames   = sync.OnceValue(func() map[string]bool { return nameForms(surnameList) })
)

func nameForms(list string) map[string]bool {
	out := map[string]bool{}
	for n := range strings.Lines(list) {
		out[sameForm(Name, strings.TrimSpace(n))] = true
	}
	return out
}

func firstName(v string) bool {
	return slices.ContainsFunc(strings.Fields(v), func(w string) bool { return firstNames()[sameForm(Name, w)] })
}

var (
	twoCapitals = regexp.MustCompile(`\p{Lu}[\p{L}'’\-]+[ \x{a0}]+\p{Lu}[\p{L}'’\-]+`)
	codeSign    = regexp.MustCompile("[{}<>=;`|\\\\]")
	word        = regexp.MustCompile(`[\p{L}]+`)
	linkWord    = regexp.MustCompile(`^(?i:et|ou|and|or|de|du|des|la|le|les|avec|par|chez|pour|with|by|from|bonjour|cher|chère|dear|cordialement|signé|contacter|appeler|m|mr|mrs|ms|mme|mlle|dr|monsieur|madame|sas|sarl|sasu|association|service)$`)
)

// Doubts cherche ce que les règles laissent passer : une colonne de personnes que rien n'annonce, une case restée en clair dans une colonne masquée, un nom en pleine phrase.
func (m *Masker) Doubts(text string, known func(string) bool, people func([]string) []Person) []Doubt {
	found := m.find(text)
	covered := func(start, end int) bool {
		i := sort.Search(len(found), func(i int) bool { return found[i].End > start })
		return i < len(found) && found[i].Start < end
	}
	var all doubtSet
	if slices.ContainsFunc(found, func(f Finding) bool { return f.Kind == Email || f.Kind == Phone }) {
		all.tables(text, found, known)
	}
	if people == nil {
		return all.list
	}
	suspects := sentences(text, covered, known)
	if len(suspects) == 0 {
		return all.list
	}
	for _, p := range people(suspects) {
		if n := len(strings.Fields(p.Value)); p.Sure < doubtSure || n < 2 || n > 4 || p.Text >= len(suspects) || !person(p.Value) || !firstName(p.Value) || known(p.Value) || exampleName(p.Value) {
			continue
		}
		line := suspects[p.Text]
		at := strings.Index(line, p.Value)
		if at < 0 {
			continue
		}
		all.add(Doubt{Reason: SentenceDoubt, Kind: Name, Shape: Shape(p.Value), Sample: Invented(line[wordsBefore(line, at, 2) : at+len(p.Value)])})
	}
	return all.list
}

type doubtSet struct{ list []Doubt }

func (s *doubtSet) add(d Doubt) {
	d.Count = 1
	if i := slices.IndexFunc(s.list, func(x Doubt) bool {
		return x.Reason == d.Reason && x.Kind == d.Kind && x.Label == d.Label && x.Shape == d.Shape
	}); i >= 0 {
		s.list[i].Count++
		return
	}
	s.list = append(s.list, d)
}

func sentences(text string, covered func(int, int) bool, known func(string) bool) []string {
	var out []string
	for _, l := range lines(text) {
		line := text[l.start:l.end]
		if len(line) > doubtSentence || codeSign.MatchString(line) {
			continue
		}
		suspect := slices.ContainsFunc(twoCapitals.FindAllStringIndex(line, -1), func(m []int) bool {
			return firstName(line[m[0]:m[1]]) && !covered(l.start+m[0], l.start+m[1]) && !known(line[m[0]:m[1]])
		})
		if suspect && prose(line) {
			out = append(out, line)
		}
	}
	return out
}

func prose(line string) bool {
	words, lower := strings.Fields(line), 0
	for _, w := range words {
		if strings.IndexFunc(strings.TrimRight(w, ",.:!?"), func(r rune) bool { return !unicode.IsLower(r) && r != '\'' && r != '’' }) < 0 {
			lower++
		}
	}
	return len(words) >= 5 && 2*lower >= len(words)
}

func wordsBefore(line string, at, n int) int {
	for ; n > 0 && at > 0; n-- {
		at = strings.LastIndexAny(strings.TrimRight(line[:at], " \u00a0"), " \u00a0") + 1
	}
	return at
}

// tables relit chaque tableau qui porte des contacts masqués, quelle que soit la façon dont ses colonnes se séparent.
func (s *doubtSet) tables(text string, found []Finding, known func(string) bool) {
	ls := lines(text)
	for i := 0; i < len(ls); i++ {
		line := text[ls[i].start:ls[i].end]
		var split func(span) []span
		best := 0
		for _, d := range []byte{'\t', ';', ',', '|'} {
			if n := strings.Count(line, string(d)); n > best {
				best, split = n, func(l span) []span { return delimitedCells(text, l, d) }
			}
		}
		if best == 0 {
			if !strings.Contains(line, "  ") {
				continue
			}
			split = func(l span) []span { return gapCells(text, l) }
		}
		header := split(ls[i])
		if len(header) < 2 || !headerCells(text, header) {
			continue
		}
		var rows [][]span
		n := 1
		for ; i+n < len(ls); n++ {
			if separatorLine.MatchString(text[ls[i+n].start:ls[i+n].end]) {
				continue
			}
			cells := split(ls[i+n])
			if len(cells) != len(header) {
				break
			}
			rows = append(rows, cells)
		}
		if s.table(text, header, rows, found, known) {
			i += n - 1
		}
	}
}

func (s *doubtSet) table(text string, header []span, rows [][]span, found []Finding, known func(string) bool) bool {
	kindOf := func(c span) Kind {
		i := sort.Search(len(found), func(i int) bool { return found[i].End > c.start })
		if i < len(found) && found[i].Start < c.end {
			return found[i].Kind
		}
		return ""
	}
	contacts := 0
	kinds := make([][]Kind, len(rows))
	for r, cells := range rows {
		kinds[r] = make([]Kind, len(cells))
		reached := false
		for j, c := range cells {
			kinds[r][j] = kindOf(c)
			reached = reached || kinds[r][j] == Email || kinds[r][j] == Phone
		}
		if reached {
			contacts++
		}
	}
	if contacts < doubtRows {
		return false
	}
	for j := range header {
		filled, hidden, people, named := 0, 0, 0, 0
		var clear []int
		for r, cells := range rows {
			v := text[cells[j].start:cells[j].end]
			switch {
			case v == "":
				continue
			case kinds[r][j] == Name || known(v):
				hidden++
			case kinds[r][j] == "":
				clear = append(clear, r)
				if person(v) {
					people++
					if firstName(v) {
						named++
					}
				}
			}
			filled++
		}
		reason := ""
		switch {
		case hidden >= doubtRows && 2*hidden >= filled:
			reason = CellDoubt
		case hidden == 0 && people >= doubtRows && 5*people >= 3*filled && 2*named >= people:
			reason = ColumnDoubt
		default:
			continue
		}
		for _, r := range clear {
			v := text[rows[r][j].start:rows[r][j].end]
			if word.FindString(v) == "" || notPersonal[strings.ToLower(v)] || organizations.MatchString(v) || reason == ColumnDoubt && !person(v) {
				continue
			}
			s.add(Doubt{Reason: reason, Kind: Name, Label: titleOf(text[header[j].start:header[j].end]), Shape: Shape(v), Sample: sampleRows(text, header, rows[r], kinds[r])})
		}
	}
	return true
}

func titleOf(v string) string {
	v = strings.Trim(v, "\ufeff\"'` ")
	if len(v) > 40 || person(v) || strings.ContainsFunc(v, unicode.IsDigit) || firstName(v) {
		return "?"
	}
	return v
}

// sampleRows rend le titre et une ligne aux valeurs inventées, de même structure, prêts pour un test.
func sampleRows(text string, header, row []span, kinds []Kind) string {
	var head, cells []string
	for j, h := range header {
		head = append(head, titleOf(text[h.start:h.end]))
		v := Invented(text[row[j].start:row[j].end])
		switch kinds[j] {
		case Email:
			v = "b.lefort@free.fr"
		case Phone:
			v = "06 12 87 65 43"
		}
		cells = append(cells, v)
	}
	return strings.Join(head, ";") + "\n" + strings.Join(cells, ";")
}

// Shape réduit une valeur à sa forme : « Bastien LEFORT » donne « Aa AA ».
func Shape(v string) string {
	var out []rune
	for _, r := range v {
		c := r
		switch {
		case unicode.IsLower(r):
			if c = 'a'; len(out) > 0 && out[len(out)-1] == 'a' {
				continue
			}
		case unicode.IsLetter(r):
			if c = 'A'; len(out) > 1 && out[len(out)-1] == 'A' && out[len(out)-2] == 'A' {
				continue
			}
		case unicode.IsDigit(r):
			c = '9'
		}
		out = append(out, c)
		if len(out) == 40 {
			break
		}
	}
	return string(out)
}

const inventedDigits = "6128765439"

var inventedWords = []string{"bastien", "lefort", "marchand", "hugo"}

// Invented remplace chaque mot et chaque chiffre par d'autres, en gardant longueur, casse, ponctuation et mots de liaison.
func Invented(v string) string {
	if utf8.RuneCountInString(v) > 200 {
		return "?"
	}
	var out strings.Builder
	digits, pos := 0, 0
	plain := func(s string) {
		for _, r := range s {
			if unicode.IsDigit(r) {
				r = rune(inventedDigits[digits%len(inventedDigits)])
				digits++
			}
			out.WriteRune(r)
		}
	}
	n := 0
	for _, loc := range word.FindAllStringIndex(v, -1) {
		plain(v[pos:loc[0]])
		pos = loc[1]
		if linkWord.MatchString(v[loc[0]:loc[1]]) {
			out.WriteString(v[loc[0]:loc[1]])
			continue
		}
		model, i := inventedWords[n%len(inventedWords)], 0
		n++
		for _, r := range v[loc[0]:loc[1]] {
			c := rune(model[i%len(model)])
			if unicode.IsUpper(r) {
				c = unicode.ToUpper(c)
			}
			out.WriteRune(c)
			i++
		}
	}
	plain(v[pos:])
	return out.String()
}

// Count compte les passages masqués d'un texte.
func (m *Masker) Count(text string) int { return len(m.find(text)) }

// Gave dit que cette session connaît ce repère.
func (t *Table) Gave(token string) bool {
	_, ok := t.backward[token]
	return ok
}
