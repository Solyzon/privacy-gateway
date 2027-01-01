package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	first  = "11111111-1111-4111-8111-111111111111"
	second = "22222222-2222-4222-8222-222222222222"
)

const singleSchema = `create table requests (uid text primary key, machine text not null, at real not null, method text, path text, session text, status integer, ms integer, first_byte_ms integer, connect_ms integer, remote_addr text, conn_reused integer, request_bytes integer, response_bytes integer, model text, message_id text, stop_reason text, input_tokens integer, output_tokens integer, cache_creation_input_tokens integer, cache_read_input_tokens integer, error text, record text not null, account text, request_id text, client text, quota_5h real, quota_7d real, quota_status text, quota_claim text)`

func recordOf(i int) string {
	return fmt.Sprintf(`{"path":"/v1/messages","request_headers":{"user-agent":"claude-cli/2.1","x-stainless-lang":"js","accept":"application/json"},"response_headers":{"anthropic-ratelimit-unified-5h-reset":"%d","anthropic-ratelimit-unified-7d-reset":"1800000000","content-type":"text/event-stream; charset=utf-8","strict-transport-security":"max-age=31536000; includeSubDomains; preload","x-long":%q},"usage":{"input_tokens":%d,"service_tier":"standard"}}`, 1790000000+i, strings.Repeat("valeur ", 150), i)
}

