package service

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	Label = "com.solyzon.privacy-gateway"
	Unit  = "privacy-gateway.service"
	Addr  = "127.0.0.1:8787"
)

type Service struct {
	Label    string
	Version  string
	Addr     string
	Source   string
	Home     string
	UserHome string
	OS       string
	Run      func(name string, args ...string) ([]byte, error)

	KeepWiring bool
}

func Default() Service {
	home, _ := os.UserHomeDir()
	source, _ := os.Executable()
	state := filepath.Join(home, ".solyzon", "privacy-gateway")
	return Service{
		Label:    Label,
		Addr:     savedAddr(state, Addr),
		Source:   source,
		Home:     state,
		UserHome: home,
		OS:       runtime.GOOS,
		Run:      func(name string, args ...string) ([]byte, error) { return exec.Command(name, args...).CombinedOutput() },
	}
}

func (s Service) Binary() string      { return filepath.Join(s.Home, "bin", "privacy-gateway") }
func (s Service) Settings() string    { return filepath.Join(s.UserHome, ".claude", "settings.json") }
func (s Service) StatusLog() string   { return filepath.Join(s.Home, "status.log") }
func (s Service) AuditFile() string   { return filepath.Join(s.Home, "audit.json") }
func (s Service) SessionsDir() string { return filepath.Join(s.Home, "sessions") }
func (s Service) CodexConfig() string { return filepath.Join(s.UserHome, ".codex", "config.toml") }
func (s Service) CodexUsed() bool {
	_, err := os.Stat(filepath.Join(s.UserHome, ".codex"))
	return err == nil
}
func (s Service) plistPath() string {
	return filepath.Join(s.UserHome, "Library", "LaunchAgents", s.Label+".plist")
}
func (s Service) unitPath() string {
	return filepath.Join(s.UserHome, ".config", "systemd", "user", Unit)
}
func (s Service) domain() string        { return fmt.Sprintf("gui/%d", os.Getuid()) }
func (s Service) launchdTarget() string { return s.domain() + "/" + s.Label }

func (s Service) Plist() string { return s.plist(s.Binary(), filepath.Join(s.Home, "stderr.log")) }

func (s Service) plist(binary, log string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + s.Label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + binary + `</string>
		<string>serve</string>
		<string>--addr</string>
		<string>` + s.Addr + `</string>
		<string>--home</string>
		<string>` + s.Home + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>ThrottleInterval</key>
	<integer>1</integer>
	<key>ExitTimeOut</key>
	<integer>` + strconv.Itoa(int(Drain.Seconds())) + `</integer>
	<key>StandardErrorPath</key>
	<string>` + log + `</string>
</dict>
</plist>
`
}

func (s Service) UnitFile() string {
	return `[Unit]
Description=privacy-gateway, masking proxy in front of the Anthropic API

[Service]
ExecStart=` + s.Binary() + ` serve --addr ` + s.Addr + `
Restart=always
RestartSec=1
TimeoutStopSec=` + strconv.Itoa(int(Drain.Seconds())) + `

[Install]
WantedBy=default.target
`
}

func Healthy(url string) bool { return HealthyWithin(url, 2*time.Second) }

func HealthyWithin(url string, limit time.Duration) bool {
	client := http.Client{Timeout: limit}
	resp, err := client.Get(url + "/healthz")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func waitHealthy(url string, limit time.Duration) bool {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if Healthy(url) {
			return true
		}
	}
	return false
}

func (s Service) Uninstall() error {
	if s.Transition() != nil {
		return ErrBusy
	}
	if err := s.unwireAccounts(); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	if err := s.unwireDesktop(); err != nil {
		return fmt.Errorf("application Claude : %w", err)
	}
	if err := UnsetCodex(s.CodexConfig()); err != nil {
		return fmt.Errorf("codex: %w", err)
	}
	switch s.OS {
	case "darwin":
		s.Run("launchctl", "bootout", s.launchdTarget())
		s.dismiss()
		os.Remove(s.plistPath())
		if err := s.RemoveMenuBar(); err != nil {
			return fmt.Errorf("icône de la barre des menus : %w", err)
		}
	case "linux":
		s.Run("systemctl", "--user", "disable", "--now", Unit)
		s.dismiss()
		os.Remove(s.unitPath())
	}
	return nil
}

func (s Service) Running() (bool, string) {
	switch s.OS {
	case "darwin":
		out, err := s.Run("launchctl", "print", s.launchdTarget())
		if err != nil {
			return false, "agent launchd absent"
		}
		if strings.Contains(string(out), "state = running") {
			return true, "agent launchd actif"
		}
		return false, "agent launchd chargé mais arrêté"
	case "linux":
		out, _ := s.Run("systemctl", "--user", "is-active", Unit)
		state := strings.TrimSpace(string(out))
		return state == "active", "unité systemd " + state
	}
	return false, "système non pris en charge"
}
