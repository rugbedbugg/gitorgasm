package administration

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
)

var errInvalidTransition = errors.New("invalid administration state transition")

// Execution is worker-only metadata. Authorization bindings must never be serialized
// into public receipts, job arguments, audit metadata, or logs.
type Execution struct {
	Operation
	InstallationID int64  `json:"-"`
	AccountID      int64  `json:"-"`
	ActorUserID    int64  `json:"-"`
	SessionHash    []byte `json:"-"`
	Organization   string `json:"-"`
}

// LoadExecution intentionally does not require a current grant: the worker must be
// able to finalize stopped work after access or a session has been revoked. It does
// not authorize GitHub actions; the same live Authorizer used by HTTP gates those.
func LoadExecution(ctx context.Context, q store.DBTX, id string) (Execution, error) {
	binding, err := queries.LoadExecutionBinding(ctx, q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Execution{}, store.ErrNotFound
	}
	if err != nil {
		return Execution{}, err
	}
	execution := Execution{
		InstallationID: binding.InstallationID, AccountID: binding.AccountID, ActorUserID: binding.ActorUserID,
		SessionHash: binding.SessionHash, Organization: binding.Login,
	}
	execution.Operation, err = readOperation(ctx, q, id, binding.ActorUserID, binding.InstallationID)
	return execution, err
}

// ClaimOperation never reclaims running work. The worker holds its installation advisory
// lock and interrupts an unexpected running receipt rather than replaying writes.
func ClaimOperation(ctx context.Context, q store.DBTX, id string) (bool, error) {
	n, err := queries.ClaimOperation(ctx, q, id)
	return n == 1, err
}

// StartTarget persists the write boundary before the caller sends any GitHub mutation.
func StartTarget(ctx context.Context, q store.DBTX, id string, position int) error {
	n, err := queries.StartTarget(ctx, q, administrationdb.StartTargetParams{ID: id, Position: position32(position)})
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidTransition
	}
	return nil
}

// FinishTarget also accepts queued targets, because prechecks can determine a safe
// unchanged/failed outcome without attempting a write. A terminal result is immutable.
func FinishTarget(ctx context.Context, q store.DBTX, id string, position int, status, code string, resultID *int64, resultSlug *string) error {
	if !validOutcome(status, code) {
		return errInvalidTransition
	}
	n, err := queries.FinishTarget(ctx, q, administrationdb.FinishTargetParams{
		ID: id, Position: position32(position), Status: status, Code: code, ResultID: resultID, ResultSlug: resultSlug,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidTransition
	}
	return nil
}

// FinalizeOperation updates the receipt and unfinished targets in one statement,
// serialized with target transitions by the operation row lock. Completed target
// outcomes are retained even when the worker loses permission or is interrupted.
func FinalizeOperation(ctx context.Context, q store.DBTX, id, status, remainingCode string) error {
	if status != "completed" && status != "interrupted" {
		return errInvalidTransition
	}
	if remainingCode == "" {
		remainingCode = "interrupted"
	}
	if OutcomeMessage(remainingCode) == "" {
		return errInvalidTransition
	}
	n, err := queries.FinalizeOperation(ctx, q, administrationdb.FinalizeOperationParams{
		ID: id, Status: status, RemainingCode: remainingCode,
	})
	if err != nil {
		return err
	}
	if n == 1 {
		return nil
	}
	existing, err := queries.GetOperationStatus(ctx, q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	if existing == status {
		return nil
	}
	return errInvalidTransition
}

// CancellationRequested is checked before each target and after a lost StartTarget race.
func CancellationRequested(ctx context.Context, q store.DBTX, id string) (bool, error) {
	requested, err := queries.IsCancellationRequested(ctx, q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, store.ErrNotFound
	}
	return requested, err
}

// SetPrediction records only advisory prechecks, never an actual write or target audit.
func SetPrediction(ctx context.Context, q store.DBTX, id string, position int, status, code string) error {
	if !validOutcome(status, code) {
		return errInvalidTransition
	}
	n, err := queries.SetPrediction(ctx, q, administrationdb.SetPredictionParams{
		ID: id, Position: position32(position), Status: status, Code: code,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidTransition
	}
	return nil
}

// MarkPlanReady freezes the plan after every target has a prediction. Ready plans
// are terminal for their River job and do not reserve an outstanding operation slot.
func MarkPlanReady(ctx context.Context, q store.DBTX, id string) error {
	n, err := queries.MarkPlanReady(ctx, q, id)
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidTransition
	}
	return nil
}

func validOutcome(status, code string) bool {
	return terminalTargetStatus(status) && OutcomeMessage(code) != "" &&
		(status != "unknown" || code == "outcome_unknown" || code == "membership_changed")
}

func terminalTargetStatus(status string) bool {
	switch status {
	case "succeeded", "invited", "unchanged", "failed", "unknown", "not_attempted":
		return true
	default:
		return false
	}
}

// position32 narrows a target position; operations carry at most a few hundred targets.
func position32(position int) int32 {
	return int32(position) //nolint:gosec // Target positions are bounded by the request size limit.
}
