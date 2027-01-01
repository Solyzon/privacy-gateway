package mask

import (
	"math"
	"slices"
	"strings"
)

// alignedCells est le nombre de cases sous leur titre qui fait d'une ligne la suite du tableau.
const alignedCells = 2

// ColumnNames rend les noms des colonnes de personnes d'un tableau lu dans une image. Une case y appartient au titre placé au-dessus d'elle : l'écart entre deux cases ne dit rien sur une capture.
func ColumnNames(text string, cells []Cell) []Passage {
	var rows [][]Cell
	end := -1
	for _, c := range cells {
		if c.Start >= end {
			rows = append(rows, nil)
			if end = strings.IndexByte(text[c.Start:], '\n') + c.Start; end < c.Start {
				end = len(text)
			}
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], c)
	}
	spans := func(row []Cell) []span {
		out := make([]span, len(row))
		for i, c := range row {
			out[i] = span{c.Start, c.End}
		}
		return out
	}
	var out []Passage
	for i := 0; i < len(rows); i++ {
		header := rows[i]
		if len(header) < 2 || !headerCells(text, spans(header)) {
			continue
		}
		ks, any := kinds(texts(text, spans(header)))
		if !any {
			continue
		}
		for ; i+1 < len(rows); i++ {
			row, aligned := rows[i+1], 0
			of := make([]Kind, len(row))
			for j, c := range row {
				for k, title := range header {
					if c.below(title) {
						of[j] = ks[k]
						aligned++
						break
					}
				}
			}
			if aligned < alignedCells {
				break
			}
			for _, f := range cellFindings(text, spans(row), of) {
				if f.Kind == Name && !titled(f.Value) {
					out = append(out, Passage{f.Start, f.End})
				}
			}
		}
	}
	return out
}

// below dit qu'une case s'aligne sur un titre, par son bord gauche, son bord droit ou son milieu.
func (c Cell) below(title Cell) bool {
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.8*max(c.H, title.H) }
	return near(c.X, title.X) || near(c.X+c.W, title.X+title.W) || near(c.X+c.W/2, title.X+title.W/2)
}

// titled dit qu'un mot placé après le premier se lit comme un titre, un lieu ou une police : « Mona Sans ».
func titled(v string) bool {
	words := strings.Fields(v)
	return len(words) > 1 && slices.ContainsFunc(words[1:], func(w string) bool { return ordinary[sameForm(Name, w)] })
}
