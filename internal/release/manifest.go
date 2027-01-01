// Vérifie le manifeste de publication signé, au format que sz écrit (solyzon-package-v1).
package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	Project        = "privacy-gateway"
	Channel        = "stable"
	manifestHeader = "solyzon-package-v1\n"
	fileHeader     = "solyzon-package-file-v1\n"
	anySystem      = "any"
)

var (
	ErrSignature = errors.New("signature invalide")
	ErrStale     = errors.New("le manifeste de publication a expiré")
	ErrOther     = errors.New("manifeste d'un autre paquet ou d'un autre canal")
	ErrNoFile    = errors.New("aucun fichier publié pour ce système")

	fileName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	sha      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type File struct {
	Name      string `json:"name"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
}

type Manifest struct {
	Project     string   `json:"project"`
	Version     string   `json:"version"`
	Channel     string   `json:"channel"`
	Commit      string   `json:"commit"`
	PublishedAt string   `json:"published_at"`
	ExpiresAt   string   `json:"expires_at"`
	Minimum     string   `json:"minimum"`
	Blocked     []string `json:"blocked"`
	Requires    []string `json:"requires"`
	Files       []File   `json:"files"`
	KeyID       string   `json:"key_id"`
	Signature   string   `json:"signature"`
}

func (m Manifest) Message() []byte {
	var b strings.Builder
	b.WriteString(manifestHeader)
	fmt.Fprintf(&b, "%q %q %q %q %q %q %q\n%q\n%q\n", m.Project, m.Version, m.Channel, m.Commit, m.PublishedAt, m.ExpiresAt, m.Minimum, m.Blocked, m.Requires)
	for _, f := range m.Files {
		fmt.Fprintf(&b, "%q %q %q %d %q\n", f.Name, f.OS, f.Arch, f.Size, f.SHA256)
	}
	return []byte(b.String())
}

func (m Manifest) FileMessage(f File) []byte {
	return fmt.Appendf(nil, "%s%q %q %q %q %q %d %q\n", fileHeader, m.Project, m.Version, f.Name, f.OS, f.Arch, f.Size, f.SHA256)
}

func signed(keys map[string]ed25519.PublicKey, id, encoded string, message []byte) bool {
	key, known := keys[id]
	signature, err := base64.StdEncoding.DecodeString(encoded)
	return known && err == nil && strings.HasPrefix(id, Project+":") && ed25519.Verify(key, message, signature)
}

func (m Manifest) Verify(keys map[string]ed25519.PublicKey, now time.Time) error {
	if !signed(keys, m.KeyID, m.Signature, m.Message()) {
		return ErrSignature
	}
	if m.Project != Project || m.Channel != Channel {
		return ErrOther
	}
	for _, v := range append([]string{m.Version}, m.Blocked...) {
		if _, err := parseVersion(v); err != nil {
			return err
		}
	}
	for _, f := range m.Files {
		if !fileName.MatchString(f.Name) || !sha.MatchString(f.SHA256) || f.Size <= 0 || !signed(keys, f.KeyID, f.Signature, m.FileMessage(f)) {
			return fmt.Errorf("%w : %s", ErrSignature, f.Name)
		}
	}
	expires, err := time.Parse(time.RFC3339, m.ExpiresAt)
	if err != nil {
		return ErrSignature
	}
	if !now.Before(expires) {
		return ErrStale
	}
	return nil
}

func (m Manifest) Pick() (File, error) {
	system := runtime.GOOS
	if system == "darwin" {
		system = "macos"
	}
	for _, f := range m.Files {
		if f.OS == anySystem || f.OS == system && f.Arch == runtime.GOARCH {
			return f, nil
		}
	}
	return File{}, ErrNoFile
}

func (m Manifest) Universal(name string) (File, error) {
	for _, f := range m.Files {
		if f.Name == name && f.OS == "macos" && f.Arch == "universal" {
			return f, nil
		}
	}
	return File{}, ErrNoFile
}

func (m Manifest) Due(held string) (bool, error) {
	if held != m.Version && slices.Contains(m.Blocked, held) {
		return true, nil
	}
	next, err := parseVersion(m.Version)
	if err != nil {
		return false, err
	}
	now, err := parseVersion(held)
	if err != nil {
		return false, err
	}
	return slices.Compare(next[:], now[:]) > 0, nil
}

func parseVersion(v string) ([3]int, error) {
	var out [3]int
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, fmt.Errorf("version %q illisible", v)
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || part != strconv.Itoa(n) {
			return out, fmt.Errorf("version %q illisible", v)
		}
		out[i] = n
	}
	return out, nil
}
