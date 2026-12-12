package administration_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

func (f fixture) cancel(t *testing.T, actor, installation int64, id string) (adminstore.Operation, error) {
	t.Helper()
	var op adminstore.Operation
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		var err error
		op, err = adminstore.CancelOperation(t.Context(), tx, actor, installation, id, "fixture-request")
		return err
	})
	return op, err
}

func TestCancellationQueuedReadyAndTerminalReplay(t *testing.T) {
	for _, state := range []string{"queued_execute", "queued_plan", "ready_plan"} {
		t.Run(state, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			in := f.input(1)
			if state != "queued_execute" {
				in.Mode = "plan"
			}
			var op adminstore.Operation
			if state == "ready_plan" {
				op = f.prepare(t, 1)
			} else {
				op = f.insertIntent(t, in, true)
			}
			for _, scope := range [][2]int64{{f.actor + 1, 10}, {f.actor, 20}} {
				if _, err := f.cancel(t, scope[0], scope[1], op.ID); !errors.Is(err, store.ErrNotFound) {
					t.Fatalf("foreign cancellation = %v", err)
				}
			}
			cancelled, err := f.cancel(t, f.actor, 10, op.ID)
			if err != nil || cancelled.Status != "interrupted" || cancelled.CancelRequestedAt == nil || cancelled.CompletedAt == nil {
				t.Fatalf("cancelled = %+v (%v)", cancelled, err)
			}
			for _, target := range cancelled.Results {
				if target.Status != "not_attempted" || target.Code == nil || *target.Code != "cancelled" {
					t.Fatalf("cancelled target = %+v", target)
				}
			}
			replayed, err := f.cancel(t, f.actor, 10, op.ID)
			if err != nil || replayed.CancelRequestedAt == nil || !replayed.CancelRequestedAt.Equal(*cancelled.CancelRequestedAt) {
				t.Fatalf("replayed cancel = %+v (%v)", replayed, err)
			}
			if claimed, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil || claimed {
				t.Fatalf("cancelled work claimed = %v (%v)", claimed, err)
			}
			if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "cancelled"); err != nil {
				t.Fatal(err)
			}
			for action, want := range map[string]int{
				"organization.administration_cancelled": 1,
				"organization.administration_completed": 1,
				"organization.administration_item":      3,
			} {
				if n := f.auditCount(t, op.ID, action); n != want {
					t.Fatalf("%s audits = %d, want %d", action, n, want)
				}
			}
		})
	}
}

func TestCancellationBetweenTargetsPreservesSuccessAndUnknownBoundary(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	op := f.insert(t, 1, true)
	if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.FinishTarget(ctx, f.pool, op.ID, 0, "unchanged", "already_member", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.StartTarget(ctx, f.pool, op.ID, 1); err != nil {
		t.Fatal(err)
	}
	cancelled, err := f.cancel(t, f.actor, 10, op.ID)
	if err != nil || cancelled.Status != "running" || cancelled.Results[1].Status != "running" {
		t.Fatalf("in-flight cancellation = %+v (%v)", cancelled, err)
	}
	if requested, err := adminstore.CancellationRequested(ctx, f.pool, op.ID); err != nil || !requested {
		t.Fatalf("cancel request = %v (%v)", requested, err)
	}
	if err := adminstore.StartTarget(ctx, f.pool, op.ID, 2); err == nil {
		t.Fatal("late target crossed cancellation boundary")
	}
	if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "cancelled"); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "cancelled"); err != nil {
		t.Fatal(err)
	}
	stored, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil || stored.Results[0].Status != "unchanged" || stored.Results[1].Status != "unknown" ||
		stored.Results[1].Code == nil || *stored.Results[1].Code != "outcome_unknown" || stored.Results[2].Status != "not_attempted" {
		t.Fatalf("unknown-safe cancellation = %+v (%v)", stored, err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 3 {
		t.Fatalf("first terminal audits = %d", n)
	}
	if claimed, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil || claimed {
		t.Fatalf("interrupted work replayed = %v (%v)", claimed, err)
	}
}

func TestCancellationRowLockPreventsConcurrentStart(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	op := f.insert(t, 1, true)
	if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Error(err)
		}
	}()
	if _, err := adminstore.CancelOperation(ctx, tx, f.actor, 10, op.ID, "fixture-request"); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		close(started)
		result <- adminstore.StartTarget(ctx, f.pool, op.ID, 0)
	}()
	<-started
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("StartTarget ignored a cancellation holding the operation row lock")
	}
}

