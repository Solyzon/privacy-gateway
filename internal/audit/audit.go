package audit

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

type Finding struct {
	Check  string `json:"check"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	// Summary is the one sentence shown outside the audit, in place of Detail.
	Summary string `json:"-"`
}

type Conn struct {
	PID     string
	Command string
	Remote  string
}

type Env struct {
	WantURL      string
	Unwired      func() []string
	ProcessURL   string
	Running      func() (bool, string)
	Healthy      func() bool
	Connections  func() ([]Conn, error)
	AnthropicIPs func() ([]string, error)
	OpenAIIPs    func() ([]string, error)
	Codex        func() (used bool, provider string)
	// Desktop dit si l'application Claude est là, et ce qui l'empêche de passer par la passerelle.
	Desktop       func() (used bool, hole string)
	GatewayPID    string
	StatusLog     string
	DamagedKeys   []string
	LastRequest   func(session string) time.Time
	Now           time.Time
	ClaudeSession func(pid string) (id string, started time.Time, ok bool)
	// CodexSessions rend les conversations que Codex a écrites depuis un moment donné, et l'heure de leur dernière ligne.
	CodexSessions func(since time.Time) (map[string]time.Time, error)
}

// codexLag laisse à une réponse le temps de s'écrire après sa requête.
const codexLag = 30 * time.Minute

// codexUnseen compte les conversations de Codex des dernières 24 h dont la passerelle n'a pas vu passer la fin.
func (e Env) codexUnseen() (unseen int, known bool) {
	if e.CodexSessions == nil {
		return 0, false
	}
	written, err := e.CodexSessions(e.Now.Add(-24 * time.Hour))
	if err != nil {
		return 0, false
	}
	for id, last := range written {
		if e.LastRequest(id).Add(codexLag).Before(last) {
			unseen++
		}
	}
	return unseen, true
}

func Run(e Env) []Finding {
	var out []Finding
	add := func(check string, ok bool, format string, args ...any) {
		out = append(out, Finding{Check: check, OK: ok, Detail: access.Redact(fmt.Sprintf(format, args...))})
	}

	running, state := e.Running()
	add("service", running, "%s", state)
	add("healthz", e.Healthy(), "réponse et canari de %s/healthz", e.WantURL)

	if holes := e.Unwired(); len(holes) > 0 {
		add("settings", false, "%s, %q attendu", strings.Join(holes, " ; "), e.WantURL)
	} else {
		add("settings", true, "ANTHROPIC_BASE_URL pointe sur la passerelle pour chaque compte")
	}
	if e.ProcessURL != "" && e.ProcessURL != e.WantURL {
		add("shell", false, "ANTHROPIC_BASE_URL vaut %q dans l'environnement du shell, qui passe avant les réglages", e.ProcessURL)
	}

	if len(e.DamagedKeys) > 0 {
		add("key", false, "clé des repères abîmée puis remplacée, les tables d'avant ne se relisent plus : %s", strings.Join(e.DamagedKeys, ", "))
	}

	if used, provider := e.Codex(); used {
		add("codex", provider == "privacy-gateway", "model_provider de ~/.codex/config.toml : %q, \"privacy-gateway\" attendu", provider)
	}

	if e.Desktop != nil {
		if used, hole := e.Desktop(); used {
			detail := "les sessions Code de l'application Claude passent par la passerelle, ses conversations hors de l'onglet Code restent hors périmètre"
			if hole != "" {
				detail = "les sessions Code de l'application Claude partent sans masquage : " + hole
			}
			add("desktop", hole == "", "%s", detail)
		}
	}

	anthropic, err := e.AnthropicIPs()
	openai, err2 := e.OpenAIIPs()
	conns, err3 := e.Connections()
	if err != nil || err2 != nil || err3 != nil {
		add("bypass", false, "connexions non vérifiées : %v %v %v", err, err2, err3)
	} else {
		toAnthropic := set(anthropic)
		toOpenAI := set(openai)
		unseen, known := e.codexUnseen()
		quietCodex := false
		direct, apps, browsers, routed := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, c := range conns {
			if c.PID == e.GatewayPID || c.Command == "privacy-gateway" {
				continue
			}
			codex := strings.Contains(strings.ToLower(c.Command), "codex")
			if !toAnthropic[c.Remote] && !(codex && toOpenAI[c.Remote]) {
				continue
			}
			if browser.MatchString(c.Command) || desktop.MatchString(c.Command) {
				browsers[c.Command] = true
				continue
			}
			if codex && known && unseen == 0 {
				quietCodex = true
				continue
			}
			label := c.Command
			if cli.MatchString(label) {
				if id, started, ok := e.ClaudeSession(c.PID); ok && !e.LastRequest(id).Before(started) {
					routed[c.PID] = true
					continue
				}
				label = strings.TrimSpace("Claude Code " + strings.TrimPrefix(label, "claude"))
			}
			direct[fmt.Sprintf("%s (pid %s)", label, c.PID)] = true
			apps[label] = true
		}
		outside := ""
		if len(browsers) > 0 {
			outside = ", navigateur ou conversations de l'application hors périmètre : " + strings.Join(sorted(browsers), ", ")
		}
		switch n := len(routed); {
		case n == 1:
			outside = ", 1 session de Claude Code passe par elle et garde une liaison directe hors messages (compte, télémétrie)" + outside
		case n > 1:
			outside = fmt.Sprintf(", %d sessions de Claude Code passent par elle et gardent une liaison directe hors messages (compte, télémétrie)%s", n, outside)
		}
		if quietCodex {
			outside = ", Codex garde une liaison directe hors messages (compte, mises à jour) et toutes ses conversations de 24 h sont passées par la passerelle" + outside
		}
		if len(direct) == 0 {
			add("bypass", true, "aucun agent ne parle à Anthropic ou à OpenAI sans la passerelle%s", outside)
		} else {
			add("bypass", false, "en direct, sans la passerelle : %s ; une session ouverte avant l'installation se relance, une session neuve passe en règle à son premier message%s", strings.Join(sorted(direct), ", "), outside)
			out[len(out)-1].Summary = directly(sorted(apps))
		}
	}

	total, failed := errorRate(e.StatusLog, e.Now.Add(-24*time.Hour))
	ok := total < 20 || failed*100 <= total
	add("errors", ok, "%d erreurs 400 ou 5xx sur %d requêtes de messages ou de réponses en 24 h", failed, total)
	add("reveals", true, "valeurs remises dans des appels d'outils en 24 h : %s", reveals(e.StatusLog, e.Now.Add(-24*time.Hour)))
	pieces, bypass := files(e.StatusLog, e.Now.Add(-24*time.Hour))
	add("files", true, "images et PDF en 24 h, compté à chaque envoi : %s", pieces)
	add("cleared", true, "%d requêtes en 24 h avec des valeurs en clair, dans des sessions en bypass", bypass)
	return out
}

var (
	browser = regexp.MustCompile(`(?i)chrome|safari|firefox|arc|brave|edge|opera|vivaldi|webkit|orion`)
	desktop = regexp.MustCompile(`^Claude( |$)`)
	cli     = regexp.MustCompile(`^(?:claude|\d+\.\d+\.\d+)$`)
)

var states = []struct {
	state  string
	checks []string
}{
	{"stopped", []string{"service", "healthz"}},
	{"bypassed", []string{"bypass"}},
	{"misconfigured", []string{"settings", "shell", "desktop", "codex", "key"}},
}

func State(findings []Finding) (state, detail string) {
	failed := map[string]string{}
	for _, f := range findings {
		if !f.OK {
			failed[f.Check] = cmp.Or(f.Summary, f.Check+" : "+f.Detail)
		}
	}
	for _, kind := range states {
		for _, check := range kind.checks {
			if detail, found := failed[check]; found {
				return kind.state, detail
			}
		}
	}
	return "active", ""
}

func directly(apps []string) string {
	verb := "se connecte"
	if len(apps) > 1 {
		verb = "se connectent"
	}
	return strings.Join(apps, ", ") + " " + verb + " sans passer par le proxy"
}

func set(values []string) map[string]bool {
	out := map[string]bool{}
	for _, v := range values {
		out[v] = true
	}
	return out
}

func sorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type logLine struct {
	Time     string         `json:"time"`
	Path     string         `json:"path"`
	Status   int            `json:"status"`
	Revealed map[string]int `json:"revealed"`
	Files    map[string]int `json:"files"`
	Unmasked map[string]int `json:"unmasked"`
	Bypass   map[string]int `json:"bypass"`
}

func eachLine(path string, since time.Time, visit func(logLine)) {
	for _, name := range []string{path + ".1", path} {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			var e logLine
			if json.Unmarshal(scanner.Bytes(), &e) != nil {
				continue
			}
			if t, err := time.Parse(time.RFC3339, e.Time); err == nil && !t.Before(since) {
				visit(e)
			}
		}
		f.Close()
	}
}

func errorRate(path string, since time.Time) (total, failed int) {
	eachLine(path, since, func(e logLine) {
		if e.Path != "/v1/messages" && !strings.HasSuffix(e.Path, "/responses") {
			return
		}
		total++
		if e.Status == 400 || e.Status >= 500 {
			failed++
		}
	})
	return total, failed
}

func files(path string, since time.Time) (string, int) {
	read, hidden, unread, bypass := 0, 0, 0, 0
	eachLine(path, since, func(e logLine) {
		read += e.Files["read"]
		hidden += e.Files["hidden"]
		for _, n := range e.Unmasked {
			unread += n
		}
		if len(e.Bypass) > 0 {
			bypass++
		}
	})
	return fmt.Sprintf("%d lus dont %d noircis, %d partis sans lecture", read, hidden, unread), bypass
}

func reveals(path string, since time.Time) string {
	count := map[string]int{}
	eachLine(path, since, func(e logLine) {
		for k, n := range e.Revealed {
			count[k] += n
		}
	})
	if len(count) == 0 {
		return "aucune"
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		if count[keys[a]] != count[keys[b]] {
			return count[keys[a]] > count[keys[b]]
		}
		return keys[a] < keys[b]
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, count[k]))
	}
	return strings.Join(parts, ", ")
}

func ParseLsof(out string) []Conn {
	var conns []Conn
	var pid, command string
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid = line[1:]
		case 'c':
			command = line[1:]
		case 'n':
			arrow := strings.Index(line, "->")
			if arrow < 0 {
				continue
			}
			remote := line[arrow+2:]
			host := remote[:strings.LastIndex(remote, ":")]
			conns = append(conns, Conn{PID: pid, Command: command, Remote: strings.Trim(host, "[]")})
		}
	}
	return conns
}
