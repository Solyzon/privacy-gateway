package audit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const want = "http://127.0.0.1:8787"

var now = time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)

func healthy(t *testing.T) Env {
	return Env{
		WantURL: want,
		Unwired: func() []string { return nil },
		Running: func() (bool, string) { return true, "agent launchd actif" },
		Healthy: func() bool { return true },
		Connections: func() ([]Conn, error) {
			return []Conn{{PID: "10", Command: "privacy-gateway", Remote: "160.79.104.10"}, {PID: "9", Command: "privacy-gateway", Remote: "160.79.104.10"}}, nil
		},
		AnthropicIPs: func() ([]string, error) { return []string{"160.79.104.10"}, nil },
		OpenAIIPs:    func() ([]string, error) { return []string{"104.18.33.45"}, nil },
		Codex:        func() (bool, string) { return true, "privacy-gateway" },
		GatewayPID:   "10",
		StatusLog:    filepath.Join(t.TempDir(), "status.log"),
		Now:          now,
		LastRequest:  func(string) time.Time { return time.Time{} },
		ClaudeSession: func(string) (string, time.Time, bool) {
			return "", time.Time{}, false
		},
	}
}

func failing(findings []Finding) []string {
	var out []string
	for _, f := range findings {
		if !f.OK {
			out = append(out, f.Check)
		}
	}
	return out
}

func TestHealthyMachineHasNoFinding(t *testing.T) {
	if f := failing(Run(healthy(t))); len(f) != 0 {
		t.Fatalf("unexpected findings %v", f)
	}
}

func TestEachHoleIsReported(t *testing.T) {
	cases := map[string]func(*Env){
		"service":  func(e *Env) { e.Running = func() (bool, string) { return false, "agent launchd absent" } },
		"healthz":  func(e *Env) { e.Healthy = func() bool { return false } },
		"settings": func(e *Env) { e.Unwired = func() []string { return []string{"~/.claude-2/settings.json"} } },
		"codex":    func(e *Env) { e.Codex = func() (bool, string) { return true, "" } },
		"shell":    func(e *Env) { e.ProcessURL = "https://api.anthropic.com" },
		"key":      func(e *Env) { e.DamagedKeys = []string{"key.damaged-1"} },
		"bypass": func(e *Env) {
			e.Connections = func() ([]Conn, error) {
				return []Conn{{PID: "10", Command: "privacy-gateway", Remote: "160.79.104.10"}, {PID: "99", Command: "node", Remote: "160.79.104.10"}}, nil
			}
		},
		"errors": func(e *Env) {
			var lines []string
			for i := range 40 {
				status := 200
				if i%10 == 0 {
					status = 400
				}
				lines = append(lines, fmt.Sprintf(`{"time":"%s","path":"/v1/messages","status":%d}`, now.Add(-time.Hour).Format(time.RFC3339), status))
			}
			os.WriteFile(e.StatusLog, []byte(strings.Join(lines, "\n")), 0o600)
		},
	}
	for check, breakIt := range cases {
		e := healthy(t)
		breakIt(&e)
		if f := failing(Run(e)); len(f) != 1 || f[0] != check {
			t.Errorf("%s: findings %v", check, f)
		}
	}
}

func TestOldErrorsAreIgnored(t *testing.T) {
	e := healthy(t)
	var lines []string
	for range 40 {
		lines = append(lines, fmt.Sprintf(`{"time":"%s","path":"/v1/messages","status":500}`, now.Add(-48*time.Hour).Format(time.RFC3339)))
	}
	os.WriteFile(e.StatusLog, []byte(strings.Join(lines, "\n")), 0o600)
	if f := failing(Run(e)); len(f) != 0 {
		t.Fatalf("old errors reported: %v", f)
	}
}

func TestParseLsof(t *testing.T) {
	out := "p10\ncprivacy-gateway\nf7\nn127.0.0.1:50000->160.79.104.10:443\np22\ncnode\nf9\nn[2001:db8::1]:5000->[2607:6bc0::10]:443\n"
	conns := ParseLsof(out)
	if len(conns) != 2 || conns[0] != (Conn{"10", "privacy-gateway", "160.79.104.10"}) || conns[1] != (Conn{"22", "node", "2607:6bc0::10"}) {
		t.Fatalf("got %+v", conns)
	}
}

func TestBypassLabelsAndScope(t *testing.T) {
	e := healthy(t)
	e.Connections = func() ([]Conn, error) {
		return []Conn{
			{PID: "13261", Command: "Google Chrome Helper (Aperitif)", Remote: "160.79.104.10"},
			{PID: "3993", Command: "Claude Helper", Remote: "160.79.104.10"},
			{PID: "50", Command: "Slack", Remote: "104.18.33.45"},
		}, nil
	}
	if f := failing(Run(e)); len(f) != 0 {
		t.Fatalf("browser or unrelated app reported: %v", f)
	}
	e.Connections = func() ([]Conn, error) {
		return []Conn{{PID: "85370", Command: "2.1.312", Remote: "160.79.104.10"}, {PID: "3487", Command: "claude", Remote: "160.79.104.10"}, {PID: "60", Command: "codex", Remote: "104.18.33.45"}}, nil
	}
	for _, f := range Run(e) {
		if f.Check == "bypass" && (f.OK || !strings.Contains(f.Detail, "Claude Code 2.1.312 (pid 85370)") || !strings.Contains(f.Detail, "Claude Code (pid 3487)") || !strings.Contains(f.Detail, "codex (pid 60)")) {
			t.Fatalf("got %+v", f)
		}
	}
}

