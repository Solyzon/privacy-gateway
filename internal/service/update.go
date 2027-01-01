// Met la passerelle à jour depuis la dernière publication signée, et garde les réglages de la mise à jour automatique.
package service

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
	"github.com/Solyzon/privacy-gateway/internal/release"
)

const updateEvery = 24 * time.Hour

type UpdateMode int

const (
	UpdateApply UpdateMode = iota
	UpdateCheck
	UpdateUnattended
)

var ErrNoKeys = errors.New("aucune clé de publication dans cette version")

type Updater struct {
	Service Service
	Version string
	Source  release.Source
	Keys    map[string]ed25519.PublicKey
}

type Update struct {
	Current string
	Latest  string
	Due     bool
}

func (s Service) Updater(version string) Updater {
	return Updater{Service: s, Version: version, Source: release.Source{Base: release.LatestURL, Version: version}, Keys: release.Keys}
}

func (s Service) managedFile() string { return filepath.Join(s.Home, "managed-by") }
func (s Service) autoOffFile() string { return filepath.Join(s.Home, "auto-update-off") }
func (s Service) checkedFile() string { return filepath.Join(s.Home, "update-checked") }

func (s Service) ManagedBy() string {
	raw, err := os.ReadFile(s.managedFile())
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if name := strings.TrimSpace(string(raw)); name != "" {
		return name
	}
	return "unknown"
}

func (s Service) AutoUpdate() bool {
	_, err := os.Stat(s.autoOffFile())
	return errors.Is(err, fs.ErrNotExist) && s.ManagedBy() == ""
}

func (s Service) SetAutoUpdate(on bool) error {
	if on {
		if err := os.Remove(s.autoOffFile()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(s.Home, 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.autoOffFile(), nil, 0o600)
}

func (s Service) installedVersion() (string, error) {
	out, err := s.Run(s.Binary(), "version")
	fields := strings.Fields(string(out))
	if err != nil || len(fields) == 0 {
		return "", fmt.Errorf("version de %s illisible : %v", s.Binary(), err)
	}
	return fields[len(fields)-1], nil
}

func (u Updater) manifest(ctx context.Context) (release.Manifest, error) {
	if len(u.Keys) == 0 {
		return release.Manifest{}, ErrNoKeys
	}
	m, err := u.Source.Manifest(ctx)
	if err != nil {
		return m, err
	}
	return m, m.Verify(u.Keys, time.Now())
}

// MenuBar pose l'icône de la version en place, prise dans la publication signée.
func (u Updater) MenuBar(ctx context.Context) (MenuBar, error) {
	s := u.Service
	if s.OS != "darwin" {
		return MenuBarUnchanged, errNotMac
	}
	if by := s.ManagedBy(); by != "" {
		return MenuBarUnchanged, fmt.Errorf("icône conduite par %s : donner le zip à menubar install", by)
	}
	held := u.Version
	if _, err := os.Stat(s.Binary()); err == nil {
		if held, err = s.installedVersion(); err != nil {
			return MenuBarUnchanged, err
		}
	}
	m, err := u.manifest(ctx)
	if err != nil {
		return MenuBarUnchanged, err
	}
	if m.Version != held {
		return MenuBarUnchanged, fmt.Errorf("le canal publie %s, la passerelle en place est %s : privacy-gateway update d'abord", m.Version, held)
	}
	return u.layMenuBar(ctx, m)
}

func (u Updater) layMenuBar(ctx context.Context, m release.Manifest) (MenuBar, error) {
	file, err := m.Universal(MenuBarZip)
	if err != nil {
		return MenuBarUnchanged, err
	}
	if err := os.MkdirAll(u.Service.Home, 0o700); err != nil {
		return MenuBarUnchanged, err
	}
	stage, err := os.MkdirTemp(u.Service.Home, ".menubar-")
	if err != nil {
		return MenuBarUnchanged, err
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, MenuBarZip)
	if err := u.Source.Download(ctx, file, archive); err != nil {
		return MenuBarUnchanged, err
	}
	return u.Service.InstallMenuBar(archive)
}

func (u Updater) Run(ctx context.Context, mode UpdateMode) (Update, error) {
	s := u.Service
	out := Update{Current: u.Version}
	if mode == UpdateUnattended && !s.AutoUpdate() {
		return out, nil
	}
	if len(u.Keys) == 0 {
		return out, ErrNoKeys
	}
	_, err := os.Stat(s.Binary())
	switch {
	case err == nil:
		if out.Current, err = s.installedVersion(); err != nil {
			return out, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return out, err
	case mode != UpdateCheck:
		return out, errors.New("la passerelle n'est pas installée sur ce poste")
	}
	m, err := u.manifest(ctx)
	if err != nil {
		return out, err
	}
	out.Latest = m.Version
	if out.Due, err = m.Due(out.Current); err != nil || mode == UpdateCheck {
		return out, err
	}
	held := out.Current
	if out.Due {
		if err := u.apply(ctx, m); err != nil {
			return out, err
		}
		held = m.Version
	}
	if s.ManagedBy() == "" && s.HasMenuBar() && held == m.Version && plistValue(s.menuBarApp(), "CFBundleShortVersionString") != m.Version {
		if _, err := u.layMenuBar(ctx, m); err != nil {
			return out, fmt.Errorf("icône de la barre des menus : %w", err)
		}
	}
	return out, nil
}

func (u Updater) apply(ctx context.Context, m release.Manifest) error {
	s := u.Service
	file, err := m.Pick()
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.Home, "update.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("une mise à jour est déjà en cours : %w", err)
	}
	stage, err := os.MkdirTemp(s.Home, ".update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	fresh := filepath.Join(stage, release.Project)
	if err := u.Source.Download(ctx, file, fresh); err != nil {
		return err
	}
	if out, err := s.Run(fresh, "install", "--keep-wiring"); err != nil {
		return fmt.Errorf("la nouvelle version ne s'est pas installée : %w %s", err, access.Redact(strings.TrimSpace(string(out))))
	}
	return nil
}

func (s Service) UpdateDue() bool {
	if len(release.Keys) == 0 || !s.AutoUpdate() {
		return false
	}
	info, err := os.Stat(s.checkedFile())
	return err != nil || time.Since(info.ModTime()) >= updateEvery
}

// SpawnUpdate lance la mise à jour hors du service, que son arrêt ne doit pas emporter.
func (s Service) SpawnUpdate() error {
	if err := os.WriteFile(s.checkedFile(), []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return err
	}
	args := []string{"update", "--unattended"}
	if s.OS == "linux" {
		unit := append([]string{"--user", "--collect", "--quiet", "--property=KillMode=process", s.Binary()}, args...)
		if out, err := s.Run("systemd-run", unit...); err != nil {
			return fmt.Errorf("systemd-run: %w %s", err, out)
		}
		return nil
	}
	log, err := os.OpenFile(filepath.Join(s.Home, "stderr.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(s.Binary(), args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			fmt.Fprintln(os.Stderr, "mise à jour :", err)
		}
	}()
	return nil
}
