package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
	"github.com/Solyzon/privacy-gateway/internal/audit"
	"github.com/Solyzon/privacy-gateway/internal/gateway"
	"github.com/Solyzon/privacy-gateway/internal/service"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

var version = "0.18.0"

const usage = `privacy-gateway serve | install [--keep-wiring] | restart | uninstall [--purge] | update [--check | --auto=on|off] | status [--json] | menubar install [zip] | menubar remove | audit [--json] | stats | journal summary|export|import --account <uuid> | notice --session <id> | bypass [--for 15m|1h|session] | bypass off | hide <value> | show <value> | list | forget <number>|--all | images | doubts [replay] [--with <ssh host>] [--json] | version`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	svc := service.Default()
	svc.Version = version
	svc.LeaveProxy()
	var err error
	switch os.Args[1] {
	case "install", "restart", "update":
		signal.Ignore(syscall.SIGPIPE, syscall.SIGHUP)
	}
	switch os.Args[1] {
	case "serve":
		err = serve(svc, os.Args[2:])
	case "restart":
		if err = svc.Restart(); err == nil {
			fmt.Println("relancée sur " + service.Default().Base())
		}
	case "install":
		svc.KeepWiring = len(os.Args) > 2 && os.Args[2] == "--keep-wiring"
		if err := vision.New(svc.Home).Prepare(time.Minute); err != nil {
			fmt.Fprintln(os.Stderr, "lecture des images :", err)
		}
		err = svc.Install()
		if err == nil {
			svc = service.Default()
			fmt.Println("installé sur " + svc.Base())
			if provider, base, _ := service.CodexState(svc.CodexConfig()); provider == service.CodexProvider {
				fmt.Println("Codex passe par " + access.Redact(base))
			}
		}
	case "uninstall":
		os.Exit(uninstall(svc, os.Args[2:]))
	case "update":
		os.Exit(update(svc, os.Args[2:]))
	case "menubar":
		err = menubar(svc, os.Args[2:])
	case "status":
		if len(os.Args) > 2 && os.Args[2] == "--json" {
			err = statusJSON(svc)
			break
		}
		statusText(svc)
	case "audit":
		os.Exit(runAudit(svc, os.Args[2:]))
	case "stats":
		err = stats(svc)
	case "journal":
		err = journal(svc, os.Args[2:])
	case "notice":
		notice(svc, os.Args[2:])
	case "bypass", "hide", "show", "list", "forget":
		err = choose(svc, os.Args[1], os.Args[2:])
	case "images":
		err = images(svc)
	case "doubts":
		err = showDoubts(svc, os.Args[2:])
	case "version":
		fmt.Println("privacy-gateway " + version)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "privacy-gateway: "+err.Error())
		os.Exit(1)
	}
}

func serve(svc service.Service, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", svc.Addr, "listen address")
	upstream := fs.String("upstream", "https://api.anthropic.com", "Anthropic API")
	home := fs.String("home", svc.Home, "state folder")
	fd := fs.Int("listen-fd", 0, "listening socket inherited from the caller, instead of --addr")
	perUser := fs.Bool("per-user", false, "keep the masked values of each Unix user apart (Linux)")
	fs.Parse(args)
	g, err := gateway.New(gateway.Config{Upstream: *upstream, Home: *home, Version: version, PerUser: *perUser, Protect: !*perUser})
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(*addr)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errors.New("the gateway only listens on a loopback address")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ln, err := listen(ctx, *addr, *fd)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	go g.Maintain(ctx, 24*time.Hour)
	go g.WarmUp(ctx)
	if *home == svc.Home && *addr == svc.Addr {
		go dailyAudit(ctx, svc)
		go dailyUpdate(ctx, svc)
		go watchSelf(ctx, svc.Base(), 20*time.Second, 10*time.Second, func() { os.Exit(1) })
	}
	return g.Serve(ctx, &http.Server{Handler: g, ReadHeaderTimeout: 10 * time.Second}, ln, service.Drain)
}

const silentLimit = 3

// watchSelf arrête un service muet trois fois de suite, que launchd ou systemd relance aussitôt.
func watchSelf(ctx context.Context, base string, every, limit time.Duration, restart func()) {
	for silent := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if service.HealthyWithin(base, limit) {
			silent = 0
			continue
		}
		if silent++; silent >= silentLimit && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, time.Now().Format(time.RFC3339), "la passerelle ne se répond plus, elle se relance")
			restart()
			return
		}
	}
}

