package mask

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// cellGap sépare deux cases d'une même ligne lue dans une image.
var cellGap = regexp.MustCompile(` {2,}|\t+| [|•·–] `)

// ordinary sont les prénoms qui sont aussi des mots de titre, et les mots qui suivent un prénom sans être un nom de famille.
var ordinary = func() map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(`
		france paris london florence victoria vienna sienna asia india america jordan israel chad georgia carolina virginia rio roma milan lourdes
		saint sainte junior senior mama papa baba prince princesse princess king reine queen dean major royal legend angel ange ami cher
		sam dim lun mar mer jeu ven mai may june juin juillet avril april august aout noel toussaint pascal summer autumn winter
		rose violette violet olive prune cerise ambre amber jade ruby rubis pearl perle crystal emeraude opaline turquoise corail indigo
		ocean river forest storm sky star stella luna lune dune soleil aurore aurora flora fleur iris lily daisy jasmine jasmin ivy basil
		grace hope faith will mark bill art chase miles grant frank rich max pat jack don joy just even ever many any else can mate line van
		constant parfait fortune innocent romance roman romain harmony harmonie melody trinity victoire marine marina melodie clemence prudence esperance
		phoenix robin java ada julia alexa cassandra mercedes celeste divine lovely precious destiny charity
		key api token code mode menu page bank airport metropolitaine period director day time width height studio music musique test demo
		sans serif mono slab one display brush hand shadow shadows script variable condensed extra semi fallback upright regular bold italic thin kufi ink ace
		siam siena ascension chelsea atlas alpha asta pau sony uri oscar boss miller sena
		market street road island avenue boulevard center centre tower paragon cloud energy agent engine health film foundation development electronics
		photography portfolio experience services service concept concert festival action animation jazz plage marque agency agence group groupe
		accueil agenda contact partager archives retour presentation review reviews manager directeur directrice voyance tour dynasty
		montagne train occitanie restaurants linux conseil conseils conseiller maison actualites demarches accessibilite ariane libre swash caps espace port lorient
		minecraft primaire slim sonic springs rocks froid sports grand lyon nancy lagrange tremplin`) {
		out[w] = true
	}
	return out
}()

// PicturedNames rend les noms complets écrits seuls dans leur case, avec un prénom connu en tête ou après un nom en capitales (liste de membres, en-tête de conversation, fiche), puis les mêmes noms ailleurs dans le texte.
func PicturedNames(text string) []Passage {
	names := map[string]bool{}
	for _, l := range lines(text) {
		for _, cell := range cellGap.Split(text[l.start:l.end], -1) {
			if v := afterInitials(strings.TrimSpace(cell)); FullName(v) {
				names[v] = true
			}
		}
	}
	var out []Passage
	for v := range names {
		for at := 0; ; {
			i := strings.Index(text[at:], v)
			if i < 0 {
				break
			}
			start, end := at+i, at+i+len(v)
			before, _ := utf8.DecodeLastRuneInString(text[:start])
			if !wordRune(before) && wordEnd(text[end:]) == 0 {
				out = append(out, Passage{start, end})
			}
			at = end
		}
	}
	slices.SortFunc(out, func(a, b Passage) int { return cmp.Or(a.Start-b.Start, b.End-a.End) })
	return out
}

// afterInitials saute les initiales qu'un avatar met devant le nom : « SL Sarah Lefort ».
func afterInitials(v string) string {
	initials, name, _ := strings.Cut(v, " ")
	words := strings.Fields(name)
	if len(words) < 2 || utf8.RuneCountInString(initials) != 2 {
		return v
	}
	first, _ := utf8.DecodeRuneInString(words[0])
	last, _ := utf8.DecodeRuneInString(words[len(words)-1])
	if strings.EqualFold(initials, string([]rune{first, last})) {
		return name
	}
	return v
}

// fieldLabel sont les intitulés qui précèdent un nom sur une carte ou une fiche.
var fieldLabel = map[string]bool{"nom": true, "noms": true, "prenom": true, "prenoms": true, "name": true, "names": true, "surname": true, "given": true}

// FullName dit qu'une valeur est un prénom connu et un nom, sans mot qui se lirait comme un titre.
func FullName(v string) bool {
	words := strings.Fields(v)
	if len(words) < 2 || len(words) > 4 || !person(v) || exampleName(v) {
		return false
	}
	plain := false
	for i, w := range words {
		if !particles[strings.ToLower(w)] && utf8.RuneCountInString(w) < 3 || strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !strings.ContainsRune("-'’", r) }) {
			return false
		}
		if fieldLabel[sameForm(Name, w)] {
			return false
		}
		if ordinary[sameForm(Name, w)] {
			if i > 0 {
				return false
			}
			plain = true
		}
	}
	first, last := words[0], words[len(words)-1]
	if capitals(first) == capitals(last) {
		return !plain && (firstName(first) || capitals(first) && firstName(last))
	}
	return capitals(last) && firstName(first) || capitals(first) && firstName(last)
}

func capitals(w string) bool { return !strings.ContainsFunc(w, unicode.IsLower) }
