package gateway

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

func TestDayMaskedCountsEachValueOnce(t *testing.T) {
	log := filepath.Join(t.TempDir(), "status.log")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	os.WriteFile(log+".1", []byte(`{"time":"2026-12-21T23:00:00Z","session":"a","mask_ms":900,"masked":{"SECRET":50}}
{"time":"2026-12-22T01:00:00Z","session":"a","mask_ms":10,"masked":{"SECRET":3,"EMAIL":1}}
`), 0o600)
	os.WriteFile(log, []byte(`{"time":"2026-12-22T02:00:00Z","session":"a","mask_ms":20,"masked":{"SECRET":4},"unmasked":{"image":2},"files":{"read":5,"hidden":3,"image":2,"PDF":1}}
pas du JSON
{"time":"2026-12-22T03:00:00Z","session":"b","mask_ms":30,"masked":{"SECRET":1,"EMAIL":5},"files":{"read":2,"hidden":0}}
`), 0o600)
	path := filepath.Join(t.TempDir(), DayFile)
	account := mask.Entry{Token: "SZ_EMAIL_000000000001", Kind: mask.Email}
	other := mask.Entry{Token: "SZ_EMAIL_000000000002", Kind: mask.Email}
	secret := mask.Entry{Token: "SZ_SECRET_000000000003", Kind: mask.Secret}
	yesterday := newMaskedDay(path, now.Add(-24*time.Hour))
	if err := yesterday.add([]mask.Entry{other, secret}, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for range 4000 {
		if err := yesterday.add([]mask.Entry{account}, now); err != nil {
			t.Fatal(err)
		}
	}
	restarted := newMaskedDay(path, now)
	if err := restarted.add([]mask.Entry{account, other, secret}, now); err != nil {
		t.Fatal(err)
	}
	masked, visible, median := DayMasked(path, log, now)
	if !slices.Equal(masked, []KindCount{{"EMAIL", 2}, {"SECRET", 1}, {"image", 2}, {"PDF", 1}}) || !slices.Equal(visible, []KindCount{{"image", 2}}) || median != 20 {
		t.Fatalf("masqué %v, en clair %v, médiane %v", masked, visible, median)
	}
}
