// Clés publiques de publication inscrites dans le binaire.
package release

import (
	"crypto/ed25519"
	"encoding/base64"
)

// Keys holds the key that signs today and its spare, both versions of release-privacy-gateway in the vault.
var Keys = map[string]ed25519.PublicKey{
	"privacy-gateway:1": publicKey("jABP181EJwc7VmyJdz4nW+08ePa6IEw8tFmj2Bkh9eI="),
	"privacy-gateway:2": publicKey("PAFIosyyPQyOwh7TXOIYYdENzPkyFhqhSVtIJjhQbNA="),
}

func publicKey(encoded string) ed25519.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		panic("release key " + encoded + " is not an Ed25519 public key")
	}
	return raw
}
