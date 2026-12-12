package config

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
)

func TestGitHubBaseURLsMustUseHTTPSInProduction(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	env := map[string]string{
		"GITHUB_APP_ID": "1", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "secret", "GITHUB_PRIVATE_KEY": pemKey,
		"GITHUB_WEBHOOK_SECRET": "hook", "GITHUB_OAUTH_CALLBACK_URL": "https://app.example.test/cb", "GITHUB_APP_SLUG": "app",
	}
	for _, tc := range []struct {
		name, api  string
		production bool
		want       string
	}{
		{"production https", "https://api.github.com", true, ""},
		{"production http", "http://ghe.example.test/api/v3", true, "GITHUB_API_BASE_URL must use https when GITORGASM_ENV=production"},
		{"development http", "http://127.0.0.1:9999", false, ""},
		{"relative", "/api", false, "GITHUB_API_BASE_URL must be an absolute http or https URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			get := func(k, def string) string {
				if k == "GITHUB_API_BASE_URL" {
					return tc.api
				}
				if v, ok := env[k]; ok {
					return v
				}
				return def
			}
			_, errs := loadGitHub(get, tc.production)
			var got []string
			for _, err := range errs {
				got = append(got, err.Error())
			}
			if strings.Join(got, "; ") != tc.want {
				t.Fatalf("errors = %q, want %q", got, tc.want)
			}
		})
	}
}
