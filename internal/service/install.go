package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const drainLimit = Drain + 10*time.Second

var startLimit = 30 * time.Second

func (s Service) source() string {
	if real, err := filepath.EvalSymlinks(s.Source); err == nil {
		return real
	}
	return s.Source
}

func sameFile(a, b string) bool {
	x, err := os.ReadFile(a)
	if err != nil {
		return false
	}
	y, err := os.ReadFile(b)
	return err == nil && bytes.Equal(x, y)
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

type process struct {
	pid  int
	done chan error
}

func (s Service) launch(binary, addr, home string) (*process, error) {
	log, err := os.OpenFile(filepath.Join(s.Home, "stderr.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	cmd := exec.Command(binary, "serve", "--addr", addr, "--home", home)
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{pid: cmd.Process.Pid, done: make(chan error, 1)}
	go func() { p.done <- cmd.Wait() }()
	return p, nil
}

func (p *process) stop() { syscall.Kill(p.pid, syscall.SIGTERM) }

func (p *process) exited() bool {
	select {
	case err := <-p.done:
		p.done <- err
		return true
	default:
		return false
	}
}

func (s Service) tryBinary(binary string) error {
	home, err := os.MkdirTemp("", "privacy-gateway-try-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := ln.Addr().String()
	ln.Close()
	p, err := s.launch(binary, addr, home)
	if err != nil {
		return err
	}
	try := Service{Addr: addr, Home: home}
	healthy := waitFor(startLimit, func() bool { return p.exited() || try.Proven(2*time.Second) }) && !p.exited()
	p.stop()
	<-p.done
	if !healthy {
		return errors.New("the new binary does not answer, the running gateway is left untouched")
	}
	return nil
}

func waitFor(limit time.Duration, ready func() bool) bool {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ready() {
			return true
		}
	}
	return false
}

func (s Service) loaded() bool {
	if s.OS == "darwin" {
		_, err := s.Run("launchctl", "print", s.launchdTarget())
		return err == nil
	}
	_, err := s.Run("systemctl", "--user", "is-active", Unit)
	return err == nil
}

func (s Service) unregister() error {
	if s.OS == "linux" {
		if out, err := s.Run("systemctl", "--user", "stop", Unit); err != nil {
			return fmt.Errorf("systemctl stop: %s", out)
		}
		return nil
	}
	out, _ := s.Run("launchctl", "bootout", s.launchdTarget())
	if !waitFor(drainLimit, func() bool { return !s.loaded() }) {
		return fmt.Errorf("launchctl bootout: %s", out)
	}
	return nil
}

func (s Service) register() error {
	if s.OS == "linux" {
		for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", Unit}, {"--user", "start", Unit}} {
			if out, err := s.Run("systemctl", args...); err != nil {
				return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), bytes.TrimSpace(out))
			}
		}
		return nil
	}
	var out []byte
	var err error
	if waitFor(startLimit, func() bool {
		out, err = s.Run("launchctl", "bootstrap", s.domain(), s.plistPath())
		return err == nil
	}) {
		return nil
	}
	return fmt.Errorf("launchctl bootstrap: %s", bytes.TrimSpace(out))
}

func (s Service) writeDefinition() (bool, error) {
	path, content, mode := s.unitPath(), s.UnitFile(), os.FileMode(0o644)
	if s.OS == "darwin" {
		path, content = s.plistPath(), s.Plist()
	}
	if current, err := os.ReadFile(path); err == nil && string(current) == content {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(content), mode)
}

func (s Service) Install() error { return s.change(false) }

// Restart refait le chemin d'une installation avec le binaire en place, et force la relance.
func (s Service) Restart() error {
	s.Source, s.KeepWiring = s.Binary(), true
	if _, err := os.Stat(s.Source); err != nil {
		return fmt.Errorf("passerelle non installée : %w", err)
	}
	return s.change(true)
}

func (s Service) change(force bool) error {
	if s.OS != "darwin" && s.OS != "linux" {
		return errors.New("unsupported system: " + s.OS)
	}
	release, err := s.hold()
	if err != nil {
		return err
	}
	defer release()
	err = s.place(force)
	s.wakeMenuBar()
	return err
}

func (s Service) place(force bool) error {
	source := s.source()
	_, err := os.Stat(s.Binary())
	installed := err == nil
	if err := s.prepare(installed); err != nil {
		return err
	}
	changed := source != s.Binary() && !sameFile(source, s.Binary())
	loaded := s.loaded()
	relay, kind := s.Binary(), "restart"
	if changed {
		kind = "update"
		if err := s.tryBinary(source); err != nil {
			return err
		}
		if installed {
			if err := copyExecutable(s.Binary(), s.previous()); err != nil {
				return fmt.Errorf("copy binary: %w", err)
			}
			relay = s.previous()
		}
		if err := copyExecutable(source, s.Binary()); err != nil {
			return fmt.Errorf("copy binary: %w", err)
		}
	}
	if s.Addr, err = s.choosePort(installed); err != nil {
		return err
	}
	if err := s.savePort(); err != nil {
		return err
	}
	redefined, err := s.writeDefinition()
	if err != nil {
		return err
	}
	mark, stopped := s.marker(kind), true
	switch {
	case !loaded:
		mark(PhaseSwitch)
		if err = s.register(); err == nil {
			err = s.settle()
		}
	case (changed || redefined || force) && waitFor(switchLimit, s.serving):
		stopped, err = s.replace(mark, relay)
	case changed || redefined || force:
		mark(PhaseSwitch)
		err = s.relaunch()
	case !waitFor(switchLimit, s.serving):
		mark(PhaseSwitch)
		if err = s.settle(); err != nil {
			err = s.relaunch()
		}
	}
	if err != nil && installed {
		err = s.recover(mark, changed, stopped, err)
	}
	if err != nil {
		return fmt.Errorf("%w, Claude Code settings left unchanged", err)
	}
	if err := s.wireAccounts(); err != nil {
		return err
	}
	if err := s.wireDesktop(); err != nil {
		return fmt.Errorf("Claude Code branché, application Claude non : %w", err)
	}
	if err := s.wireCodex(); err != nil {
		return fmt.Errorf("Claude Code branché, Codex non : %w", err)
	}
	return nil
}

func (s Service) wireCodex() error {
	if !s.CodexUsed() {
		return nil
	}
	if s.KeepWiring {
		if provider, _, err := CodexState(s.CodexConfig()); err != nil || provider != CodexProvider {
			return err
		}
	}
	if err := restrict(s.CodexConfig()); err != nil {
		return err
	}
	return SetCodex(s.CodexConfig(), CodexBaseURL(s.URL(), filepath.Join(s.UserHome, ".codex", "auth.json")))
}
