package scorer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// signal is one scorer input event. Both the database path and the in-memory path encode it.
type signal struct {
	UserID         int64           `json:"userId"`
	UserLogin      string          `json:"userLogin"`
	Type           string          `json:"type"`
	Repo           string          `json:"repo"`
	EventTimestamp time.Time       `json:"eventTimestamp"`
	Metadata       json.RawMessage `json:"metadata"`
}

// PrepareSignalsInput builds scorer input from events held in memory, for public reports that are never
// stored as contribution rows. It carries no teams or memberships. repoNames maps a repository ID to the
// full name the scorer groups by; events of unknown repositories are rejected.
func (r *Runner) PrepareSignalsInput(ctx context.Context, organization string, query json.RawMessage, events []models.Contribution, repoNames map[int64]string) (*Input, error) {
	release, err := r.acquire(ctx, 0, 0)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", "gitorgasm-score-*")
	if err != nil {
		release()
		return nil, err
	}
	input := &Input{file: file, release: release}
	buffered := bufio.NewWriterSize(file, 64<<10)
	if err := writeSignals(buffered, organization, query, events, repoNames); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	if err := buffered.Flush(); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	return input, nil
}

func writeSignals(w io.Writer, organization string, query json.RawMessage, events []models.Contribution, repoNames map[int64]string) error {
	sw, err := beginSignals(w, organization, query)
	if err != nil {
		return err
	}
	for _, e := range events {
		repo, ok := repoNames[e.RepositoryID]
		if !ok {
			return fmt.Errorf("scoring input: event for unknown repository %d", e.RepositoryID)
		}
		// Mirrors the SQL stream: metadata || jsonb_build_object('isBot', is_bot).
		e.Metadata.IsBot = e.IsBot
		metadata, err := json.Marshal(e.Metadata)
		if err != nil {
			return err
		}
		if err := sw.write(signal{UserID: e.UserID, UserLogin: e.Login, Type: e.Kind, Repo: repo, EventTimestamp: e.OccurredAt, Metadata: metadata}); err != nil {
			return err
		}
	}
	return sw.endWithoutPeople()
}

// signalWriter owns the scorer input envelope, so the database and in-memory paths cannot drift apart.
type signalWriter struct {
	w       io.Writer
	enc     *json.Encoder
	written bool
}

// beginSignals writes the organization and query and opens the signal list.
func beginSignals(w io.Writer, organization string, query json.RawMessage) (*signalWriter, error) {
	name, err := json.Marshal(organization)
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(w, `{"organization":%s,"query":%s,"signals":[`, name, query); err != nil {
		return nil, err
	}
	return &signalWriter{w: w, enc: json.NewEncoder(w)}, nil
}

func (s *signalWriter) write(sig signal) error {
	if s.written {
		if _, err := io.WriteString(s.w, ","); err != nil {
			return err
		}
	}
	s.written = true
	return s.enc.Encode(sig)
}

// openTeams closes the signal list and opens the team list.
func (s *signalWriter) openTeams() error {
	_, err := io.WriteString(s.w, `],"teams":[`)
	return err
}

// endWithoutPeople closes the signal list with no teams or memberships.
func (s *signalWriter) endWithoutPeople() error {
	_, err := io.WriteString(s.w, `],"teams":[],"memberships":[]}`)
	return err
}
