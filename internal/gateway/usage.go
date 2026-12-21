package gateway

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var secretHeaders = map[string]bool{
	"authorization": true, "x-api-key": true, "cookie": true, "set-cookie": true, "proxy-authorization": true,
}

type usageEntry struct {
	Time            string            `json:"time"`
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	Session         string            `json:"session,omitempty"`
	Status          int               `json:"status"`
	Ms              int64             `json:"ms"`
	FirstByteMs     int64             `json:"first_byte_ms,omitempty"`
	ConnectMs       int64             `json:"connect_ms,omitempty"`
	RemoteAddr      string            `json:"remote_addr,omitempty"`
	ConnReused      bool              `json:"conn_reused"`
	RequestBytes    int               `json:"request_bytes"`
	ResponseBytes   int64             `json:"response_bytes"`
	RequestHeaders  map[string]string `json:"request_headers,omitempty"`
	ResponseHeaders map[string]string `json:"response_headers,omitempty"`
	Request         map[string]any    `json:"request,omitempty"`
	MessageID       string            `json:"message_id,omitempty"`
	Model           string            `json:"model,omitempty"`
	StopReason      string            `json:"stop_reason,omitempty"`
	Usage           map[string]any    `json:"usage,omitempty"`
	Error           string            `json:"error,omitempty"`
}

func headerMap(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		if l := strings.ToLower(k); !secretHeaders[l] {
			out[l] = strings.Join(v, ", ")
		}
	}
	return out
}

func requestFacts(raw []byte) map[string]any {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return nil
	}
	out := map[string]any{}
	for _, k := range []string{"model", "max_tokens", "thinking", "stream", "metadata", "service_tier", "context_management"} {
		if v, ok := top[k]; ok {
			out[k] = v
		}
	}
	var list []json.RawMessage
	if json.Unmarshal(top["messages"], &list) == nil {
		out["messages"] = len(list)
	}
	json.Unmarshal(top["tools"], &list)
	out["tools"] = len(list)
	return out
}

