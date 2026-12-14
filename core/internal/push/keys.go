// Package push sends Web Push messages (RFC 8030) with VAPID authentication (RFC 8292) and
// aes128gcm message encryption (RFC 8291). It needs no push vendor.
package push

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"errors"
)

// Keys holds the parsed VAPID application server key pair.
type Keys struct {
	// Public is the uncompressed P-256 point, 65 bytes.
	Public []byte
	// Signing signs the VAPID JWT with ES256.
	Signing *ecdsa.PrivateKey
}

// ParseKeys decodes an unpadded base64url VAPID key pair and checks that the two halves match.
func ParseKeys(public, private string) (*ecdh.PrivateKey, []byte, error) {
	pub, err := base64.RawURLEncoding.DecodeString(public)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		return nil, nil, errors.New("push: public key must be an unpadded base64url 65-byte P-256 point")
	}
	raw, err := base64.RawURLEncoding.DecodeString(private)
	if err != nil || len(raw) != 32 {
		return nil, nil, errors.New("push: private key must be an unpadded base64url 32-byte scalar")
	}
	key, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return nil, nil, errors.New("push: private key is not a valid P-256 scalar")
	}
	if !bytes.Equal(key.PublicKey().Bytes(), pub) {
		return nil, nil, errors.New("push: public key does not match private key")
	}
	return key, pub, nil
}

// signingKey converts the ECDH key into the ECDSA form the JWT library needs.
func signingKey(key *ecdh.PrivateKey) (*ecdsa.PrivateKey, error) {
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), key.Bytes())
}
