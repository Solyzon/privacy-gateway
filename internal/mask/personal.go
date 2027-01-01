package mask

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// familyWord nomme la colonne du nom de famille : à côté, « nombre » ou « nome » est le prénom.
	familyWord   = `(?:(?:primer_|segundo_)?apellidos?|sobrenome|apelido|cognome|nachname|familienname)`
	foreignPhone = `(?:tel[ée]fono|handy(?:nummer)?|telefonnummer|rufnummer|celular|m[óo]vil|telem[óo]vel|cellulare)`
)

var (
	nameColumn     = regexp.MustCompile(`^(?:(?:first|last|given|family|middle|maiden|birth|full|contact|customer|holder|cardholder|account_holder|recipient|billing|shipping|patient|employee|guest)_?name|surname|forename|pr[ée]n+o[mn]|nom_complet|nom_de_famille|nom_famille|nom(?:_de)?_naissance|nom(?:_d)?_usage|noms?_(?:et_)?pr[ée]noms?|pr[ée]noms?_(?:et_)?noms?|pr[ée]noms|` + familyWord + `|vorname|(?:nombre|nome)_comple[tm]o|nome_completo|(?:vor_(?:und_)?)?nachname|nombres?_y_apellidos?|nome_e_(?:cognome|apelido|sobrenome)|cognome_e_nome)$`)
	relatedName    = regexp.MustCompile(`^(?:name|nom|display_?name|nombres?|nome)$`)
	roleColumn     = regexp.MustCompile(`^(?:contact|participant|responsable|titulaire|salari[ée]|[ée]l[èe]ve|[ée]tudiant|patient|adh[ée]rent|b[ée]n[ée]ficiaire|locataire|pr[ée]sident|tr[ée]sorier|secr[ée]taire|r[ée]f[ée]rent|interlocuteur)e?(?:_(?:du|de|de_la|de_l)_\p{L}+)?$`)
	addressColumn  = regexp.MustCompile(`^(?:(?:street|billing|shipping|postal|home|delivery|invoice|mailing|residential)_?address(?:_?line)?_?[12]?|address(?:_?line)?_?[12]?|street(?:_?(?:address|line))?_?[12]?|adresse(?:_?(?:postale|ligne))?_?[12]?|rue|direcci[óo]n(?:_postal)?|domicilio|endere[çc]o|morada|(?:post|wohn)?anschrift|(?:post|wohn)adresse|stra(?:ß|ss)e|indirizzo(?:_di_residenza)?)$`)
	contactColumn  = regexp.MustCompile(`(?:^|_)(?:e_?mail|mail|courriel|correo(?:_electr[óo]nico)?|` + foreignPhone + `|phone|mobile|t[ée]l[ée](?:ph|f)on+e?|tel|portable|gsm|fax|cell_?phone|whatsapp)(?:_(?:address|number|pro|perso|personnel|personal|work|fixe|[12]))?$`)
	phoneColumn    = regexp.MustCompile(`^(?:(?:n°|no|num|numero|numéro)_(?:de_)?)?(?:[a-z]+_)?(?:` + foreignPhone + `|phone|mobile|t[ée]l[ée](?:ph|f)on+e?|tel|portable|gsm|fax|cell_?phone|whatsapp)(?:_(?:number|pro|perso|personnel|personal|work|fixe|mobile|portable|` + personRole + `|[12]))?$`)
	phoneValue     = regexp.MustCompile(`^\+?[\d(][\d .\-/()\x{a0}\x{202f}]{6,22}$`)
	dateValue      = regexp.MustCompile(`^(?:\d+\.\d+$|\d{4}[\-/. ]\d{1,2}[\-/. ]\d{1,2}|\d{1,2}[\-/. ]\d{1,2}[\-/. ]\d{4})`)
	firstColumn    = regexp.MustCompile(`^(?:first_?name|given_?name|pr[ée]n+o[mn]|forename|vorname|` + familyWord + `)$`)
	firstWord      = regexp.MustCompile(`(?i)(?:first|last|given|family|middle|maiden|birth|full) $`)
	keyGap         = regexp.MustCompile(`[^\p{L}\p{N}°]+`)
	camelBoundary  = regexp.MustCompile(`([\p{Ll}0-9])(\p{Lu})`)
	readPrefix     = regexp.MustCompile(`^ *\d+(?:\t|→)`)
	separatorLine  = regexp.MustCompile(`^[ \t]*[|+]?[ \t]*:?-{3,}[-+|:= \t]*$`)
	identifierCell = regexp.MustCompile(`^\x{feff}?["'` + "`" + `]?[\p{L}_][\p{L}\p{N}_\-°'’]*(?: [\p{L}\p{N}_\-'’()]+){0,4}["'` + "`" + `]?$`)
	copyHeader     = regexp.MustCompile(`^COPY\s+[\w."]+\s*\(([^)]*)\)\s+FROM\s+stdin;\s*$`)
	insertHeader   = regexp.MustCompile("(?is)^INSERT\\s+INTO\\s+[\\w.\"`]+\\s*\\(([^)]*)\\)\\s*VALUES\\s*")
	fieldKey       = regexp.MustCompile("(?i)(?:^|[^\\p{L}0-9_\\-])([\"'`]?)((?:(?:first|last|given|family|middle|maiden|birth|full) |\\p{L}[\\p{L}0-9_\\-]*?)?(?:name|nom(?: de famille| de naissance| d['’]usage| complet)?|address|adresse|street|rue|phone|t[ée]l[ée]phone|tel|mobile|portable|fax)(?:[_\\-]?(?:line|ligne|number)?[_\\-]?[12]?)?(?:[ _\\-](?:du |de la |de l['’])?" + personRole + ")?)([\"'`]?)[ \\t]*(:|=>|=|\\|)[ \\t]*")
	kvLine         = regexp.MustCompile("^[ \\t]*(?:- )?(?:[\"'`]?[\\p{L}_][\\p{L}0-9_\\-]*[\"'`]?[ \\t]*[:=|]|[\"'`]?[\\p{L}_][\\p{L}0-9_\\-.°/'’()]*(?: [\\p{L}0-9_\\-.°/'’()?]+){1,6}[\"'`]?[ \\t]*[:|])")
)