func listen(ctx context.Context, addr string, fd int) (net.Listener, error) {
	if fd == 0 {
		return gateway.Listen(ctx, addr)
	}
	inherited := os.NewFile(uintptr(fd), "listener")
	defer inherited.Close()
	ln, err := net.FileListener(inherited)
	if err != nil {
		return nil, err
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); !ok || !tcp.IP.IsLoopback() {
		return nil, errors.Join(errors.New("the gateway only listens on a loopback address"), ln.Close())
	}
	return ln, nil
}

func journal(svc service.Service, args []string) error {
	if len(args) == 0 {
		return errors.New("journal accounts | summary | export | import")
	}
	fs := flag.NewFlagSet("journal", flag.ExitOnError)
	home := fs.String("home", svc.Home, "state folder")
	account := fs.String("account", "", "Claude account")
	fs.Parse(args[1:])
	if args[0] == "accounts" {
		accounts, err := gateway.Accounts(*home)
		for _, a := range accounts {
			if a != gateway.NoAccount {
				fmt.Println(a)
			}
		}
		return err
	}
	j, err := gateway.OpenJournal(*home)
	if err != nil {
		return err
	}
	defer j.Close()
	switch args[0] {
	case "summary":
		return j.Summary(*account, os.Stdout)
	case "export":
		return j.Export(*account, os.Stdin, os.Stdout)
	case "import":
		added, err := j.Import(*account, os.Stdin)
		fmt.Println(added)
		return err
	}
	return errors.New("journal accounts | summary | export | import")
}

func auditFindings(ctx context.Context, svc service.Service, healthLimit time.Duration) []audit.Finding {
	lsof := func(args ...string) (string, error) {
		command := exec.CommandContext(ctx, "lsof", args...)
		command.WaitDelay = 100 * time.Millisecond
		out, err := command.Output()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil && len(out) == 0 {
			if _, look := exec.LookPath("lsof"); look != nil {
				return "", look
			}
		}
		return string(out), nil
	}
	_, port, _ := net.SplitHostPort(svc.Addr)
	var gatewayPID string
	var connections func() ([]audit.Conn, error)
	if svc.OS == "linux" {
		conns, listener, err := audit.ProcConnections("/proc", port)
		gatewayPID = listener
		connections = func() ([]audit.Conn, error) { return conns, err }
	} else {
		pidOut, _ := lsof("-nP", "-iTCP:"+port, "-sTCP:LISTEN", "-t")
		gatewayPID = strings.TrimSpace(pidOut)
		connections = func() ([]audit.Conn, error) {
			out, err := lsof("-nP", "-iTCP", "-sTCP:ESTABLISHED", "-F", "pcn")
			return audit.ParseLsof(out), err
		}
	}
	damaged, _ := filepath.Glob(filepath.Join(svc.Home, "key"+gateway.DamagedKey+"*"))
	last, closeDB, err := gateway.LastRequests(svc.Home)
	if err != nil {
		last, closeDB = func(string) time.Time { return time.Time{} }, func() error { return nil }
	}
	defer closeDB()
	return audit.Run(audit.Env{
		WantURL:      svc.URL(),
		Unwired:      svc.Unwired,
		ProcessURL:   processURL(svc),
		Desktop:      svc.DesktopHole,
		Running:      svc.Running,
		Healthy:      func() bool { return svc.Alive(healthLimit) },
		Connections:  connections,
		AnthropicIPs: func() ([]string, error) { return net.DefaultResolver.LookupHost(ctx, "api.anthropic.com") },
		OpenAIIPs: func() ([]string, error) {
			var all []string
			for _, host := range []string{"api.openai.com", "chatgpt.com"} {
				ips, err := net.DefaultResolver.LookupHost(ctx, host)
				if err != nil {
					return nil, err
				}
				all = append(all, ips...)
			}
			return all, nil
		},
		Codex: func() (bool, string) {
			provider, _, _ := service.CodexState(svc.CodexConfig())
			return svc.CodexUsed(), provider
		},
		GatewayPID:    gatewayPID,
		StatusLog:     svc.StatusLog(),
		DamagedKeys:   damaged,
		LastRequest:   last,
		Now:           time.Now(),
		CodexSessions: svc.CodexSessions,
		ClaudeSession: func(pid string) (string, time.Time, bool) {
			return claudeSession(svc.ClaudeDirs(), pid)
		},
	})
}

