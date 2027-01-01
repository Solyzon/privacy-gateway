package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

func TestFilesAreReadBeforeTheyLeave(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	var sent []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent = append(sent, string(raw))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"content":[{"type":"text","text":"`+token(string(raw))+`"}]}`)
	}))
	defer upstream.Close()
	g, err := New(Config{Upstream: upstream.URL, Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	g.files.reader = vision.Shared()
	if err := g.files.reader.Warm(); err != nil {
		t.Fatal(err)
	}
	defer g.files.reader.Close()
	const value = "zoe.quint" + "@orange.fr"
	page := base64.StdEncoding.EncodeToString(vision.SamplePDF("Contact : "+value, "Ligne lisible"))
	in := `{"messages":[{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"` + page + `"}}]}]}`
	for range 2 {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/messages", strings.NewReader(in))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Claude-Code-Session-Id", "0a1b2c3d-0000-4000-8000-000000000001")
		g.ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), value) {
			t.Fatal("the value was not put back:", w.Body.String())
		}
	}
	if strings.Contains(sent[0], page) || token(sent[0]) == "" {
		t.Fatal("the page left as it was")
	}
	if sent[0] != sent[1] {
		t.Fatal("the same page left with other bytes")
	}
}

func token(s string) string {
	i := strings.Index(s, "SZ_EMAIL_")
	if i < 0 {
		return ""
	}
	return s[i : i+len("SZ_EMAIL_")+12]
}

func TestOnlyCertainReadingsAreHidden(t *testing.T) {
	for _, c := range []struct {
		kind          mask.Kind
		value, before string
		want          bool
	}{
		{mask.Phone, "06 " + "47 83 15 29", "", true},
		{mask.Phone, "+33 6 " + "47 83 15 29", "", true},
		{mask.Phone, "06478" + "31529", "Téléphone : ", true},
		{mask.Phone, "06478" + "31529", "N° de station ANFR ", false},
		{mask.Phone, "06 47 83 " + "1529", "Tél : ", false},
		{mask.Address, "12 rue de la " + "Gare, 44000 Nantes", "", true},
		{mask.Address, "2026 Bay-" + "Area Fall", "", false},
		{mask.Email, "zoe.quint" + "@orange.fr", "", true},
		{mask.Email, "Iea.martin" + "@orange.fr", "", false},
		{mask.Secret, "Soleil-" + "Vert92!", "", true},
		{mask.Secret, "kL9vTr2w" + "QzOpXs", "", false},
		{mask.Secret, "lapin-" + "vert92!", "", false},
		{mask.Secret, "0a1b2c3d" + "-4e5f-6071", "", true},
	} {
		if got := certain(mask.Record{Kind: c.kind, Value: c.value}, c.before); got != c.want {
			t.Errorf("%s %q after %q: %v", c.kind, c.value, c.before, got)
		}
	}
}

func TestAKeyThatCannotBeReadExactlyIsHiddenWithoutPlaceholder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "a.png")
	key := "ghp_" + "kIl0OvTr2wQz8pXsB4nMc6dFg7hJkIl0OvTr"
	if err := os.WriteFile(in, vision.SamplePDF("Jeton : "+key, "Ligne lisible"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("sips", "-Z", "1200", "-s", "format", "png", in, "--out", out).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	f := newFiles(t.TempDir())
	f.reader = vision.Shared()
	if err := f.reader.Warm(); err != nil {
		t.Fatal(err)
	}
	defer f.reader.Close()
	table := mask.New(make([]byte, 32)).NewTable()
	v := f.read(body.File{Kind: "image", Data: base64.StdEncoding.EncodeToString(raw)}, table)
	if v.checked.Data == "" || len(v.values) != 0 || !slices.Equal(v.checked.Tokens, []string{blindNote}) {
		t.Fatal("hidden:", v.checked.Data != "", "values:", len(v.values), "notes:", v.checked.Tokens)
	}
}

func TestAMissedImageIsReadOnceTheReaderIsReady(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	f := newFiles(t.TempDir())
	f.reader, f.watch, f.seen = vision.Shared(), &watch{}, &seen{}
	defer f.reader.Close()
	table := mask.New(make([]byte, 32)).NewTable()
	page := body.File{Kind: "PDF", Data: base64.StdEncoding.EncodeToString(vision.SamplePDF("Contact : zoe.quint" + "@orange.fr"))}
	key := sha256.Sum256([]byte("s\x00" + table.ChoicesID() + "\x00" + page.Data))
	check := f.check(t.Context(), "s", table)
	f.put(key, verdict{missed: time.Now()})
	if check(page).Read {
		t.Fatal("an unready reader was waited for")
	}
	if err := f.reader.Warm(); err != nil {
		t.Fatal(err)
	}
	if got := check(page); !got.Read || got.Data == "" {
		t.Fatal("the missed page still leaves unread")
	}
	f.put(key, verdict{missed: time.Now(), failures: 2})
	if check(page).Read {
		t.Fatal("a page that makes the reader fail is tried again at once")
	}
	f.put(key, verdict{missed: time.Now().Add(-2 * retryAfter), failures: 2})
	if !check(page).Read {
		t.Fatal("a page missed on a full disk is never read again")
	}
}

func TestAnIdentityDocumentHidesItsBandAndHolder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	f := newFiles(t.TempDir())
	f.reader = vision.Shared()
	if err := f.reader.Warm(); err != nil {
		t.Fatal(err)
	}
	defer f.reader.Close()
	read := func(data string) string {
		var all []string
		_, _, err := f.reader.Redact(data, true, func(texts []vision.Text) vision.Choice {
			for _, text := range texts {
				all = append(all, text.Value)
			}
			return vision.Choice{}
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(all, "\n")
	}
	card := base64.StdEncoding.EncodeToString(vision.SamplePDF("CARTE NATIONALE D'IDENTITE / IDENTITY CARD", "Nom : QUINTARD", "Sexe : F", "Nationality FRA", "QUINTARD<<ZOE<<<<<<<<<<<<<<<<<", "9001011F3001019FRA<<<<<<<<<<<4"))
	v := f.read(body.File{Kind: "PDF", Data: card}, mask.New(make([]byte, 32)).NewTable())
	named := slices.ContainsFunc(v.values, func(r mask.Record) bool { return r.Kind == mask.Name && r.Value == "QUINTARD" })
	if !named || !slices.Contains(v.checked.Tokens, identityNote) {
		t.Fatal("values:", len(v.values), "notes:", v.checked.Tokens)
	}
	table := mask.New(make([]byte, 32)).NewTable()
	for _, r := range v.values {
		table.Use(r)
	}
	if back := table.Unmask(v.checked.Tokens[0]); mask.Placeholder.MatchString(back) {
		t.Errorf("a value read on the card does not come back in a tool: %s", back)
	}
	if after := read(v.checked.Data); strings.Contains(after, "QUINTARD") || strings.Contains(after, "9001011") || !strings.Contains(after, "Nationality") {
		t.Fatalf("after hiding: %q", after)
	}
}

func TestALabelledSecretAndAPersonAreHiddenInAPicture(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	f := newFiles(t.TempDir())
	f.reader = vision.Shared()
	if err := f.reader.Warm(); err != nil {
		t.Fatal(err)
	}
	defer f.reader.Close()
	picture := func(lines ...string) string {
		dir := t.TempDir()
		in, out := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "a.png")
		if err := os.WriteFile(in, vision.SamplePDF(lines...), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command("sips", "-Z", "1200", "-s", "format", "png", in, "--out", out).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(raw)
	}
	read := func(data string) string {
		var all []string
		if _, _, err := f.reader.Redact(data, false, func(texts []vision.Text) vision.Choice {
			for _, text := range texts {
				all = append(all, text.Value)
			}
			return vision.Choice{}
		}, nil); err != nil {
			t.Fatal(err)
		}
		return strings.Join(all, "\n")
	}
	table := func() *mask.Table { return mask.New(make([]byte, 32)).NewTable() }
	v := f.read(body.File{Kind: "image", Data: picture("Nom : Lefort", "Prenom : Bastien", "E-mail : b.quintard"+"@orange.fr", "Mot de passe : 49uyADxk"+"OF8Lua", "Billet : Prevente", "Montant : 42,50")}, table())
	after := read(v.checked.Data)
	for _, hidden := range []string{"Lefort", "Bastien", "orange.fr", "49uyADxk"} {
		if strings.Contains(after, hidden) {
			t.Errorf("%q still readable: %q", hidden, after)
		}
	}
	if !strings.Contains(after, "Prevente") || !strings.Contains(after, "42,50") || !slices.Contains(v.checked.Tokens, blindNote) {
		t.Errorf("after hiding %q, notes %q", after, v.checked.Tokens)
	}
	v = f.read(body.File{Kind: "image", Data: picture("Membres du groupe", "Bastien LEFORT", "Mode Sombre", "FRANCE METROPOLITAINE")}, table())
	if after := read(v.checked.Data); strings.Contains(after, "LEFORT") || !strings.Contains(after, "Membres") || !strings.Contains(after, "Sombre") || !strings.Contains(after, "FRANCE") {
		t.Errorf("a name alone on its line: %q", after)
	}
	known, sentence := table(), body.File{Kind: "image", Data: picture("Passer Orzo Tarbek en externe", "Nuit Orzo, 42,50")}
	check := f.check(t.Context(), "s", known)
	if first := check(sentence); first.Data != "" {
		t.Errorf("an unknown name in a sentence: %q", first.Tokens)
	}
	known.Use(mask.Record{Kind: mask.Name, Value: "Orzo Tarbek"})
	if v := f.read(sentence, known); v.checked.Data == "" {
		t.Error("a person of the session stayed readable in a picture")
	} else if after := read(v.checked.Data); strings.Contains(after, "Tarbek") || !strings.Contains(after, "externe") || !strings.Contains(after, "Nuit Orzo") {
		t.Errorf("a person of the session in a picture: %q", after)
	}
	if again := check(sentence); again.Data != "" {
		t.Error("a picture already sent changed during the session")
	}
	for _, mockup := range [][]string{
		{"Nom : Camille Durand", "E-mail : camille@example.com", "Mot de passe : ********", "Se connecter"},
		{"Mon profil", "Nom : Camille Durand", "Mot de passe oublie ?", "Votre mot de passe", "hello@studio.fr"},
	} {
		if v := f.read(body.File{Kind: "image", Data: picture(mockup...)}, table()); v.checked.Data != "" {
			t.Errorf("mockup %q touched: %q", mockup[0], v.checked.Tokens)
		}
	}
}
