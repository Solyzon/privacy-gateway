package mask

import (
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Kind string

const (
	Secret  Kind = "SECRET"
	IBAN    Kind = "IBAN"
	NIR     Kind = "NIR"
	Card    Kind = "CARD"
	Email   Kind = "EMAIL"
	Phone   Kind = "PHONE"
	Name    Kind = "NAME"
	Address Kind = "ADDRESS"
	Siren   Kind = "SIREN"
	Siret   Kind = "SIRET"
	VAT     Kind = "VAT"
	BIC     Kind = "BIC"
	Birth   Kind = "BIRTH"
	ID      Kind = "ID"
)

type rule struct {
	kind    Kind
	re      *regexp.Regexp
	value   int
	name    int
	bounded bool
	valid   func(string) bool
	allow   func([]string) bool
	hints   []string
	digits  int
}

func (r rule) possible(lower string, digits int) bool {
	if digits < r.digits {
		return false
	}
	return len(r.hints) == 0 || slices.ContainsFunc(r.hints, func(h string) bool { return strings.Contains(lower, h) })
}

var rules = append([]rule{
	{kind: Secret, hints: []string{"private key"}, re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]+?-----END [A-Z ]*PRIVATE KEY-----`)},
	{kind: Secret, hints: []string{"sk-ant-"}, re: regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{20,}`)},
	{kind: Secret, hints: []string{"sk-proj-"}, re: regexp.MustCompile(`sk-proj-[A-Za-z0-9_\-]{20,}`)},
	{kind: Secret, hints: []string{"sk-"}, re: regexp.MustCompile(`sk-[A-Za-z0-9]{32,}`)},
	{kind: Secret, hints: []string{"_live_", "_test_"}, re: regexp.MustCompile(`(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}`)},
	{kind: Secret, hints: []string{"whsec_"}, re: regexp.MustCompile(`whsec_[A-Za-z0-9]{24,}`)},
	{kind: Secret, hints: []string{"glpat-"}, re: regexp.MustCompile(`glpat-[A-Za-z0-9_\-]{20,}`)},
	{kind: Secret, hints: []string{"gh"}, re: regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{36,}`)},
	{kind: Secret, hints: []string{"github_pat_"}, re: regexp.MustCompile(`github_pat_[A-Za-z0-9_]{40,}`)},
	{kind: Secret, hints: []string{"akia", "asia"}, re: regexp.MustCompile(`A(?:KIA|SIA)[0-9A-Z]{16}`)},
	{kind: Secret, hints: []string{"xox"}, re: regexp.MustCompile(`xox[baprs]-[A-Za-z0-9\-]{10,}`)},
	{kind: Secret, hints: []string{"eyj"}, re: regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}`)},
	{kind: Secret, hints: []string{"://"}, re: regexp.MustCompile(`[a-z][a-z0-9+.\-]*://([^:/\s@]*):([^@\s/]+)@`), value: 2, allow: credentialsOf},
	{kind: Secret, hints: envHints, re: regexp.MustCompile(`(?m)^(?:[ \t]*\d+(?:\t|→)|[^\s:]*:(?:\d+:)?|[ \t]*-[ \t]+)?[ \t]*(?:export[ \t]+)?([A-Z0-9_]*(?:PASSWORD|PASSWD|SECRET|TOKEN|(?:API|SECRET|PRIVATE|ACCESS|CONSUMER|APP|SIGNING|ENCRYPTION|MASTER|LICENSE|CLIENT|SERVICE|AUTH)_?KEY|CREDENTIALS?|AUTH|DSN)(?:_\d+)?)[ \t]*[=:][ \t]*["']?([^\s"'#(),]{6,})["']?[ \t]*$`), value: 2, name: 1, valid: writtenValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile(`(?i)"([a-z0-9_\-]*(?:password|passwd|secret|token|api[_\-]?key|private[_\-]?key|access[_\-]?key))"[ \t]*:[ \t]*"([^"\\\s]{6,})"`), value: 2, name: 1, valid: writtenValue, allow: func(m []string) bool { return !wordToken(m[1], m[2]) }},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile(`(?im)^[ \t]*(?:-[ \t]+)?([a-z0-9_\-]*(?:password|passwd|secret|token|api[_\-]?key|private[_\-]?key|access[_\-]?key)):[ \t]+["']?([^\s"'#(),\[\]{}$]{6,})["']?[ \t]*$`), value: 2, name: 1, valid: writtenValue},
	{kind: IBAN, digits: 2, re: regexp.MustCompile(`[A-Z]{2}\d{2}(?:[ \-\x{a0}\x{202f}]?[A-Z0-9]{4}){2,7}(?:[ \-\x{a0}\x{202f}]?[A-Z0-9]{1,3})?`), bounded: true, valid: validIBAN},
	{kind: NIR, digits: 13, re: regexp.MustCompile(`[12]` + nirGap + `\d{2}` + nirGap + `(?:0[1-9]|1[0-2]|[2-9]\d)` + nirGap + `(?:\d{2}|2[AB])` + nirGap + `\d{3}` + nirGap + `\d{3}` + nirGap + `\d{2}`), bounded: true, valid: validNIR},
	{kind: Card, digits: 15, re: regexp.MustCompile(`(?:4\d{3}|5[1-5]\d{2}|2[2-7]\d{2}|6011|65\d{2})(?:[ \-\x{a0}\x{202f}]?\d{4}){3}|3[47]\d{2}[ \-\x{a0}\x{202f}]?\d{6}[ \-\x{a0}\x{202f}]?\d{5}`), bounded: true, valid: cardNumber},
	{kind: Email, hints: []string{"@"}, re: regexp.MustCompile(`[\p{L}\p{N}_+][\p{L}\p{N}._%+\-]*@[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)*\.\p{L}{2,}`), valid: personalEmail},
	{kind: Email, hints: []string{"%40"}, re: regexp.MustCompile(`[\p{L}\p{N}._+\-]+%40[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)*\.\p{L}{2,}`), valid: func(v string) bool { return personalEmail(strings.Replace(v, "%40", "@", 1)) }},
	{kind: Address, digits: 1, hints: streetHints, re: regexp.MustCompile(`\b\d{1,4}(?:[ \t]?(?:bis|ter|quater|[A-D]))?,?[ \t]+(?i:rue|avenue|av\.|boulevard|bd|chemin|allée|allee|impasse|place|route|quai|cours|square|passage|sentier|voie|résidence|residence|lotissement|faubourg|rond-point|esplanade|parvis|promenade|hameau|cité|villa)[ \t]+(?:(?:de|du|des|la|le|les|d'|l'|d’|l’)[ \t]*)*\p{Lu}[\p{L}'’\-]*(?:[ \t]+(?:(?:de|du|des|la|le|les|et|sur|sous|en|d'|l'|d’|l’)[ \t]*)*\p{Lu}[\p{L}'’\-]*){0,5}(?:,?[ \t]+\d{5}[ \t]+\p{Lu}[\p{L}'’\-]*(?:[ \t\-]+\p{Lu}[\p{L}'’\-]*){0,3})?`)},
	{kind: Address, digits: 6, hints: streetHints, re: regexp.MustCompile(`(?i)\b\d{1,4}(?:[ \t]?(?:bis|ter|quater))?,?[ \t]+(?:rue|avenue|av\.?|boulevard|bd|blvd|chemin|all[ée]e|impasse|place|route|quai|cours|square|passage|sentier|r[ée]sidence|lotissement|faubourg|esplanade|mont[ée]e|ruelle)[ \t]+[^\n\d;|"<>(){}=\[\]]{2,50}[,\n \t]+(?:F-)?\d{5}[ \t]+\p{L}[\p{L}'’\-]*(?:[ \-]\p{L}[\p{L}'’\-]*){0,2}`)},
	{kind: Address, digits: 1, hints: []string{"street", "st.", "avenue", "ave.", "road", "rd.", "lane", "drive", "boulevard", "blvd"}, re: regexp.MustCompile(`\b\d{1,5}[ \t]+(?:\p{Lu}[\p{L}'\-]*[ \t]+){1,4}(?:Street|St\.|Avenue|Ave\.|Road|Rd\.|Lane|Drive|Boulevard|Blvd\.?)`)},
}, slices.Concat(phoneRules, credentialRules, providerRules, labelledRules, identityRules, paperworkRules, languageRules)...)

