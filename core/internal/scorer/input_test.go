package scorer_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestReadOnlyRetainsOneGenerationAcrossDirectoryAndEventReads(t *testing.T) {
	pool := testdb.New(t)
	worker := testdb.Worker(t, pool)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO accounts(github_id,login,type) VALUES(100,'acme','Organization');
		INSERT INTO installations(github_id,account_id,repository_selection) VALUES(10,100,'all');
		INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at) VALUES(101,10,100,'api','acme/api',false,false,false,now());
		INSERT INTO scoring_state(installation_id,generation) VALUES(10,1);
		INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,50,'engineering','Old name','closed');
		INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot) VALUES(10,101,'event',1,'alice','commit',now(),false);`); err != nil {
		t.Fatal(err)
	}
	read := make(chan struct{})
	changed := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- scorer.ReadOnlyWorker(ctx, worker, 10, 5*time.Second, func(tx pgx.Tx) error {
			state, err := scores.WorkerScoringState(ctx, tx, 10)
			if err != nil {
				return err
			}
			if state.Generation != 1 {
				t.Errorf("initial generation=%d", state.Generation)
			}
			close(read)
			<-changed
			teams, err := people.WorkerScoringTeams(ctx, tx, 10)
			if err != nil {
				return err
			}
			if !teams.Next() {
				err := teams.Err()
				teams.Close()
				if err != nil {
					return err
				}
				return errors.New("team definition disappeared")
			}
			var slug, name string
			var repos []string
			err = teams.Scan(&slug, &name, &repos)
			teams.Close()
			if err != nil {
				return err
			}
			if name != "Old name" {
				t.Errorf("directory mixed generations: %q", name)
			}
			events, err := contributions.WorkerContributionRows(ctx, tx, 10)
			if err != nil {
				return err
			}
			if !events.Next() {
				err := events.Err()
				events.Close()
				if err != nil {
					return err
				}
				return errors.New("contribution disappeared")
			}
			var id int64
			var login, kind, repo string
			var at time.Time
			var metadata []byte
			err = events.Scan(&id, &login, &kind, &repo, &at, &metadata)
			events.Close()
			if err != nil {
				return err
			}
			if id != 1 || login != "alice" {
				t.Errorf("events mixed generations: id=%d login=%s", id, login)
			}
			return nil
		})
	}()
	<-read
	_, err := pool.Exec(ctx, `BEGIN;UPDATE scoring_state SET generation=2 WHERE installation_id=10;UPDATE teams SET name='New name' WHERE installation_id=10;UPDATE contribution_events SET user_id=2,user_login='bob' WHERE installation_id=10;COMMIT;`)
	close(changed)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestReadOnlyRejectsMissingUserAndNonworkerLogins(t *testing.T) {
	owner := testdb.New(t)
	api := testdb.API(t, owner)
	ctx := t.Context()
	called := false
	fn := func(pgx.Tx) error {
		called = true
		return nil
	}
	if err := scorer.ReadOnlyUser(ctx, api, 0, 10, time.Second, fn); err == nil {
		t.Fatal("zero user ID established an API scoring context")
	}
	for _, pool := range []*pgxpool.Pool{api, owner} {
		if err := scorer.ReadOnlyWorker(ctx, pool, 10, time.Second, fn); err == nil {
			t.Fatal("nonworker login established a worker scoring context")
		}
	}
	if called {
		t.Fatal("rejected scoring context reached the input callback")
	}
}

func TestPreparedInputSurvivesTransactionAndRetainsItsGeneration(t *testing.T) {
	owner := testdb.New(t)
	worker := testdb.Worker(t, owner)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `INSERT INTO accounts(github_id,login,type) VALUES(100,'acme','Organization');
		INSERT INTO installations(github_id,account_id,repository_selection) VALUES(10,100,'all');
		INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at) VALUES(101,10,100,'api','acme/api',false,false,false,now());
		INSERT INTO scoring_state(installation_id,generation) VALUES(10,1);
		INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot) VALUES(10,101,'event',1,'alice','commit',now(),false);`); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "score")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	runner := scorer.New(bin, 1, time.Second)
	var input *scorer.Input
	err := scorer.ReadOnlyWorker(ctx, worker, 10, time.Second, func(tx pgx.Tx) error {
		var err error
		input, err = runner.PrepareWorkerInput(ctx, tx, 10, "acme", json.RawMessage(`{}`))
		return err
	})
	if input != nil {
		defer func() {
			if err := input.Close(); err != nil {
				t.Error(err)
			}
		}()
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE scoring_state SET generation = 2 WHERE installation_id = 10;
		UPDATE contribution_events SET user_login = 'bob' WHERE installation_id = 10`); err != nil {
		t.Fatal(err)
	}
	result, err := runner.Calculate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result), `"userLogin":"alice"`) || strings.Contains(string(result), `"userLogin":"bob"`) {
		t.Fatalf("prepared input mixed generations: %s", result)
	}
	err = store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
		return scores.StoreWorkerSnapshot(ctx, tx, 10, 1, "default", result, true)
	})
	if !errors.Is(err, scores.ErrStaleGeneration) {
		t.Fatalf("publication of old input = %v, want stale generation", err)
	}
}
