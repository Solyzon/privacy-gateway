package mask

import (
	"strings"
	"testing"
)

func TestRecordsWithLongOrAlignedTitles(t *testing.T) {
	mail := "maelle.lefort" + "@orange.fr"
	hidden := []string{"Lefort", "Maëlle", mail}
	for name, text := range map[string]string{
		"psql expanded, ticket export": "-[ RECORD 1 ]---\nRéférence commande   | 81234567\nNom participant      | Lefort\nPrénom participant   | Maëlle\nDate de la commande  | 05/11/2026\nEmail payeur         | " + mail + "\nTarif                | Prévente\n",
		"english titles":               "First name: Maëlle\nLast name: Lefort\nE-mail: " + mail + "\nTarif: Prévente\n",
		"mysql vertical":               "*** 1. row ***\n        id: 7\n first_name: Maëlle\n  last_name: Lefort\n      email: " + mail + "\n      tarif: Prévente\n",
		"sqlite line":                  "    nom = Lefort\n prenom = Maëlle\n  email = " + mail + "\n  tarif = Prévente\n",
	} {
		assertMasked(t, name, text, hidden, []string{"Prévente"})
	}
}

func TestPeopleInMailsAddressBooksAndMarkup(t *testing.T) {
	assertMasked(t, "mail header", "From: \"Maëlle Lefort\" <maelle.lefort"+"@orange.fr>\nTo: Hugo Marchand <h.marchand"+"@free.fr>, Google Cloud <no-reply"+"@google.com>\nSubject: Billets\n",
		[]string{"Maëlle", "Lefort", "Hugo", "Marchand"}, []string{"Google Cloud", "Subject: Billets"})
	assertMasked(t, "vcard", "BEGIN:VCARD\nFN:Maëlle Lefort\nN:Lefort;Maëlle;;;\nORG:Herse\nEND:VCARD\n", []string{"Maëlle", "Lefort"}, []string{"ORG:Herse"})
	assertMasked(t, "calendar", "ATTENDEE;ROLE=REQ-PARTICIPANT;CN=Maëlle Lefort:mailto:m.lefort"+"@orange.fr\n", []string{"Maëlle Lefort"}, nil)
	assertMasked(t, "bank transfer", "<Cdtr><Nm>Maëlle Lefort</Nm></Cdtr><CdtrAcct><Id><IBAN>x</IBAN></Id></CdtrAcct>", []string{"Maëlle Lefort"}, nil)
	assertMasked(t, "html table", "<table><tr><th>Nom</th><th>Prénom</th><th>E-mail</th><th>Tarif</th></tr><tr><td>Lefort</td><td>Maëlle</td><td>m.lefort"+"@orange.fr</td><td>Prévente</td></tr></table>", []string{"Lefort", "Maëlle"}, []string{"Prévente"})
	assertMasked(t, "account holder", "Titulaire du compte : Mme Maëlle LEFORT\n", []string{"Maëlle", "LEFORT"}, []string{"Mme "})
}

func TestMarkupAndMailsWithoutAPersonStayReadable(t *testing.T) {
	for _, text := range []string{
		"<name>Grafana Dashboard</name><version>2</version>",
		"<label>Nom</label><input name=\"email\"><p>Nom de la page</p>",
		"<table><tr><th>Nom</th><th>Version</th></tr><tr><td>Herse</td><td>2</td></tr></table>",
		"Author: Hugo Marchand <x>\nFrom: main\nTo: prod\n",
		"From: Google Cloud <no-reply" + "@test.com>\n",
		"const name = \"Maëlle Lefort\"\nconst version = 2\n",
		"Titulaire : voir le contrat\n",
	} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", got)
		}
	}
}

func TestNumbersOfPersonalDocuments(t *testing.T) {
	for name, c := range map[string][2]string{
		"student":         {"N° INE : ", "123456789" + "HK"},
		"bank account":    {"Numéro de compte : ", "000203" + "04512"},
		"bank details":    {"Banque Guichet Compte Clé\n", "30004 00823 " + "00010048721 10"},
		"family benefits": {"N° allocataire : ", "4821" + "937 K"},
		"residence":       {"Titre de séjour n° ", "99034" + "71826"},
		"tax notice":      {"Référence de l'avis : ", "24 75 " + "A12345678"},
		"device":          {"IMEI : ", "49015420" + "3237518"},
		"us social":       {"SSN: ", "518-24" + "-7391"},
		"recovery phrase": {"Seed phrase: ", "ladder crisp ocean velvet tunnel " + "maple orbit candle river stone amber falcon"},
		"door":            {"Digicode : ", "48" + "B12"},
	} {
		assertMasked(t, name, c[0]+c[1]+"\n", []string{c[1]}, []string{c[0]})
	}
	for _, text := range []string{"Facture n° 2026-004812", "Commande 402-1234567-7654321", "Contrat n° SZ-2026-ABC", "article L. 121-20-4", "compte 411000", "code de la route 2026", "client 10482213", "Total 12 345 678 901 23", "machine 490154203237518"} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", got)
		}
	}
}

func TestPeopleInAListOfContacts(t *testing.T) {
	assertMasked(t, "contact and mail only", "page,contact,email\n1,Bastien LEFORT,b.lefort"+"@free.fr\n1,Herse Solyzon SAS,direction"+"@herse-solyzon.fr\n2,Service achats,achats"+"@free.fr\n", []string{"Bastien", "LEFORT"}, []string{"page,contact,email", "Herse Solyzon SAS", "Service achats"})
	assertMasked(t, "two people, and a name without capitals", "contact,email\nBastien LEFORT et Inès MARCHAND,b.lefort"+"@free.fr\nhugo marchand,hmarchand"+"@free.fr\nvoir standard,accueil"+"@free.fr\n", []string{"Bastien", "LEFORT", "Inès", "MARCHAND", "hugo", "marchand,"}, []string{" et ", "voir standard"})
	for _, text := range []string{"contact,email\nbuild,ok\n", "| contact | mail |\n| --- | --- |\n| Nous Contacter | oui |\n", "{\"contact\": \"Contact Us\", \"email\": \"Email Address\"}"} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", got)
		}
	}
}

func TestPhonesUnderASparseHeaderAndTwoInACell(t *testing.T) {
	assertMasked(t, "sparse", "Association,Téléphone,Mail,,,,,,,\nHerse,698765431,x,,,,,,,\n", []string{"698765431"}, []string{"Herse"})
	assertMasked(t, "title with a trailing space", "   id     prenom      nom               mail\n0   1    Bastien    Lefort   b.lefort"+"@free.fr\n", []string{"Bastien", "Lefort"}, nil)
	assertMasked(t, "two", "id,tel\n1,698765431 / 612876543\n", []string{"698765431", "612876543"}, nil)
	assertMasked(t, "two without spaces", "id,tel\n1,698765431//612876543\n2,698765431/612876543\n", []string{"698765431", "612876543"}, nil)
	table := testMasker().NewTable()
	if got := table.Mask("id,tel\n1,698765431 / 612876543\n2,612876543\n"); strings.Count(got, "SZ_PHONE_") != 3 || len(table.Records()) != 2 {
		t.Errorf("each phone should keep its own placeholder: %s", got)
	}
}
