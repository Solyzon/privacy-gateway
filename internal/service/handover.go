// Passage du port d'un processus à l'autre : verrou, état lisible, relais, reprise en force et retour arrière.
package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/audit"
)

const (
	PhaseRelay    = "relay"
	PhaseSwitch   = "switch"
	PhaseCheck    = "check"
	PhaseRollback = "rollback"
)

// Drain tient, avec le reste de l'installation, sous les dix minutes après lesquelles sz la tue.
const Drain = 7 * time.Minute

const (
	relayReady  = 5 * time.Second
	switchLimit = 10 * time.Second
	waitingPort = "occupé, attente de sa libération"
)

var ErrBusy = errors.New("une mise à jour ou une relance est déjà en cours")

type Transition struct {
	Kind    string `json:"kind"`
	Phase   string `json:"phase"`
	Version string `json:"version"`
	Since   int64  `json:"since"`
}

func (s Service) lockFile() string       { return filepath.Join(s.Home, "install.lock") }
func (s Service) transitionFile() string { return filepath.Join(s.Home, "transition.json") }
func (s Service) previous() string       { return s.Binary() + ".previous" }
func (s Service) relayPrefix() string    { return s.Label + ".relay." }

func (s Service) hold() (release func(), err error) {
	if err := os.MkdirAll(s.Home, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(s.lockFile(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	// Une lecture d'état prend le verrou un instant.
	if !waitFor(time.Second, func() bool {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		return err == nil
	}) {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() {
		os.Remove(s.transitionFile())
		lock.Close()
	}, nil
}

func (s Service) marker(kind string) func(phase string) {
	since := time.Now().Unix()
	return func(phase string) {
		raw, err := json.Marshal(Transition{Kind: kind, Phase: phase, Version: s.Version, Since: since})
		if err == nil {
			err = os.WriteFile(s.transitionFile()+".new", raw, 0o600)
		}
		if err == nil {
			err = os.Rename(s.transitionFile()+".new", s.transitionFile())
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "état de la mise à jour :", err)
		}
	}
}

// Transition ne croit le fichier que si une installation tient encore le verrou.
func (s Service) Transition() *Transition {
	raw, err := os.ReadFile(s.transitionFile())
	if err != nil {
		return nil
	}
	lock, err := os.Open(s.lockFile())
	if err != nil {
		return nil
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil {
		return nil
	}
	var t Transition
	if json.Unmarshal(raw, &t) != nil {
		return nil
	}
	return &t
}

func (s Service) pid() int {
	if s.OS == "linux" {
		return s.pidOf(Unit)
	}
	return s.pidOf(s.Label)
}

func (s Service) pidOf(name string) int {
	if s.OS == "linux" {
		out, _ := s.Run("systemctl", "--user", "show", "-p", "MainPID", "--value", name)
		pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
		return pid
	}
	out, err := s.Run("launchctl", "print", s.domain()+"/"+name)
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(out)) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "pid = "); ok {
			pid, _ := strconv.Atoi(value)
			return pid
		}
	}
	return 0
}

func (s Service) holders() []int {
	_, port, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return nil
	}
	var text string
	if s.OS == "linux" {
		_, text, _ = audit.ProcConnections("/proc", port)
	} else {
		out, _ := s.Run("lsof", "-nP", "-iTCP:"+port, "-sTCP:LISTEN", "-t")
		text = string(out)
	}
	var pids []int
	for _, field := range strings.Fields(text) {
		if pid, err := strconv.Atoi(field); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// others liste les passerelles de cette personne sur ce port, hors du service : relais, et restes d'une installation coupée.
func (s Service) others() []int {
	out, err := s.Run("ps", "-axww", "-o", "pid=,command=")
	if err != nil {
		return nil
	}
	own := s.pid()
	var pids []int
	for line := range strings.Lines(string(out)) {
		id, command, _ := strings.Cut(strings.TrimSpace(line), " ")
		command = strings.TrimSpace(command)
		pid, err := strconv.Atoi(id)
		if err != nil || pid == own || pid == os.Getpid() {
			continue
		}
		for _, binary := range []string{s.Binary(), s.previous()} {
			if rest, ok := strings.CutPrefix(command, binary+" serve --addr "); ok && strings.HasPrefix(rest+" ", s.Addr+" ") {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

func (s Service) blocking() []int {
	others := s.others()
	if len(others) == 0 {
		return nil
	}
	return slices.DeleteFunc(s.holders(), func(pid int) bool { return !slices.Contains(others, pid) })
}

// serving veut le service lui-même au port, pas un relais qui répondrait à sa place.
func (s Service) serving() bool {
	return s.Proven(5*time.Second) && len(s.blocking()) == 0
}

// startRelay passe par launchd ou systemd : lancé directement, le relais hériterait de la priorité basse de l'appelant.
func (s Service) startRelay(binary string) error {
	name := s.relayPrefix() + strconv.FormatInt(time.Now().UnixNano(), 36)
	log := filepath.Join(s.Home, "relay.log")
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		return err
	}
	if s.OS == "linux" {
		if out, err := s.Run("systemd-run", "--user", "--collect", "--quiet", "--unit="+name, "--property=Restart=on-failure",
			"--property=StandardError=append:"+log, fmt.Sprintf("--property=TimeoutStopSec=%d", int(Drain.Seconds())),
			binary, "serve", "--addr", s.Addr, "--home", s.Home); err != nil {
			return fmt.Errorf("relais : %w %s", err, out)
		}
	} else {
		relay, definition := s, filepath.Join(s.Home, "relay.plist")
		relay.Label = name
		if err := os.WriteFile(definition, []byte(relay.plist(binary, log)), 0o600); err != nil {
			return err
		}
		if out, err := s.Run("launchctl", "bootstrap", s.domain(), definition); err != nil {
			return fmt.Errorf("relais : %w %s", err, out)
		}
	}
	waitFor(relayReady, func() bool {
		raw, _ := os.ReadFile(log)
		return strings.Contains(string(raw), waitingPort)
	})
	pid := s.pidOf(name)
	if pid == 0 {
		s.dismiss()
		return errors.New("le relais s'est arrêté aussitôt")
	}
	out, _ := s.Run("ps", "-o", "nice=", "-p", strconv.Itoa(pid))
	if nice, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && nice > 0 {
		s.dismiss()
		return fmt.Errorf("le relais tourne en priorité basse (nice %d)", nice)
	}
	return nil
}

// dismiss demande à tout ce qui n'est pas le service de finir ses requêtes et de rendre le port.
func (s Service) dismiss() {
	if s.OS == "linux" {
		s.Run("systemctl", "--user", "stop", "--no-block", s.relayPrefix()+"*")
	} else if out, err := s.Run("launchctl", "list"); err == nil {
		for line := range strings.Lines(string(out)) {
			if fields := strings.Fields(line); len(fields) == 3 && strings.HasPrefix(fields[2], s.relayPrefix()) {
				s.Run("launchctl", "bootout", s.domain()+"/"+fields[2])
			}
		}
	}
	for _, pid := range s.others() {
		syscall.Kill(pid, syscall.SIGTERM)
	}
}

func (s Service) settle() error {
	s.dismiss()
	if !waitFor(switchLimit, func() bool { return len(s.blocking()) == 0 }) {
		for _, pid := range s.blocking() {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	if !waitFor(startLimit, s.serving) {
		return errors.New("the gateway does not answer on " + s.Base())
	}
	return nil
}

func (s Service) started() error {
	if !waitFor(startLimit, func() bool { running, _ := s.Running(); return running }) {
		return errors.New("the new service did not start")
	}
	time.Sleep(500 * time.Millisecond)
	return nil
}

// replace rend stopped vrai dès que l'ancien service a reçu l'ordre de s'arrêter.
func (s Service) replace(mark func(string), relay string) (stopped bool, err error) {
	mark(PhaseRelay)
	if err := s.startRelay(relay); err != nil {
		return false, fmt.Errorf("%w, the running gateway is left untouched", err)
	}
	fmt.Println("un relais prend les nouvelles requêtes, l'ancienne passerelle finit les siennes (sept minutes au plus)")
	old := s.pid()
	s.requestStop()
	if !waitFor(switchLimit, func() bool { return s.Proven(5 * time.Second) }) {
		return true, errors.New("le relais ne répond pas")
	}
	if err := s.stopped(old, Drain+10*time.Second); err != nil {
		return true, err
	}
	mark(PhaseSwitch)
	if err := s.register(); err != nil {
		return true, err
	}
	if err := s.started(); err != nil {
		return true, err
	}
	mark(PhaseCheck)
	return true, s.settle()
}

func (s Service) requestStop() {
	if s.OS == "linux" {
		s.Run("systemctl", "--user", "stop", "--no-block", Unit)
		return
	}
	s.Run("launchctl", "bootout", s.launchdTarget())
}

func (s Service) stopped(pid int, limit time.Duration) error {
	if waitFor(limit, func() bool { return !s.loaded() }) {
		return nil
	}
	if pid > 0 {
		syscall.Kill(pid, syscall.SIGKILL)
	}
	if !waitFor(switchLimit, func() bool { return !s.loaded() }) {
		return errors.New("l'ancien service ne s'arrête pas")
	}
	return nil
}

func (s Service) relaunch() error {
	old := s.pid()
	s.requestStop()
	if err := s.stopped(old, switchLimit); err != nil {
		return err
	}
	if err := s.register(); err != nil {
		return err
	}
	if err := s.started(); err != nil {
		return err
	}
	return s.settle()
}

// recover ne rend la main qu'avec une passerelle qui répond, ou après avoir tout essayé, relais compris.
func (s Service) recover(mark func(string), restore, stopped bool, cause error) error {
	if restore {
		mark(PhaseRollback)
		if err := copyExecutable(s.previous(), s.Binary()); err != nil {
			return errors.Join(cause, fmt.Errorf("retour en arrière : %w", err))
		}
	}
	if stopped || !s.serving() {
		if err := s.relaunch(); err != nil {
			if !s.Proven(5 * time.Second) {
				err = errors.Join(err, s.startRelay(s.Binary()))
			}
			return errors.Join(cause, err)
		}
	}
	if restore {
		return fmt.Errorf("%w, version précédente remise en marche", cause)
	}
	if stopped {
		return nil
	}
	return cause
}
