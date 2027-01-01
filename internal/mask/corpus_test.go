package mask

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"
)

type suspect struct {
	name string
	re   *regexp.Regexp
	ok   func(string) bool
}

func sus(name, re string, ok func(string) bool) suspect {
	return suspect{name, regexp.MustCompile(re), ok}
}

var suspects = []suspect{
	sus("vault", `\b(hv[sbr]\.[A-Za-z0-9_\-]{20,})`, nil),
	sus("vault-legacy", `\b(s\.[A-Za-z0-9]{24})\b`, nil),
	sus("age", `(AGE-SECRET-KEY-1[0-9A-Z]{50,})`, nil),
	sus("tailscale", `\b(tskey-[a-z]+-[A-Za-z0-9\-]{16,})`, nil),
	sus("telegram", `\b(\d{8,10}:AA[A-Za-z0-9_\-]{32,34})`, nil),
	sus("discord-bot", `\b([MNO][A-Za-z\d]{23,25}\.[\w\-]{6}\.[\w\-]{27,38})`, nil),
	sus("discord-webhook", `discord(?:app)?\.com/api/webhooks/\d+/([\w\-]{40,})`, nil),
	sus("google-oauth", `\b(GOCSPX-[\w\-]{20,}|ya29\.[\w\-]{20,}|1//0[\w\-]{30,})`, nil),
	sus("openrouter-groq-xai", `\b(sk-or-v1-[a-f0-9]{40,}|gsk_[A-Za-z0-9]{40,}|xai-[A-Za-z0-9]{40,})`, nil),
	sus("sk-with-dash", `\b(sk-[a-z]+-[A-Za-z0-9_\-]{20,})`, hasDigit),
	sus("resend", `\b(re_[A-Za-z0-9]{6,}_[A-Za-z0-9]{16,})`, nil),
	sus("figma", `\b(figd_[\w\-]{30,})`, nil),
	sus("grafana", `\b(glsa_\w{30,}|glc_[\w+/=]{30,})`, nil),
	sus("docker-pat", `\b(dckr_(?:pat|oat)_[\w\-]{20,})`, nil),
	sus("supabase", `\b(sbp_[a-f0-9]{40}|sb_secret_[\w\-]{20,})`, nil),
	sus("linear-notion", `\b(lin_api_\w{30,}|ntn_\w{30,})`, nil),
	sus("pypi", `\b(pypi-[\w\-]{50,})`, nil),
	sus("digitalocean", `\b(do[opr]_v1_[a-f0-9]{60,})`, nil),
	sus("shopify", `\b(shp(?:at|ca|pa|ss)_[a-fA-F0-9]{32})`, nil),
	sus("atlassian", `\b(ATATT3[\w\-=]{50,})`, nil),
	sus("sentry", `\b(sntry[su]_[\w+/=]{30,})`, nil),
	sus("slack-app", `\b(xapp-[\w\-]{20,}|xoxe[.\-][\w\-.]{20,})`, nil),
	sus("cloudflare", `\b(cf(?:ut|at|k)_[\w\-]{30,}|v1\.0-[a-f0-9]{24}-[a-f0-9]{100,})`, nil),
	sus("herse-solyzon", `\b((?:hrs|slz|sol|szl|herse)_[A-Za-z0-9_]{24,})`, hasDigit),
	sus("prefixed-token", `\b([a-z]{2,8}_(?:live|test|prod|secret|sk|pat|key|tok|token)_[A-Za-z0-9\-_]{16,})`, dense),
	sus("azure", `AccountKey=([A-Za-z0-9+/=]{60,})`, nil),
	sus("aws-secret", `(?i)aws.{0,30}["'= :]([A-Za-z0-9/+=]{40})\b`, dense),
	sus("wireguard", `(?i)(?:private_?key|preshared_?key)["']?\s*[=:]\s*["']?([A-Za-z0-9+/]{43}=)`, nil),
	sus("bcrypt", `(\$2[aby]\$\d\d\$[./A-Za-z0-9]{53})`, nil),
	sus("argon", `(\$argon2(?:id|i|d)\$v=\d+\$[^\s"']{40,})`, nil),
	sus("shadow", `(\$[56y]\$[^\s:"']{20,})`, nil),
	sus("netrc", `(?i)\bmachine\s+\S+\s+login\s+\S+\s+password\s+(\S{6,})`, nil),
	sus("docker-auth", `"auth"\s*:\s*"([A-Za-z0-9+/]{12,}={0,2})"`, nil),
	sus("cookie", `(?i)\b(?:set-)?cookie["']?:\s*["']?[^\n"']*?=([^;\s"'<$]{24,})`, dense),
	sus("session-flag", `(?i)\b(?:session|sessid|sid|csrf|jwt|nonce_secret|otp_secret|totp)[\w\-]*["']?\s*[=:]\s*["']?([A-Za-z0-9_\-+/=.]{24,})`, dense),
	sus("x-key-header", `(?i)\b(?:x-[a-z\-]*(?:key|token|auth|secret)[a-z\-]*|private-token|job-token|deploy-token|apikey)["']?\s*[:=]\s*["']?([^\s"'$<{]{12,})`, dense),
	sus("auth-other-scheme", `(?i)authorization["']?\s*[:=]\s*["']?(?:token|apikey|digest|pveapitoken=\S+?=|pbsapitoken=\S+?:|key=?)\s*([A-Za-z0-9_\-.=+/]{16,})`, dense),
	sus("secret-word-near", `(?i)(?:mot de passe|password|passwd|mdp|passphrase|secret|token|jeton|clé (?:api|privée|secrète)|api.?key)[^\n"'`+"`"+`]{0,24}["'`+"`"+`:= ]+([A-Za-z0-9_\-+/=.!@#%^&*]{12,})`, dense),
	sus("mdp-fr", `(?i)\b(?:mot de passe|mdp|password|pwd|passcode|code pin|pin)\b["'`+"`"+`*]*\s*(?:est|is|=|:)\s*["'`+"`"+`*]*([^\s"'`+"`"+`<>$*{(\[]{4,40})`, func(v string) bool { return hasDigit(v) && literalValue(v) && !strings.Contains(v, "SZ_") }),
	sus("snake-secret-suffix", `(?i)\b[\w\-.]*(?:secret|token|password|passwd|api_?key|apikey|_pass|_pwd|credential)[\w\-.]*["']?\s*(?:=>|:=|=|:)\s*["']([^"'\s$<{]{8,})["']`, func(v string) bool { return dense(v) || hasDigit(v) && len(v) >= 10 && randomValue(v) }),
	sus("url-password", `[a-z][a-z0-9+.\-]*://[^:/\s@"']*:([^@\s/"']{3,})@`, nil),
	sus("url-signature", `[?&](?:sig|signature|x-amz-signature|x-amz-credential|hmac|code|state|key|auth|access|invite|ticket)=([A-Za-z0-9%_\-+/=.]{16,})`, dense),
	sus("email", `([\p{L}\p{N}._%+\-]+(?:@|%40| ?\[(?:at|arobase)\] ?| ?\(at\) ?)[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)*\.\p{L}{2,})`, func(v string) bool {
		return personalEmail(strings.NewReplacer("%40", "@", "[at]", "@", "(at)", "@", "[arobase]", "@", " ", "").Replace(v))
	}),
	sus("phone-bare", `((?:\+33|0033|\b0)[ .\-]?[1-79](?:[ .\-]?\d{2}){4})\b`, func(v string) bool { return !examplePhone(v) }),
	sus("phone-loose", `(?i)(?:phone|t[ée]l|mobile|portable|whatsapp|sms)\w*[^\n\d]{0,20}(\+?\d[\d ().\-]{8,16}\d)`, phoneLength),
	sus("iban-any", `\b((?:FR|DE|ES|IT|BE|NL|LU|CH|GB|PT|IE)\d{2}(?:[  \-]?[A-Z0-9]{2,4}){4,9})\b`, func(v string) bool { return validIBAN(strings.NewReplacer(" ", "", " ", "", "-", "").Replace(v)) }),
	sus("nir-any", `\b([12][  .]?\d{2}[  .]?(?:0[1-9]|1[0-2]|[2-9]\d)[  .]?(?:\d{2}|2[AB])[  .]?\d{3}[  .]?\d{3}[  .]?\d{2})\b`, func(v string) bool {
		v = strings.NewReplacer(" ", "", " ", "", ".", "").Replace(v)
		return len(v) == 15 && validNIR(v)
	}),
	sus("card-any", `\b((?:4\d{3}|5[1-5]\d{2}|2[2-7]\d{2}|6011|65\d{2})[  \-]?\d{4}[  \-]?\d{4}[  \-]?\d{4})\b`, luhn),
	sus("amex", `\b(3[47]\d{2}[ \-]?\d{6}[ \-]?\d{5})\b`, luhn),
	sus("siren-near", `(?i)(?:siren|siret|rcs|entreprise|soci[ée]t[ée])[^\n]{0,40}?\b(\d{3}[  ]?\d{3}[  ]?\d{3}(?:[  ]?\d{5})?)\b`, luhn),
	sus("plate", `\b([A-HJ-NP-TV-Z]{2}-\d{3}-[A-HJ-NP-TV-Z]{2})\b`, nil),
	sus("gps", `(-?\d{1,2}\.\d{5,}\s*,\s*-?\d{1,3}\.\d{5,})`, nil),
	sus("birth-near", `(?i)\b(?:née?|naissance|birth\w*|dob|anniversaire)\b[^\n\d]{0,30}(\d{1,2}[/.\- ](?:\d{1,2}|\p{L}{3,9})[/.\- ]\d{4}|\d{4}-\d{2}-\d{2})`, nil),
	sus("id-card", `(?i)\b(?:cni|carte d.identité|identity card|permis|num[ée]ro fiscal|spi|t[ée]l[ée]d[ée]clarant|tax.?id|ine|num[ée]ro d.?[ée]tudiant|matricule)\b[^\n\d]{0,30}([A-Z0-9]*\d[A-Z0-9 ]{6,16}\d)`, nil),
	sus("address-loose", `(?i)\b(\d{1,4}(?: ?(?:bis|ter))?,? (?:rue|avenue|av|boulevard|bd|blvd|chemin|all[ée]e|impasse|place|route|quai|cours|square|passage|sentier|r[ée]sidence|lotissement|ruelle|mont[ée]e|clos|mail|villa|faubourg|fbg|esplanade) [^\n,;|"<>(){}=]{3,50})`, nil),
	sus("private-key-line", `(-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----)`, nil),
	sus("hex64", `\b([0-9a-f]{64})\b`, nil),
}