func single(t *testing.T, home string, rows int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(home, singleFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(singleSchema); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range rows {
		var account any = []any{first, second, nil, "pas-un-compte"}[i%4]
		if _, err := tx.Exec("insert into requests (uid, machine, at, path, status, record, account, quota_5h) values (?, 'mac', ?, '/v1/messages', 200, ?, ?, 0.4)", fmt.Sprintf("mac:%d", i), float64(1790000000+i*60), recordOf(i), account); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, j *journal, account string) (n int) {
	t.Helper()
	held, err := j.of(account)
	if err != nil {
		t.Fatal(err)
	}
	if err := held.db.QueryRow("select count(*) from requests").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTheSingleJournalIsSplitPerAccountAndKept(t *testing.T) {
	home := t.TempDir()
	single(t, home, 1203)
	j, err := openJournal(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.split(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a, b, none := count(t, j, first), count(t, j, second), count(t, j, NoAccount); a != 301 || b != 301 || none != 601 {
		t.Fatalf("réparti en %d, %d et %d", a, b, none)
	}
	if _, err := os.Stat(filepath.Join(home, singleFile)); !os.IsNotExist(err) {
		t.Fatal("l'ancienne base est toujours au même endroit")
	}
	if info, err := os.Stat(filepath.Join(home, keptFile)); err != nil || info.Size() == 0 {
		t.Fatal("l'ancienne base n'est pas gardée")
	}
	held, _ := j.of(first)
	var packed []byte
	var reset int64
	if err := held.db.QueryRow("select record, reset_5h from requests where uid = 'mac:4'").Scan(&packed, &reset); err != nil {
		t.Fatal(err)
	}
	if record, err := held.packer.unpack(packed); err != nil || string(record) != recordOf(4) {
		t.Fatalf("enregistrement changé : %v %s", err, record)
	}
	if len(packed)*4 > len(recordOf(4)) || reset != 1790000004 {
		t.Fatalf("%d octets sur %d, remise à zéro %d", len(packed), len(recordOf(4)), reset)
	}
	if info, _ := os.Stat(JournalPath(home, first)); info.Mode().Perm() != 0o600 {
		t.Fatalf("droits %v", info.Mode())
	}
	if err := j.split(context.Background()); err != nil {
		t.Fatalf("second passage : %v", err)
	}
}

func TestAnInterruptedSplitStartsAgainWithoutLosingNorDoubling(t *testing.T) {
	home := t.TempDir()
	single(t, home, 1100)
	j, _ := openJournal(home)
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if err := j.split(stopped); err != nil {
		t.Fatal(err)
	}
	if n := count(t, j, first); n == 0 || n == 275 {
		t.Fatalf("%d lignes après l'arrêt", n)
	}
	again, _ := openJournal(home)
	if err := again.split(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, again, first) + count(t, again, second) + count(t, again, NoAccount); n != 1100 {
		t.Fatalf("%d lignes au lieu de 1100", n)
	}
}

func TestTwoMachinesExchangeOnlyWhatTheOtherLacks(t *testing.T) {
	here, there := t.TempDir(), t.TempDir()
	single(t, here, 400)
	single(t, there, 200)
	open := func(home string) *Journal {
		j, err := OpenJournal(home)
		if err != nil {
			t.Fatal(err)
		}
		if err := j.j.split(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { j.Close() })
		return j
	}
	mine, theirs := open(here), open(there)
	var summary, sent bytes.Buffer
	if err := mine.Summary(first, &summary); err != nil {
		t.Fatal(err)
	}
	if err := mine.Export(first, bytes.NewReader(summary.Bytes()), &sent); err != nil {
		t.Fatal(err)
	}
	pack := sent.Bytes()
	for i, want := range []int64{50, 0} {
		if added, err := theirs.Import(first, bytes.NewReader(pack)); err != nil || added != want {
			t.Fatalf("passage %d : %d lignes ajoutées, %v", i, added, err)
		}
	}
	var same bytes.Buffer
	theirs.Summary(first, &same)
	if same.String() != summary.String() {
		t.Fatal("les deux journaux diffèrent encore")
	}
	held, _ := theirs.j.of(first)
	var packed []byte
	held.db.QueryRow("select record from requests where uid = 'mac:396'").Scan(&packed)
	if record, err := held.packer.unpack(packed); err != nil || string(record) != recordOf(396) {
		t.Fatalf("enregistrement perdu en route : %v", err)
	}
	if _, err := theirs.Import(second, bytes.NewReader(pack)); err == nil {
		t.Fatal("les lignes d'un compte entrent dans un autre")
	}
	if _, err := theirs.Import("../"+first, bytes.NewReader(pack)); err == nil {
		t.Fatal("un compte sort du dossier")
	}
	if _, err := theirs.Import(NoAccount, bytes.NewReader(pack)); err == nil {
		t.Fatal("les requêtes sans compte se partagent")
	}
}

func TestARecordOfAnotherShapeGetsItsOwnDictionary(t *testing.T) {
	j, _ := openJournal(t.TempDir())
	held, _ := j.of(first)
	shapes := [][]byte{[]byte(recordOf(1)), []byte(`{"autre":"` + strings.Repeat("abcdefghij klmnop qrstuv ", 90) + `"}`)}
	for i := range 40 {
		raw := shapes[i%2]
		packed, err := held.packer.pack(held.db, raw)
		if err != nil {
			t.Fatal(err)
		}
		if back, err := held.packer.unpack(packed); err != nil || !bytes.Equal(back, raw) {
			t.Fatalf("aller-retour %d : %v", i, err)
		}
	}
	if n := len(held.packer.known); n > 2 {
		t.Fatalf("%d dictionnaires pour deux formes", n)
	}
	again, err := newPacker(held.db)
	if err != nil {
		t.Fatal(err)
	}
	packed, _ := held.packer.pack(held.db, shapes[0])
	if back, err := again.unpack(packed); err != nil || !json.Valid(back) {
		t.Fatalf("relu après redémarrage : %v", err)
	}
}

func TestTheOwnerOfAConnectionIsReadFromTheKernel(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:2253 0100007F:AFC8 01 00000000:00000000 00:00000000 00000000 10002        0 1
   1: 0200A8C0:AFC8 08080808:01BB 01 00000000:00000000 00:00000000 00000000 20001        0 2
   2: 0100007F:AFC8 0100007F:2253 01 00000000:00000000 00:00000000 00000000 20002        0 3
`
	from, _ := kernelAddress("127.0.0.1:45000")
	to, _ := kernelAddress("127.0.0.1:8787")
	if from != "0100007F:AFC8" || to != "0100007F:2253" {
		t.Fatalf("adresses %s %s", from, to)
	}
	if uid := ownerOf(strings.NewReader(table), from, to); uid != "20002" {
		t.Fatalf("utilisateur %q", uid)
	}
}

func TestADayReadsEveryAccount(t *testing.T) {
	home := t.TempDir()
	j, _ := openJournal(home)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	for i, id := range []string{first, second, ""} {
		e := usageEntry{Method: "POST", Path: "/v1/messages", Status: 200, Usage: map[string]any{"output_tokens": 10.0}}
		if id != "" {
			e.Request = map[string]any{"metadata": json.RawMessage(fmt.Sprintf(`{"user_id":"{\"account_uuid\":\"%s\"}"}`, id))}
			e.ResponseHeaders = map[string]string{"anthropic-ratelimit-unified-5h-utilization": "0.5", "anthropic-ratelimit-unified-5h-reset": fmt.Sprint(now.Add(time.Hour).Unix())}
		}
		if err := j.insert(e, now.Add(-time.Duration(i+1)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	day, err := DayStats(home, "", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if day.Requests != 3 || day.Output != 30 || len(day.Accounts) != 2 || day.Accounts[0].Reset5h != now.Add(time.Hour).Unix() {
		t.Fatalf("journée %+v", day)
	}
}
