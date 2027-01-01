package mask

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// looseHeader accepte une case d'en-tête moins propre (vide, ponctuée), jamais un morceau de code.
var (
	looseHeader  = regexp.MustCompile(`^[^=<>{}\[\];|\\]{0,80}$`)
	contactWord  = regexp.MustCompile(`(?i)(?:^|\s)(?:e-?mail|mail|courriel|phone|t[ée]l[ée]phone|mobile|portable)(?:\s|$)`)
	maxCellLines = 60
)

func withoutPrefix(text string, l span, strip bool) span {
	if strip {
		if loc := readPrefix.FindStringIndex(text[l.start:l.end]); loc != nil {
			l.start += loc[1]
		}
	}
	return l
}

func hasReadPrefix(text string, l span) bool {
	return readPrefix.MatchString(text[l.start:l.end])
}

// pipeCells découpe une ligne sur « | ». Seul un tableau bordé perd ses barres extérieures : sous psql, une dernière case vide se termine aussi par une barre.
func pipeCells(text string, l span, bordered bool) []span {
	l = trimmed(text, l)
	if bordered && l.start < l.end && text[l.start] == '|' {
		l.start++
	}
	if bordered && l.end > l.start && text[l.end-1] == '|' {
		l.end--
	}
	var cells []span
	for start := l.start; ; {
		i := strings.IndexByte(text[start:l.end], '|')
		if i < 0 {
			return append(cells, trimmed(text, span{start, l.end}))
		}
		cells = append(cells, trimmed(text, span{start, start + i}))
		start += i + 1
	}
}

func bordered(text string, l span) bool {
	l = trimmed(text, l)
	return l.end-l.start > 1 && text[l.start] == '|' && text[l.end-1] == '|'
}

func delimitedCells(text string, l span, delim byte) []span {
	var cells []span
	for pos := l.start; ; {
		var cell span
		if pos < l.end && text[pos] == '"' {
			i := pos + 1
			for i < l.end && !(text[i] == '"' && (i+1 >= l.end || text[i+1] != '"')) {
				if text[i] == '"' {
					i++
				}
				i++
			}
			cell = span{pos + 1, min(i, l.end)}
			pos = min(i+1, l.end)
			for pos < l.end && text[pos] != delim {
				pos++
			}
		} else {
			i := strings.IndexByte(text[pos:l.end], delim)
			if i < 0 {
				i = l.end - pos
			}
			cell = trimmed(text, span{pos, pos + i})
			pos += i
		}
		cells = append(cells, cell)
		if pos >= l.end {
			return cells
		}
		pos++
	}
}

func texts(text string, cells []span) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = text[c.start:c.end]
	}
	return out
}

func kinds(columns []string) ([]Kind, bool) {
	reachable, located, first := contactColumns(columns)
	out := make([]Kind, len(columns))
	any := false
	for i, c := range columns {
		out[i] = columnKind(c, reachable || located)
		if out[i] == Name && !reachable && !located {
			out[i] = ""
		} else if k := columnKey(c); out[i] == Name && (!first && relatedName.MatchString(k) || roleColumn.MatchString(k)) {
			out[i] = fullName
			if k == "contact" {
				out[i] = contactName
			}
		}
		any = any || out[i] != ""
	}
	return out, any
}

// contactCell lit une case « contact », mot que portent aussi les menus et les traductions : la ligne doit porter une vraie adresse ou un vrai numéro.
// Un nom sans majuscule n'y compte que si l'adresse e-mail de la ligne le reprend.
func contactCell(text string, cells []span, at int) []Finding {
	mailbox, reachable := "", false
	for i, c := range cells {
		if v := text[c.start:c.end]; i != at {
			local, _, mail := strings.Cut(v, "@")
			if mail {
				mailbox += " " + local
			}
			reachable = reachable || mail || len(digitsOnly(v)) >= 8
		}
	}
	if !reachable {
		return nil
	}
	var out []Finding
	cell := cells[at]
	v := text[cell.start:cell.end]
	from := 0
	for _, cut := range append(severalPeople.FindAllStringIndex(v, -1), []int{len(v), len(v)}) {
		s := trimmed(text, span{cell.start + from, cell.start + cut[0]})
		from = cut[1]
		if name := text[s.start:s.end]; person(name) || strings.Contains(name, " ") && personalValue(Name, name, false) && namedAfter(name, mailbox) {
			out = append(out, Finding{Start: s.start, End: s.end, Kind: Name, Value: name})
		}
	}
	return out
}

func cellFindings(text string, cells []span, ks []Kind) []Finding {
	var out []Finding
	for i, c := range cells {
		if i >= len(ks) || ks[i] == "" {
			continue
		}
		kind, v := ks[i], text[c.start:c.end]
		if kind == contactName {
			out = append(out, contactCell(text, cells, i)...)
			continue
		}
		full := kind == fullName
		if full {
			if kind = Name; !strings.Contains(v, " ") {
				continue
			}
		}
		if personalValue(kind, v, full) {
			out = append(out, Finding{Start: c.start, End: c.end, Kind: kind, Value: v})
		}
	}
	return out
}

