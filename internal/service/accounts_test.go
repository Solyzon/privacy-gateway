package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEveryAccountFolderIsWired(t *testing.T) {
	home := t.TempDir()
	write := func(path, content string) {
		full := filepath.Join(home, path)
		os.MkdirAll(filepath.Dir(full), 0o700)
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude.json", `{"oauthAccount":{"accountUuid":"one","emailAddress":"SZ_EMAIL_40c0b1f65c55"}}`)
	write(".claude/settings.json", `{"model":"opus"}`)
	write(".claude-2/.claude.json", `{"oauthAccount":{"accountUuid":"two","emailAddress":"SZ_EMAIL_4c0a42936c0e"}}`)
	os.Symlink(filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".claude-2", "settings.json"))
	write(".claude-3/.claude.json", `{}`)
	write(".claude-3/settings.json", `{"env":{"A":"b"}}`)
	write(".claude-backup/settings.json", `{}`)

	s := Service{UserHome: home, Addr: Addr}
	if holes := s.Unwired(); len(holes) != 2 {
		t.Fatalf("deux réglages distincts à brancher : %v", holes)
	}
	if err := s.wireAccounts(); err != nil {
		t.Fatal(err)
	}
	if holes := s.Unwired(); len(holes) != 0 {
		t.Fatalf("encore en direct : %v", holes)
	}
	if info, _ := os.Lstat(filepath.Join(home, ".claude-2", "settings.json")); info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("le lien entre comptes a été remplacé par un fichier")
	}
	if url, _ := BaseURL(filepath.Join(home, ".claude-backup", "settings.json")); url != "" {
		t.Fatal("un dossier sans compte a été modifié")
	}
	if known := s.Accounts(); known["one"] != "SZ_EMAIL_40c0b1f65c55" || known["two"] != "SZ_EMAIL_4c0a42936c0e" || len(known) != 2 {
		t.Fatalf("comptes inattendus : %v", known)
	}
	if err := s.unwireAccounts(); err != nil {
		t.Fatal(err)
	}
	if holes := s.Unwired(); len(holes) != 2 {
		t.Fatalf("un réglage vise encore la passerelle : %v", holes)
	}
}
