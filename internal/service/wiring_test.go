package service

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Solyzon/privacy-gateway/internal/access"
	"github.com/Solyzon/privacy-gateway/internal/gateway"
)

func installable(t *testing.T, addr string, starts bool) Service {
	t.Helper()
	user := t.TempDir()
	s := Service{Label: "test", Addr: addr, UserHome: user, Home: filepath.Join(user, ".solyzon", "privacy-gateway"), OS: "darwin"}
	s.Source = s.Binary()
	s.Run = func(_ string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "print" {
			return nil, errors.New("not loaded")
		}
		if len(args) > 0 && args[0] == "bootstrap" && starts {
			g, err := gateway.New(gateway.Config{Upstream: "http://127.0.0.1:1", Home: s.Home, Protect: true})
			if err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp", savedAddr(s.Home, addr))
			if err != nil {
				t.Fatal(err)
			}
			server := &http.Server{Handler: g}
			go server.Serve(ln)
			t.Cleanup(func() { server.Close() })
		}
		return nil, nil
	}
	put(s.Binary())
	return s
}

func somebodyElse(t *testing.T) (addr string, heard *[]string) {
	heard = &[]string{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*heard = append(*heard, r.URL.String())
		w.Write([]byte(`{"status":"ok","proof":"00"}`))
	}))
	t.Cleanup(other.Close)
	return strings.TrimPrefix(other.URL, "http://"), heard
}

func TestASecondPersonGetsAnotherPortAndItsOwnProxy(t *testing.T) {
	taken, heard := somebodyElse(t)
	s := installable(t, taken, true)
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	mine := savedAddr(s.Home, taken)
	secret := access.Read(s.Home)
	_, was, _ := net.SplitHostPort(taken)
	_, now, _ := net.SplitHostPort(mine)
	if a, b := atoi(was), atoi(now); b <= a {
		t.Fatal("port kept or lower:", mine)
	}
	if url, _ := BaseURL(s.Settings()); url != "http://"+mine+"/"+secret {
		t.Fatal("wired to", url)
	}
	for _, request := range *heard {
		if strings.Contains(request, secret) {
			t.Fatal("the secret reached the other proxy")
		}
	}
	if info, _ := os.Stat(s.Settings()); info.Mode().Perm() != 0o600 {
		t.Fatal("settings readable by others:", info.Mode())
	}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func free(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	return ln.Addr().String()
}

func TestAnInstallThatCannotProveItsProxyWiresNothing(t *testing.T) {
	s := installable(t, free(t), false)
	SetBaseURL(s.Settings(), "https://proxy.example")
	limit := startLimit
	startLimit = 0
	defer func() { startLimit = limit }()
	err := s.Install()
	if err == nil || strings.Contains(err.Error(), access.Read(s.Home)) {
		t.Fatal(err)
	}
	if url, _ := BaseURL(s.Settings()); url != "https://proxy.example" {
		t.Fatal("wired to", url)
	}
}

func TestAnUpdateKeepsWhatWasUnplugged(t *testing.T) {
	s := installable(t, free(t), true)
	plugged, unplugged := s.Settings(), filepath.Join(s.UserHome, ".claude-2", "settings.json")
	put(filepath.Join(s.UserHome, ".claude-2", ".claude.json"))
	os.MkdirAll(filepath.Dir(plugged), 0o700)
	os.WriteFile(plugged, []byte(`{"env":{"ANTHROPIC_BASE_URL":"http://`+s.Addr+`"}}`), 0o600)
	os.WriteFile(unplugged, []byte(`{}`), 0o600)
	os.MkdirAll(filepath.Join(s.UserHome, ".codex"), 0o700)
	s.KeepWiring = true
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	if url, _ := BaseURL(plugged); url != s.URL() {
		t.Fatal("old address not moved:", url)
	}
	if url, _ := BaseURL(unplugged); url != "" {
		t.Fatal("plugged back:", url)
	}
	if _, err := os.Stat(s.CodexConfig()); err == nil {
		t.Fatal("codex plugged")
	}
	if access.LegacyUntil(s.Home).IsZero() {
		t.Fatal("upgrade without a window for the old address")
	}
	if err := s.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if url, _ := BaseURL(plugged); url != "" {
		t.Fatal("still wired:", url)
	}
}

func TestTheOldProxyOfThisPersonKeepsItsPort(t *testing.T) {
	taken, _ := somebodyElse(t)
	s := installable(t, taken, false)
	s.Run = func(string, ...string) ([]byte, error) { return []byte("4242\n"), nil }
	for installed, kept := range map[bool]bool{true: true, false: false} {
		addr, err := s.choosePort(installed)
		if err != nil || (addr == taken) != kept {
			t.Error(installed, addr, err)
		}
	}
}
