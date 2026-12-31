package gateway

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

type guarded struct {
	home, secret, url string
	g                 *Gateway
	upstream          []string
}

func guard(t *testing.T, legacy time.Duration) *guarded {
	t.Helper()
	p := &guarded{home: t.TempDir()}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		p.upstream = append(p.upstream, r.URL.RequestURI()+" "+string(raw))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(up.Close)
	if err := access.OpenLegacy(p.home, time.Now().Add(legacy)); err != nil {
		t.Fatal(err)
	}
	g, err := New(Config{Upstream: up.URL, Home: p.home, Protect: true})
	if err != nil {
		t.Fatal(err)
	}
	g.caller = nil
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	p.g, p.url, p.secret = g, server.URL, access.Read(p.home)
	return p
}

func (p *guarded) post(t *testing.T, path, text string) (int, string) {
	t.Helper()
	resp, err := http.Post(p.url+path, "application/json", strings.NewReader(`{"messages":[{"role":"user","content":"`+text+`"}],"metadata":{"user_id":"x_session_abc"}}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestOnlyTheSecretAddressIsServed(t *testing.T) {
	for name, c := range map[string]struct {
		legacy   time.Duration
		path     func(secret string) string
		stranger bool
		status   int
	}{
		"secret":                  {-time.Hour, func(s string) string { return "/" + s + "/v1/messages" }, false, 200},
		"no secret":               {-time.Hour, func(string) string { return "/v1/messages" }, false, 403},
		"wrong secret":            {time.Hour, func(string) string { return "/" + strings.Repeat("0", 64) + "/v1/messages" }, false, 403},
		"old address for a week":  {time.Hour, func(string) string { return "/v1/messages" }, false, 200},
		"old address, other user": {time.Hour, func(string) string { return "/v1/messages" }, true, 403},
	} {
		p := guard(t, c.legacy)
		if c.stranger {
			p.g.caller = func(*http.Request) bool { return false }
		}
		status, _ := p.post(t, c.path(p.secret), "password=Sup3rS3cretValue99")
		if status != c.status || (len(p.upstream) == 1) != (c.status == 200) {
			t.Errorf("%s: %d, relayed %v", name, status, p.upstream)
		}
		if tables, _ := os.ReadDir(filepath.Join(p.home, "tables")); c.status != 200 && len(tables) != 0 {
			t.Errorf("%s: a value was kept", name)
		}
	}
}

func TestTheSecretNeverLeaves(t *testing.T) {
	p := guard(t, -time.Hour)
	_, answer := p.post(t, "/"+p.secret+"/v1/messages", "ANTHROPIC_BASE_URL="+p.url+"/"+p.secret)
	if len(p.upstream) != 1 || strings.Contains(p.upstream[0], p.secret) || strings.Contains(answer, p.secret) {
		t.Fatal("sent upstream or answered:", p.upstream)
	}
	p.g.usage.checkpoint()
	filepath.WalkDir(p.home, func(path string, d fs.DirEntry, err error) error {
		if raw, _ := os.ReadFile(path); !d.IsDir() && d.Name() != access.SecretFile && strings.Contains(string(raw), p.secret) {
			t.Error("written in", path)
		}
		return err
	})
}

func TestHealthzProvesWithoutTellingMore(t *testing.T) {
	p := guard(t, -time.Hour)
	get := func(path string) string {
		resp, err := http.Get(p.url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return strings.TrimSpace(string(raw))
	}
	if got := get("/healthz"); got != `{"status":"ok"}` {
		t.Error("bare:", got)
	}
	addr := strings.TrimPrefix(p.url, "http://")
	if !access.Proves(p.url, p.secret, time.Second) || access.Proves(p.url, strings.Repeat("0", 64), time.Second) {
		t.Error("proof of", addr)
	}
}
