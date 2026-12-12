package github

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type installationToken struct {
	value     string
	expiresAt time.Time
}

// appJWT backdates iat by 60 seconds for clock drift and keeps exp within GitHub's ten-minute limit.
// A signed JWT is reused until a minute before it expires, so callers do not sign one per request.
func (c *Client) appJWT() (string, error) {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jwt.value != "" && now.Before(c.jwt.expiresAt.Add(-time.Minute)) {
		return c.jwt.value, nil
	}
	expires := now.Add(9 * time.Minute)
	claims := jwt.RegisteredClaims{
		Issuer:    strconv.FormatInt(c.cfg.AppID, 10),
		IssuedAt:  jwt.NewNumericDate(now.Add(-60 * time.Second)),
		ExpiresAt: jwt.NewNumericDate(expires),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(c.cfg.PrivateKey)
	if err != nil {
		return "", err
	}
	c.jwt = installationToken{value: signed, expiresAt: expires}
	return signed, nil
}

// installationToken caches POST /app/installations/{installation_id}/access_tokens (apps/create-installation-access-token),
// refreshing five minutes before expiry. Concurrent callers share one request; each still honours its own context.
func (c *Client) installationToken(ctx context.Context, id int64) (string, error) {
	c.mu.Lock()
	t, ok := c.tokens[id]
	c.mu.Unlock()
	if ok && c.now().Before(t.expiresAt.Add(-5*time.Minute)) {
		return t.value, nil
	}
	result := c.mint.DoChan(strconv.FormatInt(id, 10), func() (any, error) {
		return c.mintInstallationToken(context.WithoutCancel(ctx), id)
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return "", r.Err
		}
		token, _ := r.Val.(string)
		return token, nil
	}
}

func (c *Client) mintInstallationToken(ctx context.Context, id int64) (string, error) {
	jwtToken, err := c.appJWT()
	if err != nil {
		return "", err
	}
	const operation = "apps/create-installation-access-token"
	req, err := c.newRequest(ctx, http.MethodPost, "/app/installations/"+strconv.FormatInt(id, 10)+"/access_tokens", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if _, err := c.do(ctx, operation, "app", req, &out); err != nil {
		return "", err
	}
	if out.Token == "" || out.ExpiresAt.IsZero() {
		return "", &APIError{Operation: operation, Status: http.StatusOK, Kind: KindInvalid, Message: "token response missing token or expiry"}
	}
	c.mu.Lock()
	c.tokens[id] = installationToken{value: out.Token, expiresAt: out.ExpiresAt}
	c.mu.Unlock()
	return out.Token, nil
}

// forgetToken drops a cached token GitHub rejected, unless a newer token already replaced it.
func (c *Client) forgetToken(id int64, token string) {
	c.mu.Lock()
	if t, ok := c.tokens[id]; ok && t.value == token {
		delete(c.tokens, id)
	}
	c.mu.Unlock()
}

// ForgetInstallation drops a cached token, for example after the installation is deleted.
func (c *Client) ForgetInstallation(id int64) {
	c.mu.Lock()
	delete(c.tokens, id)
	c.mu.Unlock()
}
