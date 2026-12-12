package config

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var githubKeys = []string{
	"GITHUB_APP_ID", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GITHUB_PRIVATE_KEY",
	"GITHUB_WEBHOOK_SECRET", "GITHUB_OAUTH_CALLBACK_URL", "GITHUB_APP_SLUG",
}

// loadGitHub returns nil when no GitHub variable is set. Partial configuration is an error.
// In production both base URLs must use https, because requests to them carry the client secret and tokens.
func loadGitHub(get func(string, string) string, production bool) (*GitHub, []error) {
	var set, missing []string
	for _, k := range githubKeys {
		if get(k, "") != "" {
			set = append(set, k)
		} else {
			missing = append(missing, k)
		}
	}
	if len(set) == 0 {
		return nil, nil
	}
	if len(missing) > 0 {
		return nil, []error{fmt.Errorf("GitHub App configuration is partial; missing %s", strings.Join(missing, ", "))}
	}
	var errs []error
	appID, err := strconv.ParseInt(get("GITHUB_APP_ID", ""), 10, 64)
	if err != nil || appID <= 0 {
		errs = append(errs, errors.New("GITHUB_APP_ID must be a positive integer"))
	}
	pk, err := parsePrivateKey(get("GITHUB_PRIVATE_KEY", ""))
	if err != nil {
		errs = append(errs, fmt.Errorf("GITHUB_PRIVATE_KEY: %w", err))
	}
	timeout, err := time.ParseDuration(get("GITHUB_REQUEST_TIMEOUT", "20s"))
	if err != nil || timeout <= 0 {
		errs = append(errs, errors.New("GITHUB_REQUEST_TIMEOUT must be a positive duration"))
	}
	web := strings.TrimRight(get("GITHUB_WEB_BASE_URL", "https://github.com"), "/")
	api := strings.TrimRight(get("GITHUB_API_BASE_URL", "https://api.github.com"), "/")
	for _, base := range [...]struct{ name, raw string }{{"GITHUB_WEB_BASE_URL", web}, {"GITHUB_API_BASE_URL", api}} {
		name := base.name
		u, err := url.Parse(base.raw)
		switch {
		case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
			errs = append(errs, fmt.Errorf("%s must be an absolute http or https URL", name))
		case production && u.Scheme != "https":
			errs = append(errs, fmt.Errorf("%s must use https when GITORGASM_ENV=production", name))
		}
	}
	return &GitHub{
		AppID:          appID,
		ClientID:       get("GITHUB_CLIENT_ID", ""),
		ClientSecret:   get("GITHUB_CLIENT_SECRET", ""),
		PrivateKey:     pk,
		WebhookSecret:  []byte(get("GITHUB_WEBHOOK_SECRET", "")),
		APIBaseURL:     api,
		WebBaseURL:     web,
		OAuthCallback:  get("GITHUB_OAUTH_CALLBACK_URL", ""),
		InstallURL:     web + "/apps/" + get("GITHUB_APP_SLUG", "") + "/installations/new",
		RequestTimeout: timeout,
	}, errs
}

// parsePrivateKey accepts PEM text, PEM with literal "\n" escapes, or base64-encoded PEM.
func parsePrivateKey(raw string) (*rsa.PrivateKey, error) {
	text := strings.ReplaceAll(raw, `\n`, "\n")
	if !strings.Contains(text, "-----BEGIN") {
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
		if err != nil {
			return nil, errors.New("not PEM and not base64-encoded PEM")
		}
		text = string(dec)
	}
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, errors.New("no PEM block found")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("unsupported private key encoding")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not RSA")
	}
	return rk, nil
}
