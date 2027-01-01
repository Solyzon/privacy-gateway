package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/stream"
)

const maxBody = 64 << 20

var hopHeaders = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Proxy-Authorization": true,
	"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true, "Host": true,
	"Content-Length": true, "Accept-Encoding": true,
}

type Config struct {
	Upstream string
	ChatGPT  string
	OpenAI   string
	Home     string
	Version  string
	PerUser  bool
	Protect  bool
	Hold     time.Duration
}

const (
	anthropicAPI = iota
	responsesAPI
)

type target struct {
	url string
	api int
	// inspected marque une requête sortie d'une connexion ouverte par connect : elle ne peut viser qu'Anthropic.
	inspected bool
}

func (g *Gateway) route(r *http.Request) target {
	if r.TLS != nil {
		return target{url: g.cfg.Upstream + r.URL.RequestURI(), api: anthropicAPI, inspected: true}
	}
	path := r.URL.Path
	switch {
	case path == "/codex" || strings.HasPrefix(path, "/codex/"):
		return target{url: g.cfg.ChatGPT + strings.TrimPrefix(r.URL.RequestURI(), "/codex"), api: responsesAPI}
	case path == "/openai" || strings.HasPrefix(path, "/openai/"):
		return target{url: g.cfg.OpenAI + strings.TrimPrefix(r.URL.RequestURI(), "/openai"), api: responsesAPI}
	}
	return target{url: g.cfg.Upstream + r.URL.RequestURI(), api: anthropicAPI}
}

func masked(r *http.Request, t target) bool {
	if r.Method != http.MethodPost {
		return false
	}
	if t.api == anthropicAPI && messages(r.URL.Path) {
		return true
	}
	if t.inspected {
		return strings.HasPrefix(r.URL.Path, "/v1/messages")
	}
	return (t.api == responsesAPI || strings.HasPrefix(r.URL.Path, "/v1/")) && strings.Contains(r.Header.Get("Content-Type"), "json")
}

func messages(path string) bool { return path == "/v1/messages" || path == "/v1/messages/count_tokens" }

type unmasker interface {
	Event([]byte) []byte
	Revealed() map[string]int
	Withheld() map[string]int
}

type Gateway struct {
	cfg      Config
	masker   *mask.Masker
	client   *http.Client
	log      *statusLog
	day      *maskedDay
	usage    *journal
	sessions *sessions
	tables   *tables
	files    *files
	choices  *choices
	watch    *watch
	keepWarm atomic.Bool
	older    sync.Map
	canary   string

	inspector   *inspector
	secret      string
	legacyUntil time.Time
	caller      func(*http.Request) bool
}

func LoadKey(home string) ([]byte, error) {
	path := filepath.Join(home, "key")
	key, err := os.ReadFile(path)
	if err == nil && len(key) == 32 {
		return key, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		aside := fmt.Sprintf("%s%s%d", path, DamagedKey, time.Now().Unix())
		if err := os.Rename(path, aside); err != nil {
			return nil, err
		}
		fmt.Fprintf(os.Stderr, "clé de %d octets au lieu de 32, gardée dans %s, une nouvelle est créée\n", len(key), aside)
	}
	key = make([]byte, 32)
	rand.Read(key)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return nil, err
	}
	return key, os.Rename(tmp, path)
}

const warmDelay = 10 * time.Second

const DamagedKey = ".damaged-"

// WarmUp prépare la lecture des images en arrière-plan, pour que la première image n'attende pas. Le délai laisse de côté la passerelle d'essai d'une installation, arrêtée aussitôt.
func (g *Gateway) WarmUp(ctx context.Context) {
	if !g.files.reader.Available() {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(warmDelay):
	}
	g.keepWarm.Store(true)
	if err := g.files.reader.Warm(); err != nil {
		fmt.Fprintln(os.Stderr, "lecture des images :", err)
	}
}

