package scores

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const (
	scoreRequestTimeout = 25 * time.Second
	scoreStatementLimit = 20 * time.Second
)

// snapshotRef identifies a stored snapshot that matched the current generation.
type snapshotRef struct {
	Generation int64
	Key        string
	State      scores.ScoringState
	Fresh      bool
	Period     periodBounds
}

func (s *Handler) Query(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	board, ok := readBoardParams(w, r)
	if !ok {
		return
	}
	decoded, ok := readScoreQuery(w, r)
	if !ok {
		return
	}
	var out scoreResponse
	ctx, cancel := context.WithTimeout(r.Context(), scoreRequestTimeout)
	defer cancel()
	err := s.ensureSnapshot(ctx, id, u.UserID, decoded, func(tx pgx.Tx, ref snapshotRef) error {
		out = scoreResponse{Period: ref.Period, State: ref.State, Fresh: ref.Fresh}
		return out.loadPage(ctx, tx, id, ref.Generation, u.UserID, u.GitHubID, ref.Key, board)
	})
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}

// ensureSnapshot is shared by JSON queries and exports so neither can score different inputs.
// It calculates and stores the snapshot when the current generation has none, then invokes load
// inside the same verification transaction before any concurrent trim can evict it.
func (s *Handler) ensureSnapshot(ctx context.Context, id, userID int64, decoded scoreQuery, load func(pgx.Tx, snapshotRef) error) error {
	run := &snapshotRun{}
	defer run.close(s.Runs)
	// Slots come before the snapshot transaction: waiting for one inside it would hold a pooled
	// connection for the whole scorer wait. A busy runner ends the first attempt, the wait happens
	// outside any transaction, and the second attempt uses the reservation.
	err := s.snapshotAttempt(ctx, id, userID, decoded, run)
	if errors.Is(err, errScorerSlotNeeded) {
		run.reserved, err = s.Scorer.Reserve(ctx, id, userID)
		if err == nil {
			err = s.snapshotAttempt(ctx, id, userID, decoded, run)
		}
	}
	return s.finishSnapshot(ctx, id, userID, err, run, load)
}

// errScorerSlotNeeded ends a snapshot attempt that must score but found every slot taken.
var errScorerSlotNeeded = errors.New("scorer slot needed")

// snapshotRun carries one request's state across its snapshot attempts.
type snapshotRun struct {
	ref      snapshotRef
	input    *scorer.Input
	reserved *scorer.Reservation
	// A charge is kept only when a scorer process ran: a failed run still cost the slot.
	charge *scoreCharge
	ran    bool
}

func (run *snapshotRun) close(runs *ScoreGuard) {
	if run.input != nil {
		_ = run.input.Close()
	}
	run.reserved.Release()
	if run.charge != nil && !run.ran {
		runs.refund(run.charge)
	}
}

func (s *Handler) snapshotAttempt(ctx context.Context, id, userID int64, decoded scoreQuery, run *snapshotRun) error {
	return scorer.ReadOnlyUser(ctx, s.Pool, userID, id, scoreStatementLimit, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.InputProvisional || state.Generation == 0 || state.ScoredGeneration != state.Generation || state.DataAsOf == nil {
			return errScoresPending
		}
		run.ref.Generation = state.Generation
		effective := decoded
		if _, explicit := decoded["rules"]; !explicit {
			rules, err := scores.ActiveRules(ctx, tx, id, userID)
			if err != nil {
				return err
			}
			if rules != nil {
				effective = make(scoreQuery, len(decoded)+1)
				maps.Copy(effective, decoded)
				effective["rules"] = rules
			}
		}
		anchored := effective.withAsOf(*state.DataAsOf)
		run.ref.Period, err = resolvePeriod(anchored)
		if err != nil {
			return err
		}
		query := anchored.encode()
		if isDefaultPresetQuery(decoded) {
			run.ref.Key = "default"
		} else {
			sum := sha256.Sum256(query)
			run.ref.Key = hex.EncodeToString(sum[:])
		}
		exists, err := scores.SnapshotExists(ctx, tx, id, run.ref.Generation, userID, run.ref.Key)
		if err != nil {
			return err
		}
		if !exists {
			if run.charge == nil {
				reservedCharge, retry, ok := s.Runs.allow(id, userID)
				if !ok {
					return &rateLimitedError{retry: retry}
				}
				run.charge = reservedCharge
			}
			if run.reserved == nil {
				if run.reserved = s.Scorer.TryReserve(id, userID); run.reserved == nil {
					return errScorerSlotNeeded
				}
			}
			login, err := tenancy.InstallationLogin(ctx, tx, id, userID)
			if err != nil {
				return err
			}
			run.input, err = s.Scorer.PrepareUserInput(ctx, tx, run.reserved, id, userID, login, query)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Handler) finishSnapshot(ctx context.Context, id, userID int64, err error, run *snapshotRun,
	load func(pgx.Tx, snapshotRef) error,
) error {
	ref, input := run.ref, run.input
	if errors.Is(err, errInvalidPeriod) {
		err = scorer.ErrInvalidQuery
	}
	if err != nil {
		return err
	}
	var data []byte
	if input != nil {
		run.ran = true
		data, err = s.Scorer.Calculate(ctx, input)
		if err != nil {
			return err
		}
	}
	// The input transaction must close before publication. CAS rejects any generation
	// that advanced while the subprocess was running, including on cached requests.
	err = store.WithInstallation(ctx, s.Pool, userID, id, func(tx pgx.Tx) error {
		if data != nil {
			if err := scores.StoreSnapshot(ctx, tx, id, ref.Generation, userID, ref.Key, data, false); err != nil {
				return err
			}
		}
		current, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if current.Generation != ref.Generation {
			return scores.ErrStaleGeneration
		}
		ref.State = current
		ref.Fresh = scoreFresh(current, s.Now())
		return load(tx, ref)
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		if ensureErr := s.ensureCurrent(ctx, id, userID); ensureErr != nil {
			return ensureErr
		}
	}
	return err
}

func isDefaultPresetQuery(decoded scoreQuery) bool {
	if _, hasRules := decoded["rules"]; hasRules {
		return false
	}
	if rawFilter, hasFilter := decoded["filter"]; hasFilter {
		f, ok := rawFilter.(map[string]any)
		if !ok || len(f) > 0 {
			return false
		}
	}
	period, ok := decoded["period"].(map[string]any)
	return ok && len(period) == 2 && period["kind"] == "preset" && period["preset"] == "last30_days"
}

func (s *Handler) ensureCurrent(ctx context.Context, id, userID int64) error {
	return store.WithInstallation(ctx, s.Pool, userID, id, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.InputProvisional || state.Generation == 0 || state.ScoredGeneration >= state.Generation {
			return nil
		}
		_, err = s.Jobs.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: state.Generation}, nil)
		return err
	})
}
