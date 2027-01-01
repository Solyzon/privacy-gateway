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

// Pictured est l'origine d'un nom lu dans une image. Il ne touche pas le prompt système, dont chaque changement ferait relire toute la session.
const Pictured = "picture"

// nameIndex range les noms connus : les mots seuls, et les noms complets par premier mot.
func (t *Table) nameIndex() map[string][]string {
	if t.names == nil {
		t.names, t.spelled = map[string][]string{}, spellings{full: map[string]bool{}, words: map[string]bool{}, read: map[string]bool{}}
		for v, tok := range t.forward {
			if t.system && t.entries[tok].Name == Pictured {
				continue
			}
			if r, _ := utf8.DecodeRuneInString(v); t.entries[tok].Kind == Name && !t.choices.shows(Name, v) && unicode.IsUpper(r) && utf8.RuneCountInString(v) >= 2 {
				first := v[:wordEnd(v)]
				t.names[first] = append(t.names[first], v)
				if t.linked && strings.Contains(v, " ") {
					t.spelled.add(v)
				}
			}
		}
	}
	return t.names
}

// spellings retrouve un nom complet connu écrit autrement (casse, accents, ordre) : son repère garde les mêmes premiers chiffres, et le modèle peut rapprocher les deux.
type spellings struct{ full, words, read map[string]bool }

func (s *spellings) add(v string) {
	form := sameForm(Name, v)
	s.full[form] = true
	for _, w := range strings.Fields(form) {
		s.words[w] = true
	}
}

func (s *spellings) word(w string) bool {
	known, seen := s.read[w]
	if !seen {
		known = s.words[strings.SplitN(sameForm(Name, w)+" ", " ", 2)[0]]
		s.read[w] = known
	}
	return known
}

// otherSpelling rend le nom complet qui commence ici et qui est, à l'écriture près, un nom connu.
func (t *Table) otherSpelling(text string) string {
	if len(t.spelled.full) == 0 || !t.spelled.word(text[:wordEnd(text)]) {
		return ""
	}
	best := ""
	for end, n := wordEnd(text), 1; n < 4 && strings.HasPrefix(text[end:], " "); n++ {
		next := text[end+1:]
		w := next[:wordEnd(next)]
		if r, _ := utf8.DecodeRuneInString(w); !unicode.IsUpper(r) && !particles[w] || !t.spelled.word(w) {
			break
		}
		end += 1 + len(w)
		if v := t.bare(text[:end]); t.spelled.full[sameForm(Name, v)] {
			best = v
		}
	}
	return best
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '\'' || r == '’'
}

// quoted rend la longueur d'une apostrophe placée au début d'un mot, élision comprise (« d'Anne »), ou zéro.
func quoted(word string) int {
	for i, r := range word {
		if r == '\'' || r == '’' {
			return i + utf8.RuneLen(r)
		}
		if i > 1 {
			break
		}
	}
	return 0
}

// bare retire d'un nom l'apostrophe qui le ferme et le « 's » anglais. Le prompt système garde la lecture du début de la session.
func (t *Table) bare(v string) string {
	if t.system {
		return v
	}
	return strings.TrimRight(strings.TrimSuffix(strings.TrimSuffix(v, "'s"), "’s"), "'’")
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
		if len(v) > len(best) && strings.HasPrefix(text, v) && (wordEnd(text[len(v):]) == 0 || !t.system && quoted(text[len(v):]) > 0) {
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
	if len(t.nameIndex()) == 0 && (t.system || len(t.mailboxes()) == 0) {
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
		next := end
		if skip := quoted(text[pos:end]); skip > 0 && !t.system {
			next = pos + skip
		}
		if unicode.IsUpper(r) {
			v := t.otherSpelling(text[pos:])
			if v == "" {
				v = t.ownerOf(text[pos:])
			}
			if v != "" && !t.Knows(v) && !t.choices.shows(Name, v) {
				out.WriteString(text[done:pos])
				out.WriteString(t.add(Name, v, Pictured))
				done, next = pos+len(v), pos+len(v)
			} else if v := t.knownName(text[pos:]); v != "" {
				stop, hidden := pos+len(v), ""
				if gap := nameGap(text[stop:]); gap != "" {
					if last := t.knownName(text[stop+len(gap):]); last != "" && last != v {
						hidden, stop = t.forward[v]+gap+t.forward[last], stop+len(gap)+len(last)
					}
				}
				if hidden == "" && strings.Contains(v, " ") {
					hidden = t.forward[v]
				}
				if hidden != "" && !t.choices.shows(Name, text[pos:stop]) {
					out.WriteString(text[done:pos])
					out.WriteString(hidden)
					done, next = stop, stop
				}
			}
		}
		pos = next
	}
	if done == 0 {
		return text
	}
	return out.String() + text[done:]
}
