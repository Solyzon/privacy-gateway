package mask

import (
	"strings"
	"testing"
)

func nobody(string) bool { return false }

func TestDoubtsDescribeWhatStaysReadable(t *testing.T) {
	m := testMasker()
	mail := "@orange.fr"
	rows := "Animateur;Courriel\nMathieu Garnier;mga" + mail + "\nSolène Berthier;sbe" + mail + "\nKarim Haddad;kha" + mail + "\n"
	left := "prenom,nom,email\nMathieu,Garnier,mga" + mail + "\nSolène,Berthier,sbe" + mail + "\nKarim,Haddad,kha" + mail + "\nInès,(voir Paul),ine" + mail + "\n"
	for text, want := range map[string]Doubt{
		rows: {Reason: ColumnDoubt, Kind: Name, Label: "Animateur", Shape: "Aa Aa", Count: 3},
		left: {Reason: CellDoubt, Kind: Name, Label: "nom", Shape: "(a Aa)", Count: 1},
	} {
		got := m.Doubts(text, nobody, nil)
		if len(got) != 1 {
			t.Fatalf("%q: %+v", text, got)
		}
		for _, v := range []string{"Mathieu", "Garnier", "Solène", "Berthier", "Paul", "mga"} {
			if strings.Contains(got[0].Sample, v) {
				t.Errorf("a real value reached the journal: %s", got[0].Sample)
			}
		}
		if got[0].Sample = ""; got[0] != want {
			t.Errorf("got %+v, want %+v", got[0], want)
		}
	}
	for _, text := range []string{
		"Spectacle;Courriel\nNuit Étoilée;mga" + mail + "\nGrand Bal;sbe" + mail + "\nSoirée Jazz;kha" + mail + "\n",
		"Animateur;Version\nMathieu Garnier;1\nSolène Berthier;2\nKarim Haddad;3\n",
	} {
		if got := m.Doubts(text, nobody, nil); len(got) != 0 {
			t.Errorf("noise: %+v", got)
		}
	}
}

func TestANameInASentenceNeedsTheModelAndAFirstName(t *testing.T) {
	m := testMasker()
	text := "On a rendez-vous avec Mathieu Garnier mardi pour signer.\nLe serveur Proxmox VE tourne depuis hier sans souci.\n"
	var asked []string
	people := func(lines []string) []Person {
		asked = lines
		return []Person{{Text: 0, Value: "Mathieu Garnier", Sure: 0.97}, {Text: 0, Value: "Proxmox VE", Sure: 0.99}}
	}
	got := m.Doubts(text, nobody, people)
	if len(asked) != 1 || len(got) != 1 || got[0].Shape != "Aa Aa" {
		t.Fatalf("asked %q, got %+v", asked, got)
	}
	if strings.Contains(got[0].Sample, "Mathieu") || !strings.Contains(got[0].Sample, " avec ") {
		t.Errorf("sample %q", got[0].Sample)
	}
	if got := m.Doubts(text, func(v string) bool { return v == "Mathieu Garnier" }, people); len(got) != 0 {
		t.Errorf("a name already hidden is no doubt: %+v", got)
	}
}
