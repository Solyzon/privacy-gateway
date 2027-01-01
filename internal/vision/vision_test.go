package vision

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestTheReaderIsCompiledFromTheseSources(t *testing.T) {
	recorded, err := os.ReadFile("helper/sources.sha256")
	if err != nil {
		t.Fatal(err)
	}
	now := ""
	for _, name := range []string{"build.sh", "Reader.swift", "reader-darwin-universal.gz"} {
		raw, err := os.ReadFile(filepath.Join("helper", name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		now += hex.EncodeToString(sum[:]) + "  " + name + "\n"
	}
	if now != string(recorded) {
		t.Fatal("le lecteur d'images n'est pas compilé depuis ces sources : internal/vision/helper/build.sh sur un Mac, puis committer le .gz et sources.sha256")
	}
}

func TestImagesShareOneWaitForTheReader(t *testing.T) {
	r := New(t.TempDir())
	r.mu.Lock()
	if r.settle(200 * time.Millisecond) {
		t.Fatal("a reader still loading is ready")
	}
	start := time.Now()
	if r.settle(time.Minute); time.Since(start) > 100*time.Millisecond {
		t.Fatal("the second image waited again")
	}
	r.loaded.Store(true)
	if !r.settle(0) || r.patience.Load() != 0 {
		t.Fatal("the next loading would not be waited for")
	}
}

func reader(t *testing.T) *Reader {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	r := Shared()
	t.Cleanup(r.Close)
	return r
}

func picture(t *testing.T, format string, pdf []byte) string {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "a."+format)
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("sips", "-Z", "1200", "-s", "format", format, in, "--out", out).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func TestPassagesAreHidden(t *testing.T) {
	r := reader(t)
	pdf := SamplePDF("Contact : zoe.quint@orange.fr", "Ligne lisible")
	files := map[string]string{"png": picture(t, "png", pdf), "jpeg": picture(t, "jpeg", pdf), "pdf": base64.StdEncoding.EncodeToString(pdf)}
	for name, data := range files {
		const value = "zoe.quint@orange.fr"
		out, media, err := r.Redact(data, name == "pdf", func(texts []Text) Choice {
			for i, text := range texts {
				if at := strings.Index(text.Value, value); at >= 0 {
					return Choice{Boxes: []Box{{Text: i, Start: len([]rune(text.Value[:at])), End: len([]rune(text.Value[:at])) + len(value), Label: "REPERE"}}}
				}
			}
			t.Errorf("%s: value not read: %v", name, texts)
			return Choice{}
		}, func(b Box, again string) string {
			if !strings.Contains(again, value) {
				return ""
			}
			return b.Label
		})
		if err != nil || out == "" || !strings.HasSuffix(media, name) {
			t.Fatal(name, media, err)
		}
		_, _, err = r.Redact(out, name == "pdf", func(texts []Text) Choice {
			all := ""
			for _, text := range texts {
				all += text.Value + "\n"
			}
			if strings.Contains(all, "quint") || strings.Contains(all, "orange") || !strings.Contains(all, "Contact") || !strings.Contains(all, "Ligne lisible") {
				t.Errorf("%s: after hiding: %q", name, all)
			}
			return Choice{}
		}, nil)
		if err != nil {
			t.Fatal(name, err)
		}
	}
}

func TestAnUnreadableFileIsAnErrorAndTheReaderGoesOn(t *testing.T) {
	r := reader(t)
	for _, data := range []string{"AAAA", "pas du base64 !"} {
		if _, _, err := r.Redact(data, false, func([]Text) Choice { return Choice{} }, nil); err == nil {
			t.Fatal("no error for", data)
		}
	}
	if err := r.Warm(); err != nil {
		t.Fatal(err)
	}
}

// Une image que Vision refuse, ou un lecteur tombé, ne doit jamais laisser partir les suivantes sans lecture.
func TestPicturesAreStillReadAfterTheReaderDied(t *testing.T) {
	r := reader(t)
	good := picture(t, "png", SamplePDF("Ligne lisible"))
	pixel := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	read := func(data string) error {
		_, _, err := r.Redact(data, false, func([]Text) Choice { return Choice{} }, nil)
		return err
	}
	for range pauseAfter + 1 {
		if read(pixel) == nil {
			t.Fatal("a one pixel picture was read")
		}
	}
	for _, when := range []string{"after refused pictures", "after a death", "after the restart"} {
		if when == "after a death" {
			r.cmd.Process.Kill()
			r.cmd.Process.Wait()
		}
		start := time.Now()
		if err := read(good); err != nil {
			t.Fatalf("%s: %v after %v", when, err, time.Since(start))
		}
	}
}

func TestTouchLoadsTheReaderAndRestKeepsItWhileThereIsActivity(t *testing.T) {
	r := Shared()
	if !r.Available() {
		t.Skip("lecteur absent")
	}
	defer r.Close()
	if err := r.Warm(); err != nil {
		t.Fatal(err)
	}
	r.Touch()
	r.mu.Lock()
	loaded := r.loaded.Load() && r.cmd != nil
	r.mu.Unlock()
	if !loaded {
		t.Fatal("reader not loaded by activity")
	}
	r.rest()
	if r.cmd == nil {
		t.Fatal("reader unloaded during activity")
	}
	r.used.Store(time.Now().Add(-idleAfter - time.Second).UnixNano())
	r.rest()
	if r.cmd != nil {
		t.Fatal("reader still loaded after the silence")
	}
}

func TestTheCellsOfAWideRowStayApart(t *testing.T) {
	raw, err := os.ReadFile("testdata/columns.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = reader(t).Redact(base64.StdEncoding.EncodeToString(raw), false, func(texts []Text) Choice {
		if len(texts) != 1 || !strings.Contains(texts[0].Value, "\nCamille Durand   Sur place") {
			t.Errorf("cells run together: %+v", texts)
		}
		return Choice{}
	}, func(Box, string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
}
