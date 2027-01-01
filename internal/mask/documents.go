package mask

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Passage est un morceau d'un texte, en octets.
type Passage struct{ Start, End int }

// Meets dit que deux passages se recouvrent.
func (p Passage) Meets(q Passage) bool { return p.Start < q.End && q.Start < p.End }

// Identity est ce qui fait d'un texte celui d'une pièce d'identité : sa bande codée, et les noms qu'elle donne.
type Identity struct {
	Band  []Passage
	Names []string
}

const (
	shortestMRZ = 28
	longestCard = 1500
)

var (
	mrzRun    = regexp.MustCompile(`[A-Z0-9<«]{6,}|<<[<\d]*`)
	mrzHead   = regexp.MustCompile(`^(?:P[A-Z<]|I[A-Z<]|[AC][A-Z<])[A-Z]{3}[A-Z0-9<]*<<$|^D1[A-Z]{3}[A-Z0-9<]*<<*\d$`)
	mrzDates  = regexp.MustCompile(`(\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01]))(\d)[MFX<](\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01]))(\d)[A-Z]{3}|[A-Z]{3}(\d{6})(\d)[MFX<](\d{6})(\d)`)
	mrzDriver = regexp.MustCompile(`^D1[A-Z]{3}[A-Z0-9]*\d([A-Z]+)<*\d$`)
	mrzHolder = regexp.MustCompile(`^(?:P[A-Z<][A-Z]{3}|IDFRA)?([A-Z]+(?:<[A-Z]+)*)<<([A-Z]+(?:<[A-Z]+)*)?`)

	cardTitle  = regexp.MustCompile(`(?i)carte nationale d['’ ]?identit[ée]|\bidentity card\b|\bpasse?port\b|permis de conduire|driving licen[cs]e|titre de s[ée]jour|residence permit`)
	cardIssuer = regexp.MustCompile(`(?i)r[ée]publique fran[çc]aise|\bfrench republic\b|union europ[ée]enne|european union`)
	cardLabels = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bsurname\b|\bnom\b`),
		regexp.MustCompile(`(?i)pr[ée]noms?\b|given names?`),
		regexp.MustCompile(`(?i)\bsexe?\b`),
		regexp.MustCompile(`(?i)nationalit[ée y]`),
		regexp.MustCompile(`(?i)lieu de naiss|place of birth|n[ée]e?\(?e?\)? le\b|date de naiss|date of birth`),
		regexp.MustCompile(`(?i)expir|valable jusqu`),
		regexp.MustCompile(`(?i)signature`),
		regexp.MustCompile(`(?i)\btaille\b|\bheight\b`),
		regexp.MustCompile(`(?i)autorit[ée]|authority|d[ée]livr[ée]`),
		regexp.MustCompile(`\b4a\.?[ ]`),
		regexp.MustCompile(`\b4b\.?[ ]`),
		regexp.MustCompile(`\b4[cd]\.?[ ]`),
	}
	cardHolder = regexp.MustCompile(`(?im:^|[^\p{L}])(?i:nom(?:[ ]?/[ ]?surname)?|surname|pr[ée]noms?(?:\(s\))?(?:[ ]?/[ ]?given names?)?|given names?)[ ]*(?::[ ]*|\n[ ]*)(\p{Lu}[\p{L}'’\-]+(?:,?[ ]\p{Lu}[\p{L}'’\-]+)*)`)
)

// ReadIdentity dit si un texte lu dans une image ou un PDF est celui d'une pièce d'identité.
// Il faut une bande codée, ou l'en-tête officiel avec trois rubriques : un formulaire, un article ou une maquette qui en parle n'en est pas une.
func ReadIdentity(text string) (Identity, bool) {
	var id Identity
	proved := false
	for _, at := range mrzRun.FindAllStringIndex(text, -1) {
		run := strings.ReplaceAll(text[at[0]:at[1]], "«", "<<")
		dated := false
		if d := mrzDates.FindStringSubmatch(run); d != nil {
			dated = d[1] != "" && mrzCheck(d[1], d[2]) && mrzCheck(d[3], d[4]) || d[5] != "" && mrzCheck(d[5], d[6]) && mrzCheck(d[7], d[8])
		}
		if !dated && !strings.Contains(run, "<<") {
			continue
		}
		id.Band = append(id.Band, Passage{at[0], at[1]})
		proved = proved || dated || len(run) >= shortestMRZ && mrzHead.MatchString(run)
		for _, re := range []*regexp.Regexp{mrzDriver, mrzHolder} {
			if m := re.FindStringSubmatch(run); m != nil {
				for _, name := range strings.Split(strings.Join(m[1:], "<"), "<") {
					if len(name) >= 3 {
						id.Names = append(id.Names, name)
					}
				}
				break
			}
		}
	}
	return id, proved || officialCard(text)
}

func officialCard(text string) bool {
	if len(text) > longestCard || !cardTitle.MatchString(text) || !cardIssuer.MatchString(text) {
		return false
	}
	seen := 0
	for _, l := range cardLabels {
		if l.MatchString(text) {
			seen++
		}
	}
	return seen >= 3
}

// printed sont les mots imprimés sur une pièce d'identité, sans accent : tout le reste y est propre au titulaire.
var printed = strings.Fields(`carte nationale d identite identity card republique francaise french republic union europeenne european ue eu fr fra france
nom surname prenom prenoms given name names usage alternate usuel sexe sex nationalite nationality date dates de du des la le les et of the and place
naiss naissance birth lieu n no num numero number document expir expiration expiry signature titulaire holder holders taille height adresse address
passeport passport permis conduire driving licence license type code pays country autorite authority delivre delivree delivrance issue issued valable jusqu au
jusque validite valid until titre sejour residence permit categorie prefecture prefet specimen recette bearer bearers remarques remarks couleur yeux colour eyes domicile`)

var printedWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

// printedLabel dit qu'un mot est imprimé sur toutes les pièces, même lu avec quelques lettres fausses. Le doute est plus large à côté d'un « / », qui ne sépare que les deux langues d'une rubrique.
func printedLabel(text string, at []int) bool {
	word, before, after := text[at[0]:at[1]], strings.TrimRight(text[:at[0]], " "), strings.TrimLeft(text[at[1]:], " ")
	shortest, share := 6, 4
	if strings.HasSuffix(before, "/") || strings.HasPrefix(after, "/") {
		shortest, share = 4, 3
	}
	if strings.HasPrefix(after, "'") || strings.HasPrefix(after, "’") {
		word = strings.TrimRight(word, "dDlL")
	}
	folded := strings.Map(func(r rune) rune {
		if p, ok := plainLetter[r]; ok {
			return p
		}
		return r
	}, strings.ToLower(word))
	for _, p := range printed {
		if folded == p || len(p) >= shortest && len(folded) >= shortest && distance(folded, p) <= len(p)/share {
			return true
		}
	}
	return false
}

func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := diagonal
			if a[i] != b[j] {
				cost++
			}
			diagonal = row[j+1]
			row[j+1] = min(cost, row[j+1]+1, row[j]+1)
		}
	}
	return row[len(b)]
}

var fullDate = regexp.MustCompile(`^\d{1,2}[ ./\-]\d{1,2}[ ./\-]\d{2,4}$`)

// Values rend tout ce qui n'est pas imprimé d'avance sur la pièce, hors des passages déjà pris : numéro, dates, lieux, adresse, signature lue.
func (id Identity) Values(text string, taken []Passage) []Finding {
	if len(text) > longestCard {
		return nil
	}
	var out []Finding
	for _, at := range printedWord.FindAllStringIndex(text, -1) {
		word := text[at[0]:at[1]]
		if utf8.RuneCountInString(word) < 2 && !digitWord(word) || overlaps(id.Band, at) || overlaps(taken, at) || printedLabel(text, at) {
			continue
		}
		if n := len(out); n > 0 && digitWord(text[out[n-1].Start:out[n-1].End]) == digitWord(word) && at[0]-out[n-1].End <= 3 && strings.Trim(text[out[n-1].End:at[0]], " .,'’-/") == "" && !strings.Contains(text[out[n-1].End:at[0]], "  ") {
			out[n-1].End = at[1]
		} else {
			out = append(out, Finding{Start: at[0], End: at[1]})
		}
	}
	for i, f := range out {
		out[i].Value, out[i].Kind = text[f.Start:f.End], Private
		switch {
		case fullDate.MatchString(out[i].Value):
			out[i].Kind = Birth
		case len(digitsOnly(out[i].Value)) >= 3:
			out[i].Kind = ID
		}
	}
	return slices.DeleteFunc(out, func(f Finding) bool { return len(f.Value) < 2 })
}

func digitWord(s string) bool { return s != "" && s[0] >= '0' && s[0] <= '9' }

// Holder rend les passages qui portent le nom du titulaire : après leur rubrique, ou donnés par la bande codée, qui est parfois sur une autre page.
func (id Identity) Holder(text string, names []string) []Passage {
	var holder []Passage
	add := func(start, end int) {
		at := []int{start, end}
		if !overlaps(id.Band, at) && !overlaps(holder, at) {
			holder = append(holder, Passage{start, end})
		}
	}
	for _, m := range cardHolder.FindAllStringSubmatchIndex(text, -1) {
		if value := text[m[2]:m[3]]; !cardTitle.MatchString(value) && !labelled(value) {
			add(m[2], m[3])
		}
	}
	for _, name := range names {
		for _, at := range regexp.MustCompile(`(?i)`+name).FindAllStringIndex(text, -1) {
			if isolated(text, at[0], at[1]) {
				add(at[0], at[1])
			}
		}
	}
	return holder
}

// labelled dit qu'un nom lu après sa rubrique est en fait la rubrique suivante.
func labelled(s string) bool {
	for _, l := range cardLabels[:9] {
		if l.MatchString(s) {
			return true
		}
	}
	return false
}

func overlaps(list []Passage, at []int) bool {
	for _, p := range list {
		if at[0] < p.End && p.Start < at[1] {
			return true
		}
	}
	return false
}

// mrzCheck vérifie la clé d'une date de bande codée (norme OACI 9303, poids 7, 3, 1).
func mrzCheck(digits, key string) bool {
	sum := 0
	for i, c := range digits {
		sum += int(c-'0') * []int{7, 3, 1}[i%3]
	}
	return sum%10 == int(key[0]-'0')
}
