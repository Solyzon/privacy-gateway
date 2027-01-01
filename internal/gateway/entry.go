// Admet une requête sur l'adresse à secret, ou sur l'ancienne pendant sa fenêtre, et répond à /healthz.
package gateway

import (
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

func sameUser(r *http.Request) bool {
	here, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if here == nil {
		return false
	}
	uid, err := callerUID(r.RemoteAddr, here.String())
	return err == nil && uid == strconv.Itoa(os.Getuid())
}

// admit rend la requête sans son secret, et dit si elle le portait.
func (g *Gateway) admit(r *http.Request) (clean *http.Request, secret, ok bool) {
	if g.secret == "" {
		return r, false, true
	}
	first, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if subtle.ConstantTimeCompare([]byte(first), []byte(g.secret)) == 1 {
		clean = r.Clone(r.Context())
		clean.URL = &url.URL{Path: "/" + rest, RawQuery: r.URL.RawQuery}
		if raw, found := strings.CutPrefix(r.URL.RawPath, "/"+g.secret); found {
			clean.URL.RawPath = raw
		}
		return clean, true, true
	}
	if r.URL.Path == "/healthz" {
		return r, false, true
	}
	old := !access.Valid(first) && time.Now().Before(g.legacyUntil) && (g.caller == nil || g.caller(r))
	return r, false, old
}

// local rend la requête à transmettre, ou nil quand la réponse est déjà donnée.
func (g *Gateway) local(w http.ResponseWriter, r *http.Request) *http.Request {
	if foreign(r) {
		apiError(w, http.StatusForbidden, "permission_error", "only local tools may use this address, nothing was sent")
		return nil
	}
	r, withSecret, ok := g.admit(r)
	switch {
	case !ok:
		apiError(w, http.StatusForbidden, "permission_error", "this address is not the one set up for this user, nothing was sent")
	case r.URL.Path == "/healthz":
		g.health(w, r, withSecret)
	case r.URL.Path == seenPath && withSecret && g.files.seen != nil:
		g.files.seen.serve(w)
	default:
		return r
	}
	return nil
}

func (g *Gateway) health(w http.ResponseWriter, r *http.Request, withSecret bool) {
	if !g.healthy() {
		http.Error(w, `{"status":"canary leaked"}`, http.StatusServiceUnavailable)
		return
	}
	answer := map[string]string{"status": "ok"}
	switch {
	case g.secret == "" || withSecret:
		answer["version"] = g.cfg.Version
	case r.URL.Query().Get("challenge") != "":
		here, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		if here != nil {
			_, port, _ := net.SplitHostPort(here.String())
			answer["proof"] = access.Proof(g.secret, port, r.URL.Query().Get("challenge"))
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(answer)
}
