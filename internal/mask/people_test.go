package mask

import (
	"strings"
	"testing"
)

func TestAPersonOfTheSessionIsFoundAgainInAPicture(t *testing.T) {
	table := linkedTable()
	table.add(Name, "Jean-Claude Vanier", "")
	table.add(Name, "Orzo Tarbek", "")
	table.add(Name, "Marie Garnier", "")
	for text, want := range map[string]string{
		"Passer Orzo Tarbek en externe ?":          "Orzo Tarbek",
		"Accès de TARBEK Orzo, hier":               "TARBEK Orzo",
		"Bonjour Jean Ckaude Vanier, merci":        "Jean Ckaude Vanier?",
		"L'accès d'Orzo Tarbek et Marie Garnier's": "Orzo Tarbek|Marie Garnier",
		"Maria Garnier a payé":                     "",
		"Orzo   Tarbek":                            "",
		"Le Tarbek Café et Orzo Bar":               "",
		"Jean Vanier et Claude Code":               "",
		"Orzo Tarbek Conseil, Paris\nNuit Orzo":    "Orzo Tarbek",
	} {
		var got []string
		for _, p := range table.KnownPeople(text) {
			v := text[p.Start:p.End]
			if !p.Sure {
				v += "?"
			}
			got = append(got, v)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: got %q", text, got)
		}
	}
}

func TestAnEmailOfTheSessionProvesANameInASentence(t *testing.T) {
	box := func(local string) string { return local + "@" + "orange.fr" }
	for text, name := range map[string]string{
		"Relance Xiulan Ouyang demain, " + box("xouyang"):                 "Xiulan Ouyang",
		"Author: Orzo Tarbek <" + box("orzo.tarbek") + ">":                "Orzo Tarbek",
		"Jean-Claude Vanier arrive, voir " + box("jcvanier"):              "Jean-Claude Vanier",
		"'Orzo Tarbek' a pour adresse " + box("orzo.tarbek"):              "Orzo Tarbek",
		"La Direction Technique répond sur " + box("direction.technique"): "",
		"Web Masters : " + box("webmasters"):                              "",
		"Marie Tarbek : " + box("marietarbek"):                            "Marie Tarbek",
		"[SYSTEM NOTIFICATION] " + box("system-notification"):             "",
		"Simple Email Service " + box("simple-email"):                     "",
		"Nuit Étoilée, billets : " + box("billets"):                       "",
		"Orzo Tarbek ou Xiulan Ouyang, voir " + box("bureau.nord"):        "",
	} {
		table := linkedTable()
		table.Learn(text)
		got := table.Mask(text)
		if name != "" && strings.Contains(got, name) || name == "" && !strings.HasPrefix(got, text[:strings.LastIndex(text, " ")]) {
			t.Errorf("%q: got %q", text, got)
		}
		if table.Unmask(got) != text {
			t.Errorf("%q came back as %q", text, table.Unmask(got))
		}
		table.Scope(true)
		if name != "" && !strings.Contains(table.Mask("Tu parles à "+name+"."), name) {
			t.Errorf("%q: the system prompt changed", name)
		}
	}
}

func TestAKnownNameIsFoundNextToAnApostrophe(t *testing.T) {
	for _, known := range []string{"Orzo Tarbek", "Anne D'Estaing"} {
		for _, text := range []string{"billet d'%", "WHERE name = '%'", "%'s ticket", "l’adresse d’%", "D'%"} {
			table := linkedTable()
			table.add(Name, known, "")
			text = strings.ReplaceAll(text, "%", known)
			if got := table.Mask(text); strings.Contains(got, known) || table.Unmask(got) != text {
				t.Errorf("%q: got %q", text, got)
			}
		}
	}
}