var envHints = append([]string{"credential", "auth", "dsn"}, credentialHints...)

var streetHints = []string{"rue", "avenue", "av.", "boulevard", "bd", "chemin", "allée", "allee", "impasse", "place", "route", "quai", "cours", "square", "passage", "sentier", "voie", "résidence", "residence", "lotissement", "faubourg", "rond-point", "esplanade", "parvis", "promenade", "hameau", "cité", "villa"}

var technicalMailboxes = map[string]bool{"root": true, "git": true, "ubuntu": true, "debian": true, "postgres": true, "www-data": true}

var publicDomains = []string{"noreply.github.com", "users.noreply.gitlab.com"}

// fileSuffixes ne sont pas des domaines de premier niveau : « logo@2x.png » ou « app@prod.service » sont des fichiers.
var fileSuffixes = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "svg": true, "webp": true, "avif": true, "ico": true, "woff": true,
	"js": true, "mjs": true, "cjs": true, "ts": true, "tsx": true, "jsx": true, "css": true, "scss": true, "html": true, "json": true, "yaml": true, "yml": true, "toml": true, "txt": true,
	"tgz": true, "tar": true, "gz": true, "service": true, "timer": true, "target": true, "socket": true, "crt": true, "key": true, "pem": true,
}

// moduleVersion est la suite du « @ » d'un paquet, jamais un domaine.
var moduleVersion = regexp.MustCompile(`^v?\d+\.\d+`)

