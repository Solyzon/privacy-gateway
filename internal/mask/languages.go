package mask

import (
	"regexp"
	"strings"
)

// Les mêmes tournures qu'en français, en anglais, espagnol, portugais, allemand et italien. Une valeur n'est cachée que derrière un libellé, avec sa clé de contrôle ou un prénom connu.
const (
	foreignCivility = `(?:(?:Mrs?\.?|Ms\.?|Miss|Dr\.?|Do[ñn]a|Don|D\.|D[ñn]a\.|Sra?\.|Sr\.ª|Se[ñn]ora?|Senhora?|Herrn?|Frau|Sig\.(?:ra|na)?|Signora?)[ \x{a0}]+)?`
	foreignName     = `((?:\p{Lu}[\p{L}'’\-]+[ \x{a0}]+(?:(?:de|da|do|dos|das|di|del|della|la|von|van|der|zu)[ \x{a0}]+){0,2}){1,3}\p{Lu}[\p{L}'’\-]+)`
	foreignDate     = `(\d{1,2}[/.\-]\d{1,2}[/.\-]\d{4}|\d{4}-\d{2}-\d{2}|\d{1,2}[.º°]?[ \x{a0}](?:de[ \x{a0}])?\p{L}{3,10}\.?[ \x{a0}](?:del?[ \x{a0}])?\d{4}|\p{L}{3,9}[ \x{a0}]\d{1,2}(?:st|nd|rd|th)?,[ \x{a0}]\d{4})`
	foreignSecret   = `(?:contrase[ñn]a|clave (?:secreta|de acceso)|senha|palavra[ \-]passe|passwort|kennwort|parola d['’]ordine|parola chiave segreta|codice segreto)`
	foreignStreet   = `(?:Calle|C/|Avenida|Avda\.|Av\.|Paseo|Plaza|Ronda|Rua|Travessa|Largo|Praça|Alameda|Via|Viale|Corso|Piazza|Vicolo)`
	germanStreet    = `(?:\p{Lu}[\p{L}\-.]*[ ]){0,2}\p{Lu}?[\p{L}\-]*(?i:straße|strasse|str\.|weg|platz|allee|gasse|ring|damm|ufer)`
	partyWord       = `(?:employee|tenant|landlord|policy ?holder|beneficiary|account holder|insured|patient|empleado|trabajador|inquilin[oa]|arrendatari[oa]|arrendador|paciente|titular|asegurad[oa]|beneficiari[oa]|empregad[oa]|funcion[áa]ri[oa]|locat[áa]ri[oa]|locador|segurad[oa]|benefici[áa]ri[oa]|arbeitnehmer|mitarbeiter|mieter|vermieter|versicherter?|kontoinhaber|dipendente|lavoratore|lavoratrice|conduttore|locatore|paziente|titolare|assicurat[oa]|intestatari[oa])`
)

var (
	bornHints  = []string{"born on", "nacid", "nascid", "nato ", "nata ", "nato/a", "geboren"}
	partyHints = []string{"employee", "tenant", "landlord", "holder", "beneficiar", "insured", "patient", "empleado", "trabajador", "inquilin", "arrenda", "paciente", "titular", "asegurad", "empregad", "funcion", "locat", "locador", "segurad", "benefici", "arbeitnehmer", "mitarbeiter", "mieter", "versicherte", "kontoinhaber", "dipendente", "lavorat", "conduttore", "paziente", "titolare", "assicurat", "intestatari"}
	roadHints  = []string{"calle", "c/", "avenida", "avda.", "av.", "paseo", "plaza", "ronda", "rua ", "travessa", "largo", "praça", "alameda", "via ", "viale", "corso", "piazza", "vicolo"}
)

const bornOn = `(?i:born[ \x{a0}]on|nacid[oa](?:[ \x{a0}]en[ \x{a0}][^\n\d:;.]{2,40}?)?,?[ \x{a0}]el|nascid[oa](?:[ \x{a0}]em[ \x{a0}][^\n\d:;.]{2,40}?)?,?[ \x{a0}](?:em|a|no[ \x{a0}]dia)|nat(?:o|a|o/a)(?:[ \x{a0}]ad?[ \x{a0}][^\n\d:;.]{2,40}?)?,?[ \x{a0}]il|geboren[ \x{a0}]am)`

