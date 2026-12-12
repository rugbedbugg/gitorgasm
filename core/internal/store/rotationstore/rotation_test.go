package rotationstore

import (
	"bytes"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type rotationFixture struct {
	pool         *pgxpool.Pool
	old, current *secure.Keyring
	userID       int64
}

func newRotationFixture(t *testing.T) rotationFixture {
	t.Helper()
	pool := testdb.New(t)
	old, err := secure.NewKeyring(1, bytes.Repeat([]byte{1}, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := secure.NewKeyring(2, bytes.Repeat([]byte{2}, 32), map[int16][]byte{1: bytes.Repeat([]byte{1}, 32)})
	if err != nil {
		t.Fatal(err)
	}
	id, err := identity.UpsertUser(t.Context(), pool, &models.User{ID: 123, Login: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	return rotationFixture{pool: pool, old: old, current: current, userID: id}
}

func (f rotationFixture) seed(t *testing.T, hashByte byte, refresh bool) []byte {
	t.Helper()
	aad := []byte(strconv.FormatInt(f.userID, 10))
	hash := bytes.Repeat([]byte{hashByte}, 32)
	var refreshSealed []byte
	if refresh {
		refreshSealed = f.old.Seal([]byte("refresh-secret"), aad)
	}
	if err := identity.CreateSession(t.Context(), f.pool, identity.NewSession{
		IDHash: hash, UserID: f.userID, KeyVersion: f.old.Version(),
		TokenSealed: f.old.Seal([]byte("access-secret"), aad), RefreshSealed: refreshSealed,
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestRotateBatchUsesHashOrderAndResealsBothCredentials(t *testing.T) {
	f := newRotationFixture(t)
	ctx := t.Context()
	second := f.seed(t, 2, false)
	first := f.seed(t, 1, true)
	for _, hash := range [][]byte{first, second} {
		if n, err := RotateBatch(ctx, f.pool, f.current, 1); err != nil || n != 1 {
			t.Fatalf("rotation = %d, %v", n, err)
		}
		var version int16
		var token, refresh []byte
		if err := f.pool.QueryRow(ctx, `SELECT key_version, github_token_sealed, github_refresh_sealed FROM sessions WHERE id_hash=$1`, hash).Scan(&version, &token, &refresh); err != nil {
			t.Fatal(err)
		}
		aad := []byte(strconv.FormatInt(f.userID, 10))
		activeOnly, err := secure.NewKeyring(2, bytes.Repeat([]byte{2}, 32), nil)
		if err != nil {
			t.Fatal(err)
		}
		if version != 2 {
			t.Fatal("batch did not follow id_hash order")
		}
		if got, err := activeOnly.Open(version, token, aad); err != nil || string(got) != "access-secret" {
			t.Fatalf("access token lost: %q %v", got, err)
		}
		if bytes.Equal(hash, first) {
			if got, err := activeOnly.Open(version, refresh, aad); err != nil || string(got) != "refresh-secret" {
				t.Fatalf("refresh token lost: %q %v", got, err)
			}
		} else if refresh != nil {
			t.Fatal("created nonexistent refresh credential")
		}
	}
	if n, err := Count(ctx, f.pool, 2); err != nil || n != 0 {
		t.Fatalf("remaining = %d, %v", n, err)
	}
	if n, err := RotateBatch(ctx, f.pool, f.current, 1); err != nil || n != 0 {
		t.Fatalf("completed rotation = %d, %v", n, err)
	}
}

func TestRotateBatchRollsBackUnknownKeyAndBadRefresh(t *testing.T) {
	for _, name := range []string{"unknown key", "invalid refresh"} {
		t.Run(name, func(t *testing.T) {
			f := newRotationFixture(t)
			ctx := t.Context()
			first := f.seed(t, 1, true)
			second := f.seed(t, 2, true)
			if name == "unknown key" {
				if _, err := f.pool.Exec(ctx, `UPDATE sessions SET key_version=9 WHERE id_hash=$1`, second); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := f.pool.Exec(ctx, `UPDATE sessions SET github_refresh_sealed=$2 WHERE id_hash=$1`, second, []byte{1}); err != nil {
					t.Fatal(err)
				}
			}
			var beforeToken, beforeRefresh []byte
			if err := f.pool.QueryRow(ctx, `SELECT github_token_sealed, github_refresh_sealed FROM sessions WHERE id_hash=$1`, first).Scan(&beforeToken, &beforeRefresh); err != nil {
				t.Fatal(err)
			}
			if n, err := RotateBatch(ctx, f.pool, f.current, 2); err == nil || n != 0 {
				t.Fatalf("bad batch = %d, %v", n, err)
			}
			var version int16
			var token, refresh []byte
			if err := f.pool.QueryRow(ctx, `SELECT key_version, github_token_sealed, github_refresh_sealed FROM sessions WHERE id_hash=$1`, first).Scan(&version, &token, &refresh); err != nil {
				t.Fatal(err)
			}
			if version != 1 || !bytes.Equal(token, beforeToken) || !bytes.Equal(refresh, beforeRefresh) {
				t.Fatal("failed batch partially modified credentials")
			}
			if n, err := Count(ctx, f.pool, 2); err != nil || n != 2 {
				t.Fatalf("failed batch destroyed sessions: %d %v", n, err)
			}
		})
	}
}

func TestLockedSessionsRemainPendingUntilAvailable(t *testing.T) {
	f := newRotationFixture(t)
	ctx := t.Context()
	first := f.seed(t, 1, true)
	f.seed(t, 2, true)
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id_hash FROM sessions WHERE id_hash=$1 FOR UPDATE`, first); err != nil {
		t.Fatal(err)
	}
	if n, err := RotateBatch(ctx, f.pool, f.current, 2); err != nil || n != 1 {
		t.Fatalf("unlocked batch = %d %v", n, err)
	}
	if n, err := RotateBatch(ctx, f.pool, f.current, 2); err != nil || n != 0 {
		t.Fatalf("locked batch = %d %v", n, err)
	}
	if n, err := Count(ctx, f.pool, 2); err != nil || n != 1 {
		t.Fatalf("locked session incorrectly completed: %d %v", n, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := RotateBatch(ctx, f.pool, f.current, 2); err != nil || n != 1 {
		t.Fatalf("unlocked session not rotated: %d %v", n, err)
	}
}
