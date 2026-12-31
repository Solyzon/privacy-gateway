package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ClaudeDirs rend ~/.claude puis les autres dossiers de compte, ceux qu'une session vise par CLAUDE_CONFIG_DIR.
func (s Service) ClaudeDirs() []string {
	dirs := []string{filepath.Join(s.UserHome, ".claude")}
	others, _ := filepath.Glob(filepath.Join(s.UserHome, ".claude-*"))
	for _, dir := range others {
		if _, err := os.Stat(filepath.Join(dir, ".claude.json")); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// SettingsFiles rend le fichier de réglages de chaque compte, une seule fois quand plusieurs dossiers partagent le même.
func (s Service) SettingsFiles() []string {
	var files, seen []string
	for _, dir := range s.ClaudeDirs() {
		path := filepath.Join(dir, "settings.json")
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		if !slices.Contains(seen, real) {
			seen = append(seen, real)
			files = append(files, path)
		}
	}
	return files
}

func (s Service) wireAccounts() error {
	var failures []error
	for _, path := range s.SettingsFiles() {
		current, err := BaseURL(path)
		if err == nil && s.KeepWiring && !s.ours(current) {
			continue
		}
		if err := restrict(path); err != nil {
			failures = append(failures, errors.New(s.short(path)+" : "+err.Error()))
			continue
		}
		if err == nil && current == s.URL() {
			continue
		}
		if err := SetBaseURL(path, s.URL()); err != nil {
			failures = append(failures, errors.New(s.short(path)+" : "+err.Error()))
		}
	}
	return errors.Join(failures...)
}

func (s Service) short(path string) string {
	return strings.Replace(path, s.UserHome, "~", 1)
}

// Unwired nomme les réglages de compte qui ne visent pas la passerelle.
func (s Service) Unwired() []string {
	var holes []string
	for _, path := range s.SettingsFiles() {
		switch url, err := BaseURL(path); {
		case err != nil:
			holes = append(holes, s.short(path)+" illisible : "+err.Error())
		case url != s.URL():
			holes = append(holes, "ANTHROPIC_BASE_URL vaut \""+url+"\" dans "+s.short(path))
		}
	}
	return holes
}

// Accounts associe l'identifiant de chaque compte connu de ce poste à son adresse.
func (s Service) Accounts() map[string]string {
	known := map[string]string{}
	files := []string{filepath.Join(s.UserHome, ".claude.json")}
	for _, dir := range s.ClaudeDirs() {
		files = append(files, filepath.Join(dir, ".claude.json"))
	}
	for _, path := range files {
		var config struct {
			Account struct {
				ID    string `json:"accountUuid"`
				Email string `json:"emailAddress"`
			} `json:"oauthAccount"`
		}
		if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &config) == nil && config.Account.ID != "" {
			known[config.Account.ID] = config.Account.Email
		}
	}
	return known
}

func (s Service) unwireAccounts() error {
	var failures []error
	for _, path := range s.SettingsFiles() {
		current, err := BaseURL(path)
		if err == nil && s.ours(current) {
			err = UnsetBaseURL(path, current)
		}
		if err != nil {
			failures = append(failures, errors.New(s.short(path)+" : "+err.Error()))
		}
	}
	return errors.Join(failures...)
}
