package push

import (
	"encoding/base64"
	"errors"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// vapidTTL is the JWT lifetime. RFC 8292 section 2 caps it at 24 hours.
const vapidTTL = 12 * time.Hour

// authorization builds the RFC 8292 header value `vapid t=<JWT>, k=<public key>` for one push service.
func authorization(now time.Time, endpoint string, keys Keys, subject string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("push: endpoint must be an absolute https URL")
	}
	// MapClaims keeps aud a plain string; RegisteredClaims would encode it as an array.
	claims := jwt.MapClaims{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(vapidTTL).Unix(),
		"sub": subject,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	signed, err := tok.SignedString(keys.Signing)
	if err != nil {
		return "", err
	}
	return "vapid t=" + signed + ", k=" + base64.RawURLEncoding.EncodeToString(keys.Public), nil
}
