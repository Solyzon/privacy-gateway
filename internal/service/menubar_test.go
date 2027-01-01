package service

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const barInfo = "<dict><key>CFBundleIdentifier</key><string>com.solyzon.gateway-bar</string><key>CFBundleExecutable</key><string>GatewayBar</string></dict>"

type entry struct {
	name, body string
	mode       fs.FileMode
}

func barZip(t *testing.T, info, program string, extra ...entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bar.zip")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(out)
	for _, e := range append([]entry{{menuBarName + "/Contents/Info.plist", info, 0o644}, {menuBarName + "/" + menuBarBinary, program, 0o755}}, extra...) {
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		header.SetMode(e.mode)
		w, err := z.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.body))
	}
	if err := errors.Join(z.Close(), out.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}

func mac(t *testing.T, launchctl func(args []string) error) (Service, *[]string) {
	calls := &[]string{}
	s := purgeable(t)
	s.OS = "darwin"
	s.Label = "test"
	s.Run = func(_ string, args ...string) ([]byte, error) {
		*calls = append(*calls, strings.Join(args, " "))
		return nil, launchctl(args)
	}
	return s, calls
}

func session(graphical bool) func([]string) error {
	return func(args []string) error {
		if args[0] == "print" && (!graphical || strings.Count(args[1], "/") > 1) {
			return errors.New("absent")
		}
		return nil
	}
}

func program(s Service) string {
	raw, _ := os.ReadFile(filepath.Join(s.menuBarApp(), menuBarBinary))
	return string(raw)
}

func TestABoobyTrappedZipLaysNothing(t *testing.T) {
	s, calls := mac(t, session(true))
	for name, archive := range map[string]string{
		"climbs out":  barZip(t, barInfo, "x", entry{menuBarName + "/../../escaped", "x", 0o644}),
		"elsewhere":   barZip(t, barInfo, "x", entry{"other/file", "x", 0o644}),
		"link":        barZip(t, barInfo, "x", entry{menuBarName + "/Contents/link", "/etc", fs.ModeSymlink | 0o777}),
		"another app": barZip(t, strings.Replace(barInfo, "gateway-bar", "other", 1), "x"),
	} {
		if _, err := s.InstallMenuBar(archive); err == nil {
			t.Error(name, ": accepted")
		}
	}
	left, _ := filepath.Glob(filepath.Join(s.UserHome, "*", "*"))
	if len(*calls) != 0 || len(left) != 0 {
		t.Fatal("something was touched:", *calls, left)
	}
}

func TestAnIconThatDoesNotLoadGivesBackThePreviousOne(t *testing.T) {
	var s Service
	s, _ = mac(t, func(args []string) error {
		if args[0] == "bootstrap" && program(s) == "new" {
			return errors.New("refused")
		}
		return session(true)(args)
	})
	limit := startLimit
	startLimit = 100_000_000
	defer func() { startLimit = limit }()
	if _, err := s.InstallMenuBar(barZip(t, barInfo, "old")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InstallMenuBar(barZip(t, barInfo, "new")); err == nil {
		t.Fatal("a refused agent was reported installed")
	}
	if program(s) != "old" {
		t.Fatal("previous icon lost:", program(s))
	}
}

func TestWithoutAGraphicalSessionTheIconIsLaidForTheNextLogin(t *testing.T) {
	s, calls := mac(t, session(false))
	archive := barZip(t, barInfo, "x")
	for _, want := range []MenuBar{MenuBarAtLogin, MenuBarUnchanged} {
		if got, err := s.InstallMenuBar(archive); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	if _, err := os.Stat(s.menuBarAgent().plistPath()); err != nil || program(s) != "x" {
		t.Fatal("not laid:", err)
	}
	if slices.ContainsFunc(*calls, func(c string) bool { return strings.HasPrefix(c, "boot") }) {
		t.Fatal("launchd asked without a session:", *calls)
	}
}

func TestInstallLeavesTheIconAloneAndUninstallRemovesIt(t *testing.T) {
	s := installable(t, free(t), true)
	app, plist := filepath.Join(s.menuBarApp(), "kept"), s.menuBarAgent().plistPath()
	put(app)
	put(plist)
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{app, plist} {
		if raw, _ := os.ReadFile(path); string(raw) != "x" {
			t.Fatal("install touched the icon:", path)
		}
	}
	if err := s.Uninstall(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{s.menuBarApp(), plist} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("left after uninstall:", path)
		}
	}
}

func TestTheDailyCheckNeverLaysAnIconNobodyAskedFor(t *testing.T) {
	requests := 0
	u, calls := published(t, "0.11.0", &requests)
	if _, err := u.Run(context.Background(), UpdateApply); err != nil || requests != 1 {
		t.Fatal(requests, err)
	}
	put(filepath.Join(u.Service.menuBarApp(), "Contents", "Info.plist"))
	_, err := u.Run(context.Background(), UpdateApply)
	if err == nil || !strings.Contains(err.Error(), "icône") {
		t.Fatal("an outdated icon was not looked for:", err, *calls)
	}
}

func TestTheMenuBarIsCompiledFromTheseSources(t *testing.T) {
	recorded, err := os.ReadFile("../../menubar/sources.sha256")
	if err != nil {
		t.Fatal(err)
	}
	sources, err := filepath.Glob("../../menubar/*.swift")
	if err != nil {
		t.Fatal(err)
	}
	now := ""
	for _, path := range append([]string{"../../menubar/build.sh"}, sources...) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		now += hex.EncodeToString(sum[:]) + "  " + filepath.Base(path) + "\n"
	}
	if now != string(recorded) {
		t.Fatal("les sources de l'icône ont changé sans recompilation : menubar/build.sh sur un Mac, puis committer le zip et sources.sha256")
	}
	app, err := unpackMenuBar("../../menubar/"+MenuBarZip, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, err := os.ReadFile("../../cmd/privacy-gateway/main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(main), "var version = \""+plistValue(app, "CFBundleShortVersionString")+"\"") {
		t.Fatal("l'icône compilée n'a pas la version de la passerelle : menubar/build.sh sur un Mac, puis committer le zip et sources.sha256")
	}
}
