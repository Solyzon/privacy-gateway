package mask

import (
	"strings"
	"testing"
)

func assertMasked(t *testing.T, name, text string, hidden, kept []string) {
	t.Helper()
	out, _ := maskOne(testMasker(), text)
	for _, v := range hidden {
		if strings.Contains(out, v) {
			t.Errorf("%s: %q left in clear:\n%s", name, v, out)
		}
	}
	for _, v := range kept {
		if !strings.Contains(out, v) {
			t.Errorf("%s: %q should stay readable:\n%s", name, v, out)
		}
	}
}

func TestPersonalColumnsAreMasked(t *testing.T) {
	cases := []struct {
		name, text   string
		hidden, kept []string
	}{
		{"psql", ` id | first_name | last_name |      address       | city
----+------------+-----------+--------------------+-------
  1 | Camille    | Durand    | 12 rue de la Paix  | Paris
  2 | Inès       | Lefèvre   | 3 bis avenue Foch  | Lyon
(2 rows)
`, []string{"Camille", "Durand", "Inès", "Lefèvre", "12 rue de la Paix", "3 bis avenue Foch"}, []string{"first_name", "Paris", "Lyon", "(2 rows)"}},
		{"mysql", `+----+----------------+---------------------------+
| id | name           | email                     |
+----+----------------+---------------------------+
|  7 | Thomas Moreau  | thomas@exemple-client.fr  |
+----+----------------+---------------------------+
`, []string{"Thomas Moreau"}, []string{"| id |"}},
		{"markdown", "| Nom | Prénom | Ville |\n|---|---|---|\n| Girard | Chloé | Nantes |\n", nil, []string{"Nantes", "Prénom", "Girard", "Chloé"}},
		{"csv", "id;nom;prenom;adresse;ville\n1;Fournier;Zoé;8 allée des Tilleuls;Rennes\n2;\"O'Neil\";Mehdi;\"5, place Bellecour\";Lyon\n", []string{"Fournier", "Zoé", "8 allée des Tilleuls", "O'Neil", "Mehdi", "5, place Bellecour"}, []string{"Rennes", "Lyon"}},
		{"read tool csv", "     1\tFirst Name,Last Name,Email\n     2\tJulien,Benali,julien@exemple-client.fr\n", []string{"Julien", "Benali"}, []string{"First Name"}},
		{"tsv", "first_name\tlast_name\nLéa\tHaddad\n", nil, []string{"Léa", "Haddad"}},
		{"copy", "COPY public.customers (id, first_name, last_name, street) FROM stdin;\n1\tCamille\tDurand\t12 rue de la Paix\n2\tZoé\t\\N\t\\N\n\\.\n", []string{"Camille", "Durand", "12 rue de la Paix", "Zoé"}, []string{"\\N"}},
		{"insert", "INSERT INTO customers (id, first_name, last_name) VALUES\n(1, 'Camille', 'Durand'),\n(2, 'Zoé', 'O''Neil');\n", nil, []string{"INSERT INTO customers", "Camille", "Durand", "Zoé", "O''Neil"}},
	}
	for _, c := range cases {
		assertMasked(t, c.name, c.text, c.hidden, c.kept)
	}
}

func TestPersonalFieldsAreMasked(t *testing.T) {
	cases := []struct {
		name, text   string
		hidden, kept []string
	}{
		{"json", `{"id": 3, "firstName": "Camille", "lastName": "Durand", "address": {"street": "12 rue de la Paix", "city": "Paris"}}`, []string{"Camille", "Durand", "12 rue de la Paix"}, []string{"Paris"}},
		{"json name with contact", `[{"name": "Camille Durand", "email": "camille@exemple-client.fr"}, {"name": "herse", "version": "1.2.0"}]`, []string{"Camille Durand"}, []string{`"name": "herse"`}},
		{"yaml", "customer:\n  first_name: Camille\n  last_name: Durand\n", nil, []string{"Camille", "Durand"}},
		{"sql", "UPDATE customers SET last_name = 'Durand' WHERE first_name = 'Camille';", nil, []string{"UPDATE customers SET last_name = ", "Durand", "Camille"}},
		{"kwargs", `Customer(first_name="Camille", last_name="Durand", billing_address="12 rue de la Paix")`, []string{"Camille", "Durand", "12 rue de la Paix"}, nil},
		{"psql expanded", "-[ RECORD 1 ]-----------------------\nid    | 1\nname  | Camille Durand\nphone | 06 12 34 56 78\n-[ RECORD 2 ]-----------------------\nid    | 2\nname  | herse\n", []string{"Camille Durand"}, []string{"name  | herse"}},
	}
	for _, c := range cases {
		assertMasked(t, c.name, c.text, c.hidden, c.kept)
	}
}

