// Adresse de la passerelle de cette personne : port gardé dans l'état, secret, et preuve que le proxy est le sien.
package service

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

const (
	portTries    = 100
	legacyWindow = 7 * 24 * time.Hour
)

func savedAddr(home, fallback string) string {
	raw, err := os.ReadFile(filepath.Join(home, "port"))
	if err != nil {
		return fallback
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || port < 1 || port > 65535 {
		return fallback
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

func (s Service) Base() string { return "http://" + s.Addr }

func (s Service) URL() string {
	if secret := access.Read(s.Home); secret != "" {
		return s.Base() + "/" + secret
	}
	return s.Base()
}

func (s Service) Proven(limit time.Duration) bool {
	return access.Proves(s.Base(), access.Read(s.Home), limit)
}

// Alive exige la preuve dès qu'un secret existe.
func (s Service) Alive(limit time.Duration) bool {
	if access.Read(s.Home) == "" {
		return HealthyWithin(s.Base(), limit)
	}
	return s.Proven(limit)
}

// ours reconnaît une adresse que cette passerelle a posée, ancienne ou actuelle.
func (s Service) ours(address string) bool {
	if secret := access.Read(s.Home); secret != "" && strings.HasSuffix(address, "/"+secret) {
		return true
	}
	for _, base := range []string{s.Base(), "http://" + Addr} {
		if address == base || access.Redact(address) == base+"/…" {
			return true
		}
	}
	return false
}

func (s Service) listenerIsMine(port string) (bool, error) {
	if s.OS == "darwin" {
		out, err := s.Run("lsof", "-nP", "-iTCP:"+port, "-sTCP:LISTEN", "-t")
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return false, fmt.Errorf("lsof: %w", err)
		}
		return err == nil && strings.TrimSpace(string(out)) != "", nil
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return false, err
	}
	local, uid := fmt.Sprintf(":%04X", n), strconv.Itoa(os.Getuid())
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		lines, found := bufio.NewScanner(f), false
		for lines.Scan() {
			if v := strings.Fields(lines.Text()); len(v) > 7 && strings.HasSuffix(v[1], local) && v[3] == "0A" && v[7] == uid {
				found = true
			}
		}
		if err := errors.Join(lines.Err(), f.Close()); err != nil || found {
			return found, err
		}
	}
	return false, nil
}

// choosePort garde le port en place s'il est libre ou à cette personne, sinon prend le suivant qui est libre.
func (s Service) choosePort(installed bool) (string, error) {
	host, first, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(first)
	if err != nil {
		return "", err
	}
	for i := 0; i < portTries && port+i <= 65535; i++ {
		s.Addr = net.JoinHostPort(host, strconv.Itoa(port+i))
		ln, err := net.Listen("tcp", s.Addr)
		if err == nil {
			return s.Addr, ln.Close()
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return "", err
		}
		if s.Proven(2 * time.Second) {
			return s.Addr, nil
		}
		if i == 0 && installed {
			mine, err := s.listenerIsMine(first)
			if err != nil || mine {
				return s.Addr, err
			}
		}
	}
	return "", fmt.Errorf("no free port from %d", port)
}

func (s Service) savePort() error {
	_, port, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Home, "port"), []byte(port+"\n"), 0o600)
}

// prepare crée le secret et, pour une installation d'avant lui, ouvre sept jours à l'ancienne adresse.
func (s Service) prepare(installed bool) error {
	upgrading := installed && access.Read(s.Home) == ""
	if _, err := access.Ensure(s.Home); err != nil {
		return err
	}
	until := time.Now()
	if upgrading {
		until = until.Add(legacyWindow)
	}
	return access.OpenLegacy(s.Home, until)
}

// restrict ferme aux autres comptes un fichier qui porte le secret.
func restrict(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.Chmod(path, info.Mode().Perm()&0o600)
}
