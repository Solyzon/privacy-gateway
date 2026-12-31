package service

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/release"
)

const brokenBinary = "#!/bin/sh\nexit 1\n"

func published(t *testing.T, version string, requests *int) (Updater, *[]string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(brokenBinary))
	id := release.Project + ":1"
	m := release.Manifest{Project: release.Project, Version: version, Channel: release.Channel, KeyID: id,
		ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339),
		Files:     []release.File{{Name: "privacy-gateway-any", OS: "any", Arch: "any", Size: int64(len(brokenBinary)), SHA256: hex.EncodeToString(sum[:]), KeyID: id}}}
	m.Files[0].Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, m.FileMessage(m.Files[0])))
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, m.Message()))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		if r.URL.Path == "/stable.json" {
			json.NewEncoder(w).Encode(m)
			return
		}
		w.Write([]byte(brokenBinary))
	}))
	t.Cleanup(server.Close)
	old := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(old.Close)
	calls := &[]string{}
	s := Service{Label: "test", Addr: strings.TrimPrefix(old.URL, "http://"), Home: filepath.Join(t.TempDir(), "state"), UserHome: t.TempDir(), OS: "darwin"}
	s.Run = func(name string, args ...string) ([]byte, error) {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		if name == s.Binary() {
			return []byte("privacy-gateway 0.11.0\n"), nil
		}
		if filepath.Base(name) == release.Project {
			return exec.Command(name, args...).CombinedOutput()
		}
		return nil, nil
	}
	os.MkdirAll(filepath.Dir(s.Binary()), 0o700)
	os.WriteFile(s.Binary(), []byte("old"), 0o700)
	u := s.Updater("0.11.0")
	u.Source.Base, u.Source.Transport = server.URL, server.Client().Transport
	u.Keys = map[string]ed25519.PublicKey{id: public}
	return u, calls
}

func TestABinaryThatDoesNotStartLeavesTheOldOne(t *testing.T) {
	requests := 0
	u, calls := published(t, "0.12.0", &requests)
	if _, err := u.Run(context.Background(), UpdateApply); err == nil {
		t.Fatal("a broken binary was installed")
	}
	if raw, _ := os.ReadFile(u.Service.Binary()); string(raw) != "old" || !Healthy(u.Service.URL()) {
		t.Fatalf("the old gateway was touched: %q", raw)
	}
	for _, c := range *calls {
		if strings.Contains(c, "bootout") {
			t.Fatal("service stopped:", c)
		}
	}
}

func TestTheNewBinaryInstallsItself(t *testing.T) {
	requests := 0
	u, calls := published(t, "0.12.0", &requests)
	u.Service.Run = func(name string, args ...string) ([]byte, error) {
		*calls = append(*calls, filepath.Base(name)+" "+strings.Join(args, " "))
		return []byte("privacy-gateway 0.11.0\n"), nil
	}
	if _, err := u.Run(context.Background(), UpdateApply); err != nil || !slices.Contains(*calls, release.Project+" install --keep-wiring") {
		t.Fatal(*calls, err)
	}
}

func TestUpdateDoesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		version string
		mode    UpdateMode
		prepare func(Updater)
		asked   int
		due     bool
	}{
		"managed by sz":   {"0.12.0", UpdateUnattended, func(u Updater) { os.WriteFile(u.Service.managedFile(), []byte("sz\n"), 0o600) }, 0, false},
		"turned off":      {"0.12.0", UpdateUnattended, func(u Updater) { u.Service.SetAutoUpdate(false) }, 0, false},
		"check only":      {"0.12.0", UpdateCheck, func(Updater) {}, 1, true},
		"already current": {"0.11.0", UpdateApply, func(Updater) {}, 1, false},
		"older published": {"0.10.0", UpdateApply, func(Updater) {}, 1, false},
	} {
		requests := 0
		u, _ := published(t, c.version, &requests)
		c.prepare(u)
		got, err := u.Run(context.Background(), c.mode)
		if err != nil || got.Due != c.due || requests != c.asked {
			t.Errorf("%s: due %v, %d requests, %v", name, got.Due, requests, err)
		}
	}
	requests := 0
	u, _ := published(t, "0.12.0", &requests)
	u.Keys = nil
	if _, err := u.Run(context.Background(), UpdateApply); err != ErrNoKeys || requests != 0 {
		t.Errorf("no key: %v, %d requests", err, requests)
	}
}
