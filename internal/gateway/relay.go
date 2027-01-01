package gateway

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
)

func relayEvents(w http.ResponseWriter, r io.Reader, u unmasker, observe func([]byte)) int64 {
	flusher, _ := w.(http.Flusher)
	reader := bufio.NewReaderSize(r, 64<<10)
	var event bytes.Buffer
	var total int64
	emit := func() {
		observe(event.Bytes())
		w.Write(u.Event(event.Bytes()))
		w.Write([]byte("\n\n"))
		event.Reset()
		if flusher != nil {
			flusher.Flush()
		}
	}
	for {
		line, err := reader.ReadBytes('\n')
		total += int64(len(line))
		trimmed := bytes.TrimRight(line, "\r\n")
		if len(trimmed) > 0 {
			if event.Len() > 0 {
				event.WriteByte('\n')
			}
			event.Write(trimmed)
		} else if len(line) > 0 && event.Len() > 0 {
			emit()
		}
		if err != nil {
			if event.Len() > 0 {
				emit()
			}
			return total
		}
	}
}

func copyFlushing(w http.ResponseWriter, r io.Reader) int64 {
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	var total int64
	for {
		n, err := r.Read(buf)
		total += int64(n)
		if n > 0 {
			w.Write(buf[:n])
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return total
		}
	}
}
