// Pose et retire l'icône de la barre des menus du Mac, depuis son zip.
package service

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	MenuBarZip    = "privacy-gateway-menubar-darwin-universal.zip"
	menuBarLabel  = "com.solyzon.gateway-bar"
	menuBarName   = "Passerelle Solyzon.app"
	menuBarBinary = "Contents/MacOS/GatewayBar"
	menuBarLimit  = 64 << 20
)

type MenuBar int

const (
	MenuBarUnchanged MenuBar = iota
	MenuBarRunning
	MenuBarAtLogin
)

var errNotMac = errors.New("l'icône de la barre des menus n'existe que sur Mac")

func (s Service) menuBarApp() string {
	return filepath.Join(s.UserHome, "Applications", menuBarName)
}

// MenuBarProgram est le programme de l'app posée, le seul qui puisse répondre à une demande de confirmation.
func (s Service) MenuBarProgram() string { return filepath.Join(s.menuBarApp(), menuBarBinary) }

func (s Service) menuBarAgent() Service {
	s.Label = menuBarLabel
	return s
}

func (s Service) menuBarPlist() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + menuBarLabel + `</string>
	<key>ProgramArguments</key><array><string>` + filepath.Join(s.menuBarApp(), menuBarBinary) + `</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
</dict>
</plist>
`
}

func plistValue(app, key string) string {
	raw, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	found := regexp.MustCompile(`<key>` + key + `</key>\s*<string>([^<]*)</string>`).FindSubmatch(raw)
	if found == nil {
		return ""
	}
	return string(found[1])
}

func unpackMenuBar(archive, folder string) (string, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return "", fmt.Errorf("zip illisible : %w", err)
	}
	defer z.Close()
	left := int64(menuBarLimit)
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !filepath.IsLocal(name) || name != filepath.Clean(name) || name != menuBarName && !strings.HasPrefix(name, menuBarName+"/") {
			return "", fmt.Errorf("zip refusé, chemin hors de %s : %q", menuBarName, f.Name)
		}
		target := filepath.Join(folder, name)
		if f.Mode().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if !f.Mode().IsRegular() {
			return "", fmt.Errorf("zip refusé, ni fichier ni dossier : %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		mode := fs.FileMode(0o644)
		if f.Mode()&0o111 != 0 {
			mode = 0o755
		}
		written, err := unpackFile(f, target, mode, left)
		if err != nil {
			return "", err
		}
		if left -= written; left < 0 {
			return "", errors.New("zip refusé, trop gros")
		}
	}
	app := filepath.Join(folder, menuBarName)
	if plistValue(app, "CFBundleIdentifier") != menuBarLabel || plistValue(app, "CFBundleExecutable") != filepath.Base(menuBarBinary) {
		return "", errors.New("zip refusé, ce n'est pas l'icône de la passerelle")
	}
	if info, err := os.Stat(filepath.Join(app, menuBarBinary)); err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return "", errors.New("zip refusé, exécutable absent")
	}
	return app, nil
}

func unpackFile(f *zip.File, target string, mode fs.FileMode, limit int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return 0, err
	}
	written, err := io.Copy(out, io.LimitReader(in, limit+1))
	return written, errors.Join(err, out.Close())
}

func contents(root string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			files[strings.TrimPrefix(path, root)] = info.Mode().String()
			return nil
		}
		raw, err := os.ReadFile(path)
		files[strings.TrimPrefix(path, root)] = fmt.Sprintf("%t %s", info.Mode()&0o111 != 0, raw)
		return err
	})
	return files, err
}

func sameTree(a, b string) bool {
	x, err := contents(a)
	if err != nil {
		return false
	}
	y, err := contents(b)
	return err == nil && maps.Equal(x, y)
}

func (s Service) InstallMenuBar(archive string) (MenuBar, error) {
	if s.OS != "darwin" {
		return MenuBarUnchanged, errNotMac
	}
	app, agent := s.menuBarApp(), s.menuBarAgent()
	if err := os.MkdirAll(filepath.Dir(app), 0o755); err != nil {
		return MenuBarUnchanged, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(app), ".gateway-bar-")
	if err != nil {
		return MenuBarUnchanged, err
	}
	defer os.RemoveAll(stage)
	fresh, err := unpackMenuBar(archive, stage)
	if err != nil {
		return MenuBarUnchanged, err
	}
	_, err = s.Run("launchctl", "print", s.domain())
	graphical := err == nil
	plist := []byte(s.menuBarPlist())
	oldPlist, _ := os.ReadFile(agent.plistPath())
	if bytes.Equal(oldPlist, plist) && sameTree(app, fresh) && (!graphical || agent.loaded()) {
		return MenuBarUnchanged, nil
	}
	if graphical {
		if err := agent.unregister(); err != nil {
			return MenuBarUnchanged, err
		}
	}
	previous := filepath.Join(stage, "previous")
	had := true
	if err := os.Rename(app, previous); errors.Is(err, fs.ErrNotExist) {
		had = false
	} else if err != nil {
		return MenuBarUnchanged, err
	}
	err = os.Rename(fresh, app)
	if err == nil {
		err = writePlist(agent.plistPath(), plist)
	}
	if err == nil && graphical {
		err = agent.register()
	}
	if err == nil {
		if graphical {
			return MenuBarRunning, nil
		}
		return MenuBarAtLogin, nil
	}
	back := os.RemoveAll(app)
	if had {
		back = errors.Join(back, os.Rename(previous, app))
	}
	if oldPlist == nil {
		if gone := os.Remove(agent.plistPath()); !errors.Is(gone, fs.ErrNotExist) {
			back = errors.Join(back, gone)
		}
	} else {
		back = errors.Join(back, writePlist(agent.plistPath(), oldPlist))
		if graphical && had {
			back = errors.Join(back, agent.register())
		}
	}
	if back != nil {
		return MenuBarUnchanged, errors.Join(err, fmt.Errorf("retour en arrière : %w", back))
	}
	return MenuBarUnchanged, err
}

func writePlist(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

func (s Service) HasMenuBar() bool {
	_, err := os.Lstat(s.menuBarApp())
	return s.OS == "darwin" && err == nil
}

// wakeMenuBar rouvre l'icône posée mais quittée.
func (s Service) wakeMenuBar() {
	if !s.HasMenuBar() {
		return
	}
	agent := s.menuBarAgent()
	if running, _ := agent.Running(); !running && agent.loaded() {
		s.Run("launchctl", "kickstart", agent.launchdTarget())
	}
}

func (s Service) RemoveMenuBar() error {
	if s.OS != "darwin" {
		return errNotMac
	}
	agent := s.menuBarAgent()
	_, noApp := os.Lstat(s.menuBarApp())
	_, noPlist := os.Lstat(agent.plistPath())
	if errors.Is(noApp, fs.ErrNotExist) && errors.Is(noPlist, fs.ErrNotExist) {
		return nil
	}
	if err := agent.unregister(); err != nil {
		return err
	}
	if err := os.Remove(agent.plistPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.RemoveAll(s.menuBarApp())
}