func (g *Gateway) Maintain(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		g.tables.prune()
		g.sessions.prune()
		if err := g.usage.split(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "journal :", err)
		}
		g.usage.checkpoint()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func loopback(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func foreign(r *http.Request) bool {
	if !loopback(r.Host) {
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err != nil || !loopback(u.Host)
}

func New(cfg Config) (*Gateway, error) {
	key, err := LoadKey(cfg.Home)
	if err != nil {
		return nil, err
	}
	if cfg.ChatGPT == "" {
		cfg.ChatGPT = "https://chatgpt.com/backend-api/codex"
	}
	if cfg.OpenAI == "" {
		cfg.OpenAI = "https://api.openai.com"
	}
	for _, u := range []*string{&cfg.Upstream, &cfg.ChatGPT, &cfg.OpenAI} {
		*u = strings.TrimRight(*u, "/")
	}
	if cfg.Hold == 0 {
		cfg.Hold = outageHold
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = newDialer().DialContext
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: pingAfter, PingTimeout: pingAfter}
	transport.DisableCompression = true
	transport.ResponseHeaderTimeout = 10 * time.Minute
	canary := make([]byte, 12)
	rand.Read(canary)
	tbl, err := newTables(filepath.Join(cfg.Home, "tables"), key)
	if err != nil {
		return nil, err
	}
	usage, err := openJournal(cfg.Home)
	if err != nil {
		return nil, err
	}
	g := &Gateway{
		cfg:      cfg,
		masker:   mask.New(key),
		client:   &http.Client{Transport: transport},
		log:      &statusLog{path: filepath.Join(cfg.Home, "status.log")},
		day:      newMaskedDay(filepath.Join(cfg.Home, DayFile), time.Now()),
		usage:    usage,
		sessions: newSessions(filepath.Join(cfg.Home, "sessions")),
		tables:   tbl,
		files:    newFiles(cfg.Home),
		choices:  &choices{path: choicesPath(cfg.Home), aead: tbl.aead},
		canary:   hex.EncodeToString(canary),
	}
	g.watch = newWatch(cfg.Home, key, cfg.Version, g.masker, g.files.reader)
	g.files.watch = g.watch
	if !cfg.PerUser {
		g.files.seen = &seen{}
	}
	if cfg.Protect {
		if g.secret, err = access.Ensure(cfg.Home); err != nil {
			return nil, err
		}
		g.legacyUntil = access.LegacyUntil(cfg.Home)
		if g.inspector, err = newInspector(cfg.Home, cfg.Upstream, transport); err != nil {
			return nil, err
		}
		if runtime.GOOS == "linux" {
			g.caller = sameUser
		}
	}
	return g, nil
}

func apiError(w http.ResponseWriter, status int, kind, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]string{"type": kind, "message": "privacy-gateway: " + message}})
}

