package stream

import (
	"bytes"
	"encoding/json"
	"regexp"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

var partial = regexp.MustCompile(`S(?:Z(?:_(?:[A-Z]+(?:_[0-9a-f]{0,11})?)?)?)?$`)

var fields = map[string]string{"text_delta": "text", "input_json_delta": "partial_json"}

type held struct {
	text, kind string
}

type Reveals struct {
	table *mask.Table
	count map[string]int
	kept  map[string]int
}

func (r *Reveals) note(tool, text string) {
	for _, kind := range r.table.Kinds(text) {
		if r.count == nil {
			r.count = map[string]int{}
		}
		r.count[tool+" "+string(kind)]++
	}
}

func (r *Reveals) Revealed() map[string]int { return r.count }

// Withheld compte les secrets restés sous leur repère dans l'entrée d'un outil qui écrit à un site.
func (r *Reveals) Withheld() map[string]int { return r.kept }

func (r *Reveals) unmaskFor(tool, input string) string {
	return r.table.UnmaskJSONFor(mask.SiteOf(input), input, func(kind mask.Kind, given bool) {
		to := &r.count
		if !given {
			to = &r.kept
		}
		if *to == nil {
			*to = map[string]int{}
		}
		(*to)[tool+" "+string(kind)]++
	})
}

type Unmasker struct {
	Reveals
	table   *mask.Table
	pending map[int]held
	tools   map[int]string
}

func New(table *mask.Table) *Unmasker {
	return &Unmasker{Reveals: Reveals{table: table}, table: table, pending: map[int]held{}, tools: map[int]string{}}
}

type event struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Block struct {
		Name string `json:"name"`
	} `json:"content_block"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
	} `json:"delta"`
}

func (u *Unmasker) unmask(index int, kind, s string) string {
	if tool := u.tools[index]; kind == "input_json_delta" {
		if mask.WebTools[tool] {
			return u.unmaskFor(tool, s)
		}
		u.note(tool, s)
		return u.table.UnmaskJSON(s)
	}
	return u.table.Unmask(s)
}

func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func deltaEvent(index int, kind, value string) []byte {
	payload := marshal(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]string{"type": kind, fields[kind]: value}})
	return append([]byte("event: content_block_delta\ndata: "), payload...)
}

func (u *Unmasker) Event(ev []byte) []byte {
	lines := bytes.Split(ev, []byte("\n"))
	at := -1
	for i, l := range lines {
		if bytes.HasPrefix(l, []byte("data: ")) {
			at = i
			break
		}
	}
	if at < 0 {
		return ev
	}
	var e event
	if json.Unmarshal(lines[at][6:], &e) != nil {
		return ev
	}
	switch e.Type {
	case "content_block_start":
		u.tools[e.Index] = e.Block.Name
	case "content_block_delta":
		field, ok := fields[e.Delta.Type]
		if !ok {
			return ev
		}
		value := e.Delta.Text
		if field == "partial_json" {
			value = e.Delta.PartialJSON
		}
		before := u.pending[e.Index]
		s := before.text + value
		cut := len(s)
		if field == "partial_json" && mask.WebTools[u.tools[e.Index]] {
			cut = 0
		} else if loc := partial.FindStringIndex(s); loc != nil {
			cut = loc[0]
		}
		out := u.unmask(e.Index, e.Delta.Type, s[:cut])
		if cut < len(s) {
			u.pending[e.Index] = held{text: s[cut:], kind: e.Delta.Type}
		} else {
			delete(u.pending, e.Index)
		}
		if before.text == "" && out == value {
			return ev
		}
		var raw map[string]any
		dec := json.NewDecoder(bytes.NewReader(lines[at][6:]))
		dec.UseNumber()
		dec.Decode(&raw)
		raw["delta"].(map[string]any)[field] = out
		lines[at] = append([]byte("data: "), marshal(raw)...)
		return bytes.Join(lines, []byte("\n"))
	case "content_block_stop":
		rest, ok := u.pending[e.Index]
		if !ok {
			return ev
		}
		delete(u.pending, e.Index)
		flush := deltaEvent(e.Index, rest.kind, u.unmask(e.Index, rest.kind, rest.text))
		return append(append(flush, '\n', '\n'), ev...)
	}
	return ev
}
