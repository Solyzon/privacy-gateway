package mask

import "testing"

func TestPeopleNamedInFrenchPaperwork(t *testing.T) {
	first, last := "Maëlle", "Lefort"
	name := first + " " + last
	for label, text := range map[string]string{
		"contract":   "et Madame " + name + ", née le 18/10/1988 à Lyon,\n",
		"born, caps": "LEFORT " + first + " né(e) le 2 mars 1991\n",

		"undersigned": "Je soussigné(e) Mme " + name + ", agissant pour Herse\n",
		"payslip":     "Salarié : " + name + ", matricule 12\n",
		"bold label":  "**Locataire :** " + name + "\n",
		"envelope":    "Madame " + name + "\n12 rue des Lilas\n69003 Lyon\n",
		"holder":      "Titulaire du certificat : " + name + "\n",
	} {
		assertMasked(t, label, text, []string{first}, nil)
	}
	assertMasked(t, "company register", "immatriculée au RCS de Lyon sous le numéro "+"732 829 320, dont le siège\n", []string{"732 829 320"}, []string{"RCS de Lyon"})
	assertMasked(t, "tax number", "votre numéro fiscal de référence ("+"15 76 398 370 859)\n", []string{"15 76 398 370 859"}, nil)
	assertMasked(t, "vehicle", "Véhicule : "+"LQ-991-BS\n", []string{"LQ-991-BS"}, nil)
}

func TestPaperworkLookalikesStayReadable(t *testing.T) {
	for _, text := range []string{
		"Client : Herse Solyzon\nClient : Carmen Opéra\nClient : voir Maëlle\n",
		"Victor Hugo, né le 26 février 1802 à Besançon\n",
		"Salarié : Temps Plein\nPatient : Mode Sombre\nLocataire : type Tenant\n",
		"Opéra Bastille\nplace de la Bastille\n75012 Paris\n",
		"Maëlle Lefort a vendu 12 billets, la scène Rose Bonheur est pleine\n",
		"le véhicule part à 12 h, réf. AB-12-CD\n",
		"RCS numéro 123 456 789\n",
		"de son vivant époux de " + "Maëlle " + "Lefort, demeurant à Lyon\n",
		"client: Client Name, assuré : Oui\n",
	} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", got)
		}
	}
}