func (g *Gateway) healthy() bool {
	payload := `{"messages":[{"role":"user","content":"PRIVACY_GATEWAY_CANARY_TOKEN=` + g.canary + `\n"}]}`
	out, _, err := body.MaskRequest([]byte(payload), g.masker)
	return err == nil && !strings.Contains(string(out), g.canary) && strings.Contains(string(out), "SZ_SECRET_")
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	inspected := r.TLS != nil
	if r.Method == http.MethodConnect && !inspected {
		g.connect(w, r)
		return
	}
	if inspected && r.Header.Get("Upgrade") != "" {
		g.inspector.upgrade.ServeHTTP(w, r)
		return
	}
	if !inspected {
		if r = g.local(w, r); r == nil {
			return
		}
	}
	started := time.Now()
	entry := logEntry{Method: r.Method, Path: r.URL.Path}
	usage := usageEntry{Method: r.Method, Path: r.URL.Path, RequestHeaders: headerMap(r.Header)}
	defer func() {
		entry.Time = started.UTC().Format(time.RFC3339)
		entry.Ms = time.Since(started).Milliseconds()
		aside := inspected && !strings.HasPrefix(r.URL.Path, "/v1/messages")
		if aside && entry.Status < http.StatusInternalServerError {
			return
		}
		g.log.write(entry)
		if aside {
			return
		}
		usage.Time = started.UTC().Format(time.RFC3339Nano)
		usage.Ms, usage.Status, usage.Session = entry.Ms, entry.Status, entry.Session
		if usage.Error == "" {
			usage.Error = entry.Error
		}
		g.usage.write(usage, started)
	}()

	dest := g.route(r)
	var payload io.Reader = r.Body
	if r.Body != nil && r.Body != http.NoBody {
		payload = io.NopCloser(r.Body)
	}
	var table *mask.Table
	var original []byte
	if masked(r, dest) {
		if enc := r.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
			entry.Status = http.StatusUnsupportedMediaType
			apiError(w, entry.Status, "invalid_request_error", "compressed body cannot be inspected, nothing was sent")
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil || len(raw) > maxBody {
			entry.Status = http.StatusRequestEntityTooLarge
			apiError(w, entry.Status, "request_too_large", "body unreadable or over 64 MiB")
			return
		}
		t := time.Now()
		session := sessionKey(r, raw)
		entry.Session = session
		held, err := g.tableOf(r, session)
		if err != nil {
			entry.Status = http.StatusForbidden
			apiError(w, entry.Status, "permission_error", "the calling user is unknown, nothing was sent")
			return
		}
		tbl := g.masker.NewTable()
		records := g.tables.Load(held)
		tbl.Import(records)
		linking := len(records) == 0 && g.newSession(session)
		if linking {
			tbl.Link(t)
		}
		open, until, err := g.choices.apply(tbl, session, t)
		if err != nil {
			entry.Status, entry.Error = http.StatusForbidden, "choices unreadable"
			apiError(w, entry.Status, "permission_error", "the list of values to hide is unreadable, nothing was sent: run `privacy-gateway forget --all` to start a new one")
			return
		}
		if g.secret != "" {
			tbl.Import([]mask.Record{{Kind: mask.Secret, Value: g.secret}})
		}
		out, err := body.MaskWith(raw, tbl)
		entry.MaskMs = float64(time.Since(t).Microseconds()) / 1000
		if err != nil {
			entry.Status = http.StatusBadRequest
			apiError(w, entry.Status, "invalid_request_error", "body is not valid JSON, nothing was sent")
			return
		}
		table = tbl
		if g.keepWarm.Load() {
			g.files.reader.Touch()
		}
		t = time.Now()
		out, pieces := body.MaskFiles(out, g.files.check(r.Context(), held, tbl))
		entry.FilesMs = float64(time.Since(t).Microseconds()) / 1000
		entry.addFiles(pieces)
		g.watch.texts(session, tbl)
		if tbl.Added() > 0 || linking {
			if err := g.tables.Save(held, tbl.Records()); err != nil {
				entry.Error = "table not saved"
			}
		}
		entry.Masked = counts(tbl.Entries())
		entry.addBypass(tbl.Passed())
		if err := g.day.add(tbl.Entries(), started); err != nil {
			entry.Error = "day count not saved"
		}
		if dest.api == anthropicAPI && messages(r.URL.Path) {
			note := body.PlaceholderNote
			if tbl.Linked() {
				note = body.LinkedNote
			}
			if tbl.ToldOfSites() {
				note = body.SitesNote
			}
			if noted, err := body.AddSystemNote(out, note); err == nil {
				out = noted
			}
		}
		if dest.api == anthropicAPI && r.URL.Path == "/v1/messages" {
			g.sessions.notice(session, tbl.Entries(), pieces.Unread)
			g.sessions.bypass(session, tbl.Passed(), open, until)
		}
		original = raw
		usage.RequestBytes = len(raw)
		usage.Request = requestFacts(raw)
		payload = bytes.NewReader(out)
	}

	req, err := http.NewRequestWithContext(r.Context(), r.Method, dest.url, payload)
	if err != nil {
		entry.Status = http.StatusBadGateway
		apiError(w, entry.Status, "api_error", "bad upstream address")
		return
	}
	for k, v := range r.Header {
		if !hopHeaders[k] {
			req.Header[k] = v
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	var connectStart time.Time
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		ConnectStart: func(string, string) { connectStart = time.Now() },
		ConnectDone: func(string, string, error) {
			if !connectStart.IsZero() {
				usage.ConnectMs = time.Since(connectStart).Milliseconds()
			}
		},
		GotConn: func(info httptrace.GotConnInfo) {
			usage.RemoteAddr, usage.ConnReused = info.Conn.RemoteAddr().String(), info.Reused
		},
		GotFirstResponseByte: func() { usage.FirstByteMs = time.Since(started).Milliseconds() },
	}))
	resp, held, err := g.send(req, table != nil && (dest.api == responsesAPI || messages(r.URL.Path)))
	entry.HeldMs = held.Milliseconds()
	if err != nil {
		if r.Context().Err() != nil {
			entry.Status = statusClientClosed
			return
		}
		entry.Status = http.StatusBadGateway
		entry.Error = upstreamError(err)
		apiError(w, entry.Status, "api_error", "upstream unreachable")
		return
	}
	defer resp.Body.Close()
	entry.Status = resp.StatusCode
	usage.ResponseHeaders = headerMap(resp.Header)
	for k, v := range resp.Header {
		if !hopHeaders[k] {
			w.Header()[k] = v
		}
	}
	contentType := resp.Header.Get("Content-Type")
	src := bufio.NewReaderSize(resp.Body, 64<<10)
	sse := strings.HasPrefix(contentType, "text/event-stream")
	if table != nil && !sse && !strings.HasPrefix(contentType, "application/json") {
		head, _ := src.Peek(6)
		sse = bytes.HasPrefix(head, []byte("event:")) || bytes.HasPrefix(head, []byte("data:"))
	}
	switch {
	case table != nil && sse:
		w.WriteHeader(resp.StatusCode)
		var u unmasker = stream.New(table)
		if dest.api == responsesAPI {
			u = stream.NewResponses(table)
		}
		usage.ResponseBytes = relayEvents(w, src, u, usage.observeEvent)
		entry.Revealed, entry.Withheld = u.Revealed(), u.Withheld()
	case table != nil && strings.HasPrefix(contentType, "application/json"):
		raw, err := io.ReadAll(src)
		if err != nil {
			entry.Status = http.StatusBadGateway
			return
		}
		usage.ResponseBytes = int64(len(raw))
		usage.observe(raw)
		if resp.StatusCode >= 400 {
			entry.Error = errorKind(raw, table)
			entry.Shape = shape(r.Header, original)
		}
		if out, err := body.UnmaskResponse(raw, table); err == nil {
			raw = out
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(raw)))
		w.WriteHeader(resp.StatusCode)
		w.Write(raw)
	default:
		if n := resp.Header.Get("Content-Length"); n != "" {
			w.Header().Set("Content-Length", n)
		}
		w.WriteHeader(resp.StatusCode)
		usage.ResponseBytes = copyFlushing(w, src)
	}
}

