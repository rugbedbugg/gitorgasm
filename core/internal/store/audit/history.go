package audit

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit/auditdb"
)

// Entry is the public, tenant-scoped audit representation.
type Entry struct {
	ID            int64           `json:"id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	ActorUserID   *int64          `json:"actor_user_id"`
	ActorLogin    *string         `json:"actor_login"`
	ActorGitHubID *int64          `json:"actor_github_id"`
	Action        string          `json:"action"`
	Target        *string         `json:"target"`
	Metadata      json.RawMessage `json:"metadata"`
	RequestID     *string         `json:"request_id"`
}

// List returns one page of entries ordered by occurrence time (newest first when descending)
// for a currently granted installation, with the total matching count.
func List(ctx context.Context, q store.DBTX, actorUserID, installationID int64, action string, descending bool, offset, limit int) ([]Entry, int64, error) {
	_, err := queries.HasAuditAccess(ctx, q, auditdb.HasAuditAccessParams{ActorUserID: actorUserID, InstallationID: installationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, store.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return nil, 0, store.ErrInvalidPage
	}
	params := auditdb.ListAuditEntriesParams{
		ActorUserID: actorUserID, InstallationID: &installationID, Action: action, Descending: descending,
		PageOffset: int64(offset), PageLimit: int64(limit),
	}
	rows, err := queries.ListAuditEntries(ctx, q, params)
	if err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 && offset > 0 {
		// A page past the end re-reads the first row so the total stays exact.
		params.PageOffset, params.PageLimit = 0, 1
		if rows, err = queries.ListAuditEntries(ctx, q, params); err != nil {
			return nil, 0, err
		}
		if len(rows) == 0 {
			return []Entry{}, 0, nil
		}
		return []Entry{}, rows[0].Total, nil
	}
	entries := make([]Entry, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.Total
		entries = append(entries, Entry{ID: r.ID, OccurredAt: r.OccurredAt, ActorUserID: r.ActorUserID,
			ActorLogin: r.ActorLogin, ActorGitHubID: r.ActorGithubID, Action: r.Action,
			Target: r.Target, Metadata: r.Metadata, RequestID: r.RequestID})
	}
	return entries, total, nil
}
