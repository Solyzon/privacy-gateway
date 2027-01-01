// Application Claude : elle impose l'adresse d'Anthropic à ses sessions Code, qui passent donc par la passerelle en proxy HTTPS.
package service

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
)

const (
	ProxyKey  = "HTTPS_PROXY"
	CAKey     = "NODE_EXTRA_CA_CERTS"
	proxyUser = "gateway"
)

func (s Service) DesktopUsed() bool {
	_, err := os.Stat(filepath.Join(s.UserHome, "Library", "Application Support", "Claude"))
	return s.OS == "darwin" && err == nil
}

func (s Service) caPath() string { return filepath.Join(s.Home, access.CAFile) }

func (s Service) ProxyURL() string {
	return (&url.URL{Scheme: "http", User: url.UserPassword(proxyUser, access.Read(s.Home)), Host: s.Addr}).String()
}

// oursProxy reconnaît un proxy que cette passerelle a posé, même sur un ancien port.
func (s Service) oursProxy(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return false
	}
	password, _ := u.User.Password()
	return u.User.Username() == proxyUser && password != "" && password == access.Read(s.Home)
}

// foreignDesktop nomme un proxy ou un certificat posé par quelqu'un d'autre, jamais remplacé.
func (s Service) foreignDesktop(env []pair) string {
	for _, key := range []string{ProxyKey, "https_proxy"} {
		if current := text(env, key); current != "" && !s.oursProxy(current) {
			return key + " est déjà réglé sur un autre proxy dans " + s.short(s.Settings())
		}
	}
	if current := text(env, CAKey); current != "" && current != s.caPath() {
		return CAKey + " est déjà réglé sur un autre certificat dans " + s.short(s.Settings())
	}
	return ""
}

func (s Service) DesktopHole() (used bool, hole string) {
	if !s.DesktopUsed() {
		return false, ""
	}
	_, env, err := envOf(s.Settings())
	if err != nil {
		return true, s.short(s.Settings()) + " illisible : " + err.Error()
	}
	if taken := s.foreignDesktop(env); taken != "" {
		return true, taken
	}
	if text(env, ProxyKey) != s.ProxyURL() || text(env, CAKey) != s.caPath() {
		return true, ProxyKey + " et " + CAKey + " ne visent pas la passerelle dans " + s.short(s.Settings())
	}
	return true, ""
}

// proxyProven ouvre une connexion comme le fera l'application, sans rien envoyer à Anthropic.
func (s Service) proxyProven(limit time.Duration) error {
	pool, err := access.Trusted(s.Home)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", s.Addr, limit)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(limit))
	login := base64.StdEncoding.EncodeToString([]byte(proxyUser + ":" + access.Read(s.Home)))
	fmt.Fprintf(conn, "CONNECT %[1]s:443 HTTP/1.1\r\nHost: %[1]s:443\r\nProxy-Authorization: Basic %[2]s\r\n\r\n", access.Inspected, login)
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return errors.New("proxy refusé : " + resp.Status)
	}
	return tls.Client(conn, &tls.Config{ServerName: access.Inspected, RootCAs: pool}).Handshake()
}

// wireDesktop laisse en place un proxy étranger, que l'audit signale.
func (s Service) wireDesktop() error {
	if !s.DesktopUsed() {
		return nil
	}
	path := s.Settings()
	_, env, err := envOf(path)
	if err != nil {
		return err
	}
	if s.KeepWiring && !s.ours(text(env, BaseURLKey)) || s.foreignDesktop(env) != "" {
		return nil
	}
	if _, hole := s.DesktopHole(); hole == "" {
		return nil
	}
	if err := s.proxyProven(5 * time.Second); err != nil {
		return fmt.Errorf("le proxy ne répond pas comme attendu, réglages laissés tels quels : %w", err)
	}
	return setEnv(path, [2]string{ProxyKey, s.ProxyURL()}, [2]string{CAKey, s.caPath()})
}

func (s Service) unwireDesktop() error {
	_, env, err := envOf(s.Settings())
	if err != nil {
		return err
	}
	var keys []string
	if s.oursProxy(text(env, ProxyKey)) {
		keys = append(keys, ProxyKey)
	}
	if text(env, CAKey) == s.caPath() {
		keys = append(keys, CAKey)
	}
	if len(keys) == 0 {
		return nil
	}
	return unsetEnv(s.Settings(), keys...)
}

// LeaveProxy évite à la passerelle, lancée depuis une session, de passer par elle-même.
func (s Service) LeaveProxy() {
	for _, key := range []string{ProxyKey, "https_proxy"} {
		if s.oursProxy(os.Getenv(key)) {
			os.Unsetenv(key)
		}
	}
}
