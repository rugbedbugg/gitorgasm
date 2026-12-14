package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// Subscription is one browser's push endpoint and its RFC 8291 receiver keys (unpadded base64url).
type Subscription struct{ Endpoint, P256dh, Auth string }

// Payload is the JSON the service worker reads in its push handler.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// ErrGone reports that the push service no longer knows the subscription; delete it.
var ErrGone = errors.New("push subscription is gone")

// Sender delivers encrypted Web Push messages.
type Sender struct {
	keys    Keys
	subject string
	http    *http.Client
	now     func() time.Time
}

// NewSender parses the VAPID configuration.
func NewSender(cfg *config.VAPID, timeout time.Duration) (*Sender, error) {
	key, pub, err := ParseKeys(cfg.PublicKey, cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	signing, err := signingKey(key)
	if err != nil {
		return nil, fmt.Errorf("push: signing key: %w", err)
	}
	return &Sender{
		keys:    Keys{Public: pub, Signing: signing},
		subject: cfg.Subject,
		http:    &http.Client{Timeout: timeout, Transport: otelhttp.NewTransport(http.DefaultTransport)},
		now:     time.Now,
	}, nil
}

// Send encrypts p for sub and posts it to the push service. 404 and 410 return ErrGone.
func (s *Sender) Send(ctx context.Context, sub Subscription, p Payload) error {
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	cipherText, err := encrypt(sub, body, salt, ephemeral)
	if err != nil {
		return err
	}
	auth, err := authorization(s.now(), sub.Endpoint, s.keys, s.subject)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(cipherText))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "normal")
	if t := topic(p.Tag); t != "" {
		req.Header.Set("Topic", t)
	}
	req.Header.Set("Authorization", auth)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("push: send: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK:
		return nil
	case http.StatusNotFound, http.StatusGone:
		return ErrGone
	default:
		return fmt.Errorf("push: push service answered %d", resp.StatusCode)
	}
}

// topic maps a tag to the 32 base64url characters that RFC 8030 section 5.4 allows. Hashing keeps
// distinct tags distinct, so one pending message never replaces an unrelated one.
func topic(tag string) string {
	if tag == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tag))
	return base64.RawURLEncoding.EncodeToString(sum[:24])
}
