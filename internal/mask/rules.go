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
	{kind: Secret, hints: []string{"://"}, re: regexp.MustCompile(`[a-z][a-z0-9+.\-]*://[^:/\s@]+:([^@\s/]+)@`), value: 1},
	{kind: Secret, hints: envHints, re: regexp.MustCompile(`(?m)^(?:[ \t]*\d+(?:\t|→)|[^\s:]*:(?:\d+:)?|[ \t]*-[ \t]+)?[ \t]*(?:export[ \t]+)?([A-Z0-9_]*(?:PASSWORD|PASSWD|SECRET|TOKEN|(?:API|SECRET|PRIVATE|ACCESS|CONSUMER|APP|SIGNING|ENCRYPTION|MASTER|LICENSE|CLIENT|SERVICE|AUTH)_?KEY|CREDENTIALS?|AUTH|DSN)(?:_\d+)?)[ \t]*[=:][ \t]*["']?([^\s"'#(),]{6,})["']?[ \t]*$`), value: 2, name: 1},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile(`(?i)"([a-z0-9_\-]*(?:password|passwd|secret|token|api[_\-]?key|private[_\-]?key|access[_\-]?key))"[ \t]*:[ \t]*"([^"\\\s]{6,})"`), value: 2, name: 1},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile(`(?im)^[ \t]*(?:-[ \t]+)?([a-z0-9_\-]*(?:password|passwd|secret|token|api[_\-]?key|private[_\-]?key|access[_\-]?key)):[ \t]+["']?([^\s"'#(),\[\]{}$]{6,})["']?[ \t]*$`), value: 2, name: 1},
	{kind: IBAN, digits: 2, re: regexp.MustCompile(`[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?`), bounded: true, valid: validIBAN},
	{kind: NIR, digits: 13, re: regexp.MustCompile(`[12] ?\d{2} ?(?:0[1-9]|1[0-2]) ?(?:\d{2}|2[AB]) ?\d{3} ?\d{3} ?\d{2}`), bounded: true, valid: validNIR},
	{kind: Card, digits: 15, re: regexp.MustCompile(`(?:4\d{3}|5[1-5]\d{2}|3[47]\d{2}|6011)(?:[ \-]?\d{4}){3}`), bounded: true, valid: luhn},
	{kind: Email, hints: []string{"@"}, re: regexp.MustCompile(`[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)*\.\p{L}{2,}`), valid: personalEmail},
	{kind: Name, re: regexp.MustCompile(`\b(?:M\.|Mme\.?|Mlle\.?|Monsieur|Madame|Mademoiselle|Mr\.?|Mrs\.?|Ms\.?|Dr\.?|Docteur|Maître)[ \t]+(\p{Lu}(?:\.|[\p{L}'’\-]+)(?:[ \t]+(?:(?:de|du|des|la|le|van|von|di|da|d'|l')[ \t]*)?\p{Lu}[\p{L}'’\-]+){0,3})`), value: 1, valid: notCommonWord},
	{kind: Address, digits: 1, hints: streetHints, re: regexp.MustCompile(`\b\d{1,4}(?:[ \t]?(?:bis|ter|quater|[A-D]))?,?[ \t]+(?i:rue|avenue|av\.|boulevard|bd|chemin|allée|allee|impasse|place|route|quai|cours|square|passage|sentier|voie|résidence|residence|lotissement|faubourg|rond-point|esplanade|parvis|promenade|hameau|cité|villa)[ \t]+(?:(?:de|du|des|la|le|les|d'|l'|d’|l’)[ \t]*)*\p{Lu}[\p{L}'’\-]*(?:[ \t]+(?:(?:de|du|des|la|le|les|et|sur|sous|en|d'|l'|d’|l’)[ \t]*)*\p{Lu}[\p{L}'’\-]*){0,5}(?:,?[ \t]+\d{5}[ \t]+\p{Lu}[\p{L}'’\-]*(?:[ \t\-]+\p{Lu}[\p{L}'’\-]*){0,3})?`)},
	{kind: Address, digits: 1, hints: []string{"street", "st.", "avenue", "ave.", "road", "rd.", "lane", "drive", "boulevard", "blvd"}, re: regexp.MustCompile(`\b\d{1,5}[ \t]+(?:\p{Lu}[\p{L}'\-]*[ \t]+){1,4}(?:Street|St\.|Avenue|Ave\.|Road|Rd\.|Lane|Drive|Boulevard|Blvd\.?)`)},
}, slices.Concat(phoneRules, credentialRules, identityRules)...)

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

func personalEmail(v string) bool {
	at := strings.LastIndexByte(v, '@')
	if technicalMailboxes[strings.ToLower(v[:at])] {
		return false
	}
	domain := strings.ToLower(v[at+1:])
	if fileSuffixes[domain[strings.LastIndexByte(domain, '.')+1:]] {
		return false
	}
	if exampleDomain(domain) {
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
	raw := strings.ReplaceAll(v, " ", "")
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
	raw := strings.ReplaceAll(v, " ", "")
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

func isolated(text string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(text[:start]); alnum(r) {
			return false
		}
	}
	if end < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[end:]); alnum(r) {
			return false
		}
	}
	return true
}