var notPersonal = map[string]bool{
	"null": true, "none": true, "nil": true, `\n`: true, "-": true, "(null)": true, "[null]": true, "n/a": true, "undefined": true,
	"string": true, "str": true, "text": true, "varchar": true, "char": true, "optional": true, "any": true, "true": true, "false": true,
	"required": true, "unknown": true, "name": true, "nom": true, "id": true, "ville": true, "city": true, "pays": true, "country": true,
	"code_postal": true, "postal_code": true, "zip": true, "zipcode": true, "cp": true, "type": true, "role": true, "status": true,
	"statut": true, "date": true, "age": true, "sexe": true, "genre": true, "gender": true, "titre": true, "title": true, "civilite": true,
	"civility": true, "societe": true, "company": true, "entreprise": true, "email": true, "phone": true, "address": true, "adresse": true,
}

var organizations = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:sas|sasu|sarl|eurl|sci|sa|llc|ltd|inc|gmbh|[ée]coles?|lyc[ée]e|coll[èe]ge|universit[ée]|institut|facult[ée]|school|university|college|association|asso|club|h[ôo]tel|restaurant|caf[ée]|garage|soci[ée]t[ée]|groupe|group|mairie|ville|team|service|support|agence|agency|studio|boutique)(?:$|[^\p{L}])`)

var hints = []string{"name", "nom", "dress", "street", "rue", "phone", "tel", "mobile", "portable", "fax", mailHint}

// mailHint annonce un tableau à lire, jamais un champ : « contact, email » n'a aucun autre indice.
const mailHint = "mail"

var particles = map[string]bool{"de": true, "du": true, "des": true, "la": true, "le": true, "van": true, "von": true, "der": true, "di": true, "da": true, "del": true, "el": true, "al": true, "ben": true, "bin": true}

func columnKey(s string) string {
	edge := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' }
	s = strings.TrimFunc(s, edge)
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		s = s[i+1:]
	}
	s = camelBoundary.ReplaceAllString(s, "${1}_${2}")
	return strings.Trim(keyGap.ReplaceAllString(strings.ToLower(s), "_"), "_")
}

func columnKind(column string, related bool) Kind {
	k := columnKey(column)
	switch {
	case nameColumn.MatchString(k), roleName.MatchString(k):
		return Name
	case addressColumn.MatchString(k):
		return Address
	case phoneColumn.MatchString(k):
		return Phone
	case related && (relatedName.MatchString(k) || roleColumn.MatchString(k)):
		return Name
	}
	return ""
}

// contactColumns dit si une table décrit des personnes joignables (e-mail, téléphone), ou nommées et situées (prénom et adresse).
func contactColumns(columns []string) (reachable, located, first bool) {
	for _, c := range columns {
		k := columnKey(c)
		reachable = reachable || contact(k)
		located = located || addressColumn.MatchString(k)
		first = first || firstColumn.MatchString(k)
	}
	return reachable, located && first, first
}

func columnWord(v string) bool {
	k := columnKey(v)
	return notPersonal[k] || columnKind(k, true) != "" || contact(k)
}

func personalValue(kind Kind, v string, strict bool) bool {
	if kind == Phone {
		if a, b, two := strings.Cut(v, "/"); two && len(digitsOnly(a)) >= 8 {
			return personalValue(Phone, strings.TrimSpace(a), strict) && personalValue(Phone, strings.TrimLeft(b, "/ "), strict)
		}
		d := len(digitsOnly(v))
		return d >= 8 && d <= 15 && phoneValue.MatchString(v) && !dateValue.MatchString(v) && !examplePhone(v)
	}
	if v == "" || len(v) > 150 || notPersonal[strings.ToLower(v)] || columnWord(v) {
		return false
	}
	for _, bad := range []string{"SZ_", "://", "@", "${", "{{", "%s", "<", ">", "`", "=", ":", ";", "|", "\\", "\"", "{", "}", "[", "]", "(", ")", "*", "#", "$"} {
		if strings.Contains(v, bad) {
			return false
		}
	}
	words := strings.Fields(v)
	letters, digits := 0, 0
	for _, r := range v {
		switch {
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		}
	}
	if letters == 0 {
		return false
	}
	if kind == Address {
		return len(words) >= 2 && len(words) <= 15 && digits > 0
	}
	if digits > 0 || len(words) > 5 || strings.ContainsAny(v, ",/") || organizations.MatchString(v) {
		return false
	}
	for i := 0; i+1 < len(v); i++ {
		if v[i] == '.' && v[i+1] != ' ' {
			return false
		}
	}
	if strict {
		for _, w := range words {
			if r, _ := utf8.DecodeRuneInString(w); !unicode.IsUpper(r) && !particles[strings.ToLower(strings.TrimRight(w, "'’"))] {
				return false
			}
		}
	}
	return true
}

