package service

import (
	"os"
	"path/filepath"
	"testing"
)

func purgeable(t *testing.T) Service {
	user := t.TempDir()
	s := Service{Addr: "127.0.0.1:1", UserHome: user, Home: filepath.Join(user, ".solyzon", "privacy-gateway"), OS: "linux",
		Run: func(string, ...string) ([]byte, error) { return nil, nil }}
	return s
}

func put(path string) {
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("x"), 0o600)
}

func TestPurgeLeavesNothingAndRunsTwice(t *testing.T) {
	s := purgeable(t)
	for _, name := range []string{"key", "key.damaged-1", "tables/a.bin", "usage/none.db", "usage.db", "sessions/a.json", "status.log", "bin/privacy-gateway"} {
		put(filepath.Join(s.Home, name))
	}
	if err := SetBaseURL(s.Settings(), s.URL()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		left, err := s.Purge()
		if err != nil || len(left) != 0 {
			t.Fatal(left, err)
		}
		if _, err := os.Lstat(s.Home); !os.IsNotExist(err) {
			t.Fatal("state folder left", err)
		}
		if url, _ := BaseURL(s.Settings()); url != "" {
			t.Fatal("still wired:", url)
		}
	}
}

func TestPurgeRefusesALink(t *testing.T) {
	for name, link := range map[string]func(Service) string{
		"state folder":   func(s Service) string { return s.Home },
		"solyzon folder": func(s Service) string { return filepath.Dir(s.Home) },
	} {
		s := purgeable(t)
		elsewhere := t.TempDir()
		kept := filepath.Join(elsewhere, "privacy-gateway", "kept")
		put(kept)
		target := elsewhere
		if name == "state folder" {
			target = filepath.Dir(kept)
		}
		os.MkdirAll(filepath.Dir(link(s)), 0o700)
		if err := os.Symlink(target, link(s)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Purge(); err == nil {
			t.Error(name, ": accepted")
		}
		if _, err := os.Stat(kept); err != nil {
			t.Error(name, ": removed through the link", err)
		}
	}
}