func shapeOf(v string) string {
	var b strings.Builder
	last, run := rune(0), 0
	flush := func() {
		if run > 0 {
			if run > 1 {
				fmt.Fprintf(&b, "%c%d", last, run)
			} else {
				b.WriteRune(last)
			}
		}
	}
	for _, r := range v {
		switch {
		case unicode.IsDigit(r):
			r = '9'
		case unicode.IsUpper(r):
			r = 'A'
		case unicode.IsLetter(r):
			r = 'a'
		}
		if r == last {
			run++
			continue
		}
		flush()
		last, run = r, 1
	}
	flush()
	if s := b.String(); len(s) > 48 {
		return s[:48] + "…"
	}
	return b.String()
}

var contextWord = regexp.MustCompile(`[\p{L}_\-.$]{1,40}[^\p{L}\p{N}]{0,6}$`)

func before(text string, at int) string {
	s := text[max(0, at-46):at]
	w := contextWord.FindString(s)
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return '¶'
		}
		return r
	}, strings.ToLower(w))
}

type group struct {
	kind, ctx, shape string
}

type tally struct {
	values map[string]bool
	texts  int
}

func corpusTexts(v any, visit func(string), image func(media, data string)) {
	switch x := v.(type) {
	case string:
		visit(x)
	case []any:
		for _, e := range x {
			corpusTexts(e, visit, image)
		}
	case map[string]any:
		t, _ := x["type"].(string)
		if t == "thinking" || t == "redacted_thinking" {
			return
		}
		if t == "base64" {
			d, _ := x["data"].(string)
			m, _ := x["media_type"].(string)
			image(m, d)
			return
		}
		for k, e := range x {
			if k == "id" || k == "signature" || k == "tool_use_id" || k == "type" {
				continue
			}
			corpusTexts(e, visit, image)
		}
	}
}

