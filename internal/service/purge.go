// Efface tout ce que la passerelle a posé sur le poste, et dit ce qui reste.
package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func (s Service) checkStateFolder() error {
	info, err := os.Lstat(s.Home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	user, err := filepath.EvalSymlinks(s.UserHome)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(s.Home)
	if err != nil {
		return err
	}
	if !info.IsDir() || real != filepath.Join(user, ".solyzon", "privacy-gateway") {
		return fmt.Errorf("%s n'est pas le dossier d'état attendu ou mène ailleurs, rien n'y est effacé", s.Home)
	}
	return nil
}

func (s Service) Purge() ([]string, error) {
	if err := s.Uninstall(); err != nil {
		return nil, err
	}
	if s.OS == "darwin" && !waitFor(drainLimit, func() bool { return !s.loaded() }) {
		return nil, errors.New("la passerelle tourne encore, rien n'est effacé")
	}
	if err := s.checkStateFolder(); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(s.Home); err != nil {
		return nil, err
	}
	return s.remaining(), nil
}

func (s Service) remaining() []string {
	paths := []string{s.Home, s.unitPath()}
	if s.OS == "darwin" {
		paths = []string{s.Home, s.plistPath(),
			filepath.Join(s.UserHome, "Applications", "Passerelle Solyzon.app"),
			filepath.Join(s.UserHome, "Library", "LaunchAgents", "com.solyzon.gateway-bar.plist")}
	}
	var left []string
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			left = append(left, s.short(path))
		}
	}
	for _, path := range s.SettingsFiles() {
		if url, err := BaseURL(path); err != nil {
			left = append(left, s.short(path)+" illisible : "+err.Error())
		} else if s.ours(url) {
			left = append(left, BaseURLKey+" dans "+s.short(path))
		}
	}
	if provider, _, err := CodexState(s.CodexConfig()); err != nil || provider == CodexProvider {
		left = append(left, "réglage de "+s.short(s.CodexConfig()))
	}
	if Healthy(s.Base()) {
		left = append(left, "un processus répond encore sur "+s.Base())
	}
	return left
}
