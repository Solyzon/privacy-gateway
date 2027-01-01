package service

import (
	"context"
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
			go g.Serve(context.Background(), server, ln, 0)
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

func desktopEnv(t *testing.T, s Service) (proxy, ca string) {
	t.Helper()
	_, env, err := envOf(s.Settings())
	if err != nil {
		t.Fatal(err)
	}
	return text(env, ProxyKey), text(env, CAKey)
}

// Casse vue : un proxy d'entreprise écrasé, ou des réglages oubliés qui couperaient l'application après une désinstallation.
func TestTheDesktopAppIsWiredOnlyWhenItsProxyIsFree(t *testing.T) {
	s := installable(t, free(t), true)
	os.MkdirAll(filepath.Join(s.UserHome, "Library", "Application Support", "Claude"), 0o700)
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	proxy, ca := desktopEnv(t, s)
	if used, hole := s.DesktopHole(); !used || hole != "" || proxy != s.ProxyURL() || ca != s.caPath() {
		t.Fatal("not wired:", access.Redact(proxy), ca, hole)
	}
	if strings.Contains(access.Redact(proxy), access.Read(s.Home)) {
		t.Fatal("the secret of the proxy is shown")
	}
	if err := s.unwireDesktop(); err != nil {
		t.Fatal(err)
	}
	if proxy, ca := desktopEnv(t, s); proxy != "" || ca != "" {
		t.Fatal("left behind:", access.Redact(proxy), ca)
	}
	setEnv(s.Settings(), [2]string{ProxyKey, "http://proxy.example:3128"})
	if err := s.wireDesktop(); err != nil {
		t.Fatal(err)
	}
	if proxy, ca := desktopEnv(t, s); proxy != "http://proxy.example:3128" || ca != "" {
		t.Fatal("foreign proxy replaced:", proxy, ca)
	}
	if _, hole := s.DesktopHole(); hole == "" {
		t.Fatal("foreign proxy not reported")
	}
}

func TestAProxyThatDoesNotAnswerLeavesTheDesktopAppAlone(t *testing.T) {
	s := installable(t, free(t), false)
	os.MkdirAll(filepath.Join(s.UserHome, "Library", "Application Support", "Claude"), 0o700)
	if err := s.wireDesktop(); err == nil {
		t.Fatal("wired without a proxy")
	}
	if proxy, _ := desktopEnv(t, s); proxy != "" {
		t.Fatal("wired to", access.Redact(proxy))
	}
}
