package scores

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores/scoresdb"
)

var (
	ErrPresetLimit    = errors.New("too many scoring presets")
	ErrPresetActive   = errors.New("cannot delete the active scoring preset")
	ErrPresetNotFound = errors.New("scoring preset not found")
)

// MaxScoringPresets bounds saved presets per installation, including Default.
const MaxScoringPresets = 50

var queries = scoresdb.New()

type ScoringPreset struct {
	Name     string          `json:"name"`
	Query    json.RawMessage `json:"query"`
	IsActive bool            `json:"is_active"`
}

func ListScoringPresets(ctx context.Context, q store.DBTX, installationID, userID int64) ([]ScoringPreset, error) {
	rows, err := queries.ListScoringPresets(ctx, q, scoresdb.ListScoringPresetsParams{UserID: userID, InstallationID: installationID})
	if err != nil {
		return nil, err
	}
	presets := make([]ScoringPreset, 0, len(rows))
	for _, row := range rows {
		presets = append(presets, ScoringPreset(row))
	}
	return presets, nil
}

// GetScoringPresetQuery returns the saved body, or nil for a missing or inaccessible preset.
func GetScoringPresetQuery(ctx context.Context, q store.DBTX, installationID, userID int64, name string) (json.RawMessage, error) {
	query, err := queries.GetScoringPresetQuery(ctx, q, scoresdb.GetScoringPresetQueryParams{UserID: userID, InstallationID: installationID, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return query, err
}

// ActiveRules reads only global scoring rules; saved period and filter are view options.
func ActiveRules(ctx context.Context, q store.DBTX, installationID, userID int64) (json.RawMessage, error) {
	rules, err := queries.ActiveRules(ctx, q, scoresdb.ActiveRulesParams{UserID: userID, InstallationID: installationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return rules, err
}

// WorkerActiveRules is the installation-bound worker equivalent of ActiveRules.
func WorkerActiveRules(ctx context.Context, q store.DBTX, installationID int64) (json.RawMessage, error) {
	rules, err := queries.WorkerActiveRules(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return rules, err
}

// lockPresets serializes rules changes with contribution and membership publication.
func lockPresets(ctx context.Context, tx pgx.Tx, installationID, userID int64) error {
	if err := store.LockScoringInput(ctx, tx, installationID); err != nil {
		return err
	}
	granted, err := queries.HasPresetAccess(ctx, tx, scoresdb.HasPresetAccessParams{InstallationID: installationID, UserID: userID})
	if err != nil {
		return err
	}
	if !granted {
		return store.ErrNotFound
	}
	return nil
}

// changedRulesGeneration never scores before the first contribution publication.
func changedRulesGeneration(ctx context.Context, tx pgx.Tx, installationID int64, before json.RawMessage) (int64, error) {
	generation, err := queries.BumpChangedRulesGeneration(ctx, tx, scoresdb.BumpChangedRulesGenerationParams{InstallationID: installationID, Before: before})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return generation, err
}

// UpsertScoringPreset returns the saved preset and any generation requiring a transactional scoring job.
func UpsertScoringPreset(ctx context.Context, tx pgx.Tx, installationID, userID int64, name string, query json.RawMessage) (ScoringPreset, int64, error) {
	var preset ScoringPreset
	if err := lockPresets(ctx, tx, installationID, userID); err != nil {
		return preset, 0, err
	}
	before, err := ActiveRules(ctx, tx, installationID, userID)
	if err != nil {
		return preset, 0, err
	}
	saved, err := queries.UpsertScoringPreset(ctx, tx, scoresdb.UpsertScoringPresetParams{
		InstallationID: installationID, Name: name, Query: query, MaxPresets: MaxScoringPresets, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		// A grant revoked after lockPresets also yields no row; that is a missing organization, not a full one.
		granted, accessErr := queries.HasPresetAccess(ctx, tx, scoresdb.HasPresetAccessParams{InstallationID: installationID, UserID: userID})
		if accessErr != nil {
			return preset, 0, accessErr
		}
		if !granted {
			return preset, 0, store.ErrNotFound
		}
		return preset, 0, ErrPresetLimit
	}
	if err != nil {
		return preset, 0, err
	}
	preset = ScoringPreset(saved)
	generation, err := changedRulesGeneration(ctx, tx, installationID, before)
	return preset, generation, err
}

func DeleteScoringPreset(ctx context.Context, tx pgx.Tx, installationID, userID int64, name string) error {
	if err := lockPresets(ctx, tx, installationID, userID); err != nil {
		return err
	}
	active, err := queries.GetScoringPresetActive(ctx, tx, scoresdb.GetScoringPresetActiveParams{InstallationID: installationID, Name: name, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPresetNotFound
	}
	if err != nil {
		return err
	}
	if active {
		return ErrPresetActive
	}
	return queries.DeleteScoringPreset(ctx, tx, scoresdb.DeleteScoringPresetParams{InstallationID: installationID, Name: name, UserID: userID})
}

func ActivateScoringPreset(ctx context.Context, tx pgx.Tx, installationID, userID int64, name string) (ScoringPreset, int64, error) {
	var preset ScoringPreset
	if err := lockPresets(ctx, tx, installationID, userID); err != nil {
		return preset, 0, err
	}
	found, err := queries.GetScoringPreset(ctx, tx, scoresdb.GetScoringPresetParams{InstallationID: installationID, Name: name, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return preset, 0, ErrPresetNotFound
	}
	if err != nil {
		return preset, 0, err
	}
	preset = ScoringPreset(found)
	if preset.IsActive {
		return preset, 0, nil
	}
	before, err := ActiveRules(ctx, tx, installationID, userID)
	if err != nil {
		return preset, 0, err
	}
	if err := queries.DeactivateScoringPresets(ctx, tx, scoresdb.DeactivateScoringPresetsParams{InstallationID: installationID, UserID: userID}); err != nil {
		return preset, 0, err
	}
	if err := queries.ActivateScoringPreset(ctx, tx, scoresdb.ActivateScoringPresetParams{InstallationID: installationID, Name: name, UserID: userID}); err != nil {
		return preset, 0, err
	}
	preset.IsActive = true
	generation, err := changedRulesGeneration(ctx, tx, installationID, before)
	return preset, generation, err
}