func TestRoutedSessionKeepsItsDirectLink(t *testing.T) {
	e := healthy(t)
	e.Connections = func() ([]Conn, error) {
		return []Conn{{PID: "85370", Command: "claude", Remote: "160.79.104.10"}, {PID: "71360", Command: "2.1.312", Remote: "160.79.104.10"}}, nil
	}
	sessions := map[string]struct {
		id      string
		started time.Time
	}{"85370": {"routed", now.Add(-2 * time.Hour)}, "71360": {"stale", now.Add(-time.Hour)}}
	e.ClaudeSession = func(pid string) (string, time.Time, bool) {
		s, ok := sessions[pid]
		return s.id, s.started, ok
	}
	last := map[string]time.Time{"routed": now.Add(-30 * time.Minute), "stale": now.Add(-3 * time.Hour)}
	e.LastRequest = func(id string) time.Time { return last[id] }
	for _, f := range Run(e) {
		if f.Check == "bypass" && (f.OK || strings.Contains(f.Detail, "pid 85370") || !strings.Contains(f.Detail, "pid 71360") || !strings.Contains(f.Detail, "1 session de Claude Code passe par elle")) {
			t.Fatalf("got %+v", f)
		}
	}
}

func TestCodexIsReportedOnlyWhenAConversationWasNotSeen(t *testing.T) {
	e := healthy(t)
	e.Connections = func() ([]Conn, error) {
		return []Conn{{PID: "60", Command: "codex", Remote: "104.18.33.45"}}, nil
	}
	last := map[string]time.Time{"seen": now.Add(-time.Hour), "left": now.Add(-5 * time.Hour)}
	e.LastRequest = func(id string) time.Time { return last[id] }
	for name, c := range map[string]struct {
		written map[string]time.Time
		err     error
		ok      bool
	}{
		"idle":            {nil, nil, true},
		"routed":          {map[string]time.Time{"seen": now.Add(-55 * time.Minute)}, nil, true},
		"never seen":      {map[string]time.Time{"seen": now.Add(-55 * time.Minute), "unknown": now.Add(-time.Minute)}, nil, false},
		"left half way":   {map[string]time.Time{"left": now.Add(-time.Minute)}, nil, false},
		"unreadable list": {nil, errors.New("denied"), false},
	} {
		e.CodexSessions = func(time.Time) (map[string]time.Time, error) { return c.written, c.err }
		for _, f := range Run(e) {
			if f.Check == "bypass" && f.OK != c.ok {
				t.Errorf("%s: %+v", name, f)
			}
		}
	}
}

func TestNoFindingShowsTheSecret(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	e := healthy(t)
	e.WantURL = "http://127.0.0.1:8787/" + secret
	e.ProcessURL = "http://127.0.0.1:9/" + secret
	e.Unwired = func() []string { return []string{"ANTHROPIC_BASE_URL vaut \"" + e.ProcessURL + "\""} }
	for _, f := range Run(e) {
		if strings.Contains(f.Detail, secret) {
			t.Error(f.Check, f.Detail)
		}
	}
}

func TestStateFollowsTheWorstFinding(t *testing.T) {
	for want, failed := range map[string][]string{
		"active":        {"errors"},
		"stopped":       {"settings", "healthz", "bypass"},
		"bypassed":      {"settings", "bypass"},
		"misconfigured": {"codex"},
	} {
		var findings []Finding
		for _, check := range failed {
			findings = append(findings, Finding{Check: check})
		}
		if got, _ := State(findings); got != want {
			t.Errorf("%v: got %s, want %s", failed, got, want)
		}
	}
}

func TestTheStateNamesTheAppInOneSentence(t *testing.T) {
	bypass := Finding{Check: "bypass", Detail: "en direct, sans la passerelle : opencode (pid 98146) ; le reste", Summary: directly([]string{"opencode"})}
	if state, detail := State([]Finding{bypass}); state != "bypassed" || detail != "opencode se connecte sans passer par le proxy" {
		t.Fatalf("got %q, %q", state, detail)
	}
	if got := directly([]string{"codex", "opencode"}); got != "codex, opencode se connectent sans passer par le proxy" {
		t.Fatalf("got %q", got)
	}
	if _, detail := State([]Finding{{Check: "settings", Detail: "adresse absente"}}); detail != "settings : adresse absente" {
		t.Fatalf("got %q", detail)
	}
}

func TestTheDesktopAppLeavingUnmaskedIsAHole(t *testing.T) {
	e := healthy(t)
	for hole, want := range map[string]string{"": "active", "proxy absent": "misconfigured"} {
		e.Desktop = func() (bool, string) { return true, hole }
		if state, detail := State(Run(e)); state != want {
			t.Errorf("hole %q: %s %s", hole, state, detail)
		}
	}
}
