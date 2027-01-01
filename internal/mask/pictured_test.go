package mask

import (
	"strings"
	"testing"
	"time"
)

func TestPicturedNames(t *testing.T) {
	for text, want := range map[string]string{
		"Membres\nBastien LEFORT\nInès Marchand   Bénévole":     "Bastien LEFORT|Inès Marchand",
		"LEFORT Bastien • Guitare":                              "LEFORT Bastien",
		"BL Bastien Lefort\nenvoyé par Bastien Lefort hier":     "Bastien Lefort|Bastien Lefort",
		"Mona Sans\nVictor Mono\nKarla VARIABLE":                "",
		"Siam Center\nORSYS France\nLévy Conseil":               "",
		"Modifier les accès de Jean-\nMenu   Claude Vanier":     "Jean-|Claude Vanier",
		"Ajouter un sous-\nClaude Code":                         "",
		"Saint-Jean de Braye":                                   "",
		"Claude Marchand":                                       "Claude Marchand",
		"Claude Code\nClaude Opus\nClaude API\nClaude Page":     "",
		"Jean-Claude Vanier":                                    "Jean-Claude Vanier",
		"Xiulan Ouyang   xouyang@exemple.net":                   "Xiulan Ouyang",
		"Orzo Tarbek   tarbek.orzo12@exemple.net":               "Orzo Tarbek",
		"Solyzon Labs   labs.solyzon@solyzon.com":               "",
		"Direction Technique   direction.technique@exemple.net": "",
		"Kiosque Nomade   bonjour@exemple.net":                  "",
		"Yuki Tanaka\nYukl Tanoka":                              "Yuki Tanaka",
		"Bastien Vanier\nBostien Vanier\nFamille Vanier":        "Bastien Vanier|Bostien Vanier",
		"Yuki Tanaka\nOrzo Garnier\nInès Marchand":              "Yuki Tanaka|Orzo Garnier|Inès Marchand",
		"Yuki Tanaka\nPôle Communication\nInès Marchand":        "Yuki Tanaka|Inès Marchand",
		"Ariane Accueil\nAriane ACTUALITÉS":                     "",
		"Rose MARCHAND":                                         "Rose MARCHAND",
		"Yuki Tanaka   Sur place":                               "Yuki Tanaka",
		"NOM Isa\nPrénom Isabelle":                              "",
		"Satoshi Variable\nFeng Shui":                           "",
		"FRANCE METROPOLITAINE":                                 "",
		"Saint Nicolas\nRose Pâle":                              "",
		"Ven   Sam Dim":                                         "",
		"Jean Dupont":                                           "",
		"Mode Sombre\nMon Profil":                               "",
		"Bastien L.":                                            "",
		"Bastien Lefort et associés":                            "",
		"Studio Bastien Lefort":                                 "",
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

func TestRereadForgivesOneLetterOfAName(t *testing.T) {
	for _, c := range []struct {
		value, again string
		same, close  bool
	}{
		{"Inès Marchand", "> Ines Marchand\n", true, true},
		{"Inès Marchand", "Inès Marchond\n", false, true},
		{"Inès Marchand", "terdwane sau\n", false, false},
		{"Inès Marchand", "", false, false},
		{"Léa Roy", "Les Rois\n", false, false},
	} {
		if same, close := Reread(c.value, c.again); same != c.same || close != c.close {
			t.Errorf("%q relu %q: got %v %v", c.value, c.again, same, close)
		}
	}
}
