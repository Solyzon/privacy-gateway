// Télécharge le manifeste et les fichiers d'une publication, en https seulement.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

const (
	LatestURL     = "https://github.com/Solyzon/privacy-gateway/releases/latest/download"
	manifestName  = "stable.json"
	manifestLimit = 1 << 20
	idleLimit     = time.Minute
)

var errInsecure = errors.New("release: only https is accepted")

type Source struct {
	Base      string
	Version   string
	Transport http.RoundTripper
}

func (s Source) Manifest(ctx context.Context) (Manifest, error) {
	var m Manifest
	err := s.get(ctx, manifestName, func(body io.Reader) error {
		raw, err := io.ReadAll(io.LimitReader(body, manifestLimit+1))
		if err != nil {
			return err
		}
		if len(raw) > manifestLimit {
			return errors.New("release: manifest too large")
		}
		return json.Unmarshal(raw, &m)
	})
	return m, err
}

func (s Source) Download(ctx context.Context, f File, dst string) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	err = s.get(ctx, f.Name, func(body io.Reader) error {
		sum := sha256.New()
		n, err := io.Copy(io.MultiWriter(out, sum), io.LimitReader(body, f.Size+1))
		if err != nil {
			return err
		}
		if n != f.Size {
			return fmt.Errorf("%s : taille différente de celle annoncée", f.Name)
		}
		if hex.EncodeToString(sum.Sum(nil)) != f.SHA256 {
			return fmt.Errorf("%s : sha256 différent de celui annoncé", f.Name)
		}
		return nil
	})
	if err = errors.Join(err, out.Close()); err != nil {
		return errors.Join(err, os.Remove(dst))
	}
	return nil
}

func secure(u *url.URL) error {
	if u.Scheme != "https" {
		return errInsecure
	}
	return nil
}

type idleReader struct {
	r     io.Reader
	timer *time.Timer
}

func (i idleReader) Read(p []byte) (int, error) {
	i.timer.Reset(idleLimit)
	return i.r.Read(p)
}

func (s Source) get(ctx context.Context, name string, read func(io.Reader) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(idleLimit, cancel)
	defer timer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+"/"+name, nil)
	if err != nil {
		return err
	}
	if err := secure(req.URL); err != nil {
		return err
	}
	req.Header.Set("User-Agent", Project+"/"+s.Version)
	client := http.Client{Transport: s.Transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("release: too many redirects")
		}
		return secure(next.URL)
	}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s : réponse %d", name, resp.StatusCode)
	}
	return read(idleReader{resp.Body, timer})
}
