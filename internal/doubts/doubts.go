// Package doubts tient le journal des passages laissés en clair malgré un doute : leur forme et leur endroit, jamais leur valeur.
package doubts

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	File   = "doubts.jsonl"
	maxAge = 60 * 24 * time.Hour
	limit  = 20000

	// Hidden, Shown et Bypass viennent de l'utilisateur : une valeur qu'il a dû cacher lui-même, une autre masquée à tort, une session où le masquage gênait.
	Hidden = "hide"
	Shown  = "show"
	Bypass = "bypass"
	// Unknown est un repère écrit dans la conversation que la passerelle n'a jamais donné : déformé, ou venu d'ailleurs.
	Unknown = "placeholder"
)

// Entry décrit un doute. Where est l'empreinte à clé du texte ou de l'image, assez pour le retrouver dans l'historique de ce poste.
type Entry struct {
	At      int64  `json:"at"`
	Version string `json:"version"`
	Session string `json:"session,omitempty"`
	Where   string `json:"where,omitempty"`
	Reason  string `json:"reason"`
	Kind    string `json:"kind,omitempty"`
	Label   string `json:"label,omitempty"`
	Shape   string `json:"shape,omitempty"`
	Sample  string `json:"sample,omitempty"`
	Count   int    `json:"count"`
	Masked  int    `json:"masked,omitempty"`
}

// Same dit que deux doutes ont la même cause, où qu'ils soient.
func (e Entry) Same(x Entry) bool {
	return e.Reason == x.Reason && e.Kind == x.Kind && e.Label == x.Label && e.Shape == x.Shape
}

func (e Entry) id() string {
	return strings.Join([]string{e.Where, e.Session, e.Reason, e.Kind, e.Label, e.Shape}, "\x00")
}

func Where(key []byte, text string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("doubt\x00"))
	mac.Write([]byte(text))
	return hex.EncodeToString(mac.Sum(nil)[:8])
}

type Store struct {
	path string
	mu   sync.Mutex
	seen map[string]bool
}

func Read(home string) ([]Entry, error) {
	raw, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	lines := bufio.NewScanner(bytes.NewReader(raw))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var e Entry
		if json.Unmarshal(lines.Bytes(), &e) == nil && e.Reason != "" {
			out = append(out, e)
		}
	}
	return out, lines.Err()
}

// Open relit le journal et en retire ce qui a plus de 60 jours.
func Open(home string, now time.Time) (*Store, error) {
	all, err := Read(home)
	if err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(home, File), seen: map[string]bool{}}
	kept := slices.DeleteFunc(slices.Clone(all), func(e Entry) bool { return now.Sub(time.UnixMilli(e.At)) > maxAge })
	kept = kept[max(0, len(kept)-limit/2):]
	if len(kept) < len(all) {
		tmp := s.path + ".tmp"
		if err := os.WriteFile(tmp, encode(kept), 0o600); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, s.path); err != nil {
			return nil, err
		}
	}
	for _, e := range kept {
		s.seen[e.id()] = true
	}
	return s, nil
}

// Add ajoute les doutes pas encore notés au même endroit.
func (s *Store) Add(entries ...Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries = slices.DeleteFunc(entries, func(e Entry) bool { return s.seen[e.id()] })
	if len(entries) == 0 || len(s.seen) >= limit {
		return nil
	}
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(encode(entries))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	for _, e := range entries {
		s.seen[e.id()] = true
	}
	return nil
}

func encode(entries []Entry) []byte {
	var out []byte
	for _, e := range entries {
		line, _ := json.Marshal(e)
		out = append(append(out, line...), '\n')
	}
	return out
}

// Line réunit les doutes de même cause.
type Line struct {
	Entry
	Places   int      `json:"places"`
	Machines []string `json:"machines,omitempty"`
}

// Group rend les causes, la plus fréquente d'abord.
func Group(machine string, entries []Entry) []Line {
	var out []Line
	for _, e := range entries {
		out = merge(out, Line{Entry: e, Places: 1, Machines: []string{machine}})
	}
	return sorted(out)
}

func Merge(lists ...[]Line) []Line {
	var out []Line
	for _, l := range lists {
		for _, x := range l {
			out = merge(out, x)
		}
	}
	return sorted(out)
}

func merge(out []Line, x Line) []Line {
	i := slices.IndexFunc(out, func(y Line) bool { return y.Same(x.Entry) })
	if i < 0 {
		x.Machines = slices.Clone(x.Machines)
		return append(out, x)
	}
	y := &out[i]
	y.Count, y.Places = y.Count+x.Count, y.Places+x.Places
	if x.At > y.At {
		y.At, y.Version = x.At, x.Version
	}
	for _, m := range x.Machines {
		if !slices.Contains(y.Machines, m) {
			y.Machines = append(y.Machines, m)
		}
	}
	return out
}

func sorted(l []Line) []Line {
	slices.SortStableFunc(l, func(a, b Line) int { return b.Count - a.Count })
	return l
}