// processURL laisse de côté l'adresse que l'application Claude impose à ses sessions, quand son proxy est le nôtre.
func processURL(svc service.Service) string {
	if used, hole := svc.DesktopHole(); used && hole == "" && os.Getenv("CLAUDE_CODE_ENTRYPOINT") == "claude-desktop" {
		return ""
	}
	return os.Getenv(service.BaseURLKey)
}

type auditRecord struct {
	Time     time.Time       `json:"time"`
	Findings []audit.Finding `json:"findings"`
}

func dailyAudit(ctx context.Context, svc service.Service) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Hour
		var last auditRecord
		if raw, err := os.ReadFile(svc.AuditFile()); err == nil {
			json.Unmarshal(raw, &last)
		}
		if time.Since(last.Time) < 24*time.Hour {
			continue
		}
		record := auditRecord{Time: time.Now(), Findings: auditFindings(ctx, svc, 2*time.Second)}
		raw, _ := json.MarshalIndent(record, "", "  ")
		if err := os.WriteFile(svc.AuditFile(), raw, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "audit :", err)
		}
		var holes []string
		for _, f := range record.Findings {
			if !f.OK {
				holes = append(holes, f.Check+" : "+f.Detail)
			}
		}
		if len(holes) > 0 {
			message := strings.Join(holes, "\n")
			fmt.Fprintln(os.Stderr, record.Time.Format(time.RFC3339), "audit :", message)
			notify(svc.OS, message)
		}
	}
}

func notify(system, message string) {
	command := exec.Command("notify-send", "privacy-gateway", message)
	if system == "darwin" {
		command = exec.Command("osascript", "-e", "on run argv", "-e", `display notification (item 1 of argv) with title "privacy-gateway"`, "-e", "end run", message)
	}
	if err := command.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "notification :", err)
	}
}

func runAudit(svc service.Service, args []string) int {
	asJSON := len(args) > 0 && args[0] == "--json"
	findings := auditFindings(context.Background(), svc, 2*time.Second)
	failed := 0
	for _, f := range findings {
		if !f.OK {
			failed++
		}
	}
	if asJSON {
		json.NewEncoder(os.Stdout).Encode(findings)
	} else {
		for _, f := range findings {
			mark := "ok   "
			if !f.OK {
				mark = "TROU "
			}
			fmt.Printf("%s %-9s %s\n", mark, f.Check, f.Detail)
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func claudeSession(dirs []string, pid string) (string, time.Time, bool) {
	if strings.Trim(pid, "0123456789") != "" {
		return "", time.Time{}, false
	}
	for _, dir := range dirs {
		raw, err := os.ReadFile(filepath.Join(dir, "sessions", pid+".json"))
		var s struct {
			SessionID string `json:"sessionId"`
			StartedAt int64  `json:"startedAt"`
		}
		if err == nil && json.Unmarshal(raw, &s) == nil && s.SessionID != "" {
			return s.SessionID, time.UnixMilli(s.StartedAt), true
		}
	}
	return "", time.Time{}, false
}

func stats(svc service.Service) error {
	tools := os.Getenv("SOLYZON_TOOLS")
	if tools == "" {
		tools = filepath.Join(svc.UserHome, ".solyzon", "tools")
	}
	day, err := gateway.DayStats(svc.Home, filepath.Join(tools, "plugins", "core", "models.json"), svc.Accounts(), time.Now())
	if err != nil {
		return err
	}
	day.Masked, day.Visible, day.MaskMS = gateway.DayMasked(filepath.Join(svc.Home, gateway.DayFile), svc.StatusLog(), time.Now())
	return json.NewEncoder(os.Stdout).Encode(day)
}

// images rend les dernières images avant et après masquage, lues dans la mémoire de la passerelle.
func images(svc service.Service) error {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(svc.URL() + "/seen")
	if err != nil {
		return errors.New("passerelle injoignable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("passerelle sans liste d'images : %d", resp.StatusCode)
	}
	_, err = io.Copy(os.Stdout, resp.Body)
	return err
}

func notice(svc service.Service, args []string) {
	fs := flag.NewFlagSet("notice", flag.ExitOnError)
	session := fs.String("session", "", "Claude Code session id")
	maxAge := fs.Duration("max-age", 2*time.Second, "display duration")
	fs.Parse(args)
	if strings.ContainsAny(*session, "/.") || *session == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(svc.SessionsDir(), *session+".json"))
	if err != nil {
		return
	}
	var n struct {
		Time int64  `json:"time"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &n) == nil && time.Since(time.UnixMilli(n.Time)) <= *maxAge {
		fmt.Print(n.Text)
	}
}
