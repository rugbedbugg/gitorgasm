package administration

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/administration/administrationdb"
)

// GetOperation reads one actor-scoped receipt with the interrupted projection.
// One statement covers the summary and targets, so progress cannot produce a completed
// summary paired with an older, unfinished result snapshot.
func GetOperation(ctx context.Context, q store.DBTX, actorUserID, installationID int64, id string) (Operation, error) {
	// sqlc cannot express: river_job is not in the migrations schema.
	rows, err := q.Query(ctx, `SELECT `+summaryColumns+`, o.payload,
		t.target_kind, COALESCE(t.target_ref, lower(t.login)), t.login,
		CASE WHEN stopped.interrupted AND t.status = 'running' THEN 'unknown'
			WHEN stopped.interrupted AND t.status = 'queued' THEN 'not_attempted' ELSE t.status END,
		CASE WHEN stopped.interrupted AND t.status = 'running' THEN 'outcome_unknown'
			WHEN stopped.interrupted AND t.status = 'queued' THEN 'interrupted' ELSE t.code END,
		t.predicted_status, t.predicted_code, t.result_id, t.result_slug
		FROM administration_operations o`+publicScope+interruptedView+`
		JOIN administration_targets t ON t.operation_id = o.id
		WHERE o.actor_user_id = $1 AND o.installation_id = $2 AND o.id = $3 ORDER BY t.position`,
		actorUserID, installationID, id)
	if err != nil {
		return Operation{}, err
	}
	defer rows.Close()
	op := Operation{Results: make([]TargetResult, 0, 50)}
	for rows.Next() {
		var target TargetResult
		if err := rows.Scan(&op.ID, &op.Kind, &op.Status, &op.TeamSlug, &op.Role,
			&op.TargetCount, &op.CreatedAt, &op.CompletedAt, &op.Mode, &op.PlanOf,
			&op.PlanExpiresAt, &op.CancelRequestedAt, &op.Payload,
			&target.TargetKind, &target.TargetRef, &target.Login, &target.Status, &target.Code,
			&target.PredictedStatus, &target.PredictedCode, &target.ResultID, &target.ResultSlug); err != nil {
			return Operation{}, err
		}
		op.Results = append(op.Results, withMessage(target))
	}
	if err := rows.Err(); err != nil {
		return Operation{}, err
	}
	if len(op.Results) == 0 {
		return Operation{}, store.ErrNotFound
	}
	return op, nil
}

// readOperation reads the durable receipt without the interrupted projection, in one
// statement for the same snapshot reason as GetOperation.
func readOperation(ctx context.Context, q store.DBTX, id string, actorUserID, installationID int64) (Operation, error) {
	rows, err := queries.ReadRawOperation(ctx, q, administrationdb.ReadRawOperationParams{
		ID: id, ActorUserID: actorUserID, InstallationID: installationID,
	})
	if err != nil {
		return Operation{}, err
	}
	if len(rows) == 0 {
		return Operation{}, store.ErrNotFound
	}
	first := rows[0]
	op := Operation{
		ID: first.ID, Kind: first.Kind, Mode: first.Mode, PlanOf: first.PlanOf,
		PlanExpiresAt: first.PlanExpiresAt, CancelRequestedAt: first.CancelRequestedAt,
		Status: first.Status, TeamSlug: first.TeamSlug, Role: first.Role,
		TargetCount: int(first.TargetCount), CreatedAt: first.CreatedAt, CompletedAt: first.CompletedAt,
		Payload: first.Payload,
		Results: make([]TargetResult, 0, len(rows)),
	}
	for _, row := range rows {
		op.Results = append(op.Results, withMessage(TargetResult{
			TargetKind: row.TargetKind, TargetRef: row.TargetRef, Login: row.Login,
			Status: row.TargetStatus, Code: row.TargetCode,
			PredictedStatus: row.PredictedStatus, PredictedCode: row.PredictedCode,
			ResultID: row.ResultID, ResultSlug: row.ResultSlug,
		}))
	}
	return op, nil
}

func withMessage(target TargetResult) TargetResult {
	if target.Code != nil {
		message := TargetMessage(target.Status, *target.Code)
		target.Message = &message
	}
	return target
}

// ListOperations returns one page of the actor's summaries, newest first, with the total count.
func ListOperations(ctx context.Context, q store.DBTX, actorUserID, installationID int64, offset, limit int) ([]OperationSummary, int64, error) {
	// sqlc cannot express: river_job is not in the migrations schema.
	operations, total, err := store.QueryPage(ctx, q, `SELECT `+summaryColumns+`, count(*) OVER ()
		FROM administration_operations o`+publicScope+interruptedView+`
		WHERE o.actor_user_id = $1 AND o.installation_id = $2
		ORDER BY o.created_at DESC, o.id DESC OFFSET $3 LIMIT $4`, offset, limit,
		func(row pgx.CollectableRow) (OperationSummary, int64, error) {
			var op OperationSummary
			var total int64
			err := row.Scan(&op.ID, &op.Kind, &op.Status, &op.TeamSlug, &op.Role,
				&op.TargetCount, &op.CreatedAt, &op.CompletedAt, &op.Mode, &op.PlanOf,
				&op.PlanExpiresAt, &op.CancelRequestedAt, &total)
			return op, total, err
		}, actorUserID, installationID)
	if err != nil {
		return nil, 0, err
	}
	if operations == nil {
		operations = []OperationSummary{}
	}
	return operations, total, nil
}
