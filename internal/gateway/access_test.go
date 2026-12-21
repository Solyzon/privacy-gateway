package gateway

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOnlyLocalToolsAreServed(t *testing.T) {
	srv, up, _ := start(t)
	cases := map[string]struct {
		host, origin string
		status       int
	}{
		"local tool":       {"", "", http.StatusOK},
		"localhost":        {"localhost:8787", "", http.StatusOK},
		"local page":       {"", "http://localhost:3000", http.StatusOK},
		"rebound domain":   {"attacker.example.net:8787", "", http.StatusForbidden},
		"foreign page":     {"", "https://attacker.example.net", http.StatusForbidden},
		"sandboxed iframe": {"", "null", http.StatusForbidden},
	}
	for name, c := range cases {
		req, _ := http.NewRequest("POST", srv.URL+"/v1/messages", strings.NewReader(requestBody(false)))
		if c.host != "" {
			req.Host = c.host
		}
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		before := len(up.bodies)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		sent := len(up.bodies) > before
		if resp.StatusCode != c.status || sent != (c.status == http.StatusOK) {
			t.Errorf("%s: status %d, sent upstream %v", name, resp.StatusCode, sent)
		}
	}
}

func TestDamagedKeyIsKeptAside(t *testing.T) {
	home := t.TempDir()
	first, err := LoadKey(home)
	if err != nil || len(first) != 32 {
		t.Fatalf("no key created: %d bytes %v", len(first), err)
	}
	os.WriteFile(filepath.Join(home, "key"), first[:10], 0o600)
	second, err := LoadKey(home)
	if err != nil || len(second) != 32 {
		t.Fatalf("no key created after damage: %d bytes %v", len(second), err)
	}
	kept, _ := filepath.Glob(filepath.Join(home, "key"+DamagedKey+"*"))
	if len(kept) != 1 {
		t.Fatalf("damaged key lost: %v", kept)
	}
	if raw, _ := os.ReadFile(kept[0]); string(raw) != string(first[:10]) {
		t.Fatal("damaged key altered")
	}
	third, _ := LoadKey(home)
	if string(third) != string(second) {
		t.Fatal("the new key does not survive a restart")
	}
}

func TestMaintenancePrunesOldTables(t *testing.T) {
	dir := t.TempDir()
	tbl, err := newTables(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	old, recent := filepath.Join(dir, "old.bin"), filepath.Join(dir, "recent.bin")
	os.WriteFile(old, []byte("x"), 0o600)
	os.WriteFile(recent, []byte("x"), 0o600)
	os.Chtimes(old, time.Now(), time.Now().Add(-tableMaxAge-time.Hour))
	tbl.prune()
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old table kept")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatal("recent table removed")
	}
}