type span struct{ start, end int }

func lines(text string) []span {
	var out []span
	for start := 0; start <= len(text); {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			if start < len(text) {
				out = append(out, span{start, len(text)})
			}
			break
		}
		out = append(out, span{start, start + end})
		start += end + 1
	}
	return out
}

func trimmed(text string, s span) span {
	for s.start < s.end && (text[s.start] == ' ' || text[s.start] == '\t') {
		s.start++
	}
	for s.end > s.start && (text[s.end-1] == ' ' || text[s.end-1] == '\t' || text[s.end-1] == '\r') {
		s.end--
	}
	return s
}

func hintSpans(text string) []span {
	var out []span
	for i := 0; i < len(text); i++ {
		if c := text[i] | 0x20; c != 'n' && c != 'd' && c != 's' && c != 'r' && c != 'p' && c != 't' && c != 'm' && c != 'f' {
			continue
		}
		for _, h := range hints {
			if len(text)-i < len(h) || !foldEqual(text[i:i+len(h)], h) {
				continue
			}
			if (h == "rue" || h == "tel" || h == "fax") && ((i > 0 && identByte(text[i-1])) || (i+3 < len(text) && identByte(text[i+3]))) {
				break
			}
			out = append(out, span{i, i + len(h)})
			i += len(h) - 1
			break
		}
	}
	return out
}