func TestPersonalProseIsMasked(t *testing.T) {
	assertMasked(t, "letter", "Envoyer à Mme Camille Durand, 12 rue de la Paix, 75002 Paris, puis prévenir M. Octeau.",
		[]string{"12 rue de la Paix", "75002"}, []string{"Mme ", "M. ", "Camille Durand", "Octeau"})
	assertMasked(t, "english", "Ship it to 221 Baker Street before Mr. Holmes calls.", []string{"221 Baker Street"}, []string{"Mr. ", "Holmes"})
}

func TestPersonalLookalikesStayReadable(t *testing.T) {
	text := `class Customer(BaseModel):
    first_name: str
    last_name: Optional[str] = None
    """Args:
        first_name: The user's first name.
        address: The address to bind to.
    """
first_name = form.cleaned_data["first_name"]
firstName: string;
{"firstName": "string", "lastName": "required"}
server:
  address: 0.0.0.0:8080
  name: herse
display_name="Herse"
filename = "Report Final.pdf"
replace 2 place holders, le 3 mai, page 4 Section B
 nom | ville
-----+-------
`
	out, _ := maskOne(testMasker(), text)
	if out != text {
		t.Fatalf("code masked:\n%s", out)
	}
}

func TestPersonalTokensHaveTheirKind(t *testing.T) {
	text := "street: 12 rue de la Paix, 75002 Paris\n"
	out, table := maskOne(testMasker(), text)
	if !strings.Contains(out, "SZ_ADDRESS_") || strings.Contains(out, "rue de la Paix") {
		t.Fatalf("got %s", out)
	}
	if back := table.Unmask(out); back != text {
		t.Fatalf("round trip %q", back)
	}
}

func TestNamesWithoutAContactStayReadable(t *testing.T) {
	text := "first_name: Victor\nMme Dupont a écrit à M. Martin\nDB_PASSWORD=hunter2hunter2\n"
	out, _ := maskOne(testMasker(), text)
	for _, v := range []string{"Victor", "Dupont", "Martin"} {
		if !strings.Contains(out, v) {
			t.Errorf("%q masked:\n%s", v, out)
		}
	}
	if strings.Contains(out, "SZ_NAME_") || strings.Contains(out, "hunter2hunter2") {
		t.Fatalf("name token or secret in clear:\n%s", out)
	}
}

func TestTicketExportHidesPeopleAndKeepsTheFigures(t *testing.T) {
	text := "\ufeffRéférence commande;Date de la commande;Nom participant;Prénom participant;Nom payeur;Prénom payeur;Email payeur;Billet;Numéro de billet;Montant tarif\n" +
		"81234567;05/11/2026 18:42;Lefort;Maëlle;Lefort;Maëlle;maelle.lefort" + "@orange.fr;Prévente;99887766;12,00\n"
	assertMasked(t, "tickets", text, []string{"Lefort", "Maëlle", "@orange.fr"}, []string{"81234567", "05/11/2026 18:42", "Prévente", "99887766", "12,00", "Nom participant"})
}

