// Clés publiques de publication inscrites dans le binaire.
package release

import "crypto/ed25519"

// FORLATER: privacy-gateway:1 et privacy-gateway:2 s'inscrivent ici à la première publication signée.
var Keys = map[string]ed25519.PublicKey{}
