package mask

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	gap       = `[ .\x{a0}\x{202f}]?`
	siren     = `\d{3}` + gap + `\d{3}` + gap + `\d{3}`
	siret     = siren + gap + `\d{5}`
	label     = `["'` + "`" + `]?(?:[ \t\x{a0}]*(?:n°|no\.?|num[ée]ro|number|code))?[ \t\x{a0}]*[:=|]?[ \t\x{a0}]*["'` + "`" + `]?`
	ribGap    = `[ \t\x{a0}|]{1,12}`
	birthDate = `(\d{1,2}[/.\-]\d{1,2}[/.\-]\d{4}|\d{4}-\d{2}-\d{2}|\d{1,2}(?:er)?[ \x{a0}]\p{L}{3,9}[ \x{a0}]\d{4})`
)

// Un numéro d'entreprise n'est reconnu que par sa clé de contrôle, et par son libellé quand sa seule forme ne suffit pas.
var identityRules = []rule{
	{kind: VAT, digits: 11, hints: []string{"fr"}, re: regexp.MustCompile(`FR` + gap + `\d{2}` + gap + siren), bounded: true, valid: frenchVAT},
	{kind: VAT, digits: 7, hints: []string{"tva", "vat"}, re: regexp.MustCompile(`(?i:tva|vat)(?i:[ _\-]?(?:intracommunautaire|intracom|number|id|num[ée]ro))?` + label + `([A-Z]{2}[ ]?[0-9A-Z]{0,2}\d{7,10}[0-9A-Z]{0,2})`), value: 1, bounded: true},
	{kind: Siret, digits: 14, re: regexp.MustCompile(`\d{3}[ \x{a0}\x{202f}]\d{3}[ \x{a0}\x{202f}]\d{3}[ \x{a0}\x{202f}]\d{5}`), bounded: true, valid: luhn},
	{kind: Siret, digits: 14, hints: []string{"siret"}, re: regexp.MustCompile(`(?i:siret)` + label + `(` + siret + `)`), value: 1, bounded: true, valid: luhn},
	{kind: Siren, digits: 9, hints: []string{"siren"}, re: regexp.MustCompile(`(?i:siren)` + label + `(` + siren + `)`), value: 1, bounded: true, valid: luhn},
	{kind: Siren, digits: 9, hints: []string{"rcs"}, re: regexp.MustCompile(`\bRCS(?:[ \x{a0}]+(?:de[ \x{a0}]+)?\p{Lu}[\p{L}\-]+){0,3}[ \x{a0}]+(?:(?:sous[ \x{a0}]le[ \x{a0}])?(?:numéro|n°)[ \x{a0}]*)?(?:[AB][ \x{a0}]+)?(` + siren + `)`), value: 1, bounded: true, valid: luhn},
	{kind: Siren, digits: 9, hints: []string{"rcs", "r.c.s"}, re: regexp.MustCompile(`(` + siren + `)[ \x{a0}]+(?:RCS|R\.C\.S\.)`), value: 1, bounded: true, valid: luhn},
	{kind: BIC, hints: []string{"bic"}, re: regexp.MustCompile(`\b(?i:bic(?:[ ]?/[ ]?swift)?)` + label + `([A-Z]{6}[A-Z0-9]{2}(?:[A-Z0-9]{3})?)`), value: 1, bounded: true},
	{kind: Birth, digits: 5, hints: []string{"né", "born"}, re: regexp.MustCompile(`(?:^|[^\p{L}])(?i:né|née|né\(e\)|né·e|born)(?:[ \x{a0}](?:à|au|aux|en|in|at)[ \x{a0}][^\n\d:;.]{2,40}?,?)?[ \x{a0}](?i:le|on)[ \x{a0}]` + birthDate), value: 1, bounded: true, valid: livingBirth},
	{kind: Birth, digits: 5, hints: []string{"naissance", "birth", "dob"}, re: regexp.MustCompile(`(?i:date[_ \-]?(?:de[_ \-]?)?naissance|birth[_ \-]?da(?:te|y)|date[_ \-]?of[_ \-]?birth|\bdob)["'` + "`" + `]?[ \t\x{a0}]*[:=|][ \t\x{a0}]*["'` + "`" + `]?` + birthDate), value: 1, bounded: true, valid: livingBirth},
	{kind: ID, digits: 7, hints: []string{"passeport", "passport"}, re: regexp.MustCompile(`(?i:passe?port)(?i:[ _\-]?(?:number|num[ée]ro))?` + label + `(\d{2}[A-Z]{2}\d{5}|[A-Z]\d{8}|\d{9})`), value: 1, bounded: true},
	{kind: ID, digits: 13, hints: []string{"fiscal", "spi"}, re: regexp.MustCompile(`(?i:(?:num[ée]ro|n°|identifiant)[ \x{a0}]fiscal(?:[ \x{a0}]de[ \x{a0}]référence)?|\bspi\b)(?:[ \x{a0}]?\()?` + label + `([0-3]\d(?:[ \x{a0}]?\d{2})(?:[ \x{a0}]?\d{3}){3})`), value: 1, bounded: true},
	{kind: ID, digits: 2, hints: []string{"identité", "cni", "identity card", "permis", "driving licen"}, re: regexp.MustCompile(`(?i:carte[ \x{a0}](?:nationale[ \x{a0}])?d['’]identité|\bcni\b|identity card|permis(?:[ \x{a0}]de[ \x{a0}]conduire)?|driving licen[cs]e)` + label + `(\d{12}|\d{2}[A-Z]{2}\d{5}|[A-Z0-9]{9})`), value: 1, bounded: true, valid: hasDigit},
	{kind: ID, digits: 3, hints: []string{"immatricul", "plaque", "véhicule", "license plate", "licence plate"}, re: regexp.MustCompile(`(?i:immatricul(?:ation|ée?)|plaque|véhicule|licen[cs]e plate)[^\n]{0,20}?\b([A-HJ-NP-TV-Z]{2}[ \-]\d{3}[ \-][A-HJ-NP-TV-Z]{2})`), value: 1, bounded: true},
	{kind: ID, digits: 9, hints: []string{"ine"}, re: regexp.MustCompile(`\b(?i:ine)(?i:[ _\-]?number)?` + label + `(\d{9}[A-Z]{2}|\d{10}[A-Z])`), value: 1, bounded: true},
	{kind: ID, digits: 11, hints: []string{"rpps"}, re: regexp.MustCompile(`\b(?i:rpps)` + label + `(\d{11})`), value: 1, bounded: true, valid: luhn},
	{kind: ID, digits: 20, re: regexp.MustCompile(`\d{5}` + ribGap + `\d{5}` + ribGap + `[0-9A-Z]{11}` + ribGap + `\d{2}`), bounded: true, valid: validRIB},
	{kind: ID, digits: 10, hints: []string{"compte", "account"}, re: regexp.MustCompile(`(?i:(?:num[ée]ro|n°)(?:[ \x{a0}]de)?[ \x{a0}]compte|account[ _\-]?(?:number|no\.?))` + label + `(\d{10,12}|\d{3}[ ]\d{10})`), value: 1, bounded: true},
	{kind: ID, digits: 6, hints: []string{"allocataire"}, re: regexp.MustCompile(`(?i:allocataire)` + label + `(\d{6,7}(?:[ ]?[A-Z])?)`), value: 1, bounded: true},
	{kind: ID, digits: 8, hints: []string{"séjour", "étranger", "residence permit"}, re: regexp.MustCompile(`(?i:(?:titre|carte)[ \x{a0}]de[ \x{a0}]séjour|n°[ \x{a0}]étranger|residence permit)` + label + `(\d{10}|[A-Z]{2}\d{7}|\d{9}|[A-Z0-9]{2}\d{7,8})`), value: 1, bounded: true},
	{kind: ID, digits: 11, hints: []string{"avis"}, re: regexp.MustCompile(`(?i:r[ée]f[ée]rence[ \x{a0}](?:de[ \x{a0}](?:l['’])?)?avis(?:[ \x{a0}]d['’]imp[ôo]t)?)` + label + `(\d{2}[ ]?\d{2}[ ]?[A-Z0-9]{7}(?:[ ]?\d{2})?)`), value: 1, bounded: true},
	{kind: ID, digits: 15, hints: []string{"imei"}, re: regexp.MustCompile(`\b(?i:imei)(?:[ ]?[12])?` + label + `(\d{15}|\d{2}[ \-]\d{6}[ \-]\d{6}[ \-]\d)`), value: 1, bounded: true, valid: luhn},
	{kind: NIR, digits: 9, hints: []string{"ssn", "social security"}, re: regexp.MustCompile(`(?i:\bssn|social security(?:[ ](?:number|no\.?))?)` + label + `(\d{3}-\d{2}-\d{4})`), value: 1, bounded: true},
	{kind: NIR, digits: 13, hints: []string{"sociale", "nir"}, re: regexp.MustCompile(`(?i:s[ée]curit[ée][ \x{a0}]sociale|\bnir)` + label + `([12]` + nirGap + `\d{2}` + nirGap + `(?:0[1-9]|1[0-2]|[2-9]\d)` + nirGap + `(?:\d{2}|2[AB])` + nirGap + `\d{3}` + nirGap + `\d{3})`), value: 1, bounded: true},
	{kind: Secret, hints: []string{"phrase", "mnemonic"}, re: regexp.MustCompile(`(?i:(?:seed|recovery|secret recovery)[ _\-]phrase|phrase[ \x{a0}]de[ \x{a0}](?:récupération|restauration)|mnemonic)["'` + "`" + `]?[ \t]*[:=][ \t]*["'` + "`" + `]?((?:[a-z]{3,8}[ ]){11,23}[a-z]{3,8})\b`), value: 1},
	{kind: Secret, digits: 3, hints: []string{"digicode", "code "}, re: regexp.MustCompile(`(?i:digicode|code[ \x{a0}](?:de[ \x{a0}]la[ \x{a0}]|du[ \x{a0}]|d['’])?(?:porte|portail|immeuble|entrée|alarme))[ \x{a0}]*[:=][ \x{a0}]*((?:[A-F]?\d){3,8}[A-F]?)`), value: 1, bounded: true},
	{kind: ID, hints: []string{"<<"}, re: regexp.MustCompile(`\b[PIACV][A-Z<][A-Z]{3}[A-Z0-9<]{5,39}<<[A-Z0-9<]*(?:\s+[A-Z0-9<]{9}\d[A-Z<]{3}\d{7}[MFX<]\d{7}[A-Z0-9<]{2,16})?`)},
}

func frenchVAT(v string) bool {
	d := digitsOnly(v)
	key, _ := strconv.Atoi(d[:2])
	number, _ := strconv.Atoi(d[2:])
	return luhn(d[2:]) && key == (12+3*(number%97))%97
}

// validRIB contrôle la clé d'un relevé d'identité bancaire : banque, guichet, compte, clé.
func validRIB(v string) bool {
	raw := strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'I':
			return '1' + r - 'A'
		case r >= 'J' && r <= 'R':
			return '1' + r - 'J'
		case r >= 'S' && r <= 'Z':
			return '2' + r - 'S'
		}
		return -1
	}, v)
	if len(raw) != 23 || strings.Trim(raw, "0") == "" {
		return false
	}
	rest := 0
	for _, r := range raw {
		rest = (rest*10 + int(r-'0')) % 97
	}
	return rest == 0
}

const oldestBirth = 1910

var fourDigits = regexp.MustCompile(`\d{4}`)

// livingBirth laisse lisibles les dates d'état civil ancien : un arbre généalogique ne se lit plus sans elles.
func livingBirth(v string) bool {
	year, err := strconv.Atoi(fourDigits.FindString(v))
	return err == nil && year >= oldestBirth
}
