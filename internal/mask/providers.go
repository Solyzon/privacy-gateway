package mask

import (
	"encoding/base64"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	pathPart    = `(?:[A-Za-z]+\d{0,3}|\d{1,4})(?:[\-_.](?:[A-Za-z]+\d{0,3}|\d{1,4}))*`
	sessionWord = `(?:sess(?:ion)?(?:_?id)?|sid|jwt|csrf|xsrf|remember|token|login)`
	pemBreak    = `(?:\s|\\+[nrt]|\d+→)*`
)

// providerRules reconnaît les jetons à leur préfixe, sans libellé autour.
var providerRules = []rule{
	{kind: Secret, hints: []string{"private key"}, re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----` + pemBreak + `(?:[A-Za-z0-9+/=]{16,}` + pemBreak + `)+`)},
	{kind: Secret, hints: []string{"hvs.", "hvb.", "hvr."}, re: regexp.MustCompile(`\bhv[sbr]\.[A-Za-z0-9_\-]{20,}`)},
	{kind: Secret, hints: []string{"age-secret-key-"}, re: regexp.MustCompile(`AGE-SECRET-KEY-(?:PQ-)?1[0-9A-Z]{50,}`)},
	{kind: Secret, hints: []string{"tskey-"}, re: regexp.MustCompile(`\btskey-[a-z]+-[A-Za-z0-9\-]{16,}`)},
	{kind: Secret, hints: []string{":aa"}, re: regexp.MustCompile(`\b\d{8,10}:AA[A-Za-z0-9_\-]{32,34}`)},
	{kind: Secret, hints: []string{"/api/webhooks/"}, re: regexp.MustCompile(`discord(?:app)?\.com/api/webhooks/\d+/([\w\-]{40,})`), value: 1},
	{kind: Secret, hints: []string{"otpauth://"}, re: regexp.MustCompile(`(?i)otpauth://[^\s"']*?[?&]secret=([A-Z2-7]{16,})`), value: 1},
	{kind: Secret, hints: []string{"wifi:"}, re: regexp.MustCompile(`WIFI:(?:[TSH]:[^;\n]*;)*P:([^;\n]{4,});`), value: 1},
	{kind: Secret, hints: []string{"gocspx-", "ya29.", "1//0"}, re: regexp.MustCompile(`\b(?:GOCSPX-[\w\-]{20,}|ya29\.[\w\-]{20,}|1//0[\w\-]{30,})`)},
	{kind: Secret, hints: []string{"sk-or-", "gsk_", "xai-", "sk-svcacct-", "sk-admin-"}, re: regexp.MustCompile(`\b(?:sk-or-v1-[a-f0-9]{40,}|gsk_[A-Za-z0-9]{40,}|xai-[A-Za-z0-9]{40,}|sk-(?:svcacct|admin)-[\w\-]{20,})`)},
	{kind: Secret, hints: []string{"re_"}, re: regexp.MustCompile(`\bre_[A-Za-z0-9]{6,12}_[A-Za-z0-9]{20,}`), valid: hasDigit},
	{kind: Secret, hints: []string{"figd_", "lin_api_", "ntn_", "pypi-", "sbp_", "sb_secret_", "glsa_", "glc_", "sntrys_", "sntryu_"}, re: regexp.MustCompile(`\b(?:figd_[\w\-]{30,}|lin_api_\w{30,}|ntn_\w{30,}|pypi-[\w\-]{50,}|sbp_[a-f0-9]{40}|sb_secret_[\w\-]{20,}|glsa_\w{30,}|glc_[\w+/=]{30,}|sntry[su]_[\w+/=]{30,})`)},
	{kind: Secret, hints: []string{"dckr_", "dop_v1_", "doo_v1_", "dor_v1_", "shpat_", "shpca_", "shppa_", "shpss_", "atatt3", "xapp-", "xoxe"}, re: regexp.MustCompile(`\b(?:dckr_(?:pat|oat)_[\w\-]{20,}|do[opr]_v1_[a-f0-9]{60,}|shp(?:at|ca|pa|ss)_[a-fA-F0-9]{32}|ATATT3[\w\-=]{50,}|xapp-[\w\-]{20,}|xoxe[.\-][\w\-.]{20,})`)},
	{kind: Secret, hints: []string{"accountkey="}, re: regexp.MustCompile(`AccountKey=([A-Za-z0-9+/=]{60,})`), value: 1},
	{kind: Secret, hints: []string{"apitoken="}, re: regexp.MustCompile(`(?i)(?:pve|pbs)apitoken=[^\s=:"']+[=:]([0-9a-f\-]{36})`), value: 1},
	{kind: Secret, hints: []string{"$2", "$argon2", "$5$", "$6$", "$y$"}, re: regexp.MustCompile(`\$2[abxy]\$\d\d\$[./A-Za-z0-9]{53}|\$argon2(?:id|i|d)\$v=\d+\$[A-Za-z0-9+/=,$]{30,}|\$[56y]\$[A-Za-z0-9./$=]{20,}`)},
	{kind: Secret, hints: []string{"presharedkey", "preshared_key", "preshared-key", "privatekey"}, re: regexp.MustCompile(`(?i)(?:private|preshared)[_\-]?key["']?[ \t]*[=:][ \t]*["']?([A-Za-z0-9+/]{43}=)`), value: 1},
	{kind: Secret, hints: []string{"machine"}, re: regexp.MustCompile(`\bmachine\s+\S+\s+login\s+\S+\s+password\s+(\S{6,})`), value: 1, valid: writtenValue},
	{kind: Secret, hints: []string{`"auth"`}, re: regexp.MustCompile(`"auth"[ \t]*:[ \t]*"([A-Za-z0-9+/]{12,}={0,2})"`), value: 1, valid: basicPair},
}

// labelledRules reconnaît une valeur à ce qui la nomme : champ cité dans du code, phrase, cookie, en-tête, paramètre d'adresse.
var labelledRules = []rule{
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile("(?i)[\"'`]?([a-z0-9_\\-]*" + credentialWord + ")[\"'`]?\\]?[ \\t]*(?:=>|:=|=|:|,)[ \\t]*[\"'`]([^\"'`\\s]{8,})[\"'`]"), value: 2, name: 1, valid: quotedValue},
	{kind: Secret, hints: []string{"mot de passe", "mdp", "password", "passwd", "passphrase", "phrase secr", "jeton", "clé", "code d"}, re: regexp.MustCompile("(?i)(?:^|[^\\p{L}_\\-])(?:mot de passe|mdp|password|passwd|passphrase|phrase secr[èe]te|code d['’]acc[èe]s|clé (?:d['’])?(?:api|privée|secrète)|jeton(?: d['’]acc[èe]s)?)(?: [\\p{L}'’]{1,20}){0,3}[\"'`*]*[ \\t\\x{a0}]*(?::|=|→|\\best\\b|\\bis\\b|à|\\bto\\b)[ \\t\\x{a0}]*[\"'`*«]*[ \\x{a0}]?([^\\s\"'`<>«»]{5,63}[^\\s\"'`<>«».,;:)\\]*])"), value: 1, valid: spokenValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile("(?i)" + credentialWord + "[\"'`*)\\]]*[ \\t]*(?::|=|→)[ \\t]+[\"'`*]*([A-Za-z0-9_\\-+/=.]{16,})"), value: 1, valid: dense},
	{kind: Secret, hints: misspelledHints, re: regexp.MustCompile("(?i)(?:^|[^\\p{L}])(?:[a-z0-9]+[_\\-])*" + misspelled + "[\"'`*]*[ \\t\\x{a0}]*(?:=>|:|=|→)[ \\t\\x{a0}]*[\"'`*]*([^\\s\"'`<>«»]{5,63}[^\\s\"'`<>«».,;:)\\]*])"), value: 1, valid: spokenValue},
	{kind: Secret, digits: 4, hints: []string{"code pin", "pin code", "code secret", "code confidentiel", "code de v", "verification code", "one-time code", "otp"}, re: regexp.MustCompile("(?i)(?:^|[^\\p{L}_\\-])(?:code pin|pin code|code secret|code confidentiel|code de v[ée]rification|verification code|one-time code|otp)[\"'`*]*[ \\t\\x{a0}]*(?::|=|\\best\\b|\\bis\\b)[ \\t\\x{a0}]*[\"'`*]*(\\d{4,8})"), value: 1, bounded: true},
	{kind: Secret, hints: []string{"sess", "sid", "jwt", "csrf", "xsrf", "remember", "token", "login"}, re: regexp.MustCompile(`(?i)(?:^|[\s;,&?"'` + "`" + `:])([a-z0-9_.\-]*` + sessionWord + `[a-z0-9_.\-]*)=([A-Za-z0-9%._\-+/]{20,}={0,2})`), value: 2, name: 1, valid: sessionValue},
	{kind: Secret, hints: []string{"x-", "-token", "apikey", "authorization", "-secret"}, re: regexp.MustCompile("(?i)(?:^|[^a-z\\-])(x-[a-z\\-]*(?:key|token|secret|auth)[a-z\\-]*|private-token|job-token|deploy-token|apikey|cf-access-client-secret|authorization)[\"'`]?[ \\t]*[:=,][ \\t]*[\"'`]?(?:(?:token|apikey|key|digest)[ \\t]+)?([A-Za-z0-9_\\-.+/=]{12,})"), value: 2, name: 1, valid: dense},
	{kind: Secret, hints: []string{"key"}, re: regexp.MustCompile("(?i)(?:^|[^a-z0-9_\\-])([a-z0-9_\\-]+key)[\"'`*)\\]]*[ \\t]*(?:=>|:=|:|=)[ \\t]*[\"'`]?((?:[A-Za-z0-9+/]{40,}|[A-Za-z0-9_\\-]{40,})={0,2})"), value: 2, name: 1, allow: keyMaterial},
	{kind: Secret, hints: []string{"code=", "key=", "sig=", "signature=", "hmac=", "ticket=", "invite=", "auth=", "security-token="}, re: regexp.MustCompile(`(?i)[?&](?:code|key|sig|signature|hmac|ticket|invite|auth|x-(?:amz|goog)-(?:signature|security-token))=([A-Za-z0-9%_\-+/=.]{16,})`), value: 1, valid: dense},
}

