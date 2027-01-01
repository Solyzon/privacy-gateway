package gateway

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

const (
	seenPath  = "/seen"
	seenCount = 12
	seenBytes = 32 << 20
)

// SeenImage est une image ou un PDF dont un passage a été caché, tel qu'il est parti. Before est l'original.
type SeenImage struct {
	At     int64             `json:"at"`
	Kind   string            `json:"kind"`
	Read   bool              `json:"read"`
	Hidden map[mask.Kind]int `json:"hidden,omitempty"`
	Sent   []byte            `json:"sent"`
	Before []byte            `json:"before"`
	Spots  []Spot            `json:"spots,omitempty"`
}

// Spot est un passage que l'utilisateur peut corriger dans la fenêtre : caché quand Kind est donné, sinon lisible. Sa place va de 0 à 1, l'origine en haut à gauche.
// Value reste vide pour un secret ou une valeur toujours masquée, que rien ne rend lisible.
type Spot struct {
	Page  int       `json:"page"`
	X     float64   `json:"x"`
	Y     float64   `json:"y"`
	W     float64   `json:"w"`
	H     float64   `json:"h"`
	Kind  mask.Kind `json:"kind,omitempty"`
	Value string    `json:"value,omitempty"`
}

// hiddenSpots situe un passage caché. Son repère compte en caractères, les cases en octets.
func hiddenSpots(text vision.Text, box vision.Box, r mask.Record) []Spot {
	letters := []rune(text.Value)
	start := len(string(letters[:box.Start]))
	kind, value := r.Kind, r.Value
	if kind == "" {
		kind = mask.ID
	}
	if kind == mask.Secret || kind == mask.Private {
		value = ""
	}
	return spots(text, mask.Passage{Start: start, End: start + len(string(letters[box.Start:box.End]))}, kind, value)
}

// spots situe un passage d'un texte lu, un par case qu'il touche.
func spots(text vision.Text, p mask.Passage, kind mask.Kind, value string) []Spot {
	var out []Spot
	for _, c := range text.Cells {
		start, end := max(p.Start, c.Start), min(p.End, c.End)
		if start >= end || text.Width == 0 || text.Height == 0 {
			continue
		}
		letter := c.W / float64(c.End-c.Start)
		out = append(out, Spot{text.Page, (c.X + letter*float64(start-c.Start)) / text.Width, c.Y / text.Height, letter * float64(end-start) / text.Width, c.H / text.Height, kind, value})
	}
	return out
}

// seen garde les dernières images masquées, en mémoire seulement, pour que l'utilisateur voie ce que le modèle a reçu.
type seen struct {
	mu   sync.Mutex
	list []SeenImage
}

func (s *seen) add(file body.File, v verdict) {
	if s == nil || v.checked.Data == "" {
		return
	}
	x := SeenImage{At: time.Now().UnixMilli(), Kind: file.Kind, Read: v.checked.Read, Hidden: v.hidden, Spots: v.spots}
	var err error
	if x.Before, err = base64.StdEncoding.DecodeString(file.Data); err != nil {
		return
	}
	if x.Sent, err = base64.StdEncoding.DecodeString(v.checked.Data); err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append([]SeenImage{x}, s.list...)
	size := 0
	for i, held := range s.list {
		if size += len(held.Sent) + len(held.Before); i >= seenCount || i > 0 && size > seenBytes {
			s.list = slices.Clone(s.list[:i])
			break
		}
	}
}

func (s *seen) serve(w http.ResponseWriter) {
	s.mu.Lock()
	list := slices.Clone(s.list)
	s.mu.Unlock()
	if list == nil {
		list = []SeenImage{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(list)
}
