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
)

const (
	seenPath  = "/seen"
	seenCount = 12
	seenBytes = 32 << 20
)

// SeenImage est une image ou un PDF tel qu'il est parti. Before est l'original, présent seulement si un passage a été caché.
type SeenImage struct {
	At     int64             `json:"at"`
	Kind   string            `json:"kind"`
	Read   bool              `json:"read"`
	Hidden map[mask.Kind]int `json:"hidden,omitempty"`
	Sent   []byte            `json:"sent"`
	Before []byte            `json:"before,omitempty"`
}

// seen garde les dernières images envoyées, en mémoire seulement, pour que l'utilisateur voie ce que le modèle a reçu.
type seen struct {
	mu   sync.Mutex
	list []SeenImage
}

func (s *seen) add(file body.File, v verdict) {
	if s == nil {
		return
	}
	x := SeenImage{At: time.Now().UnixMilli(), Kind: file.Kind, Read: v.checked.Read, Hidden: v.hidden}
	original, err := base64.StdEncoding.DecodeString(file.Data)
	if err != nil {
		return
	}
	x.Sent = original
	if v.checked.Data != "" {
		x.Before = original
		if x.Sent, err = base64.StdEncoding.DecodeString(v.checked.Data); err != nil {
			return
		}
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