const nirGap = `[ .\x{a0}\x{202f}]?`

var separators = strings.NewReplacer(" ", "", "-", "", ".", "", "\u00a0", "", "\u202f", "")

func cardNumber(v string) bool {
	gaps := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, v)
	return luhn(v) && (gaps == "" || len([]rune(gaps)) >= 2 && strings.Count(gaps, string([]rune(gaps)[0])) == len([]rune(gaps)))
}

var formatVerb = regexp.MustCompile(`%[sdvq]`)

func personalEmail(v string) bool {
	at := strings.LastIndexByte(v, '@')
	if technicalMailboxes[strings.ToLower(v[:at])] || strings.HasSuffix(v[:at], "-") || formatVerb.MatchString(v[:at]) {
		return false
	}
	domain := strings.ToLower(v[at+1:])
	if fileSuffixes[domain[strings.LastIndexByte(domain, '.')+1:]] {
		return false
	}
	if exampleDomain(domain) || moduleVersion.MatchString(domain) {
		return false
	}
	for _, d := range publicDomains {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return false
		}
	}
	return true
}

func notCommonWord(v string) bool { return !notPersonal[strings.ToLower(v)] }

func digitsOnly(v string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, v)
}

func phoneLength(v string) bool {
	n := len(digitsOnly(v))
	return n >= 8 && n <= 15
}

func validIBAN(v string) bool {
	raw := separators.Replace(v)
	if len(raw) < 15 || len(raw) > 34 {
		return false
	}
	var digits strings.Builder
	for _, r := range raw[4:] + raw[:4] {
		if r >= 'A' && r <= 'Z' {
			digits.WriteString(big.NewInt(int64(r-'A') + 10).String())
		} else {
			digits.WriteRune(r)
		}
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

func validNIR(v string) bool {
	raw := separators.Replace(v)
	body, key := raw[:13], raw[13:]
	body = strings.NewReplacer("2A", "19", "2B", "18").Replace(body)
	n, ok := new(big.Int).SetString(body, 10)
	k, ok2 := new(big.Int).SetString(key, 10)
	return ok && ok2 && 97-new(big.Int).Mod(n, big.NewInt(97)).Int64() == k.Int64()
}

func luhn(v string) bool {
	d := digitsOnly(v)
	sum := 0
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if (len(d)-i)%2 == 0 {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return sum%10 == 0
}

func alnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func asciiDigit(text string, i int) bool {
	return i >= 0 && i < len(text) && text[i] >= '0' && text[i] <= '9'
}

var fourMore = regexp.MustCompile(`^ \d{4}\b`)

// inSeries dit qu'un numéro de carte ou une adresse est un morceau d'autre chose : une suite de nombres à quatre chiffres, ou les minutes d'une heure.
func inSeries(kind Kind, text string, start, end int) bool {
	switch kind {
	case Card:
		return start > 4 && text[start-1] == ' ' && digitsOnly(text[start-5:start-1]) == text[start-5:start-1] && fourMore.MatchString(text[end:])
	case Address:
		return start > 1 && text[start-1] == ':' && asciiDigit(text, start-2)
	}
	return false
}

// isolated refuse une valeur prise dans un nombre plus long, décimales et dates comprises.
func isolated(text string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(text[:start]); alnum(r) {
			return false
		}
		if start > 1 && text[start-1] == '.' && strings.IndexByte("-+*/=(,[{", text[start-2]) >= 0 {
			return false
		}
		if strings.IndexByte(".,-", text[start-1]) >= 0 && asciiDigit(text, start-2) && asciiDigit(text, start) {
			return false
		}
	}
	if end+1 < len(text) && (text[end] == '.' || text[end] == '-') && asciiDigit(text, end-1) && asciiDigit(text, end+1) {
		return false
	}
	if end < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[end:]); alnum(r) {
			return false
		}
	}
	return true
}
