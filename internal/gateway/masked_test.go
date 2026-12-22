package gateway

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestDayMaskedKeepsTheHighestCountOfEachSession(t *testing.T) {
	log := filepath.Join(t.TempDir(), "status.log")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	os.WriteFile(log+".1", []byte(`{"time":"2026-12-21T23:00:00Z","session":"a","mask_ms":900,"masked":{"SECRET":50}}
{"time":"2026-12-22T01:00:00Z","session":"a","mask_ms":10,"masked":{"SECRET":3,"EMAIL":1}}
`), 0o600)
	os.WriteFile(log, []byte(`{"time":"2026-12-22T02:00:00Z","session":"a","mask_ms":20,"masked":{"SECRET":4},"unmasked":{"image":2}}
pas du JSON
{"time":"2026-12-22T03:00:00Z","session":"b","mask_ms":30,"masked":{"SECRET":1,"EMAIL":5}}
`), 0o600)
	masked, visible, median := DayMasked(log, now)
	if !slices.Equal(masked, []KindCount{{"EMAIL", 6}, {"SECRET", 5}}) || !slices.Equal(visible, []KindCount{{"image", 2}}) || median != 20 {
		t.Fatalf("masqué %v, en clair %v, médiane %v", masked, visible, median)
	}
}
