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
	{kind: Birth, digits: 5, hints: []string{"né le", "née le", "né(e) le", "born on"}, re: regexp.MustCompile(`(?i:né|née|né\(e\)|born)[ \x{a0}](?i:le|on)[ \x{a0}]` + birthDate), value: 1, bounded: true},
	{kind: Birth, digits: 5, hints: []string{"naissance", "birth", "dob"}, re: regexp.MustCompile(`(?i:date[_ \-]?(?:de[_ \-]?)?naissance|birth[_ \-]?da(?:te|y)|date[_ \-]?of[_ \-]?birth|\bdob)["'` + "`" + `]?[ \t\x{a0}]*[:=|][ \t\x{a0}]*["'` + "`" + `]?` + birthDate), value: 1, bounded: true},
	{kind: ID, digits: 7, hints: []string{"passeport", "passport"}, re: regexp.MustCompile(`(?i:passe?port)(?i:[ _\-]?(?:number|num[ée]ro))?` + label + `(\d{2}[A-Z]{2}\d{5}|[A-Z]\d{8}|\d{9})`), value: 1, bounded: true},
}

func frenchVAT(v string) bool {
	d := digitsOnly(v)
	key, _ := strconv.Atoi(d[:2])
	number, _ := strconv.Atoi(d[2:])
	return luhn(d[2:]) && key == (12+3*(number%97))%97
}
