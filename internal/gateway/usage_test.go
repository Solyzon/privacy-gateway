package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageJournalKeepsTokensQuotaAndAccount(t *testing.T) {
	var e usageEntry
	e.observeEvent([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"model\":\"claude-haiku-5-5\",\"usage\":{\"input_tokens\":3,\"cache_read_input_tokens\":100}}}"))
	e.observeEvent([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":7}}"))
	if e.MessageID != "msg_1" || e.Model != "claude-haiku-5-5" || e.StopReason != "end_turn" {
		t.Fatalf("message mal lu : %+v", e)
	}
	e.Request = requestFacts([]byte(`{"model":"claude-haiku-5-5","messages":[{},{}],"metadata":{"user_id":"{\"account_uuid\":\"acc-1\",\"session_id\":\"s\"}"}}`))
	e.ResponseHeaders = map[string]string{"anthropic-ratelimit-unified-7d-utilization": "0.36", "request-id": "req_1"}
	e.RequestHeaders = headerMap(map[string][]string{"Authorization": {"Bearer secret"}, "User-Agent": {"claude-cli/2"}})
	if _, leaked := e.RequestHeaders["authorization"]; leaked {
		t.Fatal("l'en-tête Authorization est journalisé")
	}
	l, err := openUsage(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	l.write(e, time.Unix(100, 0))
	l.write(e, time.Unix(100, 0))
	var count int
	var acc, req string
	var quota float64
	var in, out, read int
	var record string
	row := l.db.QueryRow("select count(*), account, request_id, quota_7d, input_tokens, output_tokens, cache_read_input_tokens, record from requests")
	if err := row.Scan(&count, &acc, &req, &quota, &in, &out, &read, &record); err != nil {
		t.Fatal(err)
	}
	if count != 1 || acc != "acc-1" || req != "req_1" || quota != 0.36 || in != 3 || out != 7 || read != 100 {
		t.Fatalf("ligne inattendue : %d %s %s %v %d %d %d", count, acc, req, quota, in, out, read)
	}
	if !json.Valid([]byte(record)) {
		t.Fatal("record n'est pas du JSON")
	}
}

func TestUsageJournalKeepsRowsWhenTheDatabaseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	l, err := openUsage(path)
	if err != nil {
		t.Fatal(err)
	}
	l.db.Exec("drop table requests")
	l.write(usageEntry{Path: "/v1/messages"}, time.Unix(1, 0))
	if _, err := os.Stat(l.pending); err != nil {
		t.Fatal("la ligne n'a pas été mise de côté")
	}
	l.db.Exec(usageSchema)
	l.write(usageEntry{Path: "/v1/messages"}, time.Unix(2, 0))
	var count int
	l.db.QueryRow("select count(*) from requests").Scan(&count)
	if count != 2 {
		t.Fatalf("%d lignes au lieu de 2 après reprise", count)
	}
	if _, err := os.Stat(l.pending); !os.IsNotExist(err) {
		t.Fatal("le fichier de secours n'a pas été vidé")
	}
}

func TestUsageJournalReadsCodexUsage(t *testing.T) {
	var e usageEntry
	e.observeEvent([]byte(`data: {"type":"response.completed","response":{"id":"resp_1","model":"gpt-5","status":"completed","usage":{"input_tokens":50,"input_tokens_details":{"cached_tokens":40},"output_tokens":9}}}`))
	if e.Model != "gpt-5" || e.Usage["output_tokens"] != float64(9) || e.Usage["cache_read_input_tokens"] != float64(40) {
		t.Fatalf("usage Codex mal lu : %+v", e)
	}
}
