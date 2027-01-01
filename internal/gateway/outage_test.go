package gateway

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOutageIsInvisibleToTheClient(t *testing.T) {
	for _, path := range []string{"/v1/messages", "/v1/files"} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		home := t.TempDir()
		g, _ := New(Config{Upstream: "http://" + addr, Home: home, Version: "test", Hold: 10 * time.Second})
		srv := httptest.NewServer(g)

		var body atomic.Value
		back := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			body.Store(string(b))
			io.WriteString(w, `{}`)
		})}
		defer back.Close()
		time.AfterFunc(700*time.Millisecond, func() {
			if ln, err := net.Listen("tcp", addr); err == nil {
				back.Serve(ln)
			}
		})
		resp, out := post(t, srv.URL, path, requestBody(false))
		srv.Close()
		if got, _ := body.Load().(string); resp.StatusCode != 200 || !strings.Contains(got, `"messages"`) {
			t.Fatalf("%s: got %d %s, upstream read %q", path, resp.StatusCode, out, got)
		}
		if log, _ := os.ReadFile(filepath.Join(home, "status.log")); !strings.Contains(string(log), `"held_ms":`) {
			t.Fatalf("%s: outage not logged: %s", path, log)
		}
	}
}

func TestCutConnectionRepeatsOnlyGenerations(t *testing.T) {
	for path, want := range map[string]struct{ status, calls int }{"/v1/messages": {200, 2}, "/v1/messages/batches": {502, 1}} {
		var calls atomic.Int32
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			if calls.Add(1) == 1 {
				panic(http.ErrAbortHandler)
			}
			io.WriteString(w, `{}`)
		}))
		defer up.Close()
		g, _ := New(Config{Upstream: up.URL, Home: t.TempDir(), Version: "test", Hold: 5 * time.Second})
		srv := httptest.NewServer(g)
		defer srv.Close()
		if resp, _ := post(t, srv.URL, path, requestBody(false)); resp.StatusCode != want.status || int(calls.Load()) != want.calls {
			t.Errorf("%s: got %d after %d calls, want %v", path, resp.StatusCode, calls.Load(), want)
		}
	}
}

func TestDeadDNSUsesTheLastAddress(t *testing.T) {
	up := httptest.NewServer(http.NotFoundHandler())
	defer up.Close()
	d := newDialer()
	d.Resolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dns down")
	}}
	if _, err := d.DialContext(context.Background(), "tcp", "api.example.com:443"); err == nil {
		t.Fatal("the name should not resolve")
	}
	d.known["api.example.com:443"] = up.Listener.Addr().String()
	conn, err := d.DialContext(context.Background(), "tcp", "api.example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
