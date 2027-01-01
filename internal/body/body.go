package body

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

var protectedKeys = map[string]bool{
	"signature": true, "id": true, "tool_use_id": true, "model": true, "type": true, "role": true, "media_type": true,
	"call_id": true, "item_id": true, "response_id": true, "previous_response_id": true, "encrypted_content": true,
	"prompt_cache_key": true, "obfuscation": true,
}

var opaqueTypes = map[string]bool{"thinking": true, "redacted_thinking": true, "base64": true, "reasoning": true}

var jsonTextKeys = map[string]bool{"partial_json": true, "arguments": true, "input": true}

func JSONText(key, s string) bool {
	return jsonTextKeys[key] && !strings.HasPrefix(s, "*** Begin Patch")
}

type node struct {
	start, end int
	kind       byte
	keys       []*node
	values     []*node
	text       string
	label      string
}

type parser struct {
	b   []byte
	pos int
}

var errSyntax = errors.New("invalid JSON body")

func parse(b []byte) (*node, error) {
	if !json.Valid(b) {
		return nil, errSyntax
	}
	p := &parser{b: b}
	return p.value()
}

func (p *parser) space() {
	for p.pos < len(p.b) && (p.b[p.pos] == ' ' || p.b[p.pos] == '\n' || p.b[p.pos] == '\r' || p.b[p.pos] == '\t') {
		p.pos++
	}
}

func (p *parser) value() (*node, error) {
	p.space()
	n := &node{start: p.pos}
	switch p.b[p.pos] {
	case '{':
		n.kind = 'o'
		p.pos++
		for {
			p.space()
			if p.b[p.pos] == '}' {
				p.pos++
				break
			}
			key, err := p.value()
			if err != nil {
				return nil, err
			}
			p.space()
			p.pos++
			val, err := p.value()
			if err != nil {
				return nil, err
			}
			n.keys = append(n.keys, key)
			n.values = append(n.values, val)
			p.space()
			if p.b[p.pos] == ',' {
				p.pos++
			}
		}
	case '[':
		n.kind = 'a'
		p.pos++
		for {
			p.space()
			if p.b[p.pos] == ']' {
				p.pos++
				break
			}
			val, err := p.value()
			if err != nil {
				return nil, err
			}
			n.values = append(n.values, val)
			p.space()
			if p.b[p.pos] == ',' {
				p.pos++
			}
		}
	case '"':
		n.kind = 's'
		p.pos++
		escaped := false
		for p.b[p.pos] != '"' {
			if p.b[p.pos] == '\\' {
				escaped = true
				p.pos++
			}
			p.pos++
		}
		p.pos++
		raw := p.b[n.start:p.pos]
		if escaped {
			if err := json.Unmarshal(raw, &n.text); err != nil {
				return nil, err
			}
		} else {
			n.text = string(raw[1 : len(raw)-1])
		}
	default:
		n.kind = 'x'
		for p.pos < len(p.b) && !bytes.ContainsRune([]byte(",}] \n\r\t"), rune(p.b[p.pos])) {
			p.pos++
		}
	}
	n.end = p.pos
	return n, nil
}

func (n *node) field(key string) *node {
	for i, k := range n.keys {
		if k.text == key {
			return n.values[i]
		}
	}
	return nil
}

var toolUses = map[string]bool{"tool_use": true, "server_tool_use": true, "mcp_tool_use": true}

func (n *node) strings(key string, visit func(n *node, key string)) { n.walk(key, false, visit) }

// walk visite les textes. Dans l'entrée d'un outil (tool), aucun champ n'appartient au protocole : ses clés et ses champs « id » ou « type » portent des données.
func (n *node) walk(key string, tool bool, visit func(n *node, key string)) {
	switch n.kind {
	case 's':
		if !opaqueData(n.text) {
			visit(n, key)
		}
	case 'a':
		for _, v := range n.values {
			v.walk(key, tool, visit)
		}
	case 'o':
		kind := ""
		if t := n.field("type"); t != nil && t.kind == 's' {
			kind = t.text
		}
		if !tool && opaqueTypes[kind] {
			return
		}
		for i, v := range n.values {
			k := n.keys[i]
			if tool {
				visit(k, "")
				v.label = n.labelOf(k.text)
			}
			if tool || !protectedKeys[k.text] {
				v.walk(k.text, tool || k.text == "input" && toolUses[kind], visit)
			}
		}
	}
}

