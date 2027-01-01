package mask

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pictured est une case d'une image, avec sa ligne et son rang dans la ligne.
type pictured struct {
	value     string
	line, row int
}

// provenNames rend les cases qui portent le nom d'une personne. Un prénom connu suffit ; sinon la preuve vient de l'image : une adresse e-mail faite de ce nom, un nom de famille déjà prouvé, ou un nom prouvé juste au-dessus et un autre juste en dessous.
func provenNames(text string) map[string]bool {
	names, family := map[string]bool{}, map[string]bool{}
	var others []pictured
	placed := map[[2]int]bool{}
	var broken []pictured
	prove := func(c pictured) {
		names[c.value], placed[[2]int{c.line, c.row}] = true, true
		family[familyName(c.value)] = true
	}
	mailboxes := pictureMailbox.FindAllStringSubmatch(text, -1)
	for n, l := range lines(text) {
		for i, cell := range cellGap.Split(text[l.start:l.end], -1) {
			c := pictured{afterInitials(strings.TrimSpace(cell)), n, i}
			if strings.HasSuffix(c.value, "-") {
				broken = append(broken, c)
			}
			for _, b := range broken {
				start := b.value[strings.LastIndex(b.value, " ")+1:]
				if n-b.line > 0 && n-b.line < 3 && person(c.value) && len(strings.Fields(c.value)) == 2 && FullName(start+c.value) {
					names[start], names[c.value] = true, true
				}
			}
			if FullName(c.value) || slices.ContainsFunc(mailboxes, func(m []string) bool { return mailboxOf(c.value, m[1], m[2]) }) {
				prove(c)
			} else {
				others = append(others, c)
			}
		}
	}
	if len(names) == 0 {
		return names
	}
	between := func(c pictured) bool {
		return placed[[2]int{c.line - 1, c.row}] && placed[[2]int{c.line + 1, c.row}] && shapedLikeAName(c.value) && surnames()[familyName(c.value)]
	}
	for _, c := range others {
		if relative(c.value, family) || between(c) {
			names[c.value] = true
		}
	}
	return names
}

var pictureMailbox = regexp.MustCompile(`([\p{L}\d._+\-]+)@([\p{L}\d.\-]+)`)

// role sont les mots d'une boîte de service, jamais ceux d'une personne.
var role = func() map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(`equipe team direction support info infos compta comptabilite commercial commerciale ventes sales presse press technique client clients
		marketing recrutement facturation billing admin administration secretariat bureau studio cabinet societe association communication formation
		logistique juridique legal securite security production system systeme notification notifications alert alerts alerte alertes simple email emails mail mails
		service services account accounts compte comptes newsletter reply noreply delivery livraison order orders commande commandes update updates report reports
		server serveur monitoring backup deploy deployment build release default user users guest help helpdesk contact contacts hello bonjour welcome`) {
		out[w] = true
	}
	return out
}()

// shapedLikeAName dit qu'une valeur est faite de deux à quatre mots qui ont la forme d'un nom, sans mot de titre, de service ni d'intitulé.
func shapedLikeAName(v string) bool {
	words := strings.Fields(v)
	return len(words) >= 2 && len(words) <= 4 && person(v) && !exampleName(v) && !slices.ContainsFunc(words, func(w string) bool {
		form := sameForm(Name, w)
		return ordinary[form] || role[form] || fieldLabel[form] || form == "claude" && !surnames()[sameForm(Name, words[len(words)-1])] ||
			!particles[strings.ToLower(w)] && utf8.RuneCountInString(w) < 3 ||
			strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !strings.ContainsRune("-'’", r) })
	})
}

// mailboxOf dit qu'une adresse est faite de ce nom : le nom de famille, et le prénom ou ses initiales. Un mot repris par le domaine est celui d'une organisation.
func mailboxOf(v, local, domain string) bool {
	if !shapedLikeAName(v) {
		return false
	}
	plain := func(s string) string { return sameForm(Private, s) }
	words := strings.Fields(v)
	local, domain = strings.TrimRight(plain(local), "0123456789"), plain(domain)
	made := func(first, last string) bool {
		name, given := plain(last), plain(first)
		if utf8.RuneCountInString(name) < 3 || strings.Contains(domain, name) || strings.Contains(domain, given) {
			return false
		}
		rest, found := strings.CutSuffix(local, name)
		if !found {
			rest, found = strings.CutPrefix(local, name)
		}
		return found && rest != "" && (strings.HasPrefix(given, rest) || rest == initials(first))
	}
	first, last := words[0], words[len(words)-1]
	return made(first, last) || made(last, first)
}

func initials(v string) string {
	var out strings.Builder
	for part := range strings.SplitSeq(v, "-") {
		r, _ := utf8.DecodeRuneInString(sameForm(Private, part))
		out.WriteRune(r)
	}
	return out.String()
}

// relative dit qu'une valeur est un prénom, même ambigu ou mal lu d'une lettre, et le nom de famille d'une personne déjà trouvée.
func relative(v string, family map[string]bool) bool {
	words := strings.Fields(v)
	if len(words) != 2 || !person(v) || exampleName(v) || !family[sameForm(Name, words[1])] {
		return false
	}
	return firstName(words[0]) || sameForm(Name, words[0]) == "claude" || misreadFirstName(words[0])
}

// misread sont les lettres rondes que la reconnaissance confond dans une image floue.
var misread = map[rune]string{'a': "o", 'o': "a", 'c': "e", 'e': "c"}

func misreadFirstName(w string) bool {
	letters := []rune(sameForm(Name, w))
	if len(letters) < 5 {
		return false
	}
	for i, r := range letters {
		for _, other := range misread[r] {
			if firstNames()[string(letters[:i])+string(other)+string(letters[i+1:])] {
				return true
			}
		}
	}
	return false
}

// Reread dit ce que vaut une seconde lecture : la même valeur aux accents et à la casse près, ou la même à une lettre sur six près.
func Reread(value, again string) (same, close bool) {
	want, got := []rune(sameForm(Private, value)), []rune(sameForm(Private, again))
	if len(want) < 6 {
		return false, false
	}
	row := make([]int, len(got)+1)
	editRow(row, want, got)
	best := slices.Min(row)
	return best == 0, best <= len(want)/6
}

// editRow remplit la dernière ligne de la distance d'édition entre deux mots, la première étant déjà posée.
func editRow(row []int, want, got []rune) {
	for i, w := range want {
		diagonal := row[0]
		row[0] = i + 1
		for j, g := range got {
			cost := diagonal
			if w != g {
				cost++
			}
			diagonal, row[j+1] = row[j+1], min(cost, row[j+1]+1, row[j]+1)
		}
	}
}
