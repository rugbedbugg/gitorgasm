package administration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
)

var (
	ErrPlanNotReady = errors.New("administration plan is not ready")
	ErrPlanExpired  = errors.New("administration plan has expired")
)

// Confirmation binds a new execution to the original actor's current session.
// The ready plan remains immutable and its predictions never authorize a write.
type Confirmation struct {
	ID, PlanID                             string
	InstallationID, AccountID, ActorUserID int64
	SessionHash                            []byte
	IdempotencyKey                         string
}

// ConfirmPlan copies canonical intent rather than accepting another request body.
// Replay is resolved before readiness/expiry so an accepted confirmation never
// becomes an error merely because its immutable source plan subsequently expires.
func ConfirmPlan(ctx context.Context, tx pgx.Tx, in Confirmation) (Operation, bool, error) {
	// Match InsertOperation's lock order before locking a plan row.
	// sqlc cannot express: pg_advisory_xact_lock calls.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:administration:submit:actor:' || $1::bigint::text, 0)),
		pg_advisory_xact_lock(hashtextextended('gitorgasm:administration:submit:installation:' || $2::bigint::text, 0))`,
		in.ActorUserID, in.InstallationID); err != nil {
		return Operation{}, false, err
	}
	locked, err := queries.LockPlanForConfirmation(ctx, tx, administrationdb.LockPlanForConfirmationParams{
		ID: in.PlanID, ActorUserID: in.ActorUserID, InstallationID: in.InstallationID, AccountID: in.AccountID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, false, store.ErrNotFound
	}
	if err != nil {
		return Operation{}, false, err
	}
	mode, status, expired := locked.Mode, locked.Status, locked.Expired
	if mode != "plan" {
		return Operation{}, false, ErrPlanNotReady
	}
	plan, err := readOperation(ctx, tx, in.PlanID, in.ActorUserID, in.InstallationID)
	if err != nil {
		return Operation{}, false, err
	}
	targets := make([]TargetInput, len(plan.Results))
	for position, target := range plan.Results {
		targets[position] = TargetInput{Kind: target.TargetKind, Ref: target.TargetRef, Login: target.Login}
	}
	// Field order and database-canonical JSON make this stable across sessions,
	// clocks and result changes. Include the plan ID, not its predictions/expiry.
	intent := struct {
		PlanID         string
		Mode           string
		Kind           string
		TeamSlug, Role *string
		Payload        json.RawMessage
		Targets        []TargetInput
	}{in.PlanID, "execute", plan.Kind, plan.TeamSlug, plan.Role, plan.Payload, targets}
	canonical, err := json.Marshal(intent)
	if err != nil {
		return Operation{}, false, err
	}
	fingerprint := sha256.Sum256(canonical)
	existing, err := queries.LockConfirmationByIdempotencyKey(ctx, tx, administrationdb.LockConfirmationByIdempotencyKeyParams{
		ActorUserID: in.ActorUserID, InstallationID: in.InstallationID, AccountID: in.AccountID,
		IdempotencyKey: strings.ToLower(in.IdempotencyKey),
	})
	if err == nil {
		if !bytes.Equal(existing.Fingerprint, fingerprint[:]) {
			return Operation{}, false, ErrIdempotencyConflict
		}
		op, err := readOperation(ctx, tx, existing.ID, in.ActorUserID, in.InstallationID)
		return op, false, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, false, err
	}
	if status != "ready" || plan.CancelRequestedAt != nil {
		return Operation{}, false, ErrPlanNotReady
	}
	if expired {
		return Operation{}, false, ErrPlanExpired
	}
	next := NewOperation{
		ID: in.ID, InstallationID: in.InstallationID, AccountID: in.AccountID,
		ActorUserID: in.ActorUserID, SessionHash: in.SessionHash,
		IdempotencyKey: in.IdempotencyKey, Fingerprint: fingerprint[:],
		Kind: plan.Kind, Mode: "execute", PlanOf: &in.PlanID, Payload: plan.Payload, Targets: targets,
	}
	if plan.TeamSlug != nil {
		next.TeamSlug = *plan.TeamSlug
	}
	if plan.Role != nil {
		next.Role = *plan.Role
	}
	return InsertOperation(ctx, tx, next)
}

// CancelOperation serializes with StartTarget. A cancellation that wins the row
// lock prevents the next write; a write already marked running remains unknown-safe.
func CancelOperation(ctx context.Context, tx pgx.Tx, userID, installationID int64, id, requestID string) (Operation, error) {
	status, err := queries.LockOperationForCancel(ctx, tx, administrationdb.LockOperationForCancelParams{
		ID: id, ActorUserID: userID, InstallationID: installationID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, store.ErrNotFound
	}
	if err != nil {
		return Operation{}, err
	}
	if status == "completed" || status == "interrupted" {
		return readOperation(ctx, tx, id, userID, installationID)
	}
	if err := queries.RequestCancellation(ctx, tx, administrationdb.RequestCancellationParams{ID: id, RequestID: requestID}); err != nil {
		return Operation{}, err
	}
	if status == "queued" || status == "ready" {
		if err := FinalizeOperation(ctx, tx, id, "interrupted", "cancelled"); err != nil {
			return Operation{}, err
		}
	}
	return readOperation(ctx, tx, id, userID, installationID)
}
