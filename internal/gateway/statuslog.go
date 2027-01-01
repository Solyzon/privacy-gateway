// Journal des requêtes, une ligne JSON chacune, sans aucune valeur.
package gateway

import (
	"encoding/json"
	"os"
	"sync"
)

type statusLog struct {
	mu   sync.Mutex
	path string
}

const logLimit = 5 << 20

func (l *statusLog) write(e logEntry) {
	line, _ := json.Marshal(e)
	l.mu.Lock()
	defer l.mu.Unlock()
	if info, err := os.Stat(l.path); err == nil && info.Size() > logLimit {
		os.Rename(l.path, l.path+".1")
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}
