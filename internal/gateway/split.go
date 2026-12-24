package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	splitBatch = 500
	splitPause = 20 * time.Millisecond
	keptFile   = "usage-single.db"
)

func (j *journal) split(ctx context.Context) error {
	path := filepath.Join(j.home, singleFile)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	old, err := sqlite(path, busy)
	if err != nil {
		return err
	}
	defer old.Close()
	started, moved, last := time.Now(), 0, int64(0)
	for {
		batch, next, err := readSingle(old, last)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		if err := j.keep(batch); err != nil {
			return err
		}
		last, moved = next, moved+len(batch)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(splitPause):
		}
	}
	if err := j.whole(old); err != nil {
		return err
	}
	if _, err := old.Exec("pragma wal_checkpoint(truncate)"); err != nil {
		return err
	}
	if err := old.Close(); err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(j.home, keptFile)); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%s journal : %d requêtes rangées par compte en %s, ancienne base gardée dans %s\n", time.Now().Format(time.RFC3339), moved, time.Since(started).Round(time.Second), keptFile)
	return nil
}

func readSingle(old *sql.DB, after int64) ([]row, int64, error) {
	rows, err := old.Query(`select rowid, uid, machine, at, method, path, session, status, ms, first_byte_ms, connect_ms, remote_addr, conn_reused, request_bytes, response_bytes,
		model, message_id, stop_reason, input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens, error, record, account, request_id, client,
		quota_5h, quota_7d, quota_status, quota_claim from requests where rowid > ? order by rowid limit ?`, after, splitBatch)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	var out []row
	for rows.Next() {
		var r row
		var record string
		if err := rows.Scan(&after, &r.UID, &r.Machine, &r.At, &r.Method, &r.Path, &r.Session, &r.Status, &r.Ms, &r.FirstByteMs, &r.ConnectMs, &r.RemoteAddr, &r.ConnReused, &r.RequestBytes, &r.ResponseBytes,
			&r.Model, &r.MessageID, &r.StopReason, &r.Input, &r.Output, &r.CacheCreation, &r.CacheRead, &r.Error, &record, &r.Account, &r.RequestID, &r.Client,
			&r.Quota5h, &r.Quota7d, &r.QuotaStatus, &r.QuotaClaim); err != nil {
			return nil, after, err
		}
		r.Record = json.RawMessage(record)
		out = append(out, r)
	}
	return out, after, rows.Err()
}

func holder(r row) string {
	if r.Account != nil && accountID.MatchString(*r.Account) {
		return *r.Account
	}
	return NoAccount
}

func (j *journal) keep(batch []row) error {
	_, err := j.add(batch, holder)
	return err
}

func (j *journal) add(batch []row, holder func(row) string) (int64, error) {
	byAccount := map[string][]row{}
	for _, r := range batch {
		byAccount[holder(r)] = append(byAccount[holder(r)], r)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	var added int64
	for account, own := range byAccount {
		n, err := j.addTo(account, own)
		if err != nil {
			return added, err
		}
		added += n
	}
	return added, nil
}

func (j *journal) addTo(account string, own []row) (int64, error) {
	to, err := j.of(account)
	if err != nil {
		return 0, err
	}
	forget := func(tx *sql.Tx, err error) error {
		delete(j.open, account)
		return errors.Join(err, tx.Rollback(), to.db.Close())
	}
	tx, err := to.db.Begin()
	if err != nil {
		return 0, err
	}
	var added int64
	for _, r := range own {
		n, err := to.insert(tx, r)
		if err != nil {
			return 0, forget(tx, err)
		}
		added += n
	}
	if err := tx.Commit(); err != nil {
		return 0, forget(tx, err)
	}
	return added, nil
}

func (j *journal) whole(old *sql.DB) error {
	var expected, held int64
	if err := old.QueryRow("select count(*) from requests").Scan(&expected); err != nil {
		return err
	}
	accounts, err := Accounts(j.home)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		j.mu.Lock()
		to, err := j.of(account)
		var n int64
		if err == nil {
			err = to.db.QueryRow("select count(*) from requests").Scan(&n)
		}
		j.mu.Unlock()
		if err != nil {
			return err
		}
		held += n
	}
	if held < expected {
		return fmt.Errorf("journal : %d requêtes rangées sur %d, l'ancienne base reste en place", held, expected)
	}
	return nil
}
