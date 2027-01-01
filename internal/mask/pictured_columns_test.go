package mask

import (
	"slices"
	"strings"
	"testing"
)

// grid écrit un tableau comme le lecteur le rend : deux cases proches n'y sont séparées que d'une espace.
func grid(rows ...string) (string, []Cell) {
	var text strings.Builder
	var cells []Cell
	for y, row := range rows {
		for x, v := range strings.Split(row, "|") {
			if v == "" {
				continue
			}
			if x > 0 {
				text.WriteString(" ")
			}
			start := text.Len()
			text.WriteString(v)
			cells = append(cells, Cell{Passage{start, text.Len()}, float64(200 * x), float64(40 * y), float64(9 * len(v)), 18})
		}
		text.WriteString("\n")
	}
	return text.String(), cells
}

func TestNamesUnderTheirTitleAreHiddenInAPictureOfATable(t *testing.T) {
	for _, c := range []struct {
		rows []string
		want []string
	}{
		{[]string{"id|first_name|last_name|email", "1041|Mireille|Vasseur|a@b.fr", "1042||Quérand|c@d.fr", "3 lignes", "Mireille|Vasseur"}, []string{"Mireille", "Vasseur", "Quérand"}},
		{[]string{"Concert|Nom|Salle", "Nuit Étoilée|Carmen|Gaveau"}, nil},
		{[]string{"Nom|Version|E-mail", "Mona Sans|1.2|a@b.fr"}, nil},
	} {
		text, cells := grid(c.rows...)
		var got []string
		for _, p := range ColumnNames(text, cells) {
			got = append(got, text[p.Start:p.End])
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.rows[0], got, c.want)
		}
	}
}