func (e *usageEntry) observe(payload []byte) {
	var event struct {
		Type    string `json:"type"`
		Message struct {
			ID         string         `json:"id"`
			Model      string         `json:"model"`
			StopReason string         `json:"stop_reason"`
			Usage      map[string]any `json:"usage"`
		} `json:"message"`
		ID         string `json:"id"`
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Delta      struct {
			StopReason string `json:"stop_reason"`
		} `json:"delta"`
		Usage    map[string]any `json:"usage"`
		Response struct {
			ID     string         `json:"id"`
			Model  string         `json:"model"`
			Status string         `json:"status"`
			Usage  map[string]any `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(payload, &event) != nil {
		return
	}
	merge := func(u map[string]any) {
		if e.Usage == nil {
			e.Usage = map[string]any{}
		}
		for k, v := range u {
			e.Usage[k] = v
		}
	}
	switch event.Type {
	case "message_start":
		e.MessageID, e.Model = event.Message.ID, event.Message.Model
		merge(event.Message.Usage)
	case "message_delta":
		if event.Delta.StopReason != "" {
			e.StopReason = event.Delta.StopReason
		}
		merge(event.Usage)
	case "message":
		e.MessageID, e.Model, e.StopReason = event.ID, event.Model, event.StopReason
		merge(event.Usage)
	case "response.completed", "response.incomplete", "response.failed":
		e.MessageID, e.Model, e.StopReason = event.Response.ID, event.Response.Model, event.Response.Status
		merge(event.Response.Usage)
		if details, ok := event.Response.Usage["input_tokens_details"].(map[string]any); ok {
			e.Usage["cache_read_input_tokens"] = details["cached_tokens"]
		}
	}
}

func (e *usageEntry) observeEvent(event []byte) {
	for _, line := range bytes.Split(event, []byte("\n")) {
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			e.observe(bytes.TrimSpace(data))
		}
	}
}

const usageSchema = `
pragma journal_mode = wal;
pragma busy_timeout = 5000;
pragma journal_size_limit = 67108864;
create table if not exists requests (
	uid text primary key,
	machine text not null,
	at real not null,
	method text, path text, session text, status integer,
	ms integer, first_byte_ms integer, connect_ms integer,
	remote_addr text, conn_reused integer,
	request_bytes integer, response_bytes integer,
	model text, message_id text, stop_reason text,
	input_tokens integer, output_tokens integer,
	cache_creation_input_tokens integer, cache_read_input_tokens integer,
	error text,
	record text not null,
	account text, request_id text, client text,
	quota_5h real, quota_7d real, quota_status text, quota_claim text
);
create index if not exists requests_at on requests (at);
create index if not exists requests_account on requests (account, at);
create index if not exists requests_session on requests (session, at);
`

type usageLog struct {
	mu      sync.Mutex
	db      *sql.DB
	machine string
	pending string
}

func openUsage(path string) (*usageLog, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(usageSchema); err != nil {
		db.Close()
		return nil, err
	}
	machine, _ := os.Hostname()
	return &usageLog{db: db, machine: machine, pending: strings.TrimSuffix(path, ".db") + "-pending.jsonl"}, nil
}

func (l *usageLog) checkpoint() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.db.Exec("pragma wal_checkpoint(truncate)"); err != nil {
		fmt.Fprintln(os.Stderr, "usage.db :", err)
	}
}

func LastRequests(path string) (func(session string) time.Time, func() error, error) {
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String())
	if err != nil {
		return nil, nil, err
	}
	return func(session string) time.Time {
		var at sql.NullFloat64
		if db.QueryRow("select max(at) from requests where session = ?", session).Scan(&at) != nil || !at.Valid {
			return time.Time{}
		}
		return time.UnixMilli(int64(at.Float64 * 1000))
	}, db.Close, nil
}

func account(request map[string]any) any {
	metadata, _ := request["metadata"].(json.RawMessage)
	var holder struct {
		UserID string `json:"user_id"`
	}
	var user struct {
		AccountUUID string `json:"account_uuid"`
	}
	if json.Unmarshal(metadata, &holder) != nil || json.Unmarshal([]byte(holder.UserID), &user) != nil || user.AccountUUID == "" {
		return nil
	}
	return user.AccountUUID
}

func header(h map[string]string, key string) any {
	if v, ok := h[key]; ok {
		return v
	}
	return nil
}

func tokens(u map[string]any, key string) any {
	if v, ok := u[key]; ok {
		return v
	}
	return nil
}

type pendingRow struct {
	Entry   usageEntry `json:"entry"`
	Started int64      `json:"started"`
}

func (l *usageLog) write(e usageEntry, started time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.insert(e, started); err != nil {
		line, _ := json.Marshal(pendingRow{Entry: e, Started: started.UnixNano()})
		if f, ferr := os.OpenFile(l.pending, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); ferr == nil {
			f.Write(append(line, '\n'))
			f.Close()
		}
		fmt.Fprintln(os.Stderr, "usage.db :", err)
		return
	}
	l.replay()
}

func (l *usageLog) replay() {
	raw, err := os.ReadFile(l.pending)
	if err != nil {
		return
	}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var row pendingRow
		if json.Unmarshal(line, &row) != nil {
			continue
		}
		if l.insert(row.Entry, time.Unix(0, row.Started)) != nil {
			return
		}
	}
	os.Remove(l.pending)
}

func (l *usageLog) insert(e usageEntry, started time.Time) error {
	record, _ := json.Marshal(e)
	_, err := l.db.Exec(`insert or ignore into requests values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		fmt.Sprintf("%s:%d", l.machine, started.UnixNano()), l.machine, float64(started.UnixNano())/1e9,
		e.Method, e.Path, e.Session, e.Status, e.Ms, e.FirstByteMs, e.ConnectMs, e.RemoteAddr, e.ConnReused,
		e.RequestBytes, e.ResponseBytes, e.Model, e.MessageID, e.StopReason,
		tokens(e.Usage, "input_tokens"), tokens(e.Usage, "output_tokens"),
		tokens(e.Usage, "cache_creation_input_tokens"), tokens(e.Usage, "cache_read_input_tokens"),
		e.Error, string(record),
		account(e.Request), header(e.ResponseHeaders, "request-id"), header(e.RequestHeaders, "user-agent"),
		header(e.ResponseHeaders, "anthropic-ratelimit-unified-5h-utilization"),
		header(e.ResponseHeaders, "anthropic-ratelimit-unified-7d-utilization"),
		header(e.ResponseHeaders, "anthropic-ratelimit-unified-status"),
		header(e.ResponseHeaders, "anthropic-ratelimit-unified-representative-claim"))
	return err
}
