package mask

import (
	"regexp"
	"strconv"
)

const (
	gap       = `[ .\x{a0}\x{202f}]?`
	siren     = `\d{3}` + gap + `\d{3}` + gap + `\d{3}`
	siret     = siren + gap + `\d{5}`
	label     = `["'` + "`" + `]?(?:[ \t\x{a0}]*(?:n°|no\.?|num[ée]ro|number|code))?[ \t\x{a0}]*[:=|]?[ \t\x{a0}]*["'` + "`" + `]?`
	birthDate = `(\d{1,2}[/.\-]\d{1,2}[/.\-]\d{4}|\d{4}-\d{2}-\d{2}|\d{1,2}(?:er)?[ \x{a0}]\p{L}{3,9}[ \x{a0}]\d{4})`
)

// Un numéro d'entreprise n'est reconnu que par sa clé de contrôle, et par son libellé quand sa seule forme ne suffit pas.
var identityRules = []rule{
	{kind: VAT, digits: 11, hints: []string{"fr"}, re: regexp.MustCompile(`FR` + gap + `\d{2}` + gap + siren), bounded: true, valid: frenchVAT},
	{kind: VAT, digits: 7, hints: []string{"tva", "vat"}, re: regexp.MustCompile(`(?i:tva|vat)(?i:[ _\-]?(?:intracommunautaire|intracom|number|id|num[ée]ro))?` + label + `([A-Z]{2}[ ]?[0-9A-Z]{0,2}\d{7,10}[0-9A-Z]{0,2})`), value: 1, bounded: true},
	{kind: Siret, digits: 14, re: regexp.MustCompile(`\d{3}[ \x{a0}\x{202f}]\d{3}[ \x{a0}\x{202f}]\d{3}[ \x{a0}\x{202f}]\d{5}`), bounded: true, valid: luhn},
	{kind: Siret, digits: 14, hints: []string{"siret"}, re: regexp.MustCompile(`(?i:siret)` + label + `(` + siret + `)`), value: 1, bounded: true, valid: luhn},
	{kind: Siren, digits: 9, hints: []string{"siren"}, re: regexp.MustCompile(`(?i:siren)` + label + `(` + siren + `)`), value: 1, bounded: true, valid: luhn},
	{kind: Siren, digits: 9, hints: []string{"rcs"}, re: regexp.MustCompile(`\bRCS(?:[ \x{a0}]+(?:de[ \x{a0}]+)?\p{Lu}[\p{L}\-]+){0,3}[ \x{a0}]+(?:[AB][ \x{a0}]+)?(` + siren + `)`), value: 1, bounded: true, valid: luhn},
	{kind: Siren, digits: 9, hints: []string{"rcs", "r.c.s"}, re: regexp.MustCompile(`(` + siren + `)[ \x{a0}]+(?:RCS|R\.C\.S\.)`), value: 1, bounded: true, valid: luhn},
	{kind: BIC, hints: []string{"bic"}, re: regexp.MustCompile(`\b(?i:bic(?:[ ]?/[ ]?swift)?)` + label + `([A-Z]{6}[A-Z0-9]{2}(?:[A-Z0-9]{3})?)`), value: 1, bounded: true},
	{kind: Birth, digits: 5, hints: []string{"né", "born"}, re: regexp.MustCompile(`(?:^|[^\p{L}])(?i:né|née|né\(e\)|né·e|born)(?:[ \x{a0}](?:à|au|aux|en|in|at)[ \x{a0}][^\n\d:;.]{2,40}?,?)?[ \x{a0}](?i:le|on)[ \x{a0}]` + birthDate), value: 1, bounded: true, valid: livingBirth},
	{kind: Birth, digits: 5, hints: []string{"naissance", "birth", "dob"}, re: regexp.MustCompile(`(?i:date[_ \-]?(?:de[_ \-]?)?naissance|birth[_ \-]?da(?:te|y)|date[_ \-]?of[_ \-]?birth|\bdob)["'` + "`" + `]?[ \t\x{a0}]*[:=|][ \t\x{a0}]*["'` + "`" + `]?` + birthDate), value: 1, bounded: true, valid: livingBirth},
	{kind: ID, digits: 7, hints: []string{"passeport", "passport"}, re: regexp.MustCompile(`(?i:passe?port)(?i:[ _\-]?(?:number|num[ée]ro))?` + label + `(\d{2}[A-Z]{2}\d{5}|[A-Z]\d{8}|\d{9})`), value: 1, bounded: true},
	{kind: ID, digits: 13, hints: []string{"fiscal", "spi"}, re: regexp.MustCompile(`(?i:(?:num[ée]ro|n°|identifiant)[ \x{a0}]fiscal|\bspi\b)` + label + `([0-3]\d(?:[ \x{a0}]?\d{2})(?:[ \x{a0}]?\d{3}){3})`), value: 1, bounded: true},
	{kind: ID, digits: 2, hints: []string{"identité", "cni", "identity card", "permis", "driving licen"}, re: regexp.MustCompile(`(?i:carte[ \x{a0}](?:nationale[ \x{a0}])?d['’]identité|\bcni\b|identity card|permis(?:[ \x{a0}]de[ \x{a0}]conduire)?|driving licen[cs]e)` + label + `(\d{12}|\d{2}[A-Z]{2}\d{5}|[A-Z0-9]{9})`), value: 1, bounded: true, valid: hasDigit},
	{kind: ID, digits: 3, hints: []string{"immatricul", "plaque", "license plate", "licence plate"}, re: regexp.MustCompile(`(?i:immatricul(?:ation|ée?)|plaque|licen[cs]e plate)[^\n]{0,20}?\b([A-HJ-NP-TV-Z]{2}[ \-]\d{3}[ \-][A-HJ-NP-TV-Z]{2})`), value: 1, bounded: true},
	{kind: ID, hints: []string{"<<"}, re: regexp.MustCompile(`\b[PIACV][A-Z<][A-Z]{3}[A-Z0-9<]{5,39}<<[A-Z0-9<]*(?:\s+[A-Z0-9<]{9}\d[A-Z<]{3}\d{7}[MFX<]\d{7}[A-Z0-9<]{2,16})?`)},
}

func frenchVAT(v string) bool {
	d := digitsOnly(v)
	key, _ := strconv.Atoi(d[:2])
	number, _ := strconv.Atoi(d[2:])
	return luhn(d[2:]) && key == (12+3*(number%97))%97
}

const oldestBirth = 1910

var fourDigits = regexp.MustCompile(`\d{4}`)

// livingBirth laisse lisibles les dates d'état civil ancien : un arbre généalogique ne se lit plus sans elles.
func livingBirth(v string) bool {
	year, err := strconv.Atoi(fourDigits.FindString(v))
	return err == nil && year >= oldestBirth
}
