package mask

import (
	"strings"
	"testing"
	"time"
)

func TestPicturedNames(t *testing.T) {
	for text, want := range map[string]string{
		"Membres\nBastien LEFORT\nInès Marchand   Bénévole": "Bastien LEFORT|Inès Marchand",
		"LEFORT Bastien • Guitare":                          "LEFORT Bastien",
		"BL Bastien Lefort\nenvoyé par Bastien Lefort hier": "Bastien Lefort|Bastien Lefort",
		"Mona Sans\nVictor Mono\nKarla VARIABLE":            "",
		"Siam Center\nORSYS France\nLévy Conseil":           "",
		"Ariane Accueil\nAriane ACTUALITÉS":                 "",
		"Rose MARCHAND":                                     "Rose MARCHAND",
		"Yuki Tanaka   Sur place":                           "Yuki Tanaka",
		"NOM Isa\nPrénom Isabelle":                          "",
		"Satoshi Variable\nFeng Shui":                       "",
		"FRANCE METROPOLITAINE":                             "",
		"Saint Nicolas\nRose Pâle":                          "",
		"Ven   Sam Dim":                                     "",
		"Jean Dupont":                                       "",
		"Mode Sombre\nMon Profil":                           "",
		"Bastien L.":                                        "",
		"Bastien Lefort et associés":                        "",
		"Studio Bastien Lefort":                             "",
	} {
		var got []string
		for _, p := range PicturedNames(text) {
			got = append(got, text[p.Start:p.End])
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: got %q", text, got)
		}
	}
}

func TestANameReadInAPictureIsLinkedInMessagesOnly(t *testing.T) {
	table := testMasker().NewTable()
	table.Link(time.Now())
	r := Record{Kind: Name, Name: Pictured, Value: "Bastien LÉFORT"}
	token := table.Token(r)
	table.Use(r)
	for _, text := range []string{"Est-ce que Bastien Lefort est inscrit ?", "Est-ce que Lefort Bastien est inscrit ?"} {
		got := table.Mask(text)
		if strings.Contains(got, "Lefort") || !strings.Contains(got, token[:len(token)-4]) {
			t.Errorf("not linked to the picture: %q", got)
		}
		if back := table.Unmask(got); back != text {
			t.Errorf("came back as %q", back)
		}
	}
	for _, text := range []string{"Bastien est là", "bastien lefort", "Bastien et Lefort"} {
		if got := table.Mask(text); got != text {
			t.Errorf("%q masked: %q", text, got)
		}
	}
	table.Scope(true)
	if system := "Git user: Bastien LÉFORT, Bastien Lefort"; table.Mask(system) != system {
		t.Errorf("system prompt changed: %q", table.Mask(system))
	}
}
