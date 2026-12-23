package gateway

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"time"
)

type HourStats struct {
	Hour     int   `json:"hour"`
	Requests int   `json:"requests"`
	Errors   int   `json:"errors"`
	Output   int64 `json:"output_tokens"`
}

type ErrorLine struct {
	At     time.Time `json:"at"`
	Status int       `json:"status"`
	Error  string    `json:"error"`
}

type Endpoint struct {
	Address  string `json:"address"`
	Requests int    `json:"requests"`
}

// Account porte la journée d'un compte et sa dernière mesure de quota ; un quota dont la fenêtre est close est absent.
type Account struct {
	ID       string   `json:"id"`
	Email    string   `json:"email,omitempty"`
	Requests int      `json:"requests"`
	Sessions int      `json:"active_sessions"`
	Cost     *float64 `json:"cost_usd,omitempty"`
	Quota5h  *float64 `json:"quota_5h,omitempty"`
	Quota7d  *float64 `json:"quota_7d,omitempty"`
	Reset5h  int64    `json:"reset_5h,omitempty"`
	Reset7d  int64    `json:"reset_7d,omitempty"`
	Pace5h   *float64 `json:"pace_5h,omitempty"`
	Pace7d   *float64 `json:"pace_7d,omitempty"`
	Full5h   int64    `json:"full_5h,omitempty"`
	Full7d   int64    `json:"full_7d,omitempty"`
}

type Stats struct {
	Requests        int         `json:"requests"`
	Errors          int         `json:"errors"`
	Input           int64       `json:"input_tokens"`
	Output          int64       `json:"output_tokens"`
	Sessions        int         `json:"sessions"`
	ActiveSessions  int         `json:"active_sessions"`
	PerMinute       float64     `json:"requests_per_minute"`
	TokensPerSecond float64     `json:"tokens_per_second"`
	FirstByteMS     int         `json:"first_byte_ms"`
	ConnectMS       int         `json:"connect_ms"`
	Cost            *float64    `json:"cost_usd,omitempty"`
	CostAtMidnight  *float64    `json:"cost_at_midnight_usd,omitempty"`
	Accounts        []Account   `json:"accounts"`
	Masked          []KindCount `json:"masked"`
	Visible         []KindCount `json:"visible"`
	MaskMS          float64     `json:"mask_ms"`
	Hours           []HourStats `json:"hours"`
	LastErrors      []ErrorLine `json:"last_errors"`
	Endpoints       []Endpoint  `json:"endpoints"`
}

type modelPrice struct {
	Input     float64 `json:"input"`
	Output    float64 `json:"output"`
	CacheRead float64 `json:"cache_read"`
}

// Un 499 est une requête que le client a lui-même interrompue, un 404 sur / sa sonde de présence.
const failed = "(status <> 499 and path <> '/' and (status >= 400 or status = 0 or coalesce(error, '') <> ''))"

// DayStats résume la journée locale de now, lue dans usage.db sans y écrire. Sans fichier de prix, le coût est absent.
func DayStats(path, prices string, emails map[string]string, now time.Time) (Stats, error) {
	stats := Stats{Hours: []HourStats{}, LastErrors: []ErrorLine{}, Endpoints: []Endpoint{}, Accounts: []Account{}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String())
	if err != nil {
		return stats, err
	}
	defer db.Close()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := float64(midnight.Unix())
	seconds := float64(now.UnixMilli()) / 1000

	row := db.QueryRow(`select count(*), coalesce(sum(`+failed+`), 0),
		coalesce(sum(coalesce(input_tokens, 0) + coalesce(cache_creation_input_tokens, 0) + coalesce(cache_read_input_tokens, 0)), 0),
		coalesce(sum(output_tokens), 0), count(distinct nullif(session, '')),
		count(distinct case when at > ? then nullif(session, '') end), coalesce(sum(at > ?), 0) / 5.0
		from requests where at >= ?`, seconds-600, seconds-300, since)
	if err := row.Scan(&stats.Requests, &stats.Errors, &stats.Input, &stats.Output, &stats.Sessions, &stats.ActiveSessions, &stats.PerMinute); err != nil {
		return stats, err
	}
	row = db.QueryRow(`select coalesce(sum(output_tokens) * 1000.0 / nullif(sum(ms - first_byte_ms), 0), 0), cast(coalesce(avg(first_byte_ms), 0) as integer)
		from (select output_tokens, ms, first_byte_ms from requests where at >= ? and output_tokens > 0 and ms - first_byte_ms > 500 order by at desc limit 20)`, since)
	if err := row.Scan(&stats.TokensPerSecond, &stats.FirstByteMS); err != nil {
		return stats, err
	}
	if err := db.QueryRow("select connect_ms from requests where connect_ms > 0 order by at desc limit 1").Scan(&stats.ConnectMS); err != nil && err != sql.ErrNoRows {
		return stats, err
	}
	if err := stats.accounts(db, emails, since, seconds); err != nil {
		return stats, err
	}

	if err := each(db, func(rows *sql.Rows) error {
		var h HourStats
		if err := rows.Scan(&h.Hour, &h.Requests, &h.Errors, &h.Output); err != nil {
			return err
		}
		stats.Hours = append(stats.Hours, h)
		return nil
	}, `select cast((at - ?) / 3600 as integer), count(*), sum(`+failed+`), coalesce(sum(output_tokens), 0)
		from requests where at >= ? group by 1 order by 1`, since, since); err != nil {
		return stats, err
	}
	if err := each(db, func(rows *sql.Rows) error {
		var at float64
		var line ErrorLine
		if err := rows.Scan(&at, &line.Status, &line.Error); err != nil {
			return err
		}
		line.At = time.UnixMilli(int64(at * 1000))
		stats.LastErrors = append(stats.LastErrors, line)
		return nil
	}, `select at, coalesce(status, 0), substr(coalesce(error, ''), 1, 160) from requests where at >= ? and `+failed+` order by at desc limit 5`, since); err != nil {
		return stats, err
	}
	if err := each(db, func(rows *sql.Rows) error {
		var e Endpoint
		if err := rows.Scan(&e.Address, &e.Requests); err != nil {
			return err
		}
		stats.Endpoints = append(stats.Endpoints, e)
		return nil
	}, `select remote_addr, count(*) from requests where at >= ? and remote_addr <> '' group by 1 order by 2 desc limit 4`, since); err != nil {
		return stats, err
	}
	return stats, stats.price(db, prices, since, now.Sub(midnight))
}