func TestPlanningCancellationAndRollback(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	in := f.input(1)
	in.Mode = "plan"
	op := f.insertIntent(t, in, true)
	if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("fixture rollback")
	err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := adminstore.CancelOperation(ctx, tx, f.actor, 10, op.ID, "request"); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if requested, err := adminstore.CancellationRequested(ctx, f.pool, op.ID); err != nil || requested {
		t.Fatalf("rolled-back cancel persisted = %v (%v)", requested, err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_cancelled"); n != 0 {
		t.Fatalf("rolled-back cancel audits = %d", n)
	}
	if _, err := f.cancel(t, f.actor, 10, op.ID); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.SetPrediction(ctx, f.pool, op.ID, 0, "invited", "invitation_sent"); err == nil {
		t.Fatal("predicted after cancellation")
	}
	if err := adminstore.MarkPlanReady(ctx, f.pool, op.ID); err == nil {
		t.Fatal("prepared cancelled plan")
	}
	if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "cancelled"); err != nil {
		t.Fatal(err)
	}
}

func TestFirstTerminalAuditsExactlyOnceAndMetadataPrivacy(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	op := f.insert(t, 1, false)
	if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
		t.Fatal(err)
	}
	for position := range op.Results {
		if err := adminstore.FinishTarget(ctx, f.pool, op.ID, position, "unchanged", "already_member", nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := adminstore.FinishTarget(ctx, f.pool, op.ID, position, "failed", "github_forbidden", nil, nil); err == nil {
			t.Fatal("overwrote terminal outcome")
		}
	}
	for range 2 {
		if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "completed", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.cancel(t, f.actor, 10, op.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 3 {
		t.Fatalf("target audits = %d", n)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_completed"); n != 1 {
		t.Fatalf("completion audits = %d", n)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_cancelled"); n != 0 {
		t.Fatalf("terminal cancel audits = %d", n)
	}
	rows, err := f.pool.Query(ctx, `SELECT actor_user_id, installation_id, metadata::text FROM audit_events WHERE target = $1`, "administration_operation:"+op.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var actor, installation int64
		var metadata string
		if err := rows.Scan(&actor, &installation, &metadata); err != nil {
			t.Fatal(err)
		}
		if actor != f.actor || installation != 10 || strings.Contains(metadata, "First") || strings.Contains(metadata, "session") || strings.Contains(metadata, "payload") {
			t.Fatalf("unsafe audit binding/metadata: actor=%d installation=%d metadata=%s", actor, installation, metadata)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestAuditFailureAtomicallyRollsBackTargetAndFinalization(t *testing.T) {
	for _, action := range []string{"organization.administration_item", "organization.administration_completed"} {
		t.Run(action, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			op := f.insert(t, 1, false)
			if _, err := adminstore.ClaimOperation(ctx, f.pool, op.ID); err != nil {
				t.Fatal(err)
			}
			if err := adminstore.StartTarget(ctx, f.pool, op.ID, 0); err != nil {
				t.Fatal(err)
			}
			// A real database rejection proves the entire statement is atomic even
			// when helpers receive a pool rather than an explicit transaction.
			f.exec(t, fmt.Sprintf(`ALTER TABLE audit_events ADD CONSTRAINT fixture_reject_audit CHECK (action <> '%s')`, action))
			if action == "organization.administration_item" {
				if err := adminstore.FinishTarget(ctx, f.pool, op.ID, 0, "invited", "invitation_sent", nil, nil); err == nil {
					t.Fatal("target committed without audit")
				}
			}
			if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "interrupted"); err == nil {
				t.Fatal("finalization committed without complete audit set")
			}
			stored, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
			if err != nil || stored.Status != "running" || stored.Results[0].Status != "running" || stored.Results[1].Status != "queued" || stored.CompletedAt != nil {
				t.Fatalf("failed audit changed state = %+v (%v)", stored, err)
			}
			if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 0 {
				t.Fatalf("partial target audit set = %d", n)
			}
			f.exec(t, `ALTER TABLE audit_events DROP CONSTRAINT fixture_reject_audit`)
			if err := adminstore.FinalizeOperation(ctx, f.pool, op.ID, "interrupted", "interrupted"); err != nil {
				t.Fatal(err)
			}
			if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 3 {
				t.Fatalf("first committed target audit set = %d", n)
			}
		})
	}
}

func TestCancellationAuditFailureRollsBackRequestAndTargets(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	op := f.insert(t, 1, true)
	f.exec(t, `ALTER TABLE audit_events ADD CONSTRAINT fixture_reject_cancel CHECK (action <> 'organization.administration_cancelled')`)
	if _, err := f.cancel(t, f.actor, 10, op.ID); err == nil {
		t.Fatal("cancellation committed without audit")
	}
	stored, err := adminstore.LoadExecution(ctx, f.pool, op.ID)
	if err != nil || stored.Status != "queued" || stored.CancelRequestedAt != nil ||
		stored.CompletedAt != nil || stored.Results[0].Status != "queued" {
		t.Fatalf("failed cancel changed state = %+v (%v)", stored, err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_item"); n != 0 {
		t.Fatalf("failed cancel target audits = %d", n)
	}
	f.exec(t, `ALTER TABLE audit_events DROP CONSTRAINT fixture_reject_cancel`)
	if _, err := f.cancel(t, f.actor, 10, op.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.auditCount(t, op.ID, "organization.administration_cancelled"); n != 1 {
		t.Fatalf("cancel audits = %d", n)
	}
}