func TestKnownNamesAreHiddenOnlyWhenTheyFollowEachOther(t *testing.T) {
	table := testMasker().NewTable()
	table.Mask("nom;prenom;email\nPetit;Rose;rose.petit" + "@orange.fr\nMarchand;Inès;ines.marchand" + "@orange.fr\n")
	if got := table.Mask("Rose Petit a deux billets, Inès Marchand un seul"); strings.Contains(got, "Petit") || strings.Contains(got, "Marchand") {
		t.Errorf("full name left in clear: %s", got)
	}
	if got := table.Mask("https://ui-avatars.com/api/?name=Rose%20Petit&size=256"); strings.Contains(got, "Petit") || !strings.Contains(got, "&size=256") {
		t.Errorf("name left in an address: %s", got)
	}
	for _, text := range []string{"Le Petit Journal en Rose", "couleur Rose, titre Petit", "class Marchand(Base)", "RosePetit", "rose petit"} {
		if got := table.Mask(text); got != text {
			t.Errorf("%q masked: %q", text, got)
		}
	}
}

func TestPublicTestNumbersStayReadable(t *testing.T) {
	text := "Carte 4242 4242 " + "4242 4242, IBAN FR76 3000 6000 0112 " + "3456 7890 189"
	if got, _ := maskOne(testMasker(), text); got != text {
		t.Errorf("masked: %s", got)
	}
}

func TestALoneWordUnderNameStaysReadable(t *testing.T) {
	for _, text := range []string{`{"name": "Grafana", "email": "x"}`, "name,email\nVercel,y\n", "name: Nimbus\nphone: z\n"} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", got)
		}
	}
	assertMasked(t, "with first name", `{"prenom": "Maëlle", "nom": "Lefort", "email": "x"}`, []string{"Maëlle", "Lefort"}, nil)
}

func TestDatabaseAndSpreadsheetOutputs(t *testing.T) {
	mail := "maelle.lefort" + "@orange.fr"
	hidden := []string{"Lefort", "Maëlle", mail}
	kept := []string{"42,50", "Prévente"}
	for name, text := range map[string]string{
		"psql with an empty last column": " nom    | prenom | email                | tarif    | montant | note \n--------+--------+----------------------+----------+---------+------\n Lefort | Maëlle | " + mail + " | Prévente | 42,50   | \n",
		"sqlite":                         "nom|prenom|email|tarif|montant\nLefort|Maëlle|" + mail + "|Prévente|42,50\n",
		"excel empty header":             ";Nom;Prénom;E-mail ?;Tarif;Montant\n1;Lefort;Maëlle;" + mail + ";Prévente;42,50\n",
		"cell on several lines":          "Nom,Prénom,Email,Note,Tarif,Montant\nA,B,c" + mail + ",\"une\ndeux\",Plein,1\nLefort,Maëlle," + mail + ",,Prévente,\"42,50\"\n",
		"json with roles":                `[{"Nom payeur": "Lefort", "Prénom payeur": "Maëlle", "Email payeur": "` + mail + `", "Tarif": "Prévente", "Montant": "42,50"}]`,
		"python tuples":                  "('nom', 'prenom', 'email', 'tarif', 'montant')\n('Lefort', 'Maëlle', '" + mail + "', 'Prévente', '42,50')\n",
		"pandas":                         "      nom  prenom                 email     tarif  montant\n0  Lefort  Maëlle  " + mail + "  Prévente    42,50\n1   Petit    Rose     rose.p" + "@orange.fr  Prévente    12,00\n",
		"laravel":                        "[\n  \"first_name\" => \"Maëlle\",\n  \"last_name\" => \"Lefort\",\n  \"email\" => \"" + mail + "\",\n  \"tarif\" => \"Prévente\",\n  \"montant\" => \"42,50\",\n]",
	} {
		assertMasked(t, name, text, hidden, kept)
	}
}

func TestPhoneColumnsWithoutPrefix(t *testing.T) {
	assertMasked(t, "excel", "id,tel,total\n1,698765431,1200\n2,33698765431,1300\n3,+212 6 98 76 54 31,1400\n", []string{"698765431", "33698765431", "+212 6 98"}, []string{"1200", "1300", "1400"})
	for _, text := range []string{"id,tel\n1,2026-11-05\n", "id,mobile\n1,375\n", "phone_verified_at,x\n2026-11-05 10:00:00,1\n", "name,email\nLycée Voltaire,x\n"} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", got)
		}
	}
}
