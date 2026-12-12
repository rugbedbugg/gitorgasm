package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func FuzzVerifySignature(f *testing.F) {
	f.Add([]byte("secret"), []byte(`{"zen":"ok"}`), "sha256=00")
	f.Add([]byte(""), []byte(""), "sha1=abc")
	f.Fuzz(func(t *testing.T, secret, body []byte, header string) {
		mac := hmac.New(sha256.New, secret)
		mac.Write(body)
		valid := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !VerifySignature(secret, body, valid) {
			t.Fatal("rejected its own signature")
		}
		if VerifySignature(secret, body, header) && !strings.EqualFold(header, valid) {
			t.Fatalf("accepted %q, want only %q", header, valid)
		}
	})
}

func FuzzNextLink(f *testing.F) {
	f.Add(`<https://api.github.com/x?page=2>; rel="next", <https://api.github.com/x?page=9>; rel="last"`)
	f.Add(`; rel="next"`)
	f.Add(``)
	f.Fuzz(func(t *testing.T, header string) {
		next := nextLink(header)
		if next != "" && !strings.Contains(header, next) {
			t.Fatalf("next %q is not in the header %q", next, header)
		}
	})
}
