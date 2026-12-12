package scorer_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// The scorer reads [] as "no repositories" (scoring/README.md), so a team without accessible repositories is sent as [].
func TestTeamsSendEveryRepositoryAndAnEmptyListForNone(t *testing.T) {
	owner := testdb.New(t)
	worker := testdb.Worker(t, owner)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `INSERT INTO accounts(github_id,login,type) VALUES(100,'acme','Organization');
		INSERT INTO installations(github_id,account_id,repository_selection) VALUES(10,100,'all');
		INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at) VALUES
			(101,10,100,'api','acme/api',false,false,false,now()),
			(102,10,100,'web','acme/web',false,false,false,now());
		INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at,deleted_at) VALUES
			(103,10,100,'old','acme/old',false,false,false,now(),now());
		INSERT INTO scoring_state(installation_id,generation) VALUES(10,1);
		INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES
			(10,50,'backend','Backend','closed'),(10,51,'design','Design','closed'),(10,52,'legacy','Legacy','closed');
		INSERT INTO team_repositories(installation_id,team_id,repository_id) VALUES(10,50,102),(10,50,101),(10,52,103);`); err != nil {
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
	result, err := runner.Calculate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Teams []map[string]json.RawMessage `json:"teams"`
	}
	if err := json.Unmarshal(result, &sent); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, team := range sent.Teams {
		var slug string
		if err := json.Unmarshal(team["teamSlug"], &slug); err != nil {
			t.Fatal(err)
		}
		got[slug] = string(team["repositoryNames"])
	}
	want := map[string]string{"backend": `["acme/api","acme/web"]`, "design": `[]`, "legacy": `[]`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("team repositories = %v, want %v", got, want)
	}
}
