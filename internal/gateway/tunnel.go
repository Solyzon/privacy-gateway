// Proxy HTTPS pour l'application Claude, qui impose l'adresse d'Anthropic : seul api.anthropic.com est ouvert, le reste traverse sans être lu.
package gateway

import (
	"bufio"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

// quietTunnel est le silence au bout duquel un tunnel ne retient plus l'arrêt.
const quietTunnel = 5 * time.Second

type inspector struct {
	tls     *tls.Config
	conns   chan net.Conn
	closed  chan struct{}
	once    sync.Once
	upgrade *httputil.ReverseProxy
	dial    func(ctx context.Context, network, addr string) (net.Conn, error)

	mu      sync.Mutex
	tunnels map[*tunnel]struct{}
}

type tunnel struct {
	client, server net.Conn
	last           atomic.Int64
}

func newInspector(home, upstream string, transport *http.Transport) (*inspector, error) {
	cert, err := access.Certificate(home)
	if err != nil {
		return nil, err
	}
	to, err := url.Parse(upstream)
	if err != nil {
		return nil, err
	}
	direct := transport.Clone()
	direct.Protocols = new(http.Protocols)
	direct.Protocols.SetHTTP1(true)
	return &inspector{
		tls:     &tls.Config{Certificates: []tls.Certificate{*cert}, NextProtos: []string{"http/1.1"}},
		conns:   make(chan net.Conn),
		closed:  make(chan struct{}),
		dial:    transport.DialContext,
		tunnels: map[*tunnel]struct{}{},
		upgrade: &httputil.ReverseProxy{
			Transport: direct,
			Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(to) },
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				apiError(w, http.StatusBadGateway, "api_error", "upstream unreachable")
			},
		},
	}, nil
}

func (i *inspector) Accept() (net.Conn, error) {
	select {
	case conn := <-i.conns:
		return conn, nil
	case <-i.closed:
		return nil, net.ErrClosed
	}
}

func (i *inspector) Close() error {
	i.once.Do(func() { close(i.closed) })
	return nil
}

func (i *inspector) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func (g *Gateway) proxyAllowed(r *http.Request) bool {
	encoded, found := strings.CutPrefix(r.Header.Get("Proxy-Authorization"), "Basic ")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	_, password, _ := strings.Cut(string(raw), ":")
	return found && err == nil && g.secret != "" && subtle.ConstantTimeCompare([]byte(password), []byte(g.secret)) == 1
}

type buffered struct {
	net.Conn
	reader *bufio.Reader
}

func (b buffered) Read(p []byte) (int, error) { return b.reader.Read(p) }

func (g *Gateway) connect(w http.ResponseWriter, r *http.Request) {
	if g.inspector == nil || !g.proxyAllowed(r) {
		w.Header().Set("Proxy-Authenticate", `Basic realm="privacy-gateway"`)
		apiError(w, http.StatusProxyAuthRequired, "permission_error", "this proxy only serves the user it was set up for")
		return
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		apiError(w, http.StatusBadRequest, "invalid_request_error", "bad address")
		return
	}
	inspected := strings.EqualFold(strings.TrimSuffix(host, "."), access.Inspected)
	var server net.Conn
	if !inspected {
		if server, err = g.inspector.dial(r.Context(), "tcp", r.Host); err != nil {
			apiError(w, http.StatusBadGateway, "api_error", "host unreachable")
			return
		}
	}
	raw, pending, err := http.NewResponseController(w).Hijack()
	if err != nil {
		if server != nil {
			server.Close()
		}
		return
	}
	raw.SetDeadline(time.Time{})
	client := net.Conn(buffered{raw, pending.Reader})
	if _, err := io.WriteString(raw, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		raw.Close()
		if server != nil {
			server.Close()
		}
		return
	}
	if !inspected {
		g.inspector.relay(&tunnel{client: client, server: server})
		return
	}
	select {
	case g.inspector.conns <- tls.Server(client, g.inspector.tls):
	case <-g.inspector.closed:
		raw.Close()
	}
}

func (t *tunnel) copy(to, from net.Conn) {
	io.Copy(struct{ io.Writer }{to}, io.TeeReader(from, t))
	if half, ok := to.(interface{ CloseWrite() error }); ok {
		half.CloseWrite()
		return
	}
	if b, ok := to.(buffered); ok {
		if half, ok := b.Conn.(interface{ CloseWrite() error }); ok {
			half.CloseWrite()
		}
	}
}

// Write ne garde que l'heure du dernier octet passé.
func (t *tunnel) Write(p []byte) (int, error) {
	t.last.Store(time.Now().UnixNano())
	return len(p), nil
}

func (i *inspector) relay(t *tunnel) {
	t.Write(nil)
	i.mu.Lock()
	i.tunnels[t] = struct{}{}
	i.mu.Unlock()
	var both sync.WaitGroup
	both.Go(func() { t.copy(t.server, t.client) })
	both.Go(func() { t.copy(t.client, t.server) })
	both.Wait()
	t.client.Close()
	t.server.Close()
	i.mu.Lock()
	delete(i.tunnels, t)
	i.mu.Unlock()
}

// finish laisse finir les tunnels qui transportent encore, et ferme ceux qui se taisent.
func (i *inspector) finish(limit time.Duration) {
	for deadline := time.Now().Add(limit); ; time.Sleep(50 * time.Millisecond) {
		i.mu.Lock()
		left := len(i.tunnels)
		for t := range i.tunnels {
			if time.Since(time.Unix(0, t.last.Load())) > quietTunnel || time.Now().After(deadline) {
				t.client.Close()
				t.server.Close()
			}
		}
		i.mu.Unlock()
		if left == 0 || time.Now().After(deadline) {
			return
		}
	}
}

// Serve sert les requêtes directes et celles des connexions ouvertes par connect, et les arrête ensemble.
func (g *Gateway) Serve(ctx context.Context, server *http.Server, ln net.Listener, drain time.Duration) error {
	if g.inspector == nil {
		return Serve(ctx, server, ln, drain)
	}
	go server.Serve(g.inspector)
	finished := make(chan struct{})
	go func() {
		<-ctx.Done()
		g.inspector.finish(drain)
		close(finished)
	}()
	err := Serve(ctx, server, ln, drain)
	if ctx.Err() != nil {
		<-finished
	}
	return err
}
