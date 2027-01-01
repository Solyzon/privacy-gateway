package gateway

import (
	"bufio"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

type KindCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// DayMasked compte les valeurs différentes masquées aujourd'hui, puis ce qui est parti en clair, et rend le temps médian du masquage.
// Une session renvoie toute sa conversation à chaque requête : ses pièces en clair ne comptent que par leur plus haut nombre.
func DayMasked(day, log string, now time.Time) (masked, visible []KindCount, medianMS float64) {
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	hidden := map[string]int{}
	for _, kind := range readDay(day, now) {
		hidden[string(kind)]++
	}
	clear, blackened := map[string]map[string]int{}, map[string]map[string]int{}
	var durations []float64
	keep := func(sessions map[string]map[string]int, session string, counts map[string]int) {
		if len(counts) > 0 && sessions[session] == nil {
			sessions[session] = map[string]int{}
		}
		for kind, n := range counts {
			sessions[session][kind] = max(sessions[session][kind], n)
		}
	}
	for _, path := range []string{log + ".1", log} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		lines := bufio.NewScanner(f)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			var e struct {
				Time     time.Time      `json:"time"`
				Session  string         `json:"session"`
				MaskMS   float64        `json:"mask_ms"`
				Unmasked map[string]int `json:"unmasked"`
				Files    map[string]int `json:"files"`
			}
			if json.Unmarshal(lines.Bytes(), &e) != nil || e.Time.Before(midnight) {
				continue
			}
			keep(clear, e.Session, e.Unmasked)
			delete(e.Files, "read")
			delete(e.Files, "hidden")
			keep(blackened, e.Session, e.Files)
			if e.MaskMS > 0 {
				durations = append(durations, e.MaskMS)
			}
		}
		f.Close()
	}
	if len(durations) > 0 {
		slices.Sort(durations)
		medianMS = durations[len(durations)/2]
	}
	return append(ranked(map[string]map[string]int{"": hidden}), ranked(blackened)...), ranked(clear), medianMS
}

func ranked(sessions map[string]map[string]int) []KindCount {
	total := map[string]int{}
	for _, counts := range sessions {
		for kind, n := range counts {
			total[kind] += n
		}
	}
	out := []KindCount{}
	for _, kind := range slices.Collect(maps.Keys(total)) {
		out = append(out, KindCount{kind, total[kind]})
	}
	slices.SortFunc(out, func(a, b KindCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return out
}
