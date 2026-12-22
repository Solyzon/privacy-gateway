package gateway

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDayStatsCountsOnlyTheLocalDay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "usage.db")
	l, err := openUsage(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	add := func(ago time.Duration, session string, status, output int, message string) {
		e := usageEntry{Method: "POST", Path: "/v1/messages", Session: session, Status: status, Ms: 3000, FirstByteMs: 1000, ConnectMs: 5,
			RemoteAddr: "160.79.104.10:443", Model: "claude-opus-5-6", Error: message,
			Usage: map[string]any{"input_tokens": 1000000.0, "output_tokens": float64(output)}}
		if err := l.insert(e, now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	add(13*time.Hour, "yesterday", 200, 9000, "")
	add(2*time.Hour, "a", 200, 200, "")
	add(time.Minute, "a", 200, 400, "")
	add(2*time.Minute, "b", 529, 0, "overloaded")
	add(2*time.Hour-time.Second, "a", 499, 0, "")
	prices := filepath.Join(dir, "models.json")
	os.WriteFile(prices, []byte(`{"prices":{"claude-opus-5-6":{"input":4,"cache_read":0.2,"output":20}}}`), 0o600)

	got, err := DayStats(path, prices, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Requests != 4 || got.Errors != 1 || got.Output != 600 || got.Sessions != 2 || got.ActiveSessions != 2 || got.PerMinute != 0.4 {
		t.Fatalf("totaux inattendus : %+v", got)
	}
	if got.TokensPerSecond != 150 || got.ConnectMS != 5 {
		t.Fatalf("débit inattendu : %+v", got)
	}
	if len(got.Hours) != 2 || got.Hours[0].Hour != 10 || got.Hours[1].Errors != 1 {
		t.Fatalf("heures inattendues : %+v", got.Hours)
	}
	if len(got.LastErrors) != 1 || got.LastErrors[0].Status != 529 || len(got.Endpoints) != 1 || got.Endpoints[0].Requests != 4 {
		t.Fatalf("erreurs ou adresses inattendues : %+v", got)
	}
	if got.Cost == nil || math.Abs(*got.Cost-16.012) > 1e-9 || math.Abs(*got.CostAtMidnight-32.024) > 1e-9 {
		t.Fatalf("coût inattendu : %v", got.Cost)
	}
	if got, err := DayStats(path, filepath.Join(dir, "absent.json"), now); err != nil || got.Cost != nil {
		t.Fatalf("sans prix le coût est absent : %v %v", got.Cost, err)
	}
}
