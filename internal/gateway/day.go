package gateway

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

const DayFile = "masked-day.json"

// maskedDay retient les repères du jour, jamais les valeurs : le même repère dans mille sessions compte pour une valeur.
type maskedDay struct {
	mu   sync.Mutex
	path string
	day  string
	seen map[string]mask.Kind
}

type dayRecord struct {
	Day    string               `json:"day"`
	Tokens map[string]mask.Kind `json:"tokens"`
}

func dayOf(now time.Time) string { return now.Format(time.DateOnly) }

func readDay(path string, now time.Time) map[string]mask.Kind {
	var r dayRecord
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &r) != nil || r.Day != dayOf(now) || r.Tokens == nil {
		return map[string]mask.Kind{}
	}
	return r.Tokens
}

func newMaskedDay(path string, now time.Time) *maskedDay {
	return &maskedDay{path: path, day: dayOf(now), seen: readDay(path, now)}
}

func (d *maskedDay) add(entries []mask.Entry, now time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := dayOf(now); day != d.day {
		d.day, d.seen = day, map[string]mask.Kind{}
	}
	before := len(d.seen)
	for _, e := range entries {
		d.seen[e.Token] = e.Kind
	}
	if len(d.seen) == before {
		return nil
	}
	raw, err := json.Marshal(dayRecord{Day: d.day, Tokens: d.seen})
	if err != nil {
		return err
	}
	if err := os.WriteFile(d.path+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(d.path+".tmp", d.path)
}
