package mask

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const personRole = `(?:participant|payeur|acheteur|client|contact|adh[ée]rent|membre|b[ée]n[ée]ficiaire|invit[ée]|destinataire|responsable|titulaire|salari[ée]|[ée]l[èe]ve|[ée]tudiant|patient|parent|locataire|payer|buyer|attendee|customer|holder|member|guest|recipient|employee|student)e?`

var (
	roleName    = regexp.MustCompile(`^(?:(?:nom|pr[ée]nom)(?:_(?:du|de_la|de_l))?_` + personRole + `|(?:first|last|full)_?name_` + personRole + `|` + personRole + `_(?:(?:first|last|full)_?name|name|nom|pr[ée]nom))$`)
	roleContact = regexp.MustCompile(`^(?:(?:adresse_)?e_?mail|mail|courriel|phone|mobile|t[ée]l[ée]phone|tel|portable)(?:_(?:du|de_la|de_l))?_` + personRole + `$|^` + personRole + `_(?:e_?mail|phone|tel|mobile)$|^adresse_(?:e_?mail|mail)$`)
	contactKey  = regexp.MustCompile("(?i)(?:^|[^\\p{L}0-9_\\-])[\"'`]?(?:e[_\\-]?mail(?:[_\\-]?address)?|mail|courriel|phone(?:[_\\-]?number)?|mobile|t[eé]l[eé]phone|tel|portable)(?:[ _\\-](?:du |de la |de l['’])?" + personRole + ")?[\"'`]?[ \\t]*[:=|]")
	firstKey    = regexp.MustCompile("(?i)(?:^|[^\\p{L}0-9_\\-])[\"'`]?(?:pr[eé]nom|(?:first|given)[_\\-]?name)[\"'`]?[ \\t]*[:=|]")
	placeKey    = regexp.MustCompile("(?i)(?:^|[^\\p{L}0-9_\\-])[\"'`]?(?:[a-z]+[_\\-]?)?(?:address|adresse|street)[\"'`]?[ \\t]*[:=|]")
)

// fullName marque une colonne « name » ou « nom » sans colonne prénom : seul un nom en deux mots y désigne sûrement quelqu'un.
const fullName Kind = "FULLNAME"

// contactName marque une colonne « contact », lue comme fullName quand la ligne porte un e-mail ou un numéro.
const contactName Kind = "CONTACT"

var exampleNames = map[string]bool{"jean dupont": true, "marie dupont": true, "john doe": true, "jane doe": true, "john smith": true, "jane smith": true, "doe": true, "prénom nom": true, "nom prénom": true, "votre nom": true, "your name": true}

func exampleName(v string) bool { return exampleNames[strings.ToLower(strings.TrimSpace(v))] }

func contact(key string) bool { return contactColumn.MatchString(key) || roleContact.MatchString(key) }

// nameIndex range les noms connus : les mots seuls, et les noms complets par premier mot.
func (t *Table) nameIndex() map[string][]string {
	if t.names == nil {
		t.names = map[string][]string{}
		for v, tok := range t.forward {
			if r, _ := utf8.DecodeRuneInString(v); t.entries[tok].Kind == Name && !t.choices.shows(Name) && unicode.IsUpper(r) && utf8.RuneCountInString(v) >= 2 {
				first := v[:wordEnd(v)]
				t.names[first] = append(t.names[first], v)
			}
		}
	}
	return t.names
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '\'' || r == '’'
}

func wordEnd(s string) int {
	if i := strings.IndexFunc(s, func(r rune) bool { return !wordRune(r) }); i >= 0 {
		return i
	}
	return len(s)
}

// knownName rend le plus long nom connu qui commence ici et finit sur une limite de mot.
func (t *Table) knownName(text string) string {
	best := ""
	for _, v := range t.nameIndex()[text[:wordEnd(text)]] {
		if len(v) > len(best) && strings.HasPrefix(text, v) && wordEnd(text[len(v):]) == 0 {
			best = v
		}
	}
	return best
}

// nameGap rend ce qui sépare un prénom de son nom : une espace, telle quelle ou écrite dans une adresse.
func nameGap(s string) string {
	for _, gap := range []string{" ", "%20", "+"} {
		if strings.HasPrefix(s, gap) {
			return gap
		}
	}
	return ""
}

// remaskNames cache un nom complet déjà vu dans une fiche, ou un prénom et un nom connus qui se suivent. Un mot seul reste lisible : « Rose » ou « Petit » n'est pas toujours quelqu'un.
func (t *Table) remaskNames(text string) string {
	if len(t.nameIndex()) == 0 {
		return text
	}
	var out strings.Builder
	done := 0
	for pos := 0; pos < len(text); {
		r, size := utf8.DecodeRuneInString(text[pos:])
		if !wordRune(r) {
			pos += size
			continue
		}
		end := pos + wordEnd(text[pos:])
		if unicode.IsUpper(r) {
			if v := t.knownName(text[pos:]); v != "" {
				stop, hidden := pos+len(v), ""
				if gap := nameGap(text[stop:]); gap != "" {
					if next := t.knownName(text[stop+len(gap):]); next != "" && next != v {
						hidden, stop = t.forward[v]+gap+t.forward[next], stop+len(gap)+len(next)
					}
				}
				if hidden == "" && strings.Contains(v, " ") {
					hidden = t.forward[v]
				}
				if hidden != "" {
					out.WriteString(text[done:pos])
					out.WriteString(hidden)
					done, end = stop, stop
				}
			}
		}
		pos = end
	}
	if done == 0 {
		return text
	}
	return out.String() + text[done:]
}
