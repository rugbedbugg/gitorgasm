package administration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

func (f fixture) insertIntent(t *testing.T, in adminstore.NewOperation, enqueue bool) adminstore.Operation {
	t.Helper()
	ctx := t.Context()
	var op adminstore.Operation
	err := store.WithInstallation(ctx, f.pool, in.ActorUserID, in.InstallationID, func(tx pgx.Tx) error {
		var created bool
		var err error
		op, created, err = adminstore.InsertOperation(ctx, tx, in)
		if err != nil {
			return err
		}
		if !created {
			return errors.New("unexpected replay")
		}
		if !enqueue {
			return nil
		}
		client, err := queue.NewInsertClient(f.pool)
		if err != nil {
			return err
		}
		job, err := client.InsertTx(ctx, tx, queue.AdministerOrganization{OperationID: op.ID, InstallationID: in.InstallationID}, nil)
		if err != nil {
			return err
		}
		return adminstore.SetJobID(ctx, tx, op.ID, job.Job.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func (f fixture) prepare(t *testing.T, n int) adminstore.Operation {
	t.Helper()
	ctx := t.Context()
	in := f.input(n)
	in.Mode = "plan"
	op := f.insertIntent(t, in, true)
	if claimed, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil || !claimed {
		t.Fatalf("claim plan = %v (%v)", claimed, err)
	}
	for position := range op.Results {
		if err := adminstore.SetPrediction(ctx, f.pool, op.ID, position, "invited", "invitation_sent"); err != nil {
			t.Fatal(err)
		}
	}
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	op, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func (f fixture) confirm(t *testing.T, in adminstore.Confirmation) (adminstore.Operation, bool, error) {
	t.Helper()
	var op adminstore.Operation
	var created bool
	err := store.WithInstallation(t.Context(), f.pool, in.ActorUserID, in.InstallationID, func(tx pgx.Tx) error {
		var err error
		op, created, err = adminstore.ConfirmPlan(t.Context(), tx, in)
		return err
	})
	return op, created, err
}

func (f fixture) confirmation(plan string, n int) adminstore.Confirmation {
	hash := sha256.Sum256([]byte("current confirmer session"))
	return adminstore.Confirmation{
		ID: fmt.Sprintf("confirmation-%d", n), PlanID: plan, InstallationID: 10, AccountID: 100,
		ActorUserID: f.actor, SessionHash: hash[:],
		IdempotencyKey: fmt.Sprintf("10000000-0000-4000-8000-%012d", n),
	}
}

func (f fixture) auditCount(t *testing.T, id, action string) int {
	t.Helper()
	var count int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events
		WHERE target = $1 AND action = $2`, "administration_operation:"+id, action).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestPlanPredictionsReadyAndImmutableConfirmation(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	in := f.input(1)
	in.Mode, in.Kind = "plan", "team_create"
	in.Payload = json.RawMessage(`{"name":"Platform Engineering","description":"","privacy":"closed"}`)
	in.Targets = []adminstore.TargetInput{{Kind: "team", Ref: "Platform Engineering"}}
	op := f.insertIntent(t, in, true)
	if ok, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil || !ok {
		t.Fatalf("claim = %v (%v)", ok, err)
	}
	planning, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil || planning.Status != "planning" {
		t.Fatalf("planning = %+v (%v)", planning, err)
	}
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err == nil {
		t.Fatal("accepted incomplete predictions")
	}
	if err := adminstore.StartTarget(ctx, f.pool, op.ID, 0); err == nil {
		t.Fatal("plan crossed actual write boundary")
	}
	if err := adminstore.FinishTarget(ctx, f.pool, op.ID, 0, "succeeded", "team_created", nil, nil); err == nil {
		t.Fatal("plan stored an actual outcome")
	}
	if err := adminstore.SetPrediction(ctx, f.pool, op.ID, 0, "succeeded", "team_created"); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	ready, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil || ready.Status != "ready" || ready.CompletedAt == nil || ready.PlanExpiresAt == nil ||
		ready.PlanExpiresAt.Sub(*ready.CompletedAt) != time.Hour || ready.Results[0].Status != "queued" ||
		ready.Results[0].PredictedStatus == nil || *ready.Results[0].PredictedStatus != "succeeded" {
		t.Fatalf("ready = %+v (%v)", ready, err)
	}
	if err := adminstore.SetPrediction(ctx, f.pool, op.ID, 0, "failed", "team_conflict"); err == nil {
		t.Fatal("ready plan predictions mutated")
	}
	confirmation := f.confirmation(op.ID, 1)
	execution, created, err := f.confirm(t, confirmation)
	if err != nil || !created || execution.Mode != "execute" || execution.PlanOf == nil || *execution.PlanOf != op.ID ||
		execution.Results[0].TargetRef != "Platform Engineering" || execution.Results[0].Login != nil ||
		execution.Results[0].PredictedStatus != nil || !bytes.Equal(execution.Payload, ready.Payload) {
		t.Fatalf("execution = %+v created=%v (%v)", execution, created, err)
	}
	loaded, err := adminstore.LoadExecution(ctx, f.pool, execution.ID)
	if err != nil || !bytes.Equal(loaded.SessionHash, confirmation.SessionHash) || bytes.Equal(loaded.SessionHash, in.SessionHash) {
		t.Fatalf("current-session binding = %+v (%v)", loaded, err)
	}
	after, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil || !reflect.DeepEqual(ready, after) {
		t.Fatalf("confirmation mutated plan: before=%+v after=%+v (%v)", ready, after, err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_planned"); n != 1 {
		t.Fatalf("planned audits = %d", n)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 0 {
		t.Fatalf("predictions created %d actual target audits", n)
	}
	// A plan remains ready even when its completed job is retained or removed.
	f.exec(t, `DELETE FROM river_job WHERE args->>'operation_id' = $1`, op.ID)
	after, err = adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil || after.Status != "ready" {
		t.Fatalf("ready job retention = %+v (%v)", after, err)
	}
}

func TestConfirmPlanReplayPrecedesExpiryAndRejectsConflicts(t *testing.T) {
	f := newFixture(t)
	plan := f.prepare(t, 1)
	in := f.confirmation(plan.ID, 1)
	first, created, err := f.confirm(t, in)
	if err != nil || !created {
		t.Fatalf("first confirmation = %+v %v (%v)", first, created, err)
	}
	f.exec(t, `UPDATE administration_operations SET plan_expires_at = now() - interval '1 second' WHERE id = $1`, plan.ID)
	in.ID = "replay-must-not-be-created"
	replayed, created, err := f.confirm(t, in)
	if err != nil || created || replayed.ID != first.ID {
		t.Fatalf("expired replay = %+v %v (%v)", replayed, created, err)
	}
	fresh := f.confirmation(plan.ID, 2)
	if _, _, err := f.confirm(t, fresh); !errors.Is(err, adminstore.ErrPlanExpired) {
		t.Fatalf("expired fresh confirmation = %v", err)
	}
	other := f.prepare(t, 2)
	in.PlanID = other.ID
	if _, _, err := f.confirm(t, in); !errors.Is(err, adminstore.ErrIdempotencyConflict) {
		t.Fatalf("different plan same key = %v", err)
	}
	var executions int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM administration_operations WHERE plan_of IS NOT NULL`).Scan(&executions); err != nil || executions != 1 {
		t.Fatalf("executions = %d (%v)", executions, err)
	}
}

func TestConfirmPlanOriginalActorAccountGrantAndReadiness(t *testing.T) {
	f := newFixture(t)
	plan := f.prepare(t, 1)
	base := f.confirmation(plan.ID, 1)
	for _, tc := range []struct {
		name   string
		change func(*adminstore.Confirmation)
	}{
		{"actor", func(in *adminstore.Confirmation) { in.ActorUserID++ }},
		{"installation", func(in *adminstore.Confirmation) { in.InstallationID = 20 }},
		{"account", func(in *adminstore.Confirmation) { in.AccountID = 200 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.change(&in)
			if _, _, err := f.confirm(t, in); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("foreign confirmation = %v", err)
			}
		})
	}
	queued := f.input(2)
	queued.Mode = "plan"
	pending := f.insertIntent(t, queued, true)
	if _, _, err := f.confirm(t, f.confirmation(pending.ID, 2)); !errors.Is(err, adminstore.ErrPlanNotReady) {
		t.Fatalf("queued plan = %v", err)
	}
	f.exec(t, `DELETE FROM user_installations WHERE user_id = $1 AND installation_id = 10`, f.actor)
	if _, _, err := f.confirm(t, base); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked grant = %v", err)
	}
	f.exec(t, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 10)`, f.actor)
	f.exec(t, `UPDATE installations SET deleted_at = now() WHERE github_id = 10`)
	if _, _, err := f.confirm(t, base); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted installation = %v", err)
	}
}

func TestConfirmPlanConcurrentIdempotency(t *testing.T) {
	f := newFixture(t)
	plan := f.prepare(t, 1)
	type result struct {
		op      adminstore.Operation
		created bool
		err     error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for n := range 2 {
		go func() {
			<-start
			in := f.confirmation(plan.ID, 1)
			in.ID = fmt.Sprintf("concurrent-confirmation-%d", n)
			var r result
			r.err = store.WithInstallation(t.Context(), f.pool, in.ActorUserID, in.InstallationID, func(tx pgx.Tx) error {
				var err error
				r.op, r.created, err = adminstore.ConfirmPlan(t.Context(), tx, in)
				return err
			})
			results <- r
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.op.ID != b.op.ID || a.created == b.created {
		t.Fatalf("concurrent confirmation = %+v / %+v", a, b)
	}
}

func TestPlanningCountsTowardCapsButReadyDoesNot(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for n := range adminstore.MaxOutstandingPerActor {
		in := f.input(n)
		in.Mode = "plan"
		op := f.insertIntent(t, in, true)
		if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
			t.Fatal(err)
		}
	}
	err := store.WithInstallation(ctx, f.pool, f.actor, 10, func(tx pgx.Tx) error {
		_, _, err := adminstore.InsertOperation(ctx, tx, f.input(100))
		return err
	})
	if !errors.Is(err, adminstore.ErrOperationLimit) {
		t.Fatalf("planning cap = %v", err)
	}
	for position := range 3 {
		if err := adminstore.SetPrediction(ctx, f.pool, "receipt-000", position, "invited", "invitation_sent"); err != nil {
			t.Fatal(err)
		}
	}
	if err := adminstore.MarkPlanReady(ctx, f.pool, "receipt-000"); err != nil {
		t.Fatal(err)
	}
	f.insert(t, 100, true)
}

func TestPlanningInterruptionProjectsWithoutChangingPredictions(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	in := f.input(1)
	in.Mode = "plan"
	op := f.insertIntent(t, in, true)
	if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.SetPrediction(ctx, f.pool, op.ID, 0, "invited", "invitation_sent"); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE args->>'operation_id' = $1`, op.ID)
	view, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
	if err != nil || view.Status != "interrupted" || view.Results[0].Status != "not_attempted" || view.Results[0].PredictedStatus == nil {
		t.Fatalf("projected planning = %+v (%v)", view, err)
	}
	stored, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil || stored.Status != "planning" || stored.Results[0].Status != "queued" {
		t.Fatalf("projection changed storage = %+v (%v)", stored, err)
	}
	if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "interrupted"); err != nil {
		t.Fatal(err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 3 {
		t.Fatalf("interrupted plan target audits = %d", n)
	}
}

func TestTypedResourcesAndHistoricalNullableReferences(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for n, tc := range []struct{ kind, targetKind, ref, code string }{
		{"invitation_cancellation", "invitation", "9223372036854775807", "invitation_cancelled"},
		{"team_create", "team", "Platform Engineering", "team_created"},
		{"team_update", "team", "platform-engineering", "team_updated"},
		{"team_delete", "team", "platform-engineering", "team_deleted"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			in := f.input(n)
			in.Kind = tc.kind
			in.Targets = []adminstore.TargetInput{{Kind: tc.targetKind, Ref: tc.ref}}
			in.Payload = json.RawMessage(`{"name":"Platform Engineering","privacy":"closed"}`)
			op := f.insertIntent(t, in, false)
			if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
				t.Fatal(err)
			}
			if err := adminstore.StartTarget(ctx, f.pool, op.ID, 0); err != nil {
				t.Fatal(err)
			}
			var resultID *int64
			var resultSlug *string
			if tc.kind == "team_create" || tc.kind == "team_update" {
				id := int64(9876)
				resultID, resultSlug = &id, new("actual-github-slug")
			}
			if err := adminstore.FinishTarget(ctx, f.pool, op.ID, 0, "succeeded", tc.code, resultID, resultSlug); err != nil {
				t.Fatal(err)
			}
			if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "completed", ""); err != nil {
				t.Fatal(err)
			}
			got, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, op.ID)
			if err != nil || got.Results[0].TargetKind != tc.targetKind || got.Results[0].TargetRef != tc.ref || got.Results[0].Login != nil ||
				!reflect.DeepEqual(got.Results[0].ResultID, resultID) || !reflect.DeepEqual(got.Results[0].ResultSlug, resultSlug) {
				t.Fatalf("resource history = %+v (%v)", got, err)
			}
		})
	}
	legacy := f.insert(t, 100, false)
	f.exec(t, `UPDATE administration_targets SET target_ref = NULL WHERE operation_id = $1`, legacy.ID)
	got, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, legacy.ID)
	if err != nil || got.Mode != "execute" || got.Results[0].TargetKind != "login" || got.Results[0].TargetRef != "first" || got.Results[0].Login == nil || *got.Results[0].Login != "First" {
		t.Fatalf("historical nullable ref = %+v (%v)", got, err)
	}
	data, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(data), `"payload":{}`) || !strings.Contains(string(data), `"result_id":null`) {
		t.Fatalf("historical v2 receipt = %s (%v)", data, err)
	}
}

