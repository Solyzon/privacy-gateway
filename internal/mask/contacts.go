package mask

import (
	"regexp"
	"strings"
)

// Une personne se reconnaît aussi dans ce qu'écrivent les messageries, les carnets d'adresses et les exports en balises.
var (
	mailHeader  = regexp.MustCompile(`(?m)^[> \t*]*(?:From|To|Cc|Bcc|Reply-To|De|À|Cci|Expéditeur|Destinataires?|Répondre à)[*]*[ \x{a0}]?:[^\n]*@[^\n]*$`)
	mailbox     = regexp.MustCompile(`(?:^|[,;:])[ \t*]*["']?([^"'<>,;:@\n*]{3,60}?)["']?[ \t]*(?:<|\[mailto:|\()([^<>()\[\]\s@]+)@[^<>()\[\]\s]+`)
	cardName    = regexp.MustCompile(`(?m)^(?:FN|N|NICKNAME)(?:;[^:\n]*)?:([^\r\n]{2,80})`)
	guestName   = regexp.MustCompile(`(?:ORGANIZER|ATTENDEE)(?:;[^:;\n]*)*?;CN="?([^";:\r\n]{3,60})`)
	tagField    = regexp.MustCompile(`<(?:[A-Za-z][\w\-]{0,20}:)?([A-Za-z_][\w\-]{1,40})(?:\s[^<>]{0,200})?>([^<>\n]{2,120})</`)
	tagContact  = regexp.MustCompile(`(?i)<(?:[a-z][\w\-]{0,20}:)?[\w\-]{0,20}(?:mail|phone|t[ée]l|mobile|iban)[\w\-]{0,20}[\s>]`)
	htmlRow     = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
	htmlCell    = regexp.MustCompile(`(?is)<t[hd]\b[^>]*>(.*?)</t[hd]>`)
	accountLine = regexp.MustCompile(`(?i:titulaire(?:[ \x{a0}]du[ \x{a0}]compte)?|account holder|nom du bénéficiaire)[ \t\x{a0}]*:[ \t\x{a0}]*((?:\p{Lu}[\p{L}'’\-.]*[ ]){1,4}\p{Lu}[\p{L}'’\-]+)`)
	civility    = regexp.MustCompile(`^(?i:m\.|mr\.?|mme|mlle|monsieur|madame|mademoiselle|mrs\.?|ms\.?|dr\.?|m)[ \x{a0}]+(?:(?i:ou)[ \x{a0}]+(?i:mme|madame)[ \x{a0}]+)?`)
)

// severalPeople sépare les personnes d'une même case : « Hugo Marchand et Inès Roy ».
var severalPeople = regexp.MustCompile(`[ \x{a0}]+(?i:et|and|&|ou)[ \x{a0}]+|[ \x{a0}]*[,/+][ \x{a0}]*`)

const recordReach = 3000

// namedAfter dit que le début d'une adresse e-mail reprend le nom affiché : « Jean Dupont » pour jdupont, jamais « Google Cloud » pour no-reply.
func namedAfter(name, mailbox string) bool {
	local := sameForm(Email, mailbox)
	for _, w := range strings.Fields(sameForm(Name, name)) {
		if len(w) >= 3 && strings.Contains(local, w) {
			return true
		}
	}
	return false
}

func person(v string) bool { return strings.Contains(v, " ") && personalValue(Name, v, true) }

func contactFindings(text, lower string) []Finding {
	var out []Finding
	add := func(kind Kind, start, end int) {
		s := trimmed(text, span{start, end})
		if kind == Name {
			s.start += len(civility.FindString(text[s.start:s.end]))
		}
		out = append(out, Finding{Start: s.start, End: s.end, Kind: kind, Value: text[s.start:s.end]})
	}
	if strings.Contains(text, "@") {
		for _, l := range mailHeader.FindAllStringIndex(text, -1) {
			for _, m := range mailbox.FindAllStringSubmatchIndex(text[l[0]:l[1]], -1) {
				if v := text[l[0]+m[2] : l[0]+m[3]]; person(strings.TrimSpace(v)) && namedAfter(v, text[l[0]+m[4]:l[0]+m[5]]) {
					add(Name, l[0]+m[2], l[0]+m[3])
				}
			}
		}
		if strings.Contains(text, ";CN=") {
			for _, m := range guestName.FindAllStringSubmatchIndex(text, -1) {
				if person(text[m[2]:m[3]]) {
					add(Name, m[2], m[3])
				}
			}
		}
	}
	if strings.Contains(text, "BEGIN:VCARD") {
		for _, m := range cardName.FindAllStringSubmatchIndex(text, -1) {
			if v := strings.Trim(text[m[2]:m[3]], "; "); personalValue(Name, strings.Join(strings.FieldsFunc(v, func(r rune) bool { return r == ';' }), " "), true) {
				end := m[2] + strings.Index(text[m[2]:m[3]], v) + len(v)
				add(Name, end-len(v), end)
			}
		}
	}
	if strings.Contains(text, "</") {
		out = append(out, tagFindings(text)...)
	}
	if strings.Contains(lower, "titulaire") || strings.Contains(lower, "account holder") || strings.Contains(lower, "nom du b") {
		for _, m := range accountLine.FindAllStringSubmatchIndex(text, -1) {
			v := text[m[2]:m[3]]
			if person(v[len(civility.FindString(v)):]) {
				add(Name, m[2], m[3])
			}
		}
	}
	return out
}

// tagFindings lit les champs entre balises (XML de virement, d'export, de facture) et les tableaux HTML, seulement près d'un contact.
func tagFindings(text string) []Finding {
	var out []Finding
	if tagContact.MatchString(text) {
		for _, m := range tagField.FindAllStringSubmatchIndex(text, -1) {
			key, v := text[m[2]:m[3]], trimmed(text, span{m[4], m[5]})
			kind := columnKind(key, true)
			if kind == "" && key == "Nm" {
				kind = Name
			}
			value := text[v.start:v.end]
			if kind == "" || !personalValue(kind, value, true) {
				continue
			}
			if kind == Name {
				if !nameColumn.MatchString(columnKey(key)) && !strings.Contains(value, " ") {
					continue
				}
				if !tagContact.MatchString(text[max(0, m[0]-recordReach):min(len(text), m[1]+recordReach)]) {
					continue
				}
			}
			out = append(out, Finding{Start: v.start, End: v.end, Kind: kind, Value: value})
		}
	}
	if !strings.Contains(text, "<td") && !strings.Contains(text, "<TD") {
		return out
	}
	var ks []Kind
	for _, r := range htmlRow.FindAllStringSubmatchIndex(text, -1) {
		var cells []span
		for _, c := range htmlCell.FindAllStringSubmatchIndex(text[r[2]:r[3]], -1) {
			cells = append(cells, trimmed(text, span{r[2] + c[2], r[2] + c[3]}))
		}
		if found, any := kinds(texts(text, cells)); any {
			ks = found
			continue
		}
		if len(cells) == len(ks) {
			out = append(out, cellFindings(text, cells, ks)...)
		}
	}
	return out
}
