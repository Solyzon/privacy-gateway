package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

const (
	shownEmail = "camille" + "@exemple-client.fr"
	otherEmail = "paul.roux" + "@exemple-client.fr"
)

func sent(t *testing.T, url, session string) (int, string) {
	payload := `{"model":"m","system":[{"type":"text","text":"compte ` + shownEmail + `"}],"metadata":{"user_id":"user_a_account_b_session_` + session + `"},"messages":[{"role":"user","content":"DB_PASSWORD=` + secret + `\n` + shownEmail + ` et ` + otherEmail + `, projet Nébuleuse"}]}`
	resp, out := post(t, url, "/v1/messages", payload)
	return resp.StatusCode, out
}

func halves(t *testing.T, payload string) (system, messages string) {
	at, end := strings.Index(payload, `"system":`), strings.Index(payload, `"messages":`)
	if at < 0 || end < at {
		t.Fatalf("unexpected body: %s", payload)
	}
	return payload[at:end], payload[end:]
}

func TestABypassCoversTheMessagesOfItsSessionOnly(t *testing.T) {
	srv, up, home := start(t)
	list, err := OpenChoices(home)
	if err != nil {
		t.Fatal(err)
	}
	sent(t, srv.URL, "s1")
	now := time.Now()
	for _, c := range []mask.Choice{{Session: "s1"}, {Value: "nebuleuse"}} {
		c.Added = now.UnixMilli()
		if err := list.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(2 * time.Millisecond)
	sent(t, srv.URL, "s1")
	sent(t, srv.URL, "s2")

	firstSystem, first := halves(t, up.bodies[0])
	system, messages := halves(t, up.bodies[1])
	if strings.Contains(first, shownEmail) || !strings.Contains(first, "Nébuleuse") {
		t.Errorf("before any choice: %s", first)
	}
	if system != firstSystem {
		t.Errorf("system changed in an open session:\n%s\n%s", firstSystem, system)
	}
	if !strings.Contains(messages, shownEmail) || !strings.Contains(messages, otherEmail) || strings.Contains(messages, secret) || strings.Contains(messages, "Nébuleuse") {
		t.Errorf("after the choices: %s", messages)
	}
	if _, other := halves(t, up.bodies[2]); strings.Contains(other, shownEmail) || strings.Contains(other, "Nébuleuse") {
		t.Errorf("another session: %s", other)
	}

	warning := filepath.Join(home, "sessions", "s1.bypass")
	if raw, _ := os.ReadFile(warning); string(raw) != `{"text":"2 e-mails","until":0}` {
		t.Errorf("status line warning: %s", raw)
	}
	log, _ := os.ReadFile(filepath.Join(home, "status.log"))
	if !strings.Contains(string(log), `"bypass":{"EMAIL":2}`) || strings.Contains(string(log), shownEmail) {
		t.Errorf("status.log: %s", log)
	}
	sealed, _ := os.ReadFile(filepath.Join(home, "choices.bin"))
	if len(sealed) == 0 || strings.Contains(string(sealed), shownEmail) {
		t.Error("choices stored in clear")
	}

	active, _ := list.Active(time.Now())
	if err := list.Forget(active[0], time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	sent(t, srv.URL, "s1")
	if _, messages := halves(t, up.bodies[3]); strings.Contains(messages, shownEmail) {
		t.Errorf("still in clear once the bypass is over: %s", messages)
	}
	if _, err := os.Stat(warning); err == nil {
		t.Error("the status line still warns once the bypass is over")
	}
}

func TestUnreadableChoicesStopTheRequest(t *testing.T) {
	srv, up, home := start(t)
	if err := os.WriteFile(filepath.Join(home, "choices.bin"), []byte(strings.Repeat("x", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, out := sent(t, srv.URL, "s1"); status != 403 || len(up.bodies) != 0 {
		t.Fatalf("status %d, %d sent: %s", status, len(up.bodies), out)
	}
}
