package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
)

// recordSize is the aes128gcm record size. One record holds the whole payload.
const recordSize = 4096

// pointLen is the size of an uncompressed P-256 public key, the aes128gcm key id.
const pointLen = 65

// maxPayload keeps plaintext, the delimiter, and the 16-byte tag inside one record.
const maxPayload = recordSize - 16 - 1

// encrypt implements RFC 8291 over RFC 8188 aes128gcm with one record. salt must be 16 random bytes
// and serverKey a fresh P-256 key; tests pass the RFC 8291 example values.
func encrypt(sub Subscription, payload, salt []byte, serverKey *ecdh.PrivateKey) ([]byte, error) {
	if len(payload) > maxPayload {
		return nil, fmt.Errorf("push: payload of %d bytes exceeds %d", len(payload), maxPayload)
	}
	if len(salt) != 16 {
		return nil, errors.New("push: salt must be 16 bytes")
	}
	uaPublic, err := base64.RawURLEncoding.DecodeString(sub.P256dh)
	if err != nil {
		return nil, errors.New("push: p256dh is not unpadded base64url")
	}
	auth, err := base64.RawURLEncoding.DecodeString(sub.Auth)
	if err != nil || len(auth) != 16 {
		return nil, errors.New("push: auth must be 16 bytes of unpadded base64url")
	}
	receiver, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, errors.New("push: p256dh is not a P-256 point")
	}
	secret, err := serverKey.ECDH(receiver)
	if err != nil {
		return nil, fmt.Errorf("push: ecdh: %w", err)
	}
	asPublic := serverKey.PublicKey().Bytes()

	// RFC 8291 section 3.4: the auth secret salts the ECDH secret into the input keying material.
	keyInfo := make([]byte, 0, 14+len(uaPublic)+len(asPublic))
	keyInfo = append(keyInfo, "WebPush: info\x00"...)
	keyInfo = append(keyInfo, uaPublic...)
	keyInfo = append(keyInfo, asPublic...)
	ikm, err := hkdf.Key(sha256.New, secret, auth, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	// RFC 8188 section 2.2 and 2.3.
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// Header: salt, record size, key id length, key id (the server public key).
	out := make([]byte, 0, 16+4+1+len(asPublic)+len(payload)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, pointLen)
	out = append(out, asPublic...)
	plain := make([]byte, 0, len(payload)+1)
	plain = append(plain, payload...)
	plain = append(plain, 0x02) // last-record delimiter, no padding
	return gcm.Seal(out, nonce, plain, nil), nil
}
