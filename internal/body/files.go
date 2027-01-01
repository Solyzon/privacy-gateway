package body

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// File est une pièce jointe en base64 d'une requête.
type File struct {
	Kind, Media, Data string
}

// Checked est l'avis rendu sur une pièce : lue ou non, et si des passages y sont cachés, son contenu noirci et leurs repères.
type Checked struct {
	Read        bool
	Media, Data string
	Tokens      []string
}

type Attachment struct {
	Kind string
	Hash string
}

// FileReport compte les pièces lues et noircies, ces dernières aussi par type, et liste celles qui partent sans avoir été lues.
type FileReport struct {
	Read, Hidden int
	Kinds        map[string]int
	Unread       []Attachment
}

func attachmentKind(mediaType string) string {
	switch {
	case mediaType == "application/pdf":
		return "PDF"
	case strings.HasPrefix(mediaType, "image/"):
		return "image"
	}
	return "fichier"
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

type edit struct {
	start, end int
	text       string
}

const hiddenNote = "Hidden above by the local privacy gateway, in reading order (a small box shows only the first 4 digits): "

// MaskFiles soumet chaque pièce jointe à check, remplace les pièces noircies et donne leurs repères en toutes lettres juste après, puisqu'un repère dessiné se lit mal.
func MaskFiles(b []byte, check func(File) Checked) ([]byte, FileReport) {
	var report FileReport
	if !bytes.Contains(b, []byte(`"base64"`)) && !bytes.Contains(b, []byte(`"data:`)) {
		return b, report
	}
	root, err := parse(b)
	if err != nil {
		return b, report
	}
	var edits []edit
	var tokens []string
	verdict := func(f File) (Checked, bool) {
		c := check(f)
		if !c.Read {
			report.Unread = append(report.Unread, Attachment{Kind: f.Kind, Hash: digest(f.Data)})
			return c, false
		}
		report.Read++
		if c.Data == "" {
			return c, false
		}
		report.Hidden++
		if report.Kinds == nil {
			report.Kinds = map[string]int{}
		}
		report.Kinds[f.Kind]++
		tokens = append(tokens, c.Tokens...)
		return c, true
	}
	var walk func(n *node)
	walk = func(n *node) {
		switch n.kind {
		case 's':
			if opaqueData(n.text) {
				head, data, _ := strings.Cut(n.text, ",")
				media, _, _ := strings.Cut(strings.TrimPrefix(head, "data:"), ";")
				if c, hidden := verdict(File{Kind: attachmentKind(media), Media: media, Data: data}); hidden {
					edits = append(edits, edit{n.start, n.end, `"data:` + c.Media + `;base64,` + c.Data + `"`})
				}
			}
		case 'a':
			for _, v := range n.values {
				tokens = nil
				walk(v)
				if len(tokens) > 0 && v.kind == 'o' {
					edits = append(edits, edit{v.end, v.end, `,{"type":"` + textType(v) + `","text":` + string(encode(hiddenNote+strings.Join(tokens, ", "))) + `}`})
				}
				tokens = nil
			}
		case 'o':
			kind, media, data := n.field("type"), n.field("media_type"), n.field("data")
			if kind != nil && kind.text == "base64" && media != nil && data != nil && data.kind == 's' {
				if c, hidden := verdict(File{Kind: attachmentKind(media.text), Media: media.text, Data: data.text}); hidden {
					edits = append(edits, edit{n.start, n.end, `{"type":"base64","media_type":"` + c.Media + `","data":"` + c.Data + `"}`})
				}
				return
			}
			for _, v := range n.values {
				walk(v)
			}
		}
	}
	walk(root)
	if len(edits) == 0 {
		return b, report
	}
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		out.Write(b[pos:e.start])
		out.WriteString(e.text)
		pos = e.end
	}
	out.Write(b[pos:])
	return out.Bytes(), report
}

func textType(block *node) string {
	if t := block.field("type"); t != nil && strings.HasPrefix(t.text, "input_") {
		return "input_text"
	}
	return "text"
}