var languageRules = []rule{
	{kind: Secret, hints: []string{"contrase", "clave ", "senha", "palavra", "passwort", "kennwort", "parola", "codice segreto"}, re: regexp.MustCompile("(?i)(?:^|[^\\p{L}])" + foreignSecret + "(?: [\\p{L}'’]{1,20}){0,3}?[\"'`*]*[ \\t\\x{a0}]*(?::|=>|=|→|[ ](?:es|é|è|ist|lautet)[ ])[ \\t\\x{a0}]*[\"'`*«„“]*([^\\s\"'`<>«»„“]{5,63}[^\\s\"'`<>«»„“.,;:)\\]*])"), value: 1, valid: spokenValue},
	{kind: Birth, digits: 5, hints: bornHints, re: regexp.MustCompile(`(?:^|[^\p{L}])` + bornOn + `[ \x{a0}]` + foreignDate), value: 1, bounded: true, valid: livingBirth},
	{kind: Birth, digits: 5, hints: []string{"nacimiento", "nascimento", "nascita", "geburts", "birth", "dob"}, re: regexp.MustCompile("(?i:fecha[ _]de[ _]nacimiento|data[ _]de[ _]nascimento|data[ _]di[ _]nascita|geburts(?:datum|tag)|date[ _]of[ _]birth|birth[ _]?date|\\bdob)[\"'`*]*[ \\t\\x{a0}]*[:=|][\"'`*]*[ \\t\\x{a0}]*[\"'`]?" + foreignDate), value: 1, bounded: true, valid: livingBirth},
	{kind: Name, digits: 5, hints: bornHints, re: regexp.MustCompile(foreignCivility + foreignName + `,?[ \x{a0}](?:(?i:was|is|ist)[ \x{a0}])?` + bornOn + `[ \x{a0}]` + foreignDate), value: 1, allow: func(m []string) bool { return FullName(m[1]) && livingBirth(m[2]) }},
	{kind: Name, hints: []string{"undersigned", "abajo firmante", "abaixo assinad", "unterzeichn", "sottoscritt"}, re: regexp.MustCompile(`(?i:undersigned|abajo firmante|abaixo assinad[oa]|unterzeichne(?:te|r|nde)r?|sottoscritt(?:o|a|o/a)),?[ \x{a0}]+` + foreignCivility + foreignName), value: 1, valid: FullName},
	{kind: Name, hints: partyHints, re: regexp.MustCompile(`(?m)^[ \t>*|\-]*(?i:` + partyWord + `)(?:/?(?:in|a|e)|\((?:in|a|e|r)\))?(?:[ \x{a0}]\([^()\n]{1,30}\))?\**[ \x{a0}]?:\**[ \x{a0}]*` + foreignCivility + foreignName), value: 1, valid: FullName},
	{kind: Address, digits: 5, hints: roadHints, re: regexp.MustCompile(`(?:^|[^\p{L}])(` + foreignStreet + `[ ]?(?:(?:de|del|de la|da|do|dos|das|di|della|delle|dei|d['’])[ ]?)?\p{Lu}[^\n\d;|"<>(){}=\[\]:]{1,40}?,?[ ]+(?:n\.?[º°o]\.?[ ]?)?\d{1,4}[A-Za-z]?(?:,[ ][^\n,;|"<>]{1,20})?,?[ ]+(?:\d{5}|\d{4}-\d{3}|\d{5}-\d{3})[ ]+\p{Lu}[\p{L}'’\-]{2,}(?:[ ]\p{Lu}[\p{L}'’\-]+)?)`), value: 1, valid: townAddress},
	{kind: Address, digits: 6, hints: []string{"straße", "strasse", "str.", "weg", "platz", "allee", "gasse", "ring", "damm", "ufer"}, re: regexp.MustCompile(germanStreet + `[ ]\d{1,4}[ ]?[a-z]?,?[ \n]+(?:D-)?\d{5}[ ]\p{Lu}[\p{L}\-]{2,}(?:[ ](?:am|an der|im)[ ]\p{Lu}[\p{L}\-]+)?`), valid: townAddress},
	{kind: ID, digits: 7, hints: []string{"dni", "nie", "nif"}, re: regexp.MustCompile(`\b(?i:dni|nie|nif)(?:/(?i:nie|nif))?` + label + `(\d{8}[ \-]?[A-Z]|[XYZ][ \-]?\d{7}[ \-]?[A-Z]|[1235689]\d{2}[ ]?\d{3}[ ]?\d{3})`), value: 1, bounded: true, valid: iberianID},
	{kind: ID, digits: 11, re: regexp.MustCompile(`\d{3}\.\d{3}\.\d{3}-\d{2}`), bounded: true, valid: brazilianID},
	{kind: ID, digits: 11, hints: []string{"steuer", "idnr"}, re: regexp.MustCompile(`(?i:steuer-?[ ]?id(?:entifikationsnummer|entnummer)?|steuerliche identifikationsnummer|\bidnr\.?)(?:[ \-]?(?i:nr\.?|nummer))?` + label + `(\d{2}[ ]?\d{3}[ ]?\d{3}[ ]?\d{3})`), value: 1, bounded: true, valid: germanTaxID},
	{kind: ID, digits: 7, re: regexp.MustCompile(`[A-Z]{6}\d{2}[A-EHLMPR-T]\d{2}[A-Z]\d{3}[A-Z]`), bounded: true, valid: italianTaxCode},
	{kind: ID, digits: 2, hints: []string{"ausweis", "reisepass", "pasaporte", "passaport", "carta d'identit", "carta d’identit"}, re: regexp.MustCompile(`(?i:(?:personal)?ausweis(?:[ \-]?nummer|[ \-]?nr\.?)?|reisepass(?:[ \-]?nummer|[ \-]?nr\.?)?|pasaporte|passaport[eo]|carta d['’]identit[àa])` + label + `([A-Z]{1,3}\d{6,7}|[CFGHJK-NPRTV-Z0-9]{9}\d?|C[A-Z]\d{5}[A-Z]{2})`), value: 1, bounded: true, valid: hasDigit},
	{kind: ID, digits: 6, hints: []string{"national insurance", "nino"}, re: regexp.MustCompile(`(?i:national insurance|\bnino)` + label + `([A-CEGHJ-PR-TW-Z]{2}[ ]?\d{2}[ ]?\d{2}[ ]?\d{2}[ ]?[A-D])`), value: 1, bounded: true},
}

