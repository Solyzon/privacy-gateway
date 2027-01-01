package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"time"
)

const (
	outageHold  = 5 * time.Minute
	firstPause  = 200 * time.Millisecond
	longestWait = 2 * time.Second
	lookupLimit = 2 * time.Second
	dialLimit   = 10 * time.Second
	pingAfter   = 15 * time.Second
)

type dialer struct {
	net.Dialer
	mu    sync.Mutex
	known map[string]string
}

func newDialer() *dialer {
	return &dialer{Dialer: net.Dialer{Timeout: dialLimit, KeepAlive: pingAfter}, known: map[string]string{}}
}

// DialContext falls back on the last address that answered when the name no longer resolves; TLS still checks the host.
func (d *dialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	d.mu.Lock()
	last := d.known[addr]
	d.mu.Unlock()
	if last != "" && !d.resolves(ctx, addr) {
		if conn, err := d.Dialer.DialContext(ctx, network, last); err == nil {
			return conn, nil
		}
	}
	conn, err := d.Dialer.DialContext(ctx, network, addr)
	if err == nil {
		d.mu.Lock()
		d.known[addr] = conn.RemoteAddr().String()
		d.mu.Unlock()
	}
	return conn, err
}

func (d *dialer) resolves(ctx context.Context, addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, lookupLimit)
	defer cancel()
	_, err = d.Resolver.LookupHost(ctx, host)
	return err == nil
}

// send waits out a network outage: a request that never left is sent again, one that left only if repeatable.
func (g *Gateway) send(req *http.Request, repeatable bool) (resp *http.Response, held time.Duration, err error) {
	ctx, began := req.Context(), time.Now()
	for pause := firstPause; ; pause = min(2*pause, longestWait) {
		var left atomic.Bool
		try := req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GotConn: func(httptrace.GotConnInfo) { left.Store(true) },
		}))
		if req.GetBody != nil {
			if try.Body, err = req.GetBody(); err != nil {
				return nil, held, err
			}
		}
		if resp, err = g.client.Do(try); err == nil {
			return resp, held, nil
		}
		if !passing(err, left.Load(), repeatable) || time.Since(began)+pause > g.cfg.Hold {
			return nil, held, err
		}
		select {
		case <-ctx.Done():
			return nil, held, ctx.Err()
		case <-time.After(pause):
		}
		held = time.Since(began)
	}
}

func passing(err error, left, repeatable bool) bool {
	var certificate *tls.CertificateVerificationError
	var netErr net.Error
	if errors.Is(err, context.Canceled) || errors.As(err, &certificate) {
		return false
	}
	return !left || repeatable && !(errors.As(err, &netErr) && netErr.Timeout())
}
