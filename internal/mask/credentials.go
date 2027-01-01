package mask

import (
	"encoding/base64"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	credentialWord = `(?:password|passwd|passphrase|secret|token|api[_\-]?key|private[_\-]?key|access[_\-]?key)`
	envWord        = `(?:PASSWORD|PASSWD|[A-Z0-9]_PWD|SECRET|TOKEN|(?:API|SECRET|PRIVATE|ACCESS|CONSUMER|APP|SIGNING|ENCRYPTION|MASTER|LICENSE|CLIENT|SERVICE|AUTH)_?KEY)`
	literal        = "[\"']?([^\\s\"'`$<{(\\[%&|;,#\\\\][^\\s\"'`&|;,)\\\\]{5,})"
)

// misspelled sont les fautes courantes sur ces mots : le libellé y vaut encore, mais la valeur doit alors ressembler à un secret.
const misspelled = `(?:pas+w[or]?r?d|pas+wrod|pas+wor?t|pas+ord|pa?s+word|pas+wd|mot[ _\-]?de[ _\-]?pas+e?|mot[ _\-]pas+e|sec+rett?|sercet|secert|sectet|tokken|tokn|toekn|tokenn|api[_\-]?(?:kye|kay|kee|cle|clé))`

var misspelledHints = []string{"pasw", "passw", "psword", "pssword", "passord", "pasord", "mot", "secret", "seccret", "sercet", "secert", "sectet", "tokken", "tokn", "toekn", "tokenn", "api"}

var credentialHints = []string{"password", "passwd", "passphrase", "secret", "token", "key", "_pwd"}

var credentialRules = []rule{
	{kind: Secret, hints: []string{"aiza"}, re: regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}`)},
	{kind: Secret, hints: []string{"npm_"}, re: regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}`)},
	{kind: Secret, hints: []string{"sg."}, re: regexp.MustCompile(`\bSG\.[A-Za-z0-9_\-]{16,}\.[A-Za-z0-9_\-]{16,}`)},
	{kind: Secret, hints: []string{"hf_"}, re: regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}`)},
	{kind: Secret, hints: []string{"gl"}, re: regexp.MustCompile(`\bgl(?:rt|rtr|dt|ptt|cbt|soat|ft|imt|agent|oas|ffct)-[A-Za-z0-9_\-]{20,}(?:\.[0-9a-z]{2}\.[0-9a-z]{9})?`)},
	{kind: Secret, hints: []string{"hooks.slack.com/"}, re: regexp.MustCompile(`hooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9/]{20,})`), value: 1},
	{kind: Secret, hints: []string{"bearer"}, re: regexp.MustCompile(`(?i)\bbearer[ \t]+([A-Za-z0-9_\-.~+/]{16,}=*)`), value: 1, valid: hasDigit},
	{kind: Secret, hints: []string{"basic"}, re: regexp.MustCompile(`(?i)\bbasic[ \t]+([A-Za-z0-9+/]{8,}={0,2})`), value: 1, valid: basicPair},
	{kind: Secret, hints: []string{"curl"}, re: regexp.MustCompile(`\bcurl\b(?:[^\n]|\\\n)*?[ \t](?:-u|--user)[ =]*["']?[^\s:"'$]+:([^\s"'$<{][^\s"']{3,})`), value: 1, valid: writtenValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile("(?i)(?:^|[\\s\"'`=])--?([a-z0-9_\\-]*" + credentialWord + ")=" + literal), value: 2, name: 1, valid: literalValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile("(?i)(?:^|[\\s\"'`])--?([a-z0-9_\\-]*" + credentialWord + ")[ \t]+[\"']?([^\\s\"'`$<{(\\[%&|;,#=\\\\][^\\s\"'`&|;,)=\\\\]{5,})"), value: 2, name: 1, valid: randomValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile("(?:^|[\\s;&|(\"'`])([A-Z0-9_]*" + envWord + ")=" + literal), value: 2, name: 1, valid: literalValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile(`(?im)^[ \t]*([a-z0-9_.\-]*` + credentialWord + `)=["']?([^\s"'#$<{(\[%][^\s"'#]{5,})["']?[ \t]*$`), value: 2, name: 1, valid: literalValue},
	{kind: Secret, hints: credentialHints, re: regexp.MustCompile("(?i)(?:^|[\\s;&?\"'`=,(:/\\-])([a-z0-9_\\-]*" + credentialWord + ")=" + literal), value: 2, name: 1, valid: randomValue},
}

var (
	constantName   = regexp.MustCompile(`^[A-Z]+(?:_[A-Z0-9]+)*$|^[A-Z]+\d{1,2}[A-Z]*(?:_[A-Z]+\d{0,2})+$`)
	memberPath     = regexp.MustCompile(`^[A-Za-z_]\w*(?:\.[A-Za-z_]\w*)+$`)
	codeExpression = regexp.MustCompile(`^[A-Za-z_][\w.]*[(\[]`)
	filePath       = regexp.MustCompile(`^(?:~|\.{1,2})?/[\w.\-]+/`)
	identifier     = regexp.MustCompile(`^[A-Za-z]+\d?(?:_[A-Za-z]*\d{0,2})*$`)
)

func hasDigit(v string) bool { return strings.ContainsFunc(v, unicode.IsDigit) }

func literalValue(v string) bool {
	if fieldName.MatchString(v) {
		return false
	}
	v = strings.TrimRight(v, ",;)")
	if v == "undefined" || !writtenValue(v) || strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		return false
	}
	return !slices.ContainsFunc([]*regexp.Regexp{constantName, memberPath, codeExpression, filePath}, func(re *regexp.Regexp) bool { return re.MatchString(v) })
}

func randomValue(v string) bool {
	return len(v) >= 8 && hasDigit(v) && literalValue(v) && !identifier.MatchString(v)
}

func basicPair(v string) bool {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil {
		return false
	}
	user, password, found := strings.Cut(string(raw), ":")
	printable := func(s string) bool {
		return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r == unicode.ReplacementChar || !unicode.IsPrint(r) })
	}
	return found && printable(user) && printable(password)
}
