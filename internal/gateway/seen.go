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

// SeenImage est une image ou un PDF dont un passage a été caché, tel qu'il est parti. Before est l'original.
type SeenImage struct {
	At     int64             `json:"at"`
	Kind   string            `json:"kind"`
	Read   bool              `json:"read"`
	Hidden map[mask.Kind]int `json:"hidden,omitempty"`
	Sent   []byte            `json:"sent"`
	Before []byte            `json:"before"`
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
	x := SeenImage{At: time.Now().UnixMilli(), Kind: file.Kind, Read: v.checked.Read, Hidden: v.hidden}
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