func foldEqual(s, lower string) bool {
	for i := 0; i < len(lower); i++ {
		if s[i]|0x20 != lower[i] {
			return false
		}
	}
	return true
}

func enclosingObject(text string, pos int) (span, bool) {
	depth := 0
	for i := pos - 1; i >= 0 && pos-i < 4096; i-- {
		switch text[i] {
		case '}':
			depth++
		case '{':
			if depth == 0 {
				for j := i + 1; j < len(text) && j-i < 8192; j++ {
					switch text[j] {
					case '{':
						depth++
					case '}':
						if depth == 0 {
							return span{i, j + 1}, true
						}
						depth--
					}
				}
				return span{i, min(len(text), i+8192)}, true
			}
			depth--
		}
	}
	return span{}, false
}

func indentation(line string) int {
	n := len(line) - len(strings.TrimLeft(line, " \t"))
	if strings.HasPrefix(line[n:], "- ") {
		n += 2
	}
	return n
}

func lineAt(text string, pos int) span {
	start := strings.LastIndexByte(text[:pos], '\n') + 1
	end := strings.IndexByte(text[pos:], '\n')
	if end < 0 {
		return span{start, len(text)}
	}
	return span{start, pos + end}
}

// separatorColumn situe le séparateur d'une ligne « champ : valeur » : MySQL et SQLite alignent leurs champs à droite, sur lui.
func separatorColumn(line string) int {
	i := strings.IndexAny(line, ":=|")
	if i < 0 {
		return -1
	}
	return utf8.RuneCountInString(line[:i])
}

func enclosingRecord(text string, pos int) span {
	cur := lineAt(text, pos)
	indent, column := indentation(text[cur.start:cur.end]), separatorColumn(text[cur.start:cur.end])
	same := func(l span) bool {
		line := text[l.start:l.end]
		return (indentation(line) == indent || separatorColumn(line) == column) && kvLine.MatchString(line)
	}
	first, last := cur, cur
	for n := 0; n < 50 && first.start > 0; n++ {
		prev := lineAt(text, first.start-1)
		if !same(prev) {
			break
		}
		first = prev
	}
	for n := 0; n < 50 && last.end < len(text); n++ {
		next := lineAt(text, last.end+1)
		if !same(next) {
			break
		}
		last = next
	}
	return span{first.start, last.end}
}

func recordAround(text string, pos int) string {
	s, ok := enclosingObject(text, pos)
	if !ok {
		s = enclosingRecord(text, pos)
	}
	return text[s.start:s.end]
}

func fieldValue(text string, pos int, sep string) span {
	end := strings.IndexByte(text[pos:], '\n')
	if end < 0 {
		end = len(text)
	} else {
		end += pos
	}
	if pos >= end {
		return span{}
	}
	switch q := text[pos]; q {
	case '"', '\'':
		i := pos + 1
		for i < end {
			if text[i] == '\\' {
				i += 2
				continue
			}
			if text[i] == q {
				if q == '\'' && i+1 < end && text[i+1] == '\'' {
					i += 2
					continue
				}
				break
			}
			i++
		}
		if i >= end {
			return span{}
		}
		return span{pos + 1, i}
	}
	if sep == "|" {
		if i := strings.IndexByte(text[pos:end], '|'); i >= 0 {
			end = pos + i
		}
	}
	v := trimmed(text, span{pos, end})
	for v.end > v.start && (text[v.end-1] == ',' || text[v.end-1] == ';') {
		v.end--
	}
	return v
}