// labelOf donne le nom d'un champ : sa clé, ou ce qui le décrit à côté quand un outil remplit un formulaire ({"name": "Password", "value": …}).
func (n *node) labelOf(key string) string {
	if key != "value" && key != "text" {
		return key
	}
	for _, k := range []string{"name", "label", "field", "element", "placeholder", "selector"} {
		if d := n.field(k); d != nil && d.kind == 's' && mask.SensitiveLabel(d.text) {
			return d.text
		}
	}
	return key
}

var dataURL = regexp.MustCompile(`^data:(?:[A-Za-z0-9.+\-]+/[A-Za-z0-9.+\-]+)?(?:;[A-Za-z0-9.+\-_=]+)*;base64,`)

func opaqueData(s string) bool {
	if !strings.HasPrefix(s, "data:") {
		return false
	}
	loc := dataURL.FindStringIndex(s)
	return loc != nil && !strings.ContainsFunc(s[loc[1]:], func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("+/=-_\r\n", r))
	})
}

func encode(s string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func rewrite(b []byte, root *node, fn func(n *node, key string) string) []byte {
	var out bytes.Buffer
	pos := 0
	root.strings("", func(n *node, key string) {
		next := fn(n, key)
		if next == n.text {
			return
		}
		out.Write(b[pos:n.start])
		out.Write(encode(next))
		pos = n.end
	})
	if pos == 0 {
		return b
	}
	out.Write(b[pos:])
	return out.Bytes()
}

func MaskRequest(b []byte, m *mask.Masker) ([]byte, *mask.Table, error) {
	table := m.NewTable()
	out, err := MaskWith(b, table)
	return out, table, err
}

func MaskWith(b []byte, table *mask.Table) ([]byte, error) {
	root, err := parse(b)
	if err != nil {
		return nil, err
	}
	turns := [2]*node{root.field("messages"), root.field("input")}
	scope := func(n *node) {
		table.Scope(!slices.ContainsFunc(turns[:], func(t *node) bool { return t != nil && n.start >= t.start && n.end <= t.end }))
	}
	var all []string
	root.strings("", func(n *node, _ string) { all = append(all, n.text) })
	table.Prepare(all)
	typed := typedTexts(turns[0])
	root.strings("", func(n *node, _ string) {
		scope(n)
		if typed[n] {
			table.LearnTyped(n.text)
		} else {
			table.Learn(n.text)
		}
	})
	defer table.Scope(false)
	return rewrite(b, root, func(n *node, _ string) string {
		scope(n)
		if token, ok := table.Field(n.label, n.text); ok {
			return token
		}
		return table.Mask(n.text)
	}), nil
}

// typedTexts rend les textes écrits dans un tour de l'utilisateur, sans les résultats d'outils.
func typedTexts(messages *node) map[*node]bool {
	out := map[*node]bool{}
	if messages == nil {
		return out
	}
	for _, m := range messages.values {
		role, content := m.field("role"), m.field("content")
		if role == nil || role.text != "user" || content == nil {
			continue
		}
		if content.kind == 's' {
			out[content] = true
		}
		for _, block := range content.values {
			if kind, text := block.field("type"), block.field("text"); kind != nil && kind.text == "text" && text != nil {
				out[text] = true
			}
		}
	}
	return out
}

func Rewrite(b []byte, fn func(key, text string) string) ([]byte, error) {
	root, err := parse(b)
	if err != nil {
		return nil, err
	}
	return rewrite(b, root, func(n *node, key string) string { return fn(key, n.text) }), nil
}

func UnmaskResponse(b []byte, table *mask.Table) ([]byte, error) {
	root, err := parse(b)
	if err != nil {
		return nil, err
	}
	web := webInputs(root)
	return rewrite(b, root, func(n *node, key string) string {
		for _, input := range web {
			if n.start >= input.start && n.end <= input.end {
				return table.UnmaskFor(mask.SiteOf(string(b[input.start:input.end])), n.text, func(mask.Kind, bool) {})
			}
		}
		if JSONText(key, n.text) {
			return table.UnmaskJSON(n.text)
		}
		return table.Unmask(n.text)
	}), nil
}

// webInputs rend l'entrée de chaque appel d'un outil qui écrit à un site.
func webInputs(root *node) []*node {
	content := root.field("content")
	if content == nil {
		return nil
	}
	var out []*node
	for _, block := range content.values {
		if name, input := block.field("name"), block.field("input"); name != nil && input != nil && mask.WebTools[name.text] {
			out = append(out, input)
		}
	}
	return out
}

func SessionID(b []byte) string {
	root, err := parse(b)
	if err != nil || root.kind != 'o' {
		return ""
	}
	meta := root.field("metadata")
	if meta == nil || meta.kind != 'o' {
		return ""
	}
	user := meta.field("user_id")
	if user == nil || user.kind != 's' {
		return ""
	}
	if i := strings.LastIndex(user.text, "_session_"); i >= 0 {
		return user.text[i+len("_session_"):]
	}
	var nested struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal([]byte(user.text), &nested) == nil {
		return nested.SessionID
	}
	return ""
}

const PlaceholderNote = "Values shaped like SZ_<KIND>_<12 hex digits> are placeholders set by a local privacy gateway for secrets or personal data you cannot see. Use them exactly as written in code, commands and answers: the real value replaces them before any tool runs and before the user reads your answer. Never guess, compare or check the real value, its length or its format, and never say the value is fake or unknown."

// LinkedNote remplace PlaceholderNote dans les sessions aux repères comparables : elle dit ce que le modèle peut compter et rapprocher, et que ses commandes lisent les vraies valeurs.
const LinkedNote = linkedStart + "A browser, a fetched address and a command receive the real value, but the" + linkedEnd

// SitesNote est LinkedNote pour les sessions nées depuis que WebFetch et WebSearch gardent les secrets.
const SitesNote = linkedStart + "A browser and a command receive the real value. WebFetch receives it too, except a SECRET, which it sends only to the site of an address the user pasted with that secret in it: for any other site, say that the gateway kept it and let the user choose, never look for another way to send it. The" + linkedEnd

const linkedStart = "Values shaped like SZ_<KIND>_<12 hex digits> are placeholders set by a local privacy gateway for secrets or personal data you cannot see. Use them exactly as written in code, commands and answers: the real value replaces them before any tool runs and before the user reads your answer. The same placeholder always stands for the same value, so count, group, join and match rows by it as you would with the value. Placeholders of one kind that share their first 8 digits are the same name, e-mail address or number written differently (case, accents, hyphens, word order, spaces). Commands and scripts read the real data, so use one whenever the value itself matters: fuzzy matching, sorting, initials, e-mail domains, ages. "

const linkedEnd = " built-in web search runs on the provider's side and would look for the placeholder itself: when the user asks to look such a value up online, open the search page with it in a browser or fetch its address instead. Never guess the real value, its length or its format, and never say it is fake or unknown."

// AddSystemNote ajoute la note au message système, sauf à la reprise abrégée d'un fil : le fournisseur la garde depuis la création du fil et refuse un système différent.
func AddSystemNote(b []byte, note string) ([]byte, error) {
	root, err := parse(b)
	if err != nil || root.kind != 'o' {
		return nil, errSyntax
	}
	if resumesThread(root) {
		return b, nil
	}
	block := `{"type":"text","text":` + string(encode(note)) + `}`
	insert := func(at int, text string) []byte {
		out := make([]byte, 0, len(b)+len(text))
		out = append(out, b[:at]...)
		out = append(out, text...)
		return append(out, b[at:]...)
	}
	system := root.field("system")
	switch {
	case system == nil:
		sep := ","
		if len(root.values) == 0 {
			sep = ""
		}
		return insert(root.end-1, sep+`"system":[`+block+`]`), nil
	case system.kind == 's':
		var out []byte
		out = append(out, b[:system.start]...)
		out = append(out, encode(system.text+"\n\n"+note)...)
		return append(out, b[system.end:]...), nil
	case system.kind == 'a':
		sep := ","
		if len(system.values) == 0 {
			sep = ""
		}
		return insert(system.end-1, sep+block), nil
	}
	return b, nil
}

// resumesThread reconnaît la reprise abrégée d'un fil : aucun bloc système n'y porte de cache, là où le message système complet en a toujours.
func resumesThread(root *node) bool {
	thread := root.field("thread")
	if thread == nil || thread.kind != 'o' {
		return false
	}
	if kind := thread.field("type"); kind == nil || kind.text != "continue" {
		return false
	}
	system := root.field("system")
	if system == nil {
		return true
	}
	if system.kind != 'a' {
		return false
	}
	for _, block := range system.values {
		if cache := block.field("cache_control"); cache != nil && cache.kind == 'o' {
			return false
		}
	}
	return true
}
