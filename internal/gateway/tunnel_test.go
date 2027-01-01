package gateway

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

type proxied struct {
	home, addr string
	stop       context.CancelFunc
	done       chan error
}

func proxy(t *testing.T, upstream string) proxied {
	t.Helper()
	p := proxied{home: t.TempDir(), done: make(chan error, 1)}
	g, err := New(Config{Upstream: upstream, Home: p.home, Version: "test", Protect: true, Hold: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var ctx context.Context
	ctx, p.stop = context.WithCancel(context.Background())
	p.addr = ln.Addr().String()
	go func() { p.done <- g.Serve(ctx, &http.Server{Handler: g}, ln, 20*time.Second) }()
	t.Cleanup(p.stop)
	return p
}

func (p proxied) client(t *testing.T, password string, roots *x509.CertPool) *http.Client {
	t.Helper()
	if roots == nil {
		var err error
		if roots, err = access.Trusted(p.home); err != nil {
			t.Fatal(err)
		}
	}
	through := &url.URL{Scheme: "http", User: url.UserPassword("gateway", password), Host: p.addr}
	transport := &http.Transport{Proxy: http.ProxyURL(through), TLSClientConfig: &tls.Config{RootCAs: roots}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 20 * time.Second}
}

func TestTheDesktopAppIsMaskedThroughTheProxy(t *testing.T) {
	const secret = "fakeExample9xK2mQ7vLp4Rt8Wz"
	var got, path atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got.Store(string(raw))
		path.Store(r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"content":[{"type":"text","text":"`+placeholderIn(string(raw))+`"}]}`)
	}))
	defer up.Close()
	p := proxy(t, up.URL)
	body := `{"messages":[{"role":"user","content":"API_TOKEN=` + secret + `"}]}`
	send := func(c *http.Client, where string) (*http.Response, string, error) {
		resp, err := c.Post("https://api.anthropic.com"+where, "application/json", strings.NewReader(body))
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, string(raw), nil
	}
	app := p.client(t, access.Read(p.home), nil)
	for _, where := range []string{"/v1/messages?beta=true", "/v1/messages/count_tokens", "/v1/messages/batches"} {
		resp, answer, err := send(app, where)
		if err != nil || resp.StatusCode != 200 {
			t.Fatal(where, resp, err)
		}
		if strings.Contains(got.Load().(string), secret) || path.Load() != where {
			t.Fatal(where, "left unmasked or moved to", path.Load())
		}
		if !strings.Contains(answer, secret) {
			t.Fatal(where, "value not given back:", answer)
		}
	}
	if _, _, err := send(app, "/api/event_logging"); err != nil || got.Load() != body {
		t.Fatal("a request other than messages was changed:", err, got.Load())
	}
	got.Store("")
	if _, _, err := send(p.client(t, strings.Repeat("0", 64), nil), "/v1/messages"); err == nil || got.Load() != "" {
		t.Fatal("served without the secret")
	}
}

func placeholderIn(text string) string {
	i := strings.Index(text, "SZ_SECRET_")
	if i < 0 {
		return ""
	}
	return text[i : i+len("SZ_SECRET_")+12]
}

func TestEveryOtherHostCrossesUnread(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.Copy(w, r.Body) }))
	defer other.Close()
	p := proxy(t, "http://127.0.0.1:1")
	only := x509.NewCertPool()
	only.AddCert(other.Certificate())
	c := p.client(t, access.Read(p.home), only)
	resp, err := c.Post(other.URL, "text/plain", strings.NewReader("bonjour"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if raw, _ := io.ReadAll(resp.Body); string(raw) != "bonjour" {
		t.Fatalf("got %q", raw)
	}
}

func TestTheLocalAuthorityCannotSpeakForAnotherHost(t *testing.T) {
	home := t.TempDir()
	first, err := access.Certificate(home)
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := access.Trusted(home)
	again, err := access.Certificate(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, cert := range []*tls.Certificate{first, again} {
		leaf, _ := x509.ParseCertificate(cert.Certificate[0])
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: access.Inspected}); err != nil {
			t.Fatal("a restart broke open sessions:", err)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "claude.ai"}); err == nil {
			t.Fatal("valid for another host")
		}
	}
}

// Casse vue : une mise à jour qui couperait la réponse en cours de l'application, ou attendrait un tunnel muet.
func TestStoppingFinishesTheAnswerAndDropsSilentTunnels(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
		w.(http.Flusher).Flush()
		close(started)
		<-release
		io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer up.Close()
	silent := httptest.NewTLSServer(http.NotFoundHandler())
	defer silent.Close()
	p := proxy(t, up.URL)
	only := x509.NewCertPool()
	only.AddCert(silent.Certificate())
	if resp, err := p.client(t, access.Read(p.home), only).Get(silent.URL); err != nil {
		t.Fatal(err)
	} else {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	resp, err := p.client(t, access.Read(p.home), nil).Post("https://api.anthropic.com/v1/messages", "application/json", strings.NewReader(requestBody(true)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	<-started
	p.stop()
	time.Sleep(300 * time.Millisecond)
	if conn, err := net.Dial("tcp", p.addr); err == nil {
		conn.Close()
		t.Fatal("the port was not released at once for the next gateway")
	}
	close(release)
	if raw, err := io.ReadAll(resp.Body); err != nil || !strings.Contains(string(raw), "message_stop") {
		t.Fatalf("answer cut: %v %q", err, raw)
	}
	select {
	case err := <-p.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a silent tunnel holds the stop")
	}
}

func TestAWebSocketCrossesTheProxy(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "websocket" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		conn, rw, _ := http.NewResponseController(w).Hijack()
		defer conn.Close()
		io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		line, _ := rw.ReadString('\n')
		io.WriteString(conn, line)
	}))
	defer up.Close()
	p := proxy(t, up.URL)
	req, _ := http.NewRequest("GET", "https://api.anthropic.com/v1/sessions/ws", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	resp, err := p.client(t, access.Read(p.home), nil).Transport.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatal(resp, err)
	}
	both := resp.Body.(io.ReadWriteCloser)
	defer both.Close()
	io.WriteString(both, "salut\n")
	if line, err := bufio.NewReader(both).ReadString('\n'); line != "salut\n" {
		t.Fatal(line, err)
	}
}
