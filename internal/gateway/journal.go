package gateway

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	JournalDir  = "usage"
	NoAccount   = "none"
	singleFile  = "usage.db"
	pendingFile = "usage-pending.jsonl"
	busy        = "?_pragma=busy_timeout(5000)"
)

var accountID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const journalSchema = `
pragma journal_mode = wal;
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
	record blob not null,
	account text, request_id text, client text,
	quota_5h real, quota_7d real, quota_status text, quota_claim text,
	reset_5h integer, reset_7d integer
);
create index if not exists requests_at on requests (at);
create index if not exists requests_session on requests (session, at);
create index if not exists requests_machine on requests (machine, at);
create table if not exists dictionaries (id integer primary key, data blob not null);
`

type journal struct {
	mu      sync.Mutex
	home    string
	machine string
	open    map[string]*accountJournal
}

type accountJournal struct {
	db     *sql.DB
	packer *packer
}

func openJournal(home string) (*journal, error) {
	if err := os.MkdirAll(filepath.Join(home, JournalDir), 0o700); err != nil {
		return nil, err
	}
	machine, _ := os.Hostname()
	return &journal{home: home, machine: machine, open: map[string]*accountJournal{}}, nil
}

func JournalPath(home, account string) string {
	return filepath.Join(home, JournalDir, account+".db")
}

func sqlite(path, query string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String()+query)
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

func openAccount(home, account string) (*accountJournal, error) {
	if account != NoAccount && !accountID.MatchString(account) {
		return nil, fmt.Errorf("compte inconnu : %q", account)
	}
	path := JournalPath(home, account)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return nil, err
	}
	db, err := sqlite(path, busy)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(journalSchema); err != nil {
		db.Close()
		return nil, err
	}
	p, err := newPacker(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &accountJournal{db: db, packer: p}, nil
}

func (j *journal) of(account string) (*accountJournal, error) {
	if account == "" {
		account = NoAccount
	}
	if held, ok := j.open[account]; ok {
		return held, nil
	}
	held, err := openAccount(j.home, account)
	if err == nil {
		j.open[account] = held
	}
	return held, err
}

func (j *journal) checkpoint() {
	j.mu.Lock()
	defer j.mu.Unlock()
	for account, held := range j.open {
		if _, err := held.db.Exec("pragma wal_checkpoint(truncate)"); err != nil {
			fmt.Fprintln(os.Stderr, "journal", account, ":", err)
		}
	}
}

type row struct {
	UID, Machine                            string
	At                                      float64
	Method, Path, Session                   *string
	Status, Ms, FirstByteMs, ConnectMs      *int64
	RemoteAddr                              *string
	ConnReused, RequestBytes, ResponseBytes *int64
	Model, MessageID, StopReason            *string
	Input, Output, CacheCreation, CacheRead *int64
	Error                                   *string
	Record                                  json.RawMessage
	Account, RequestID, Client              *string
	Quota5h, Quota7d                        *float64
	QuotaStatus, QuotaClaim                 *string
	Reset5h, Reset7d                        *int64
}

func (r *row) complete() {
	if r.Reset5h != nil || r.Reset7d != nil {
		return
	}
	var facts struct {
		Headers map[string]string `json:"response_headers"`
	}
	json.Unmarshal(r.Record, &facts)
	r.Reset5h = seconds(facts.Headers["anthropic-ratelimit-unified-5h-reset"])
	r.Reset7d = seconds(facts.Headers["anthropic-ratelimit-unified-7d-reset"])
}

func seconds(s string) *int64 {
	var n int64
	if _, err := fmt.Sscan(s, &n); err != nil || n <= 0 {
		return nil
	}
	return &n
}

