package release

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var now = time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)

func signedManifest(t *testing.T, change func(*Manifest)) (Manifest, map[string]ed25519.PublicKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("good"))
	m := Manifest{Project: Project, Version: "0.12.0", Channel: Channel, Blocked: []string{"0.13.0"}, KeyID: Project + ":1",
		ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
		Files:     []File{{Name: "privacy-gateway-test", OS: "any", Arch: "any", Size: 4, SHA256: hex.EncodeToString(sum[:]), KeyID: Project + ":1"}}}
	m.Files[0].Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, m.FileMessage(m.Files[0])))
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, m.Message()))
	change(&m)
	return m, map[string]ed25519.PublicKey{Project + ":1": public, "sollm:1": public}
}

func TestMessagesAreThoseOfSz(t *testing.T) {
	m := Manifest{Project: "p", Version: "1.2.3", Channel: "stable", Commit: "c", PublishedAt: "a", ExpiresAt: "b", Minimum: "", Blocked: []string{"1.0.0"}, Files: []File{{Name: "n", OS: "macos", Arch: "arm64", Size: 4, SHA256: "s"}}}
	want := "solyzon-package-v1\n\"p\" \"1.2.3\" \"stable\" \"c\" \"a\" \"b\" \"\"\n[\"1.0.0\"]\n[]\n\"n\" \"macos\" \"arm64\" 4 \"s\"\n"
	if got := string(m.Message()); got != want {
		t.Errorf("manifest message %q", got)
	}
	if got := string(m.FileMessage(m.Files[0])); got != "solyzon-package-file-v1\n\"p\" \"1.2.3\" \"n\" \"macos\" \"arm64\" 4 \"s\"\n" {
		t.Errorf("file message %q", got)
	}
}

func TestManifestIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Manifest)
		at     time.Duration
		want   error
	}{
		"as signed":              {func(*Manifest) {}, 0, nil},
		"false signature":        {func(m *Manifest) { m.Version = "0.14.0" }, 0, ErrSignature},
		"file signed for none":   {func(m *Manifest) { m.Files[0].Signature = "" }, 0, ErrSignature},
		"key of another package": {func(m *Manifest) { m.KeyID = "sollm:1" }, 0, ErrSignature},
		"expired":                {func(*Manifest) {}, time.Hour, ErrStale},
	} {
		m, keys := signedManifest(t, c.change)
		if err := m.Verify(keys, now.Add(c.at)); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	public, private, _ := ed25519.GenerateKey(nil)
	other := Manifest{Project: "tools", Version: "1.0.0", Channel: Channel, KeyID: Project + ":1", ExpiresAt: now.Add(time.Hour).Format(time.RFC3339)}
	other.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, other.Message()))
	if err := other.Verify(map[string]ed25519.PublicKey{Project + ":1": public}, now); !errors.Is(err, ErrOther) {
		t.Errorf("another project: %v", err)
	}
}

func TestDueNeverGoesDownUnlessBlocked(t *testing.T) {
	m := Manifest{Version: "0.12.0", Blocked: []string{"0.13.0"}}
	for held, want := range map[string]bool{"0.11.0": true, "0.12.0": false, "0.14.0": false, "0.13.0": true} {
		if got, err := m.Due(held); err != nil || got != want {
			t.Errorf("%s: got %v %v, want %v", held, got, err, want)
		}
	}
}

func TestDownloadKeepsOnlyTheAnnouncedFile(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		ok   bool
	}{
		"as announced": {"good", true},
		"false sha256": {"evil", false},
		"too big":      {"good and more", false},
		"cut short":    {"goo", false},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.UserAgent() != "privacy-gateway/test" {
				t.Errorf("agent %q", r.UserAgent())
			}
			w.Write([]byte(c.body))
		}))
		m, _ := signedManifest(t, func(*Manifest) {})
		dst := filepath.Join(t.TempDir(), "file")
		err := Source{Base: server.URL, Version: "test", Transport: server.Client().Transport}.Download(context.Background(), m.Files[0], dst)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
		if _, statErr := os.Stat(dst); (statErr == nil) != c.ok {
			t.Errorf("%s: file left %v", name, statErr)
		}
		server.Close()
	}
}

func TestOnlyHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(Manifest{}) }))
	defer plain.Close()
	moved := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	defer moved.Close()
	for _, base := range []string{plain.URL, moved.URL} {
		if _, err := (Source{Base: base, Transport: moved.Client().Transport}).Manifest(context.Background()); !errors.Is(err, errInsecure) {
			t.Errorf("%s: %v", base, err)
		}
	}
}
