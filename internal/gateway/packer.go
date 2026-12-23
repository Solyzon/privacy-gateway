package gateway

import (
	"bytes"
	"compress/flate"
	"database/sql"
	"errors"
	"io"
	"regexp"
	"sync"
)

const (
	worthKeeping    = 3
	worthLearning   = 1000
	maxDictionaries = 8
	maxDictionary   = 32 << 10
)

var (
	errRecord   = errors.New("journal: unreadable record")
	hexadecimal = regexp.MustCompile(`[0-9a-f]{12,}`)
	digits      = regexp.MustCompile(`[0-9]`)
)

type packer struct {
	mu      sync.Mutex
	known   map[byte][]byte
	writers map[byte]*flate.Writer
	latest  byte
}

func newPacker(db *sql.DB) (*packer, error) {
	p := &packer{known: map[byte][]byte{}, writers: map[byte]*flate.Writer{}}
	rows, err := db.Query("select id, data from dictionaries order by id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		p.known[byte(id)], p.latest = data, byte(id)
	}
	return p, rows.Err()
}

func neutral(record []byte) []byte {
	out := hexadecimal.ReplaceAllFunc(record, func(b []byte) []byte { return bytes.Repeat([]byte("0"), len(b)) })
	out = digits.ReplaceAll(out, []byte("0"))
	return out[:min(len(out), maxDictionary)]
}

func (p *packer) pack(to execer, record []byte) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	best, err := p.smallest(record)
	if err != nil {
		return nil, err
	}
	if best != nil && (len(best)*worthKeeping <= len(record) || len(record) < worthLearning || len(p.known) >= maxDictionaries) {
		return best, nil
	}
	next, data := byte(len(p.known)+1), neutral(record)
	if _, err := to.Exec("insert into dictionaries (id, data) values (?, ?)", int64(next), data); err != nil {
		return nil, err
	}
	p.known[next], p.latest = data, next
	return p.deflate(next, record)
}

func (p *packer) smallest(record []byte) ([]byte, error) {
	if p.latest == 0 {
		return nil, nil
	}
	best, err := p.deflate(p.latest, record)
	if err != nil || len(best)*worthKeeping <= len(record) {
		return best, err
	}
	for id := range p.known {
		packed, err := p.deflate(id, record)
		if err != nil {
			return nil, err
		}
		if len(packed) < len(best) {
			best = packed
		}
	}
	return best, nil
}

func (p *packer) deflate(id byte, record []byte) ([]byte, error) {
	out := bytes.NewBuffer(make([]byte, 0, 1024))
	out.WriteByte(id)
	w, ok := p.writers[id]
	if ok {
		w.Reset(out)
	} else {
		var err error
		if w, err = flate.NewWriterDict(out, flate.BestCompression, p.known[id]); err != nil {
			return nil, err
		}
		p.writers[id] = w
	}
	if _, err := w.Write(record); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (p *packer) unpack(packed []byte) ([]byte, error) {
	if len(packed) == 0 {
		return nil, errRecord
	}
	p.mu.Lock()
	dictionary, ok := p.known[packed[0]]
	p.mu.Unlock()
	if !ok {
		return nil, errRecord
	}
	return io.ReadAll(flate.NewReaderDict(bytes.NewReader(packed[1:]), dictionary))
}