const insertRow = `insert or ignore into requests values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func (a *accountJournal) insert(to execer, r row) (int64, error) {
	r.complete()
	packed, err := a.packer.pack(to, r.Record)
	if err != nil {
		return 0, err
	}
	res, err := to.Exec(insertRow, r.UID, r.Machine, r.At, r.Method, r.Path, r.Session, r.Status, r.Ms, r.FirstByteMs, r.ConnectMs,
		r.RemoteAddr, r.ConnReused, r.RequestBytes, r.ResponseBytes, r.Model, r.MessageID, r.StopReason, r.Input, r.Output, r.CacheCreation, r.CacheRead,
		r.Error, packed, r.Account, r.RequestID, r.Client, r.Quota5h, r.Quota7d, r.QuotaStatus, r.QuotaClaim, r.Reset5h, r.Reset7d)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type pendingRow struct {
	Entry   usageEntry `json:"entry"`
	Started int64      `json:"started"`
}

func (j *journal) write(e usageEntry, started time.Time) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.insert(e, started); err != nil {
		line, _ := json.Marshal(pendingRow{Entry: e, Started: started.UnixNano()})
		if f, ferr := os.OpenFile(filepath.Join(j.home, pendingFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); ferr == nil {
			f.Write(append(line, '\n'))
			f.Close()
		}
		fmt.Fprintln(os.Stderr, "journal :", err)
		return
	}
	j.replay()
}

func (j *journal) replay() {
	path := filepath.Join(j.home, pendingFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var held pendingRow
		if json.Unmarshal(line, &held) != nil {
			continue
		}
		if j.insert(held.Entry, time.Unix(0, held.Started)) != nil {
			return
		}
	}
	os.Remove(path)
}

func (j *journal) insert(e usageEntry, started time.Time) error {
	to, err := j.of(account(e.Request))
	if err != nil {
		return err
	}
	_, err = to.insert(to.db, j.row(e, started))
	return err
}

func (j *journal) row(e usageEntry, started time.Time) row {
	record, _ := json.Marshal(e)
	reused := int64(0)
	if e.ConnReused {
		reused = 1
	}
	number := func(n int64) *int64 { return &n }
	share := func(key string) *float64 {
		var v float64
		if _, err := fmt.Sscan(e.ResponseHeaders[key], &v); err != nil {
			return nil
		}
		return &v
	}
	r := row{
		UID: fmt.Sprintf("%s:%d", j.machine, started.UnixNano()), Machine: j.machine, At: float64(started.UnixNano()) / 1e9,
		Method: &e.Method, Path: &e.Path, Session: &e.Session, Status: number(int64(e.Status)), Ms: &e.Ms, FirstByteMs: &e.FirstByteMs, ConnectMs: &e.ConnectMs,
		RemoteAddr: &e.RemoteAddr, ConnReused: &reused, RequestBytes: number(int64(e.RequestBytes)), ResponseBytes: &e.ResponseBytes,
		Model: &e.Model, MessageID: &e.MessageID, StopReason: &e.StopReason,
		Input: tokens(e.Usage, "input_tokens"), Output: tokens(e.Usage, "output_tokens"),
		CacheCreation: tokens(e.Usage, "cache_creation_input_tokens"), CacheRead: tokens(e.Usage, "cache_read_input_tokens"),
		Error: &e.Error, Record: record,
		RequestID: header(e.ResponseHeaders, "request-id"), Client: header(e.RequestHeaders, "user-agent"),
		Quota5h: share("anthropic-ratelimit-unified-5h-utilization"), Quota7d: share("anthropic-ratelimit-unified-7d-utilization"),
		QuotaStatus: header(e.ResponseHeaders, "anthropic-ratelimit-unified-status"), QuotaClaim: header(e.ResponseHeaders, "anthropic-ratelimit-unified-representative-claim"),
	}
	if id := account(e.Request); id != "" {
		r.Account = &id
	}
	return r
}

func header(h map[string]string, key string) *string {
	if v, ok := h[key]; ok {
		return &v
	}
	return nil
}

func tokens(u map[string]any, key string) *int64 {
	var n int64
	switch v := u[key].(type) {
	case float64:
		n = int64(v)
	case int64:
		n = v
	default:
		return nil
	}
	return &n
}

func Accounts(home string) ([]string, error) {
	files, err := os.ReadDir(filepath.Join(home, JournalDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, f := range files {
		name := f.Name()
		if filepath.Ext(name) != ".db" {
			continue
		}
		if id := name[:len(name)-3]; id == NoAccount || accountID.MatchString(id) {
			out = append(out, id)
		}
	}
	return out, err
}

func readAll(home string) (*sql.DB, error) {
	accounts, err := Accounts(home)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	view := "create temp view requests as select * from (select null as uid, null as machine, null as at, null as method, null as path, null as session, null as status, null as ms, null as first_byte_ms, null as connect_ms, null as remote_addr, null as conn_reused, null as request_bytes, null as response_bytes, null as model, null as message_id, null as stop_reason, null as input_tokens, null as output_tokens, null as cache_creation_input_tokens, null as cache_read_input_tokens, null as error, null as record, null as account, null as request_id, null as client, null as quota_5h, null as quota_7d, null as quota_status, null as quota_claim, null as reset_5h, null as reset_7d) where 0"
	for i, account := range accounts {
		if i == maxAttached {
			fmt.Fprintln(os.Stderr, "journal :", len(accounts)-i, "comptes laissés hors des chiffres")
			break
		}
		name := fmt.Sprintf("a%d", i)
		if _, err := db.Exec("attach database ? as "+name, (&url.URL{Scheme: "file", Path: JournalPath(home, account), RawQuery: "mode=ro"}).String()); err != nil {
			return nil, errors.Join(err, db.Close())
		}
		view += " union all select * from " + name + ".requests"
	}
	if _, err := db.Exec(view); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

const maxAttached = 10

func LastRequests(home string) (func(session string) time.Time, func() error, error) {
	db, err := readAll(home)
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
