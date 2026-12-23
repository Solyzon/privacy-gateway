package gateway

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestDayStatsCountsOnlyTheLocalDay(t *testing.T) {
	dir := t.TempDir()
	l, err := openJournal(dir)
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

	got, err := DayStats(dir, prices, nil, now)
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
	if got, err := DayStats(dir, filepath.Join(dir, "absent.json"), nil, now); err != nil || got.Cost != nil {
		t.Fatalf("sans prix le coût est absent : %v %v", got.Cost, err)
	}
}

func named(account string) string {
	return uuidOf[account]
}

var uuidOf = map[string]string{
	"one": first, "two": second, "three": "33333333-3333-4333-8333-333333333333",
	"steady": first, "saved": second, "paused": "33333333-3333-4333-8333-333333333333", "single": "44444444-4444-4444-8444-444444444444",
}

func TestEachAccountKeepsItsOwnQuota(t *testing.T) {
	dir := t.TempDir()
	l, err := openJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	add := func(ago time.Duration, account, week string, reset time.Time) {
		e := usageEntry{Method: "POST", Path: "/v1/messages", Session: account, Status: 200, Model: "claude-opus-5-6",
			Request:         requestFacts([]byte(`{"metadata":{"user_id":"{\"account_uuid\":\"` + named(account) + `\"}"}}`)),
			ResponseHeaders: map[string]string{"anthropic-ratelimit-unified-7d-utilization": week, "anthropic-ratelimit-unified-7d-reset": strconv.FormatInt(reset.Unix(), 10)}}
		if err := l.insert(e, now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	open, closed := now.Add(24*time.Hour), now.Add(-time.Hour)
	add(2*time.Minute, "one", "0.60", open)
	add(time.Minute, "one", "0.65", open)
	add(30*time.Second, "two", "0.15", open)
	add(48*time.Hour, "three", "0.90", closed)

	got, err := DayStats(dir, "", map[string]string{named("one"): "SZ_EMAIL_40c0b1f65c55"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Accounts) != 3 {
		t.Fatalf("comptes inattendus : %+v", got.Accounts)
	}
	one, two, three := got.Accounts[0], got.Accounts[1], got.Accounts[2]
	if one.Email != "SZ_EMAIL_40c0b1f65c55" || one.Requests != 2 || one.Sessions != 1 || *one.Quota7d != 0.65 || one.Reset7d != open.Unix() || one.Quota5h != nil {
		t.Fatalf("premier compte inattendu : %+v", one)
	}
	if two.Requests != 1 || *two.Quota7d != 0.15 {
		t.Fatalf("deuxième compte inattendu : %+v", two)
	}
	if three.Requests != 0 || three.Quota7d != nil {
		t.Fatalf("une fenêtre close ne dit plus rien du quota : %+v", three)
	}
}

func TestPaceTellsWhenTheLimitComesBeforeTheReset(t *testing.T) {
	dir := t.TempDir()
	l, err := openJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	add := func(ago time.Duration, account string, week float64, reset time.Time) {
		e := usageEntry{Method: "POST", Path: "/v1/messages", Session: account, Status: 200, Model: "claude-opus-5-6",
			Request:         requestFacts([]byte(`{"metadata":{"user_id":"{\"account_uuid\":\"` + named(account) + `\"}"}}`)),
			ResponseHeaders: map[string]string{"anthropic-ratelimit-unified-7d-utilization": strconv.FormatFloat(math.Floor(week*100)/100, 'f', 2, 64), "anthropic-ratelimit-unified-7d-reset": strconv.FormatInt(reset.Unix(), 10)}}
		if err := l.insert(e, now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	far, near := now.Add(48*time.Hour), now.Add(3*time.Hour)
	for minute := 0; minute <= 60; minute++ {
		ago := time.Duration(minute) * time.Minute
		add(ago, "steady", 0.505-0.06*float64(minute)/60, far)
		add(ago+time.Second, "saved", 0.505-0.06*float64(minute)/60, near)
		if minute >= 40 {
			add(ago+2*time.Second, "paused", 0.505-0.06*float64(minute-40)/60, far)
		}
	}
	add(time.Minute, "single", 0.20, far)
	got, err := DayStats(dir, "", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Account{}
	for _, a := range got.Accounts {
		byID[a.ID] = a
	}
	if a := byID[named("steady")]; a.Pace7d == nil || math.Abs(*a.Pace7d-0.06) > 0.004 || math.Abs(float64(a.Full7d-now.Unix())/3600-8.3) > 0.7 {
		t.Fatalf("6 %% par heure depuis 50 %% remplissent en un peu plus de 8 heures : %+v", a)
	}
	if a := byID[named("saved")]; a.Pace7d == nil || a.Full7d != 0 {
		t.Fatalf("la remise à zéro arrive avant la limite : %+v", a)
	}
	if a := byID[named("paused")]; a.Pace7d == nil || *a.Pace7d > 0.026 {
		t.Fatalf("les minutes creuses comptent dans le rythme : %+v", a)
	}
	if a := byID[named("single")]; a.Pace7d != nil {
		t.Fatalf("une seule mesure ne donne pas de rythme : %+v", a)
	}
}
