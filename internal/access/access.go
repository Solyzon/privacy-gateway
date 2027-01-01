// Secret d'adresse de la passerelle, preuve qu'un proxy le détient et fenêtre de l'ancienne adresse.
package access

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	SecretFile = "secret"
	legacyFile = "legacy-until"
)

var (
	valid   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	inPaths = regexp.MustCompile(`/[0-9a-f]{64}`)
	inProxy = regexp.MustCompile(`:[0-9a-f]{64}@`)
)

func Valid(s string) bool { return valid.MatchString(s) }

func Redact(text string) string {
	return inProxy.ReplaceAllString(inPaths.ReplaceAllString(text, "/…"), ":…@")
}

func Read(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, SecretFile))
	if s := strings.TrimSpace(string(raw)); err == nil && Valid(s) {
		return s
	}
	return ""
}

func write(home, name, content string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	path := filepath.Join(home, name)
	if err := os.WriteFile(path+".tmp", []byte(content+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func Ensure(home string) (string, error) {
	if s := Read(home); s != "" {
		return s, nil
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	s := hex.EncodeToString(raw)
	return s, write(home, SecretFile, s)
}

func OpenLegacy(home string, until time.Time) error {
	if _, err := os.Stat(filepath.Join(home, legacyFile)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return write(home, legacyFile, until.UTC().Format(time.RFC3339))
}

func LegacyUntil(home string) time.Time {
	raw, err := os.ReadFile(filepath.Join(home, legacyFile))
	if err != nil {
		return time.Time{}
	}
	until, err := time.Parse(time.RFC3339, strings.TrimSpace(string(raw)))
	if err != nil {
		return time.Time{}
	}
	return until
}

// Proof lie la réponse au port servi, pour qu'un proxy tiers ne puisse pas la relayer.
func Proof(secret, port, challenge string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	io.WriteString(mac, "healthz\n"+port+"\n"+challenge)
	return hex.EncodeToString(mac.Sum(nil))
}

func Proves(base, secret string, limit time.Duration) bool {
	address, err := url.Parse(base)
	if err != nil || secret == "" {
		return false
	}
	raw := make([]byte, 16)
	rand.Read(raw)
	challenge := hex.EncodeToString(raw)
	client := http.Client{Timeout: limit, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(base + "/healthz?challenge=" + challenge)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var answer struct {
		Proof string `json:"proof"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&answer) != nil {
		return false
	}
	return hmac.Equal([]byte(answer.Proof), []byte(Proof(secret, address.Port(), challenge)))
}