var (
	template      = regexp.MustCompile(`^\\*(?:\$\$?[{(]|\$[A-Z_][A-Z0-9_]*[}\x60"'),;\]]*$|\{|<|%\(|\[|\d+[^\w])|[\-_]\$[A-Za-z_]+$|^[\^~]?\d+(?:\.\d+){1,3}$`)
	vaultPath     = regexp.MustCompile(`^(?:` + pathPart + `/){2,}` + pathPart + `$|^(?:` + pathPart + `/)+` + pathPart + `\.[a-z]{2,5}$`)
	fieldName     = regexp.MustCompile(`^[a-z]+(?:_[a-z]+)*[,;]$`)
	plainMember   = regexp.MustCompile(`^[a-z_]+(?:\.[A-Za-z_]+)+$`)
	concatenated  = regexp.MustCompile("['\"`][.+]|[.+]['\"`]")
	algorithm     = regexp.MustCompile(`(?i)^(?:argon2\w*|sha-?\d+\w*|bcrypt\w*|scrypt\w*|pbkdf2\w*|md5|base64\w*|oauth2?|ed25519|[reh]s\d{3}|aes-?\d+\w*|utf-?8)$`)
	upperAndLower = regexp.MustCompile(`[a-z].*[A-Z]|[A-Z].*[a-z]`)
	longWord      = regexp.MustCompile(`[a-z]{8}`)
	publicKey     = regexp.MustCompile(`(?i)pub|site|anon|host|peer|widget|cache|object|file|storage|sort|partition|idempotency|foreign|primary|lookup|download`)
	// reference désigne un secret sans le porter : variable d'environnement, nom de constante, variable CSS, nom de jeton Proxmox, format d'affichage.
	reference = regexp.MustCompile(`^(?:process|import\.meta|Deno|Bun)\.env\.\w+!?$|^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*_(?:PASSWORD|PASSWD|SECRET|TOKEN|KEY|PWD|PASS)$|^--[a-z]+(?:-[a-z0-9]+)+$|^[\w.\-]+@(?:pam|pve|pbs)![\w\-]+$|^%[sdvqxHMSTY](?:$|\W)`)
	uuid      = regexp.MustCompile(`(?i)^(?:local_)?[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	wordScale = regexp.MustCompile(`^(?:\d{1,4}[\-_.])*[a-z]+(?:[\-_.:/][a-z]+)*[\-_.:/]?\d{0,4}$`)
)

// writtenValue écarte ce qui renvoie à un secret sans le porter : gabarit, chemin de coffre, membre d'objet, valeur déjà cachée.
func writtenValue(v string) bool {
	if template.MatchString(v) || reference.MatchString(v) || fieldName.MatchString(v) || strings.Contains(v, "${") || strings.Contains(v, "$(") || strings.Contains(v, "{{") || strings.Contains(v, "***") || strings.ContainsAny(v, "•…") {
		return false
	}
	return !vaultPath.MatchString(v) && (hasDigit(v) || !plainMember.MatchString(v))
}

func entropy(s string) float64 {
	var n [256]int
	for i := range len(s) {
		n[s[i]]++
	}
	h := 0.0
	for _, c := range n {
		if c > 0 {
			p := float64(c) / float64(len(s))
			h -= p * math.Log2(p)
		}
	}
	return h
}

func dense(v string) bool {
	return hasDigit(v) && entropy(v) >= 3.3 && literalValue(v) && writtenValue(v)
}

// keyMaterial reconnaît une clé tirée au hasard derrière un libellé quelconque en « key », sauf une clé publique ou un identifiant.
func keyMaterial(m []string) bool {
	v := m[2]
	return dense(v) && entropy(v) >= 4.5 && upperAndLower.MatchString(v) && !longWord.MatchString(v) && !strings.HasPrefix(v, "AAAA") && !publicKey.MatchString(m[1])
}

func sessionValue(v string) bool { return !uuid.MatchString(v) && dense(v) }

func special(v string) bool {
	upper, lower, sign := false, false, false
	for _, r := range v {
		upper, lower = upper || unicode.IsUpper(r), lower || unicode.IsLower(r)
		sign = sign || strings.ContainsRune("!@#%^&*+?~", r)
	}
	return upper && lower && sign
}

func quotedValue(v string) bool {
	if !writtenValue(v) || !literalValue(v) || algorithm.MatchString(v) || strings.ContainsAny(v, "{}()<>") {
		return false
	}
	return special(v) || randomValue(v) && !wordScale.MatchString(v)
}

func spokenValue(v string) bool {
	if !writtenValue(v) || !literalValue(v) || algorithm.MatchString(v) || strings.ContainsAny(v, "{}()|") || strings.Contains(v, "://") {
		return false
	}
	return special(v) || hasDigit(v) && !wordScale.MatchString(v) && strings.ContainsFunc(v, unicode.IsLetter)
}

// credentialsOf écarte le mot de passe d'une adresse qui répète le compte, comme « app:app@db » : c'est un réglage de développement.
func credentialsOf(m []string) bool {
	return len(m[2]) > 2 && m[1] != m[2] && !concatenated.MatchString(m[2]) && writtenValue(m[2])
}

var sensitiveLabel = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:` + credentialWord + `|` + misspelled + `|` + foreignSecret + `|mot de passe|mdp|clé (?:api|privée|secrète))["'\])]*$`)

func SensitiveLabel(label string) bool {
	return sensitiveLabel.MatchString(camelCase.ReplaceAllString(label, "${1}_$2"))
}

// wordToken écarte un simple mot rangé sous « …token », comme un jeton de style : une clé n'est jamais un mot seul, un mot de passe peut l'être.
func wordToken(label, v string) bool {
	return strings.HasSuffix(strings.ToLower(label), "token") && plainWord.MatchString(v)
}

// Field masque la valeur entière d'un champ dont le nom dit que c'est un secret, même sans forme reconnaissable.
func (t *Table) Field(label, value string) (string, bool) {
	if len(value) < 6 || len(value) > 512 || strings.ContainsAny(value, " \n\t") || !SensitiveLabel(label) ||
		onlyPlaceholder.MatchString(value) || wordToken(label, value) || !literalValue(value) || exampleSecret(value) {
		return "", false
	}
	return t.add(Secret, value, ""), true
}

// Unmistakable dit qu'un texte porte une clé reconnue à son seul format, comme « ghp_… », sans libellé pour l'expliquer.
func Unmistakable(text string) bool {
	lower := strings.ToLower(text)
	return slices.ContainsFunc(rules, func(r rule) bool {
		return r.kind == Secret && r.value == 0 && r.name == 0 && r.possible(lower, len(text)) && r.re.MatchString(text)
	})
}

const (
	encodedMin = 24
	encodedMax = 16 << 10
)

var encodedRun = regexp.MustCompile(`[A-Za-z0-9+/]{24,}={0,2}`)

// encodedFindings masque un texte codé en base64 qui porte une valeur sensible, comme un Secret de Kubernetes.
func (m *Masker) encodedFindings(text string) []Finding {
	if len(text) < encodedMin {
		return nil
	}
	var out []Finding
	for _, loc := range encodedRun.FindAllStringIndex(text, -1) {
		run := strings.TrimRight(text[loc[0]:loc[1]], "=")
		if len(run) > encodedMax || len(run)%4 == 1 {
			continue
		}
		var head [12]byte
		if _, err := base64.RawStdEncoding.Decode(head[:], []byte(run[:16])); err != nil || !readable(head[:], false) {
			continue
		}
		raw, err := base64.RawStdEncoding.DecodeString(run)
		if err != nil || !readable(raw, true) {
			continue
		}
		if found := m.scan(string(raw)); len(found) > 0 {
			out = append(out, Finding{Start: loc[0], End: loc[1], Kind: Secret, Value: text[loc[0]:loc[1]]})
		}
	}
	return out
}

func readable(b []byte, whole bool) bool {
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			return !whole && len(b) < utf8.UTFMax
		}
		if !unicode.IsPrint(r) && r != '\n' && r != '\t' && r != '\r' {
			return false
		}
		b = b[n:]
	}
	return true
}
