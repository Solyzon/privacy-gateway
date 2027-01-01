// Autorité de certification locale, propre à ce poste et limitée par construction à un seul nom d'hôte.
package access

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

const (
	// Inspected est le seul hôte dont la passerelle ouvre le trafic.
	Inspected     = "api.anthropic.com"
	CAFile        = "ca.pem"
	authorityFile = "ca.key"
	authorityLife = 10 * 365 * 24 * time.Hour
	renewBefore   = 365 * 24 * time.Hour
)

type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n
}

func readAuthority(home string) (authority, bool) {
	raw, err := os.ReadFile(filepath.Join(home, authorityFile))
	if err != nil {
		return authority{}, false
	}
	pair, err := tls.X509KeyPair(raw, raw)
	if err != nil {
		return authority{}, false
	}
	key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	return authority{cert: pair.Leaf, key: key}, ok && time.Until(pair.Leaf.NotAfter) > renewBefore
}

func newAuthority(home string) (authority, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return authority{}, err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "privacy-gateway, ce poste seulement"},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(authorityLife),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign,
		ExtKeyUsage:                 []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		PermittedDNSDomainsCritical: true, PermittedDNSDomains: []string{Inspected},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return authority{}, err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return authority{}, err
	}
	both := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}), encodeCert(der)...)
	if err := write(home, authorityFile, string(bytes.TrimSpace(both))); err != nil {
		return authority{}, err
	}
	cert, err := x509.ParseCertificate(der)
	return authority{cert: cert, key: key}, err
}

func encodeCert(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// Certificate rend le certificat servi pour Inspected, et crée l'autorité de ce poste à la première demande.
func Certificate(home string) (*tls.Certificate, error) {
	ca, ok := readAuthority(home)
	if !ok {
		var err error
		if ca, err = newAuthority(home); err != nil {
			return nil, err
		}
	}
	public := encodeCert(ca.cert.Raw)
	if current, err := os.ReadFile(filepath.Join(home, CAFile)); err != nil || !bytes.Equal(current, public) {
		if err := write(home, CAFile, string(bytes.TrimSpace(public))); err != nil {
			return nil, err
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: Inspected}, DNSNames: []string{Inspected},
		NotBefore: ca.cert.NotBefore, NotAfter: ca.cert.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, ca.cert, &key.PublicKey, ca.key)
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

// Trusted rend les autorités que lira une session à qui on donne CAFile.
func Trusted(home string) (*x509.CertPool, error) {
	raw, err := os.ReadFile(filepath.Join(home, CAFile))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return nil, errors.New(CAFile + " illisible")
	}
	return pool, nil
}