func TestCorpus(t *testing.T) {
	root := os.Getenv("PGW_CORPUS")
	if root == "" {
		t.Skip("PGW_CORPUS absent")
	}
	images := os.Getenv("PGW_IMAGES")
	m := New([]byte("corpus"))
	m.cache = newFindCache(1)
	var files []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	var mu sync.Mutex
	seen := map[[16]byte]bool{}
	found, leaks := map[group]*tally{}, map[group]*tally{}
	media := map[string]int{}
	var texts, size, lines, imgs int
	count := func(into map[group]*tally, g group, v string) {
		c := into[g]
		if c == nil {
			c = &tally{values: map[string]bool{}}
			into[g] = c
		}
		h := sha256.Sum256([]byte(v))
		c.values[string(h[:8])] = true
		c.texts++
	}
	if n, _ := strconv.Atoi(os.Getenv("PGW_SAMPLE")); n > 1 {
		files = slices.DeleteFunc(files, func(p string) bool { return sha256.Sum256([]byte(p))[0]%byte(n) != 0 })
	}
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range runtime.NumCPU() - 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				known := map[string]bool{}
				type pending struct {
					g group
					v string
				}
				var open []pending
				f, err := os.Open(p)
				if err != nil {
					continue
				}
				r := bufio.NewReaderSize(f, 1<<20)
				for {
					line, err := r.ReadBytes('\n')
					if len(line) > 2 && (bytes.Contains(line, []byte(`"message"`))) {
						var e struct {
							Message struct {
								Content any `json:"content"`
							} `json:"message"`
						}
						if json.Unmarshal(line, &e) == nil {
							corpusTexts(e.Message.Content, func(s string) {
								if len(s) < 6 {
									return
								}
								h := sha256.Sum256([]byte(s))
								k := [16]byte(h[:16])
								mu.Lock()
								dup := seen[k]
								seen[k] = true
								if !dup {
									texts++
									size += len(s)
								}
								mu.Unlock()
								if dup {
									return
								}
								hits := m.find(s)
								for _, x := range hits {
									known[x.Value] = true
								}
								mu.Lock()
								for _, x := range hits {
									count(found, group{string(x.Kind), before(s, x.Start), shapeOf(x.Value)}, x.Value)
								}
								mu.Unlock()
								for _, q := range suspects {
									for _, loc := range q.re.FindAllStringSubmatchIndex(s, -1) {
										a, b := loc[2], loc[3]
										v := s[a:b]
										if strings.Contains(v, "SZ_") || q.ok != nil && !q.ok(v) {
											continue
										}
										covered := false
										for _, x := range hits {
											if x.Start < b && a < x.End {
												covered = true
												break
											}
										}
										if !covered {
											open = append(open, pending{group{q.name, before(s, a), shapeOf(v)}, v})
										}
									}
								}
							}, func(mt, d string) {
								h := sha256.Sum256([]byte(d))
								k := [16]byte(h[:16])
								mu.Lock()
								dup := seen[k]
								seen[k] = true
								if !dup {
									media[mt]++
									imgs++
								}
								mu.Unlock()
								if !dup && images != "" && h[0] < 24 {
									if raw, err := base64.StdEncoding.DecodeString(d); err == nil {
										os.WriteFile(filepath.Join(images, hex.EncodeToString(h[:8])+"."+mt[strings.LastIndexByte(mt, '/')+1:]), raw, 0o600)
									}
								}
							})
						}
					}
					mu.Lock()
					lines++
					mu.Unlock()
					if err != nil {
						break
					}
				}
				f.Close()
				mu.Lock()
				for _, o := range open {
					if !known[o.v] {
						count(leaks, o.g, o.v)
					}
				}
				mu.Unlock()
			}
		}()
	}
	for _, p := range files {
		jobs <- p
	}
	close(jobs)
	wg.Wait()
	fmt.Printf("files %d lines %d distinct texts %d, %.2f GB, distinct images %d %v\n", len(files), lines, texts, float64(size)/1e9, imgs, media)
	report := func(title string, in map[group]*tally) {
		kinds := map[string]*tally{}
		keys := make([]group, 0, len(in))
		for g, c := range in {
			keys = append(keys, g)
			k := kinds[g.kind]
			if k == nil {
				k = &tally{values: map[string]bool{}}
				kinds[g.kind] = k
			}
			k.texts += c.texts
			for v := range c.values {
				k.values[v] = true
			}
		}
		sort.Slice(keys, func(a, b int) bool {
			if keys[a].kind != keys[b].kind {
				return keys[a].kind < keys[b].kind
			}
			return in[keys[a]].texts > in[keys[b]].texts
		})
		fmt.Println("==", title)
		n, last := 0, ""
		for _, g := range keys {
			if g.kind != last {
				fmt.Printf("# %s: %d values, %d hits\n", g.kind, len(kinds[g.kind].values), kinds[g.kind].texts)
				n, last = 0, g.kind
			}
			if n++; n <= 25 {
				fmt.Printf("  %6d %5d  %-42s %s\n", in[g].texts, len(in[g].values), g.ctx, g.shape)
			}
		}
	}
	report("masked", found)
	report("suspects left in clear", leaks)
}
