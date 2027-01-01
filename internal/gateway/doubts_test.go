package gateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/doubts"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

func TestADoubtIsNotedWithoutItsValueThenReplayed(t *testing.T) {
	const session = "11111111-2222-3333-4444-555555555555"
	home, claude := t.TempDir(), t.TempDir()
	key, err := LoadKey(home)
	if err != nil {
		t.Fatal(err)
	}
	mail := "@orange.fr"
	text := "Animateur;Courriel\nMathieu Garnier;mga" + mail + "\nSolène Berthier;sbe" + mail + "\nKarim Haddad;kha" + mail + "\n"
	w := newWatch(home, key, "1", mask.New(key), &vision.Reader{})
	table := w.masker.NewTable()
	table.Mask(text)
	w.texts(session, table)
	var noted []doubts.Entry
	for end := time.Now().Add(5 * time.Second); len(noted) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if noted, err = doubts.Read(home); err != nil {
			t.Fatal(err)
		}
	}
	if len(noted) != 1 || noted[0].Label != "Animateur" || noted[0].Count != 3 || noted[0].Masked != 3 {
		t.Fatalf("%+v", noted)
	}
	raw, _ := os.ReadFile(filepath.Join(home, doubts.File))
	for _, v := range []string{"Mathieu", "Garnier", "mga", "Haddad"} {
		if strings.Contains(string(raw), v) {
			t.Errorf("%q is on disk: %s", v, raw)
		}
	}
	folder := filepath.Join(claude, "projects", "x")
	os.MkdirAll(folder, 0o700)
	line, _ := json.Marshal(map[string]any{"message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "content": text}}}})
	os.WriteFile(filepath.Join(folder, session+".jsonl"), line, 0o600)
	now, err := ReplayDoubts(context.Background(), home, "here", []string{claude}, &vision.Reader{})
	if err != nil || len(now) != 1 || now[0].Still != 1 || now[0].Fixed+now[0].Gone+now[0].More != 0 {
		t.Fatalf("%v %+v", err, now)
	}
	noted[0].Label, noted[0].Where = "Autre", doubts.Where(key, text)
	changed, _ := json.Marshal(noted[0])
	os.WriteFile(filepath.Join(home, doubts.File), changed, 0o600)
	if now, err = ReplayDoubts(context.Background(), home, "here", []string{claude}, &vision.Reader{}); err != nil || now[0].Fixed != 1 {
		t.Fatalf("%v %+v", err, now)
	}
}
