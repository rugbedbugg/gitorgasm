package administration

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
)

func TestFailureAttrsUseFixedCodesOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want map[string]any
	}{
		{"github", failed(&github.APIError{Operation: "invite", Status: 502, Kind: github.KindTransient, Message: "secret body"}),
			map[string]any{"failure": "github_unavailable", "github_operation": "invite", "github_status": 502}},
		{"postgres", failed(fmt.Errorf("finish: %w", &pgconn.PgError{Code: "40001", Message: "row data"})),
			map[string]any{"failure": "internal_error", "sqlstate": "40001"}},
		{"cancelled", failed(context.Canceled), map[string]any{"failure": "interrupted"}},
		{"nested", failed(failed(errors.New("private"))), map[string]any{"failure": "internal_error"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attrs := failureAttrs(tc.err)
			got := map[string]any{}
			for i := 0; i+1 < len(attrs); i += 2 {
				got[attrs[i].(string)] = attrs[i+1]
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Fatalf("attrs = %v, want %v", got, tc.want)
			}
			if !errors.Is(tc.err, errExecution) || tc.err.Error() != errExecution.Error() {
				t.Fatalf("failure %q does not read as errExecution", tc.err)
			}
		})
	}
}
