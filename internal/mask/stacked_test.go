package mask

import (
	"strings"
	"testing"
)

func TestAFirstNameAboveItsFamilyNameIsHidden(t *testing.T) {
	// Chaque carte est « Prénom/NOM », écrite dans sa colonne.
	read := func(cards ...string) string {
		var text strings.Builder
		var cells []Cell
		for row := range 2 {
			for i, card := range cards {
				v := strings.Split(card, "/")[row]
				cells = append(cells, Cell{Passage{text.Len(), text.Len() + len(v)}, float64(200*i + 50 - 5*len(v)), float64(100 + 20*row), float64(10 * len(v)), 14})
				text.WriteString(v + "   ")
			}
			text.WriteString("\n")
		}
		text.WriteString("Arbre TARBEK")
		var out []string
		for _, p := range StackedNames(text.String(), cells) {
			out = append(out, text.String()[p.Start:p.End])
		}
		return strings.Join(out, " ")
	}
	for cards, want := range map[string]string{
		"Camille/LEFEBVRE": "Camille LEFEBVRE",
		"Camille/TARBEK":   "",
		"Camille/TARBEK Bastien/TARBEK Ilda/ZORVAN":        "Camille Bastien Ilda TARBEK TARBEK ZORVAN TARBEK",
		"Camille/TARBEK Bastien/ORLUK Ilda/ZORVAN":         "",
		"Sydney/AUSTRALIE Adelaide/AUSTRALIE Perth/CANADA": "",
		"Camille/MENU Bastien/CONTACT Ilda/PRESSE":         "",
		"Ventes/LEFEBVRE":  "",
		"Rose/LEFEBVRE":    "Rose LEFEBVRE",
		"camille/LEFEBVRE": "",
	} {
		if got := read(strings.Fields(cards)...); got != want {
			t.Errorf("%q: got %q", cards, got)
		}
	}
	text := "Camille LEFEBVRE"
	apart := []Cell{{Passage{0, 7}, 0, 100, 70, 14}, {Passage{8, 16}, 300, 120, 80, 14}}
	if got := StackedNames(text, apart); got != nil {
		t.Error("two words of different columns were joined:", got)
	}
}