func pipeTable(text string, ls []span, i int) (int, []Finding) {
	if i+1 >= len(ls) || !strings.ContainsRune(text[ls[i].start:ls[i].end], '|') {
		return 0, nil
	}
	strip := hasReadPrefix(text, ls[i])
	head := withoutPrefix(text, ls[i], strip)
	if !separatorLine.MatchString(text[withoutPrefix(text, ls[i+1], strip).start:ls[i+1].end]) {
		return 0, nil
	}
	edges := bordered(text, head)
	header := pipeCells(text, head, edges)
	ks, any := kinds(texts(text, header))
	if len(header) < 2 || !any {
		return 0, nil
	}
	var out []Finding
	n := 2
	for ; i+n < len(ls); n++ {
		row := withoutPrefix(text, ls[i+n], strip)
		if separatorLine.MatchString(text[row.start:row.end]) {
			continue
		}
		cells := pipeCells(text, row, edges)
		if !strings.ContainsRune(text[row.start:row.end], '|') || len(cells) != len(header) {
			break
		}
		out = append(out, cellFindings(text, cells, ks)...)
	}
	return n, out
}

func headerCells(text string, cells []span) bool {
	named, empty := 0, 0
	for _, c := range cells {
		v := text[c.start:c.end]
		if v == "" {
			empty++
			continue
		}
		if identifierCell.MatchString(v) {
			named++
		} else if !looseHeader.MatchString(v) {
			return false
		}
	}
	return named >= 2 && 2*named >= len(cells)-empty
}

func delimitedTable(text string, ls []span, i int) (int, []Finding) {
	strip := hasReadPrefix(text, ls[i])
	head := withoutPrefix(text, ls[i], strip)
	line := text[head.start:head.end]
	var delim byte
	best := 0
	for _, d := range []byte{'\t', ';', ',', '|'} {
		if n := strings.Count(line, string(d)); n > best {
			delim, best = d, n
		}
	}
	if best == 0 {
		return 0, nil
	}
	split := func(l span) []span { return delimitedCells(text, l, delim) }
	tuples := delim == ',' && tupleLine(text, head)
	if tuples {
		split = func(l span) []span { return tupleCells(text, l) }
	}
	header := split(head)
	if !headerCells(text, header) {
		return 0, nil
	}
	ks, any := kinds(texts(text, header))
	if !any {
		return 0, nil
	}
	var out []Finding
	n := 1
	for ; i+n < len(ls); n++ {
		row := withoutPrefix(text, ls[i+n], strip)
		if row.start == row.end || tuples && !tupleLine(text, row) {
			break
		}
		for more := 0; !tuples && more < maxCellLines && i+n+1 < len(ls) && strings.Count(text[row.start:row.end], `"`)%2 == 1; more++ {
			n++
			row.end = ls[i+n].end
		}
		cells := split(row)
		if len(cells) != len(header) {
			break
		}
		out = append(out, cellFindings(text, cells, ks)...)
	}
	return n, out
}

// tupleLine reconnaît une ligne de liste ou de tuple Python, comme celles d'un curseur de base affiché par print.
func tupleLine(text string, l span) bool {
	l = trimmed(text, l)
	for l.end > l.start && text[l.end-1] == ',' {
		l.end--
	}
	if l.end-l.start < 5 {
		return false
	}
	a, b := text[l.start], text[l.end-1]
	return a == '(' && b == ')' || a == '[' && b == ']'
}

func tupleCells(text string, l span) []span {
	l = trimmed(text, l)
	for l.start < l.end && (text[l.start] == '(' || text[l.start] == '[') {
		l.start++
	}
	for l.end > l.start && (text[l.end-1] == ',' || text[l.end-1] == ']' || text[l.end-1] == ')') {
		l.end--
	}
	var cells []span
	start, depth := l.start, 0
	var quote byte
	flush := func(end int) {
		c := trimmed(text, span{start, end})
		if c.end-c.start >= 2 && (text[c.start] == '\'' || text[c.start] == '"') && text[c.end-1] == text[c.start] {
			c = span{c.start + 1, c.end - 1}
		}
		cells = append(cells, c)
	}
	for i := l.start; i < l.end; i++ {
		switch c := text[i]; {
		case quote != 0 && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			depth--
		case c == ',' && depth == 0:
			flush(i)
			start = i + 1
		}
	}
	flush(l.end)
	return cells
}

// gapCells découpe une ligne sur les suites d'au moins deux espaces.
func gapCells(text string, l span) []span {
	var cells []span
	l = span{l.start, trimmed(text, l).end}
	for pos := l.start; pos < l.end; {
		for pos < l.end && text[pos] == ' ' {
			pos++
		}
		end := l.end
		if i := strings.Index(text[pos:l.end], "  "); i >= 0 {
			end = pos + i
		}
		if pos < end {
			cells = append(cells, span{pos, end})
		}
		pos = end
	}
	return cells
}

