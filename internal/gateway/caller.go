package gateway

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
)

var (
	errCaller = errors.New("gateway: unknown calling user")
	sockets   = []string{"/proc/net/tcp", "/proc/net/tcp6"}
)

func (g *Gateway) tableOf(r *http.Request, session string) (string, error) {
	if !g.cfg.PerUser || session == "" {
		return session, nil
	}
	here, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if here == nil {
		return "", errCaller
	}
	uid, err := callerUID(r.RemoteAddr, here.String())
	if err != nil {
		return "", err
	}
	return uid + "-" + session, nil
}

func callerUID(remote, here string) (string, error) {
	from, err := kernelAddress(remote)
	if err != nil {
		return "", err
	}
	to, err := kernelAddress(here)
	if err != nil {
		return "", err
	}
	for _, path := range sockets {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		uid := ownerOf(f, from, to)
		f.Close()
		if uid != "" {
			return uid, nil
		}
	}
	return "", errCaller
}

func kernelAddress(s string) (string, error) {
	addr, err := netip.ParseAddrPort(s)
	if err != nil {
		return "", errCaller
	}
	raw := addr.Addr().Unmap().AsSlice()
	out := ""
	for i := 0; i < len(raw); i += 4 {
		out += fmt.Sprintf("%02X%02X%02X%02X", raw[i+3], raw[i+2], raw[i+1], raw[i])
	}
	return fmt.Sprintf("%s:%04X", out, addr.Port()), nil
}

const established = "01"

func ownerOf(table io.Reader, from, to string) string {
	lines := bufio.NewScanner(table)
	for lines.Scan() {
		if f := strings.Fields(lines.Text()); len(f) > 7 && f[1] == from && f[2] == to && f[3] == established {
			return f[7]
		}
	}
	return ""
}
