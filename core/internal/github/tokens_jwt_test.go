package github

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestAppJWTIsReusedUntilNearExpiry(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c := New(&config.GitHub{AppID: 1, PrivateKey: key, RequestTimeout: time.Second})
	c.now = func() time.Time { return now }
	first, err := c.appJWT()
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(7 * time.Minute)
	if again, _ := c.appJWT(); again != first {
		t.Fatal("JWT was signed again before it was near expiry")
	}
	now = now.Add(90 * time.Second)
	if fresh, _ := c.appJWT(); fresh == first {
		t.Fatal("JWT was reused within a minute of expiry")
	}
}
