package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestRotateKeyDryRunPreservesCredentialsAndRealRunFinishes(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	oldKey := bytes.Repeat([]byte{1}, 32)
	newKey := bytes.Repeat([]byte{2}, 32)
	old, err := secure.NewKeyring(1, oldKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	userID, err := identity.UpsertUser(ctx, pool, &models.User{ID: 987, Login: "rotation-actor"})
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte(strconv.FormatInt(userID, 10))
	hash := secure.Hash("private-session-cookie")
	token := old.Seal([]byte("private-access-token"), aad)
	refresh := old.Seal([]byte("private-refresh-token"), aad)
	if err := identity.CreateSession(ctx, pool, identity.NewSession{
		IDHash: hash, UserID: userID, KeyVersion: 1, TokenSealed: token, RefreshSealed: refresh,
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", pool.Config().ConnString())
	t.Setenv("TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(newKey))
	t.Setenv("TOKEN_ENCRYPTION_KEY_VERSION", "2")
	t.Setenv("TOKEN_ENCRYPTION_KEY_PREVIOUS", "1:"+base64.StdEncoding.EncodeToString(oldKey))
	t.Setenv("SCORING_BIN", "/not-needed-for-rotation")
	t.Setenv("APP_ORIGIN", "")
	var output bytes.Buffer
	log := slog.New(slog.NewTextHandler(&output, nil))
	if err := runRotateKey(ctx, log, []string{"--dry-run", "--batch-size", "1"}); err != nil {
		t.Fatal(err)
	}
	var version int16
	var gotToken, gotRefresh []byte
	read := func() {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT key_version, github_token_sealed, github_refresh_sealed FROM sessions WHERE id_hash=$1`, hash).Scan(&version, &gotToken, &gotRefresh); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if version != 1 || !bytes.Equal(token, gotToken) || !bytes.Equal(refresh, gotRefresh) {
		t.Fatal("dry run modified credentials")
	}
	if !strings.Contains(output.String(), "remaining=1") {
		t.Fatal("dry run omitted remaining count")
	}
	locked, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = locked.Rollback(ctx) }()
	if _, err := locked.Exec(ctx, `SELECT id_hash FROM sessions WHERE id_hash=$1 FOR UPDATE`, hash); err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := runRotateKey(waitCtx, log, []string{"--batch-size", "1"}); err == nil {
		t.Fatal("rotation falsely completed while its remaining session was locked")
	}
	if strings.Contains(output.String(), "key rotation complete") {
		t.Fatal("locked rotation reported completion")
	}
	if err := locked.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := runRotateKey(ctx, log, []string{"--batch-size", "1"}); err != nil {
		t.Fatal(err)
	}
	read()
	activeOnly, err := secure.NewKeyring(2, newKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	if version != 2 {
		t.Fatal("rotation did not use active version")
	}
	if got, err := activeOnly.Open(version, gotToken, aad); err != nil || string(got) != "private-access-token" {
		t.Fatalf("access token lost: %v", err)
	}
	if got, err := activeOnly.Open(version, gotRefresh, aad); err != nil || string(got) != "private-refresh-token" {
		t.Fatalf("refresh token lost: %v", err)
	}
	if !strings.Contains(output.String(), "remaining=0") {
		t.Fatal("rotation omitted completion count")
	}
	for _, secret := range []string{"private-session-cookie", "private-access-token", "private-refresh-token", base64.StdEncoding.EncodeToString(oldKey), base64.StdEncoding.EncodeToString(newKey)} {
		if strings.Contains(output.String(), secret) {
			t.Fatal("rotation logged credential data")
		}
	}
}

func TestRotateKeyRejectsTenantLoginsBeforeReportingRemaining(t *testing.T) {
	owner := testdb.New(t)
	t.Setenv("TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)))
	t.Setenv("TOKEN_ENCRYPTION_KEY_VERSION", "2")
	t.Setenv("TOKEN_ENCRYPTION_KEY_PREVIOUS", "")
	for _, login := range []struct {
		name string
		url  string
	}{
		{"api", testdb.API(t, owner).Config().ConnString()},
		{"worker", testdb.Worker(t, owner).Config().ConnString()},
	} {
		t.Run(login.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", login.url)
			var output bytes.Buffer
			log := slog.New(slog.NewTextHandler(&output, nil))
			if err := runRotateKey(t.Context(), log, []string{"--dry-run"}); err == nil || !strings.Contains(err.Error(), "privileged database login") {
				t.Fatalf("tenant login accepted for credential rotation: %v", err)
			}
			if strings.Contains(output.String(), "remaining=") || strings.Contains(output.String(), "rotation complete") {
				t.Fatal("tenant-filtered rotation reported a misleading remaining count")
			}
		})
	}
}
