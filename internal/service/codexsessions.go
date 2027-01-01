package service

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var codexRollout = regexp.MustCompile(`([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.jsonl$`)

// CodexSessions rend l'identifiant des conversations que Codex a écrites depuis since, sans ouvrir leurs fichiers.
func (s Service) CodexSessions(since time.Time) (map[string]time.Time, error) {
	found := map[string]time.Time{}
	err := filepath.WalkDir(filepath.Join(s.UserHome, ".codex", "sessions"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		id := codexRollout.FindStringSubmatch(strings.ToLower(d.Name()))
		if id == nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(since) {
			found[id[1]] = info.ModTime()
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return found, nil
	}
	return found, err
}