func counts(entries []mask.Entry) map[string]int {
	out := map[string]int{}
	for _, e := range entries {
		out[string(e.Kind)]++
	}
	return out
}

type logEntry struct {
	Time     string         `json:"time"`
	Method   string         `json:"method"`
	Path     string         `json:"path"`
	Session  string         `json:"session,omitempty"`
	Status   int            `json:"status"`
	Ms       int64          `json:"ms"`
	MaskMs   float64        `json:"mask_ms"`
	Masked   map[string]int `json:"masked,omitempty"`
	Error    string         `json:"error,omitempty"`
	HeldMs   int64          `json:"held_ms,omitempty"`
	Unmasked map[string]int `json:"unmasked,omitempty"`
	Bypass   map[string]int `json:"bypass,omitempty"`
	FilesMs  float64        `json:"files_ms,omitempty"`
	Files    map[string]int `json:"files,omitempty"`
	Revealed map[string]int `json:"revealed,omitempty"`
	Withheld map[string]int `json:"withheld,omitempty"`
	Shape    []string       `json:"shape,omitempty"`
}

const statusClientClosed = 499

func shape(h http.Header, raw []byte) []string {
	var out []string
	for k := range h {
		if l := strings.ToLower(k); strings.HasPrefix(l, "anthropic-") || strings.HasPrefix(l, "x-") {
			out = append(out, "header:"+l)
		}
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) == nil {
		for k, v := range top {
			n := ""
			if k == "messages" {
				var list []json.RawMessage
				json.Unmarshal(v, &list)
				n = fmt.Sprintf("=%d", len(list))
			}
			out = append(out, "body:"+k+n)
		}
	}
	sort.Strings(out)
	return out
}

func upstreamError(err error) string {
	var dns *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case strings.Contains(err.Error(), "tls"):
		return "tls"
	}
	return "connection"
}

var (
	errorDigits = regexp.MustCompile(`\d+`)
	errorQuoted = regexp.MustCompile("`[^`]*`|\"[^\"]*\"|'[^']*'")
)

func errorKind(raw []byte, table *mask.Table) string {
	var e struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	message := errorQuoted.ReplaceAllString(e.Error.Message, "…")
	message = errorDigits.ReplaceAllString(message, "N")
	if len(message) > 160 {
		message = message[:160]
	}
	return strings.TrimSpace(e.Error.Type + " " + table.Mask(message))
}