func nextIsSeparator(text string, pos int) bool {
	nl := strings.IndexByte(text[pos:], '\n')
	if nl < 0 {
		return false
	}
	rest := text[pos+nl+1:]
	if e := strings.IndexByte(rest, '\n'); e >= 0 {
		rest = rest[:e]
	}
	return separatorLine.MatchString(rest)
}

func lineStart(text string, pos int) bool {
	line := text[strings.LastIndexByte(text[:pos], '\n')+1 : pos]
	return strings.Trim(line, " \t|") == ""
}

func identByte(c byte) bool {
	return c >= 0x80 || c == '_' || c == '-' || (c >= '0' && c <= '9') || (c|0x20 >= 'a' && c|0x20 <= 'z')
}

func fieldMatches(text string, hs []span) [][]int {
	var out [][]int
	last := -1
	for _, h := range hs {
		start := h.start
		for start > 0 && h.start-start < 80 && identByte(text[start-1]) {
			start--
		}
		start -= len(firstWord.FindString(text[max(0, start-8):start]))
		start = max(0, start-1)
		end := min(len(text), h.end+120)
		for _, m := range fieldKey.FindAllStringSubmatchIndex(text[start:end], -1) {
			if start+m[4] > h.start || start+m[5] < h.end || start+m[4] == last {
				continue
			}
			for i := range m {
				if m[i] >= 0 {
					m[i] += start
				}
			}
			last = m[4]
			out = append(out, m)
		}
	}
	return out
}

func fieldFindings(text string, hs []span) []Finding {
	var out []Finding
	for _, m := range fieldMatches(text, hs) {
		open, key, close, sep := text[m[2]:m[3]], text[m[4]:m[5]], text[m[6]:m[7]], text[m[8]:m[9]]
		kind := columnKind(key, false)
		if open != close || (kind == "" && columnKind(key, true) == "") {
			continue
		}
		if sep == "|" && (nextIsSeparator(text, m[1]) || !lineStart(text, m[2])) {
			continue
		}
		v := fieldValue(text, m[1], sep)
		if v.start == v.end {
			continue
		}
		if kind != Address && kind != Phone {
			near := recordAround(text, m[4])
			if !contactKey.MatchString(near) && (kind != Name || !placeKey.MatchString(near)) {
				continue
			}
			if kind == "" && !strings.Contains(text[v.start:v.end], " ") && !firstKey.MatchString(near) {
				continue
			}
			kind = Name
		}
		if personalValue(kind, text[v.start:v.end], sep != "|" || columnKind(key, false) == "") {
			out = append(out, Finding{Start: v.start, End: v.end, Kind: kind, Value: text[v.start:v.end]})
		}
	}
	return out
}

func personalFindings(text string) []Finding {
	hs := hintSpans(text)
	if len(hs) == 0 {
		return nil
	}
	return eachPhone(append(tableFindings(text, hs), fieldFindings(text, slices.DeleteFunc(hs, func(h span) bool { return h.end-h.start == len(mailHint) && foldEqual(text[h.start:h.end], mailHint) }))...))
}

// eachPhone donne à chaque numéro d'une case « a / b » son propre repère, celui qu'il porte ailleurs.
func eachPhone(found []Finding) []Finding {
	for i := range found {
		f := found[i]
		first, second, two := strings.Cut(f.Value, "/")
		if f.Kind != Phone || !two || len(digitsOnly(first)) < 8 {
			continue
		}
		rest := f
		rest.Value = strings.TrimLeft(second, "/ ")
		rest.Start = f.End - len(rest.Value)
		found[i].Value = strings.TrimRight(first, " \t")
		found[i].End = f.Start + len(found[i].Value)
		found = append(found, rest)
	}
	return found
}
