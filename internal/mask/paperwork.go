package mask

import "regexp"

const (
	paperCivility = `(?:(?:M\.|Mme|Mlle|Me|Dr|[Mm]onsieur|[Mm]adame|[Mm]ademoiselle|[Mm]a[îi]tre)[ \x{a0}]+)?`
	paperName     = `((?:\p{Lu}[\p{L}'’\-]+[ \x{a0}]+(?:(?:de|du|des|la|le|van|von|el|ben)[ \x{a0}]+){0,2}){1,3}\p{Lu}[\p{L}'’\-]+)`
	paperStreet   = `(?i:rue|avenue|av\.|boulevard|bd|chemin|all[ée]e|impasse|place|route|quai|cours|square|passage|r[ée]sidence|lotissement|faubourg)`
)

// paperworkRules reconnaît une personne à la tournure d'un papier administratif : contrat, bulletin de paie, attestation, courrier. Le prénom doit être connu (FullName).
var paperworkRules = []rule{
	{kind: Name, digits: 5, hints: []string{"né"}, re: regexp.MustCompile(paperCivility + paperName + `,?[ \x{a0}](?i:né|née|né\(e\)|né·e)[ \x{a0}]le[ \x{a0}]` + birthDate), value: 1, allow: func(m []string) bool { return FullName(m[1]) && livingBirth(m[2]) }},

	{kind: Name, hints: []string{"soussigné"}, re: regexp.MustCompile(`(?i:soussigné(?:e|\(e\)|·e)?),?[ \x{a0}]+` + paperCivility + paperName), value: 1, valid: FullName},
	{kind: Name, hints: []string{"salarié", "employé", "locataire", "bailleur", "assuré", "patient", "allocataire", "bénéficiaire", "titulaire"}, re: regexp.MustCompile(`(?m)^[ \t>*|\-]*(?i:salarié|employé|locataire|bailleur|assuré|patient|allocataire|bénéficiaire|titulaire[^:\n]{0,40})(?:e|\(e\)|·e)?\**[ \x{a0}]?:\**[ \x{a0}]*` + paperCivility + paperName), value: 1, valid: FullName},
	{kind: Name, digits: 5, hints: streetHints, re: regexp.MustCompile(`(?m)^[ \t]*` + paperCivility + paperName + `[ \t]*\r?\n[ \t]*\d{1,4}(?:[ ]?(?:bis|ter))?,?[ ]+` + paperStreet + `[ ][^\n]{2,80}\n?[^\n]{0,20}\b\d{5}[ ]+\p{Lu}`), value: 1, valid: FullName},
}