// alignedTable lit un tableau sans séparateur (pandas, column -t) : une case appartient à une colonne si elle commence ou finit au même endroit que son titre, à une espace près quand le titre en porte une à la fin.
func alignedTable(text string, ls []span, i int) (int, []Finding) {
	head := trimmed(text, ls[i])
	wrapped := strings.HasSuffix(text[head.start:head.end], "\\")
	head = span{ls[i].start, head.end}
	if wrapped {
		head.end--
	}
	header := gapCells(text, head)
	if len(header) < 2 || !headerCells(text, header) {
		return 0, nil
	}
	columns := texts(text, header)
	if wrapped || contactWord.MatchString(text) {
		columns = append(columns, contactWord.FindString(text))
	}
	ks, any := kinds(columns)
	if !any {
		return 0, nil
	}
	at := func(l span, pos int) int { return utf8.RuneCountInString(text[l.start:pos]) }
	starts, ends := map[int]int{}, map[int]int{}
	for j, c := range header {
		starts[at(head, c.start)], ends[at(head, c.end)] = j, j
	}
	var out []Finding
	n := 1
	for ; i+n < len(ls); n++ {
		row := ls[i+n]
		cells := gapCells(text, row)
		if len(cells) == 0 {
			break
		}
		for _, c := range cells {
			j, ok := ends[at(row, c.end)]
			if !ok {
				j, ok = starts[at(row, c.start)]
			}
			if !ok {
				j, ok = ends[at(row, c.end)-1]
			}
			if ok {
				out = append(out, cellFindings(text, []span{c}, ks[j:j+1])...)
			}
		}
	}
	if len(out) == 0 {
		return 0, nil
	}
	return n, out
}

func copyTable(text string, ls []span, i int) (int, []Finding) {
	m := copyHeader.FindStringSubmatch(text[ls[i].start:ls[i].end])
	if m == nil {
		return 0, nil
	}
	ks, any := kinds(strings.Split(m[1], ","))
	if !any {
		return 0, nil
	}
	var out []Finding
	n := 1
	for ; i+n < len(ls) && text[ls[i+n].start:ls[i+n].end] != `\.`; n++ {
		cells := delimitedCells(text, ls[i+n], '\t')
		if len(cells) != len(ks) {
			break
		}
		out = append(out, cellFindings(text, cells, ks)...)
	}
	return n, out
}

func insertTable(text string, ls []span, i int) (int, []Finding) {
	m := insertHeader.FindStringSubmatchIndex(text[ls[i].start:])
	if m == nil {
		return 0, nil
	}
	ks, any := kinds(strings.Split(text[ls[i].start+m[2]:ls[i].start+m[3]], ","))
	if !any {
		return 0, nil
	}
	var out []Finding
	pos := ls[i].start + m[1]
	skip := func() {
		for pos < len(text) && strings.IndexByte(" \t\r\n", text[pos]) >= 0 {
			pos++
		}
	}
	for {
		skip()
		if pos >= len(text) || text[pos] != '(' {
			break
		}
		pos++
		var cells []span
		for pos < len(text) && text[pos] != ')' {
			skip()
			if pos < len(text) && text[pos] == '\'' {
				start := pos + 1
				pos++
				for pos < len(text) && (text[pos] != '\'' || (pos+1 < len(text) && text[pos+1] == '\'')) {
					if text[pos] == '\'' || text[pos] == '\\' {
						pos++
					}
					pos++
				}
				cells = append(cells, span{start, min(pos, len(text))})
				pos++
			} else {
				start := pos
				for pos < len(text) && text[pos] != ',' && text[pos] != ')' {
					pos++
				}
				cells = append(cells, trimmed(text, span{start, pos}))
			}
			skip()
			if pos < len(text) && text[pos] == ',' {
				pos++
			}
		}
		if len(cells) == len(ks) {
			out = append(out, cellFindings(text, cells, ks)...)
		}
		pos++
		skip()
		if pos >= len(text) || text[pos] != ',' {
			break
		}
		pos++
	}
	n := 1
	for i+n < len(ls) && ls[i+n].start < pos {
		n++
	}
	return n, out
}

func tableFindings(text string, hs []span) []Finding {
	ls := lines(text)
	var out []Finding
	j := 0
	for i := 0; i < len(ls); i++ {
		for j < len(hs) && hs[j].start < ls[i].start {
			j++
		}
		line := text[ls[i].start:ls[i].end]
		if j >= len(hs) || hs[j].start >= ls[i].end || !strings.ContainsAny(line, "|,;\t(") && !strings.Contains(line, "  ") {
			continue
		}
		for _, parse := range []func(string, []span, int) (int, []Finding){copyTable, insertTable, pipeTable, delimitedTable, alignedTable} {
			if n, found := parse(text, ls, i); n > 0 {
				out = append(out, found...)
				i += n - 1
				break
			}
		}
	}
	return out
}
