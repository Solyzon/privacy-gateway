package mask

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Cell est un morceau de texte lu d'un bloc dans une image, et sa place en pixels, l'origine en haut à gauche.
type Cell struct {
	Passage
	X, Y, W, H float64
}

// stackedTrust est le nombre de cartes qui suffit à reconnaître une disposition.
const stackedTrust = 3

// place sont les pays et les régions qu'une vignette écrit en capitales sous le nom d'une ville.
var place = func() map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(`
		allemagne germany deutschland angleterre england ecosse scotland irlande ireland royaume kingdom uni united espagne spain espana italie italy italia portugal
		belgique belgium suisse switzerland luxembourg autriche austria grece greece pologne poland suede sweden norvege norway danemark denmark finlande finland
		islande iceland croatie croatia hongrie hungary roumanie romania bulgarie ukraine russie russia turquie turkey maroc morocco algerie algeria tunisie tunisia
		egypte egypt senegal nigeria kenya afrique africa canada quebec ontario usa etats unis states mexique mexico bresil brazil argentine argentina chili chile perou
		colombie colombia cuba chine china japon japan coree korea thailande thailand vietnam indonesie indonesia philippines malaisie singapour singapore australie
		australia zelande zealand queensland texas california californie florida floride nevada arizona europe monde world provence bretagne normandie alsace corse
		aquitaine bourgogne picardie auvergne savoie martinique guadeloupe reunion guyane`) {
		out[w] = true
	}
	return out
}()

// StackedNames rend les prénoms et les noms en capitales écrits l'un sous l'autre (arbre, badge, trombinoscope), puis les mêmes noms en capitales ailleurs dans l'image.
// Un nom de famille courant suffit ; un autre demande trois cartes de même forme, dont une déjà sûre ou deux de la même famille.
func StackedNames(text string, cells []Cell) []Passage {
	type card struct {
		first, last Passage
		family      string
	}
	value := func(p Passage) string { return text[p.Start:p.End] }
	var cards []card
	for _, top := range cells {
		if !givenName(value(top.Passage)) {
			continue
		}
		at := slices.IndexFunc(cells, func(c Cell) bool { return c.under(top) && capitalName(value(c.Passage)) })
		if at >= 0 {
			cards = append(cards, card{top.Passage, cells[at].Passage, sameForm(Name, value(cells[at].Passage))})
		}
	}
	proven, holders := map[string]bool{}, map[string]string{}
	trusted := 0
	for _, c := range cards {
		first := sameForm(Name, value(c.first))
		if ordinary[first] {
			continue
		}
		trusted++
		if surnames()[c.family] {
			proven[c.family] = true
		}
		if other, seen := holders[c.family]; seen && other != first {
			proven[c.family] = true
		}
		holders[c.family] = cmp.Or(holders[c.family], first)
	}
	known := func(c card) bool { return surnames()[c.family] || trusted >= stackedTrust && proven[c.family] }
	shape := trusted >= stackedTrust && len(proven) > 0
	var out []Passage
	hidden := map[string]bool{}
	for _, c := range cards {
		if known(c) || shape && !ordinary[sameForm(Name, value(c.first))] {
			out = append(out, c.first, c.last)
			hidden[value(c.last)] = true
		}
	}
	for v := range hidden {
		if utf8.RuneCountInString(v) < 4 {
			continue
		}
		for at := 0; ; {
			i := strings.Index(text[at:], v)
			if i < 0 {
				break
			}
			p := Passage{at + i, at + i + len(v)}
			before, _ := utf8.DecodeLastRuneInString(text[:p.Start])
			if !wordRune(before) && wordEnd(text[p.End:]) == 0 && !slices.ContainsFunc(out, p.Meets) {
				out = append(out, p)
			}
			at = p.End
		}
	}
	slices.SortFunc(out, func(a, b Passage) int { return a.Start - b.Start })
	return out
}

// under dit qu'un morceau est la ligne juste sous un autre, de taille proche, et aligné sur son milieu ou son bord gauche.
func (c Cell) under(top Cell) bool {
	high := max(c.H, top.H)
	gap := (c.Y + c.H/2) - (top.Y + top.H/2)
	return gap > 0.6*high && gap < 2.2*high && min(c.H, top.H) > 0.55*high &&
		(math.Abs(c.X-top.X) < 0.6*high || math.Abs((c.X+c.W/2)-(top.X+top.W/2)) < 0.8*high)
}

func onlyLetters(w string) bool {
	return !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !strings.ContainsRune("-'’", r) })
}

func givenName(v string) bool {
	words := strings.Fields(v)
	return len(words) > 0 && len(words) < 4 && !capitals(v) && !saint.MatchString(v) && !slices.ContainsFunc(words, func(w string) bool {
		r, _ := utf8.DecodeRuneInString(w)
		return !unicode.IsUpper(r) || utf8.RuneCountInString(w) < 3 || !onlyLetters(w) || !firstName(w)
	})
}

func capitalName(v string) bool {
	words := strings.Fields(v)
	return len(words) > 0 && len(words) < 5 && capitals(v) && utf8.RuneCountInString(v) > 2 && !columnWord(v) && !slices.ContainsFunc(words, func(w string) bool {
		form := sameForm(Name, w)
		return !onlyLetters(w) || ordinary[form] || role[form] || fieldLabel[form] || place[form]
	})
}
