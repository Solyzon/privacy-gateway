package gateway

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

// choices garde les décisions de l'utilisateur (valeurs à toujours masquer, sessions en bypass), chiffrées par la clé de la machine et relues dès que le fichier change.
type choices struct {
	path string
	aead cipher.AEAD

	mu    sync.Mutex
	stamp time.Time
	list  []mask.Choice
	ready map[string]*mask.Choices
}

var errChoices = errors.New("liste de valeurs illisible")

const choicesLabel = "choices"

func choicesPath(home string) string { return filepath.Join(home, "choices.bin") }

func (c *choices) load() error {
	info, err := os.Stat(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		c.stamp, c.list, c.ready = time.Time{}, nil, nil
		return nil
	}
	if err != nil {
		return err
	}
	if info.ModTime().Equal(c.stamp) {
		return nil
	}
	sealed, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	if len(sealed) < c.aead.NonceSize() {
		return errChoices
	}
	plain, err := c.aead.Open(nil, sealed[:c.aead.NonceSize()], sealed[c.aead.NonceSize():], []byte(choicesLabel))
	if err != nil {
		return errChoices
	}
	var list []mask.Choice
	if json.Unmarshal(plain, &list) != nil {
		return errChoices
	}
	c.stamp, c.list, c.ready = info.ModTime(), list, map[string]*mask.Choices{}
	return nil
}

// apply donne à la table les décisions valables maintenant pour les messages, et celles du début de la session pour le prompt système.
// open dit que la session est en bypass, until jusqu'à quand, zéro pour toute la session.
func (c *choices) apply(table *mask.Table, session string, now time.Time) (open bool, until int64, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return false, 0, err
	}
	if len(c.list) == 0 {
		return false, 0, nil
	}
	table.Choose(c.at(time.UnixMilli(table.Since()), session), c.at(now, session))
	endless := false
	for _, x := range c.list {
		if x.Bypass() && x.Active(now, session) {
			open, endless, until = true, endless || x.Until == 0, max(until, x.Until)
		}
	}
	if endless {
		until = 0
	}
	return open, until, nil
}

func (c *choices) at(when time.Time, session string) *mask.Choices {
	key := make([]byte, len(c.list))
	var active []mask.Choice
	for i, choice := range c.list {
		key[i] = '0'
		if choice.Active(when, session) {
			key[i] = '1'
			active = append(active, choice)
		}
	}
	found, ok := c.ready[string(key)]
	if !ok {
		found = mask.NewChoices(active)
		c.ready[string(key)] = found
	}
	return found
}

func (c *choices) save() error {
	plain, err := json.Marshal(c.list)
	if err != nil {
		return err
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", c.path, os.Getpid())
	if err := os.WriteFile(tmp, c.aead.Seal(nonce, nonce, plain, []byte(choicesLabel)), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Choices est la liste ouverte par la ligne de commande.
type Choices struct{ c *choices }

func OpenChoices(home string) (*Choices, error) {
	key, err := LoadKey(home)
	if err != nil {
		return nil, err
	}
	t, err := newTables(filepath.Join(home, "tables"), key)
	if err != nil {
		return nil, err
	}
	return &Choices{&choices{path: choicesPath(home), aead: t.aead}}, nil
}

// Active rend les décisions en cours, dans l'ordre où elles ont été prises.
func (c *Choices) Active(now time.Time) ([]mask.Choice, error) {
	if err := c.c.load(); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(c.c.list), func(x mask.Choice) bool { return !x.Active(now, x.Session) }), nil
}

// Add remplace la décision en cours sur la même valeur, ou le bypass en cours de la même session. Une décision finie reste 30 jours, le temps que finissent les sessions commencées avec elle.
func (c *Choices) Add(choice mask.Choice) error {
	if err := c.end(time.UnixMilli(choice.Added), func(x mask.Choice) bool { return x.Value == choice.Value && x.Session == choice.Session }); err != nil {
		return err
	}
	c.c.list = append(c.c.list, choice)
	return c.c.save()
}

func (c *Choices) Forget(choice mask.Choice, now time.Time) error {
	if err := c.end(now, func(x mask.Choice) bool { return x == choice }); err != nil {
		return err
	}
	return c.c.save()
}

func (c *Choices) end(now time.Time, which func(mask.Choice) bool) error {
	if err := c.c.load(); err != nil {
		return err
	}
	kept := c.c.list[:0:0]
	for _, x := range c.c.list {
		if x.Ended == 0 && which(x) {
			x.Ended = now.UnixMilli()
		}
		last := max(x.Ended, x.Until)
		if last == 0 || now.Sub(time.UnixMilli(last)) < tableMaxAge {
			kept = append(kept, x)
		}
	}
	c.c.list = kept
	return nil
}

// Reset repart d'une liste vide, même quand l'ancienne est illisible.
func (c *Choices) Reset() error {
	if err := os.Remove(c.c.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (e *logEntry) addBypass(passed map[mask.Kind]int) {
	if len(passed) == 0 {
		return
	}
	e.Bypass = map[string]int{}
	for kind, n := range passed {
		e.Bypass[string(kind)] = n
	}
}
