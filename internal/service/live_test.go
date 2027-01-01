//go:build darwin

package service

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

var liveBinaries = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "pgw-live-")
	if err != nil {
		return "", err
	}
	for _, name := range []string{"one", "two"} {
		if raw, err := exec.Command("go", "build", "-ldflags", "-X main.version="+name, "-o", filepath.Join(dir, name), "../../cmd/privacy-gateway").CombinedOutput(); err != nil {
			return "", fmt.Errorf("%s %w", raw, err)
		}
	}
	return dir, nil
})

func live(t *testing.T, name, port string) (s Service, binaries string) {
	if os.Getenv("PGW_LAUNCHD") == "" {
		t.Skip("PGW_LAUNCHD=1 pour jouer les pannes d'une mise à jour sous le vrai launchd, sous un autre nom et un autre port")
	}
	t.Parallel()
	binaries, err := liveBinaries()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s = Default()
	s.Label, s.Addr, s.Home, s.UserHome = "com.solyzon.privacy-gateway-test-"+name, "127.0.0.1:"+port, filepath.Join(dir, "home"), filepath.Join(dir, "user")
	s.Source = filepath.Join(binaries, "one")
	t.Cleanup(func() {
		s.Run("launchctl", "bootout", s.launchdTarget())
		s.dismiss()
		time.Sleep(time.Second)
		for _, pid := range s.others() {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	return s, binaries
}

func (s Service) answer() string {
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(s.URL() + "/healthz")
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return string(raw)
}

// servedBy veut la bonne version, servie par le service lui-même, seul et en priorité normale.
func servedBy(t *testing.T, s Service, version string) {
	t.Helper()
	if !waitFor(10*time.Second, func() bool { return len(s.others()) == 0 }) {
		t.Fatal("il reste des relais :", s.others())
	}
	if got := s.answer(); !strings.Contains(got, `"`+version+`"`) {
		t.Fatalf("attendu %s, reçu %s", version, got)
	}
	nice, _ := s.Run("ps", "-o", "nice=", "-p", strconv.Itoa(s.pid()))
	if s.pid() == 0 || strings.TrimSpace(string(nice)) != "0" {
		t.Fatalf("service %d en priorité %s", s.pid(), nice)
	}
	if s.Transition() != nil {
		t.Fatal("une mise à jour est encore annoncée :", *s.Transition())
	}
}

func slowRequest(t *testing.T, s Service) net.Conn {
	t.Helper()
	slow, err := net.Dial("tcp", s.Addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slow.Close() })
	fmt.Fprintf(slow, "POST %s/v1/messages HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\n{", strings.TrimPrefix(s.URL(), "http://"+s.Addr), s.Addr)
	return slow
}

func TestLiveFrozenGatewayIsRestarted(t *testing.T) {
	s, _ := live(t, "frozen", "18791")
	syscall.Kill(s.pid(), syscall.SIGSTOP)
	if err := s.Restart(); err != nil {
		t.Fatal(err)
	}
	servedBy(t, s, "one")
}

func TestLiveStrayRelayLosesThePort(t *testing.T) {
	s, _ := live(t, "stray", "18792")
	s.Run("launchctl", "bootout", s.launchdTarget())
	if !waitFor(10*time.Second, func() bool { return !s.loaded() }) {
		t.Fatal("service toujours chargé")
	}
	stray, err := s.launch(s.Binary(), s.Addr, s.Home)
	if err != nil {
		t.Fatal(err)
	}
	if !waitFor(10*time.Second, func() bool { return slices.Contains(s.holders(), stray.pid) }) {
		t.Fatal("le relais égaré n'a pas pris le port")
	}
	if err := s.register(); err != nil {
		t.Fatal(err)
	}
	syscall.Kill(stray.pid, syscall.SIGSTOP)
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	servedBy(t, s, "one")
}

func TestLiveFailingVersionGivesBackThePreviousOne(t *testing.T) {
	s, binaries := live(t, "rollback", "18793")
	s.Source = filepath.Join(t.TempDir(), "trap")
	script := "#!/bin/sh\ncase \"$*\" in *" + s.Addr + "*) exit 1 ;; esac\nexec " + filepath.Join(binaries, "two") + " \"$@\"\n"
	if err := os.WriteFile(s.Source, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Install(); err == nil {
		t.Fatal("une version qui ne démarre pas a été annoncée installée")
	}
	servedBy(t, s, "one")
}

func TestLiveHelperInstalls(t *testing.T) {
	var s Service
	raw := os.Getenv("PGW_LIVE_HELPER")
	if raw == "" {
		t.Skip("lancé par TestLiveKilledUpdateKeepsAnswering")
	}
	fields := strings.Split(raw, "\n")
	s = Default()
	s.Label, s.Addr, s.Home, s.UserHome, s.Source = fields[0], fields[1], fields[2], fields[3], fields[4]
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
}

func TestLiveKilledUpdateKeepsAnswering(t *testing.T) {
	s, binaries := live(t, "killed", "18794")
	slowRequest(t, s)
	time.Sleep(200 * time.Millisecond)
	s.Source = filepath.Join(binaries, "two")
	helper := exec.Command(os.Args[0], "-test.run=^TestLiveHelperInstalls$")
	helper.Env = append(os.Environ(), "PGW_LIVE_HELPER="+strings.Join([]string{s.Label, s.Addr, s.Home, s.UserHome, s.Source}, "\n"))
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	relayed := func() bool { return len(s.holders()) == 1 && slices.Contains(s.others(), s.holders()[0]) }
	if !waitFor(60*time.Second, relayed) {
		t.Fatal("le relais n'a pas pris le port")
	}
	if now := s.Transition(); now == nil || now.Kind != "update" || now.Phase != PhaseRelay {
		t.Fatal("mise à jour invisible :", now)
	}
	if err := s.Install(); !errors.Is(err, ErrBusy) {
		t.Fatal("deux installations en même temps :", err)
	}
	helper.Process.Kill()
	helper.Wait()
	// Un programme lancé par l'installation tuée garde le verrou le temps de démarrer.
	if !waitFor(2*time.Second, func() bool { return s.Transition() == nil }) || !strings.Contains(s.answer(), `"ok"`) {
		t.Fatal("après l'arrêt brutal :", s.Transition(), s.answer())
	}
	old := s.pid()
	syscall.Kill(old, syscall.SIGKILL)
	if !waitFor(10*time.Second, func() bool { return s.pid() != old }) {
		t.Fatal("l'ancien service ne s'arrête pas")
	}
	if err := s.Restart(); err != nil {
		t.Fatal(err)
	}
	servedBy(t, s, "two")
}

func TestLiveReplaceNeverRefuses(t *testing.T) {
	s, binaries := live(t, "replace", "18790")
	version := s.answer
	var total, refused atomic.Int64
	var longest atomic.Int64
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		down := time.Time{}
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
			total.Add(1)
			if strings.Contains(version(), `"ok"`) {
				if !down.IsZero() {
					longest.Store(max(longest.Load(), int64(time.Since(down))))
					down = time.Time{}
				}
				continue
			}
			refused.Add(1)
			if down.IsZero() {
				down = time.Now()
			}
		}
	}()
	proxied := make(chan time.Duration, 1)
	go func() {
		var worst time.Duration
		answered := time.Now()
		for count := 0; ; count++ {
			select {
			case <-stop:
				fmt.Printf("%d connexions par le proxy, attente la plus longue %s\n", count, worst)
				proxied <- worst
				return
			case <-time.After(5 * time.Millisecond):
			}
			if s.proxyProven(5*time.Second) == nil {
				worst, answered = max(worst, time.Since(answered)), time.Now()
			}
		}
	}()
	s.Source = filepath.Join(binaries, "two")
	slow := slowRequest(t, s)
	answered := make(chan string, 1)
	go func() {
		time.Sleep(20 * time.Second)
		io.WriteString(slow, "not json!")
		line, err := bufio.NewReader(slow).ReadString('\n')
		answered <- fmt.Sprint(strings.TrimSpace(line), err)
	}()
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	if !waitFor(5*time.Second, func() bool { return strings.Contains(version(), `"two"`) }) {
		t.Fatal(version())
	}
	if got := <-answered; !strings.HasPrefix(got, "HTTP/1.1 400") {
		t.Fatalf("requête en cours coupée par la mise à jour : %s", got)
	}
	servedBy(t, s, "two")
	broken := filepath.Join(t.TempDir(), "broken")
	os.WriteFile(broken, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	s.Source = broken
	if err := s.Install(); err == nil {
		t.Fatal("un binaire cassé a été installé")
	}
	if !strings.Contains(version(), `"two"`) {
		t.Fatal(version())
	}
	close(stop)
	<-finished
	if worst := <-proxied; worst > 500*time.Millisecond {
		t.Error("proxy resté sans répondre pendant la mise à jour : ", worst)
	}
	fmt.Printf("%d requêtes, %d refusées, coupure la plus longue %s\n", total.Load(), refused.Load(), time.Duration(longest.Load()))
	if longest.Load() > int64(100*time.Millisecond) {
		t.Fatal("coupure trop longue")
	}
	syscall.Kill(s.pid(), syscall.SIGKILL)
	started := time.Now()
	if !waitFor(20*time.Second, func() bool { return strings.Contains(version(), `"two"`) }) {
		t.Fatal("launchd n'a pas relancé la passerelle tuée")
	}
	fmt.Println("relancée après kill -9 en", time.Since(started).Round(time.Millisecond))
}