func TestPlanPreparationAuditFailureIsAtomic(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	in := f.input(1)
	in.Mode = "plan"
	op := f.insertIntent(t, in, true)
	if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	for position := range op.Results {
		if err := adminstore.SetPrediction(ctx, f.pool, op.ID, position, "invited", "invitation_sent"); err != nil {
			t.Fatal(err)
		}
	}
	f.exec(t, `ALTER TABLE audit_events ADD CONSTRAINT fixture_reject_prepared CHECK (action <> 'organization.administration_planned')`)
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err == nil {
		t.Fatal("prepared plan committed without audit")
	}
	stored, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil || stored.Status != "planning" || stored.CompletedAt != nil || stored.PlanExpiresAt != nil {
		t.Fatalf("failed preparation changed state = %+v (%v)", stored, err)
	}
	f.exec(t, `ALTER TABLE audit_events DROP CONSTRAINT fixture_reject_prepared`)
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	// Repeated preparation cannot extend the immutable expiry or duplicate audit.
	ready, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err == nil {
		t.Fatal("prepared an already-ready plan again")
	}
	again, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil || !reflect.DeepEqual(ready.Operation, again.Operation) {
		t.Fatalf("repeated preparation changed plan = %+v (%v)", again, err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_planned"); n != 1 {
		t.Fatalf("prepared audit count = %d", n)
	}
}

func TestExpansionWriterCanStillCreateHistoricalLoginReceipt(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	in := f.input(1)
	// This is the preceding release's actual column shape: no mode, payload,
	// target kind or target ref. Expansion compatibility must survive cutover.
	f.exec(t, `INSERT INTO administration_operations
		(id, installation_id, account_id, actor_user_id, session_hash, idempotency_key, fingerprint, kind, target_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'invite', 1)`,
		in.ID, in.InstallationID, in.AccountID, in.ActorUserID, in.SessionHash, in.IdempotencyKey, in.Fingerprint)
	f.exec(t, `INSERT INTO administration_targets (operation_id, position, login) VALUES ($1, 0, 'MixedCase')`, in.ID)
	got, err := adminstore.GetOperation(ctx, f.pool, f.actor, 10, in.ID)
	if err != nil || got.Mode != "execute" || len(got.Results) != 1 ||
		got.Results[0].TargetRef != "mixedcase" || got.Results[0].Login == nil || *got.Results[0].Login != "MixedCase" {
		t.Fatalf("preceding release receipt = %+v (%v)", got, err)
	}
}
