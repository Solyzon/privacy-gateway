package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Solyzon/privacy-gateway/internal/access"
	"github.com/Solyzon/privacy-gateway/internal/service"
)

func TestNoCommandPrintsTheSecret(t *testing.T) {
	user := t.TempDir()
	svc := service.Service{Label: "test", Addr: "127.0.0.1:1", UserHome: user, Home: filepath.Join(user, ".solyzon", "privacy-gateway"), OS: "darwin",
		Run: func(string, ...string) ([]byte, error) { return []byte("state = running"), nil }}
	secret, err := access.Ensure(svc.Home)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetBaseURL(svc.Settings(), svc.URL()); err != nil {
		t.Fatal(err)
	}
	t.Setenv(service.BaseURLKey, "http://127.0.0.1:2/"+secret)
	for name, command := range map[string]func(){
		"status --json": func() { statusJSON(svc) },
		"status":        func() { statusText(svc) },
		"audit --json":  func() { runAudit(svc, []string{"--json"}) },
		"stats":         func() { stats(svc) },
	} {
		read, write, _ := os.Pipe()
		out := os.Stdout
		os.Stdout = write
		printed := make(chan []byte)
		go func() { raw, _ := io.ReadAll(read); printed <- raw }()
		command()
		write.Close()
		os.Stdout = out
		if got := string(<-printed); got == "" || strings.Contains(got, secret) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