func (s *Stats) accounts(db *sql.DB, emails map[string]string, since, now float64) error {
	if err := each(db, func(rows *sql.Rows) error {
		a := Account{}
		if err := rows.Scan(&a.ID, &a.Requests, &a.Sessions); err != nil {
			return err
		}
		a.Email = emails[a.ID]
		s.Accounts = append(s.Accounts, a)
		return nil
	}, `select account, sum(at >= ?), count(distinct case when at > ? then nullif(session, '') end)
		from requests where account <> '' and at >= ? group by 1 order by 2 desc, 1`, since, now-600, now-7*86400); err != nil {
		return err
	}
	for i := range s.Accounts {
		a := &s.Accounts[i]
		for _, window := range []struct {
			name   string
			length float64
			quota  **float64
			reset  *int64
			pace   **float64
			full   *int64
		}{{"5h", 5 * 3600, &a.Quota5h, &a.Reset5h, &a.Pace5h, &a.Full5h}, {"7d", 7 * 86400, &a.Quota7d, &a.Reset7d, &a.Pace7d, &a.Full7d}} {
			var used float64
			var reset int64
			err := db.QueryRow(`select quota_`+window.name+`, coalesce(cast(json_extract(record, '$.response_headers."anthropic-ratelimit-unified-`+window.name+`-reset"') as integer), 0)
				from requests where account = ? and at >= ? and quota_`+window.name+` is not null order by at desc limit 1`, a.ID, now-7*86400).Scan(&used, &reset)
			if err == sql.ErrNoRows || (err == nil && float64(reset) <= now) {
				continue
			}
			if err != nil {
				return err
			}
			*window.quota, *window.reset = &used, reset
			pace, err := hourlyPace(db, a.ID, window.name, float64(reset)-window.length, now)
			if err != nil {
				return err
			}
			*window.pace = pace
			if pace != nil && *pace > 0 {
				if full := now + (1-used) / *pace * 3600; full < float64(reset) {
					*window.full = int64(full)
				}
			}
		}
	}
	return nil
}

// hourlyPace rend la part de quota consommée en moyenne par heure sur la dernière heure, minutes creuses comprises.
// Le quota se lit par pas de 1 % : la droite calée sur toutes les mesures lisse l'escalier. Rien tant que la fenêtre a moins de dix minutes ou que l'heure porte moins de deux mesures distantes.
func hourlyPace(db *sql.DB, account, window string, opened, now float64) (*float64, error) {
	since := max(now-3600, opened)
	if now-since < 600 {
		return nil, nil
	}
	var count int
	var span, at, quota, both, square sql.NullFloat64
	err := db.QueryRow(`select count(*), max(at) - min(at), avg(at - ?1), avg(quota_`+window+`), avg((at - ?1) * quota_`+window+`), avg((at - ?1) * (at - ?1))
		from requests where account = ?2 and at >= ?3 and quota_`+window+` is not null`, now, account, since).Scan(&count, &span, &at, &quota, &both, &square)
	if err != nil || count < 2 {
		return nil, err
	}
	spread := square.Float64 - at.Float64*at.Float64
	if span.Float64 < 60 || spread <= 0 {
		return nil, nil
	}
	slope := (both.Float64 - at.Float64*quota.Float64) / spread
	pace := max(0, slope*span.Float64/(now-since)*3600)
	return &pace, nil
}

func (s *Stats) price(db *sql.DB, prices string, since float64, elapsed time.Duration) error {
	data, err := os.ReadFile(prices)
	if err != nil {
		return nil
	}
	known, err := readPrices(data)
	if err != nil {
		return err
	}
	total, byAccount := 0.0, map[string]float64{}
	err = each(db, func(rows *sql.Rows) error {
		var account, model string
		var input, output, read, written float64
		if err := rows.Scan(&account, &model, &input, &output, &read, &written); err != nil {
			return err
		}
		for name, p := range known {
			if model == name || strings.HasPrefix(model, name+"-20") {
				cost := (input*p.Input + output*p.Output + read*p.CacheRead + written*p.Input*2) / 1e6
				total += cost
				byAccount[account] += cost
			}
		}
		return nil
	}, `select coalesce(account, ''), model, coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0), coalesce(sum(cache_read_input_tokens), 0),
		coalesce(sum(cache_creation_input_tokens), 0) from requests where at >= ? and model <> '' group by 1, 2`, since)
	if err != nil {
		return err
	}
	s.Cost = &total
	for i := range s.Accounts {
		cost := byAccount[s.Accounts[i].ID]
		s.Accounts[i].Cost = &cost
	}
	if elapsed >= 3*time.Hour {
		projected := total * float64(24*time.Hour) / float64(elapsed)
		s.CostAtMidnight = &projected
	}
	return nil
}

func readPrices(data []byte) (map[string]modelPrice, error) {
	var file struct {
		Prices map[string]modelPrice `json:"prices"`
	}
	err := json.Unmarshal(data, &file)
	return file.Prices, err
}

func each(db *sql.DB, scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := db.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
