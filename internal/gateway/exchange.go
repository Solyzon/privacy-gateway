package gateway

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
)

const hour = 3600

type Hour struct {
	Machine string `json:"machine"`
	Hour    int64  `json:"hour"`
	Count   int64  `json:"count"`
}

type Journal struct{ j *journal }

func OpenJournal(home string) (*Journal, error) {
	j, err := openJournal(home)
	return &Journal{j}, err
}

func (x *Journal) Close() error {
	var failed error
	for _, held := range x.j.open {
		if err := held.db.Close(); err != nil {
			failed = err
		}
	}
	return failed
}

func (x *Journal) Summary(account string, w io.Writer) error {
	held, err := x.j.of(account)
	if err != nil {
		return err
	}
	rows, err := held.db.Query("select machine, cast(at / ? as integer), count(*) from requests group by 1, 2 order by 1, 2", hour)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := json.NewEncoder(w)
	for rows.Next() {
		var h Hour
		if err := rows.Scan(&h.Machine, &h.Hour, &h.Count); err != nil {
			return err
		}
		if err := out.Encode(h); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (x *Journal) Export(account string, wanted io.Reader, w io.Writer) error {
	held, err := x.j.of(account)
	if err != nil {
		return err
	}
	zip := gzip.NewWriter(w)
	out := json.NewEncoder(zip)
	hours := json.NewDecoder(wanted)
	for {
		var h Hour
		if err := hours.Decode(&h); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if err := held.export(h, out); err != nil {
			return err
		}
	}
	return zip.Close()
}

func (a *accountJournal) export(h Hour, out *json.Encoder) error {
	rows, err := a.db.Query("select * from requests where machine = ? and at >= ? and at < ?", h.Machine, float64(h.Hour*hour), float64((h.Hour+1)*hour))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r row
		var packed []byte
		if err := rows.Scan(&r.UID, &r.Machine, &r.At, &r.Method, &r.Path, &r.Session, &r.Status, &r.Ms, &r.FirstByteMs, &r.ConnectMs, &r.RemoteAddr, &r.ConnReused, &r.RequestBytes, &r.ResponseBytes,
			&r.Model, &r.MessageID, &r.StopReason, &r.Input, &r.Output, &r.CacheCreation, &r.CacheRead, &r.Error, &packed, &r.Account, &r.RequestID, &r.Client,
			&r.Quota5h, &r.Quota7d, &r.QuotaStatus, &r.QuotaClaim, &r.Reset5h, &r.Reset7d); err != nil {
			return err
		}
		if r.Record, err = a.packer.unpack(packed); err != nil {
			return fmt.Errorf("%s : %w", r.UID, err)
		}
		if err := out.Encode(r); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r row) sound(account string) error {
	switch {
	case r.UID == "" || r.Machine == "" || len(r.UID) > 200 || len(r.Machine) > 200 || !strings.Contains(r.UID, ":"):
		return fmt.Errorf("ligne sans identité : %.60q", r.UID)
	case r.At <= 0 || math.IsNaN(r.At):
		return fmt.Errorf("ligne sans date : %.60q", r.UID)
	case r.Account == nil || *r.Account != account:
		return fmt.Errorf("ligne d'un autre compte : %.60q", r.UID)
	case !json.Valid(r.Record):
		return fmt.Errorf("ligne illisible : %.60q", r.UID)
	}
	return nil
}

func (x *Journal) Import(account string, from io.Reader) (int64, error) {
	if account == NoAccount {
		return 0, fmt.Errorf("les requêtes sans compte ne se partagent pas")
	}
	zip, err := gzip.NewReader(bufio.NewReader(from))
	if err != nil {
		return 0, err
	}
	defer zip.Close()
	in := json.NewDecoder(zip)
	var added int64
	var batch []row
	flush := func() error {
		n, err := x.j.add(batch, func(row) string { return account })
		added, batch = added+n, batch[:0]
		return err
	}
	for {
		var r row
		if err := in.Decode(&r); err == io.EOF {
			return added, flush()
		} else if err != nil {
			return added, err
		}
		if err := r.sound(account); err != nil {
			return added, err
		}
		if batch = append(batch, r); len(batch) == splitBatch {
			if err := flush(); err != nil {
				return added, err
			}
		}
	}
}