var countedThing = regexp.MustCompile(`(?i)\b(?:requests|tokens|st[üu]ck|entradas|billets|tickets|eur(?:os?)?|ingressos|biglietti|personen|views)\b|musterst|[ ]12345[ ]`)

// townAddress écarte un décompte qui ressemble à un code postal : « Via Docker 24, 30000 Requests », et l'adresse type des modèles allemands.
func townAddress(v string) bool { return !countedThing.MatchString(v) }

func digitsOf(v string) []int {
	var out []int
	for _, r := range digitsOnly(v) {
		out = append(out, int(r-'0'))
	}
	return out
}

func series(v string) bool {
	d := digitsOnly(v)
	return strings.HasPrefix("12345678901", d[:min(len(d), 8)]) || strings.Count(d, d[:1]) == len(d)
}

// iberianID contrôle la lettre d'un DNI ou d'un NIE espagnol, ou la clé d'un NIF portugais.
func iberianID(v string) bool {
	v = separators.Replace(v)
	if series(v) {
		return false
	}
	last := v[len(v)-1]
	if last >= '0' && last <= '9' {
		return len(v) == 9 && weighted(digitsOf(v)[:8], 9) == int(last-'0')
	}
	body := strings.NewReplacer("X", "0", "Y", "1", "Z", "2").Replace(v[:len(v)-1])
	n := 0
	for _, d := range digitsOf(body) {
		n = n*10 + d
	}
	return "TRWAGMYFPDXBNJZSQVHLCKE"[n%23] == last
}

// weighted est la clé modulo 11 des numéros portugais et brésiliens : poids décroissants jusqu'à 2, et 0 pour un reste de 0 ou 1.
func weighted(d []int, from int) int {
	sum := 0
	for i, x := range d {
		sum += x * (from - i)
	}
	if rest := sum % 11; rest > 1 {
		return 11 - rest
	}
	return 0
}

func brazilianID(v string) bool {
	d := digitsOf(v)
	return !series(v) && weighted(d[:9], 10) == d[9] && weighted(d[:10], 11) == d[10]
}

func germanTaxID(v string) bool {
	d := digitsOf(v)
	rest := 10
	for _, x := range d[:10] {
		sum := (x + rest) % 10
		if sum == 0 {
			sum = 10
		}
		rest = sum * 2 % 11
	}
	return !series(v) && d[0] != 0 && (11-rest)%10 == d[10]
}

var oddPlaces = [26]int{1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 2, 4, 18, 20, 11, 3, 6, 8, 12, 14, 16, 10, 22, 25, 24, 23}

func italianTaxCode(v string) bool {
	sum := 0
	for i := range 15 {
		n := int(v[i] - '0')
		if v[i] >= 'A' {
			n = int(v[i] - 'A')
		}
		if i%2 == 0 {
			n = oddPlaces[n]
		}
		sum += n
	}
	return !strings.HasPrefix(v, "RSSMRA") && byte('A'+sum%26) == v[15]
}
