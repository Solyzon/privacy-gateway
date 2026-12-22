//go:build darwin

package service

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveReplaceNeverRefuses(t *testing.T) {
	if os.Getenv("PGW_LAUNCHD") == "" {
		t.Skip("PGW_LAUNCHD=1 pour essayer une vraie mise à jour launchd, sous un autre nom et un autre port")
	}
	dir := t.TempDir()
	build := func(name string) string {
		out := filepath.Join(dir, name)
		cmd := exec.Command("go", "build", "-ldflags", "-X main.version="+name, "-o", out, "../../cmd/privacy-gateway")
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v", raw, err)
		}
		return out
	}
	s := Default()
	s.Label, s.Addr, s.Home, s.UserHome = "com.solyzon.privacy-gateway-test", "127.0.0.1:18787", filepath.Join(dir, "home"), filepath.Join(dir, "user")
	s.Source = build("one")
	t.Cleanup(func() { s.Run("launchctl", "bootout", s.launchdTarget()) })
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	version := func() string {
		client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := client.Get(s.URL() + "/healthz")
		if err != nil {
			return err.Error()
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}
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
	s.Source = build("two")
	slow, err := net.Dial("tcp", s.Addr)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	fmt.Fprintf(slow, "POST /v1/messages HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\n{", s.Addr)
	answered := make(chan string, 1)
	go func() {
		time.Sleep(30 * time.Second)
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
	broken := filepath.Join(dir, "broken")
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
	fmt.Printf("%d requêtes, %d refusées, coupure la plus longue %s\n", total.Load(), refused.Load(), time.Duration(longest.Load()))
	if longest.Load() > int64(100*time.Millisecond) {
		t.Fatal("coupure trop longue")
	}
	out, _ := s.Run("launchctl", "print", s.launchdTarget())
	for _, line := range strings.Split(string(out), "\n") {
		if pid, ok := strings.CutPrefix(strings.TrimSpace(line), "pid = "); ok {
			exec.Command("kill", "-9", pid).Run()
		}
	}
	started := time.Now()
	if !waitFor(20*time.Second, func() bool { return strings.Contains(version(), `"two"`) }) {
		t.Fatal("launchd n'a pas relancé la passerelle tuée")
	}
	fmt.Println("relancée après kill -9 en", time.Since(started).Round(time.Millisecond))
}
