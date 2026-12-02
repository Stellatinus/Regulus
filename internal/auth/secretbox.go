package auth

import "errors"

// SecretBox seals small secrets of other packages (the SSH keys of the nodes,
// internal/nodessh) with the hub secret: AES-256-GCM under a key derived from
// secret.key and a purpose, the same mechanism as the two-factor secrets. The
// purpose separates the uses, so a value sealed for one never opens for
// another. The additional data ties a value to its owner: a value copied to
// another row does not open.
type SecretBox struct{ s *sealer }

// NewSecretBox makes the box for a purpose (for example "regulus node ssh keys
// v1"). secret is the hub secret (LoadOrCreateSecret).
func NewSecretBox(secret []byte, purpose string) (*SecretBox, error) {
	if len(secret) == 0 || purpose == "" {
		return nil, errors.New("a secret box needs the hub secret and a purpose")
	}
	s, err := newSealerFor(purpose, secret)
	if err != nil {
		return nil, err
	}
	return &SecretBox{s}, nil
}

// Seal encrypts plain for the owner named by aad.
func (b *SecretBox) Seal(plain, aad []byte) (string, error) { return b.s.seal(plain, aad) }

// Open decrypts a value made by Seal with the same aad.
func (b *SecretBox) Open(sealed string, aad []byte) ([]byte, error) { return b.s.open(sealed, aad) }
