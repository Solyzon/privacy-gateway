package mask

import (
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// prepareFrom est le volume à partir duquel répartir la détection entre les cœurs fait gagner du temps.
const prepareFrom = 64 << 10

// Prepare détecte d'avance, sur plusieurs cœurs, les textes que le cache ne connaît pas : le premier tour après un redémarrage porte toute la conversation.
func (t *Table) Prepare(texts []string) {
	var fresh []string
	seen := map[string]bool{}
	size := 0
	for _, s := range texts {
		if len(s) < cacheMinLength || seen[s] || t.m.cache.has(s) {
			continue
		}
		seen[s] = true
		fresh = append(fresh, s)
		size += len(s)
	}
	if size < prepareFrom {
		return
	}
	t.fresh = append(t.fresh, fresh...)
	slices.SortFunc(fresh, func(a, b string) int { return len(b) - len(a) })
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(len(fresh), max(2, runtime.NumCPU()/2)) {
		wg.Go(func() {
			for i := next.Add(1) - 1; i < int64(len(fresh)); i = next.Add(1) - 1 {
				t.m.find(fresh[i])
			}
		})
	}
	wg.Wait()
}
