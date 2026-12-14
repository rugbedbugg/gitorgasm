package administration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
)

// InsertOperation participates in the caller's enqueue transaction. The unique index
// serializes concurrent same-key submissions; the second statement sees the committed
// winner at PostgreSQL's normal READ COMMITTED isolation level.
// The returned receipt is durable state, without the interrupted projection: a newly
// created operation does not have its transactional River job attached yet.
func InsertOperation(ctx context.Context, tx pgx.Tx, in NewOperation) (Operation, bool, error) {
	key := strings.ToLower(in.IdempotencyKey)
	if in.Mode != "plan" && in.Mode != "execute" {
		return Operation{}, false, errInvalidTransition
	}
	if len(in.Payload) == 0 {
		in.Payload = json.RawMessage(`{}`)
	}
	for _, target := range in.Targets {
		if target.Ref == "" {
			return Operation{}, false, errInvalidTransition
		}
	}
	// Serialize submissions per actor and per installation so the cap check below cannot race.
	// Fixed order (actor, then installation) rules out lock cycles between submitters.
	// sqlc cannot express: pg_advisory_xact_lock calls.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:administration:submit:actor:' || $1::bigint::text, 0)),
		pg_advisory_xact_lock(hashtextextended('gitorgasm:administration:submit:installation:' || $2::bigint::text, 0))`,
		in.ActorUserID, in.InstallationID); err != nil {
		return Operation{}, false, err
	}
	id, err := queries.InsertOperation(ctx, tx, administrationdb.InsertOperationParams{
		ID: in.ID, SessionHash: in.SessionHash, IdempotencyKey: key, Fingerprint: in.Fingerprint,
		Kind: in.Kind, TeamSlug: in.TeamSlug, Role: in.Role, TargetCount: position32(len(in.Targets)),
		Mode: in.Mode, PlanOf: in.PlanOf, Payload: in.Payload,
		ActorUserID: in.ActorUserID, InstallationID: in.InstallationID, AccountID: in.AccountID,
	})
	created := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		existing, err := queries.LockOperationByIdempotencyKey(ctx, tx, administrationdb.LockOperationByIdempotencyKeyParams{
			ActorUserID: in.ActorUserID, InstallationID: in.InstallationID, IdempotencyKey: key, AccountID: in.AccountID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return Operation{}, false, store.ErrNotFound
		}
		if err != nil {
			return Operation{}, false, err
		}
		if !bytes.Equal(existing.Fingerprint, in.Fingerprint) {
			return Operation{}, false, ErrIdempotencyConflict
		}
		id = existing.ID
	} else if err != nil {
		return Operation{}, false, err
	}
	if created {
		if err := checkOutstanding(ctx, tx, in.ActorUserID, in.InstallationID, id); err != nil {
			return Operation{}, false, err
		}
		for position, target := range in.Targets {
			if err := queries.InsertTarget(ctx, tx, administrationdb.InsertTargetParams{
				OperationID: id, Position: int32(position), TargetKind: target.Kind, TargetRef: &target.Ref, Login: target.Login,
			}); err != nil {
				return Operation{}, false, err
			}
		}
	}
	op, err := readOperation(ctx, tx, id, in.ActorUserID, in.InstallationID)
	return op, created, err
}

// checkOutstanding uses a boolean-only definer guard: receipt RLS deliberately
// hides other actors, but their live jobs must still consume installation slots.
// InsertOperation already holds the actor/installation submission locks.
func checkOutstanding(ctx context.Context, q store.DBTX, actorUserID, installationID int64, self string) error {
	allowed, err := queries.HasCapacity(ctx, q, administrationdb.HasCapacityParams{
		ActorUserID: actorUserID, InstallationID: installationID, Self: self,
	})
	if err != nil {
		return err
	}
	if !allowed {
		return ErrOperationLimit
	}
	return nil
}

// SetJobID is called after InsertTx and before the submission transaction commits.
func SetJobID(ctx context.Context, q store.DBTX, id string, jobID int64) error {
	n, err := queries.SetJobID(ctx, q, administrationdb.SetJobIDParams{ID: id, JobID: jobID})
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidTransition
	}
	return nil
}

// HasIdempotencyKey avoids upstream resource revalidation for an existing receipt.
// InsertOperation still owns atomic fingerprint comparison and enqueue uniqueness.
func HasIdempotencyKey(ctx context.Context, q store.DBTX, actorUserID, installationID int64, key string) (bool, error) {
	return queries.HasIdempotencyKey(ctx, q, administrationdb.HasIdempotencyKeyParams{
		ActorUserID: actorUserID, InstallationID: installationID, IdempotencyKey: strings.ToLower(key),
	})
}

// GetOperation reads one actor-scoped receipt with the interrupted projection.
// One statement covers the summary and targets, so progress cannot produce a completed
// summary paired with an older, unfinished result snapshot.
