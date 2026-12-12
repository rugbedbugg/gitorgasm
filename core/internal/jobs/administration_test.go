package jobs_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func assertAdminResults(t *testing.T, a *adminFixture, id, status, results string) {
	t.Helper()
	gotStatus, gotResults := a.results(t, id)
	if gotStatus != status || gotResults != results {
		t.Fatalf("operation = %s %s; want %s %s", gotStatus, gotResults, status, results)
	}
	_, bad := a.gh.recorded()
	if len(bad) != 0 {
		t.Fatalf("privileged requests used wrong credentials: %v", bad)
	}
}

func TestAdministrationInvitesOnlyNewUsersAndNeverReplays(t *testing.T) {
	f := newOrgGitHub()
	for i, login := range []string{"new-user", "member", "pending"} {
		f.user(login, int64(i+20), "User")
	}
	f.user("company", 80, "Organization")
	f.members["member"] = orgMember{ID: 21, State: "active", Role: "member"}
	f.members["pending"] = orgMember{ID: 22, State: "pending", Role: "member"}
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"new-user"},{"kind":"login","login":"member"},{"kind":"login","login":"pending"},{"kind":"login","login":"company"},{"kind":"login","login":"missing"}]}`)
	f.onWrite = func(string) {
		var status string
		if err := a.pool.QueryRow(t.Context(), `SELECT status FROM administration_targets WHERE operation_id=$1 AND position=0`, id).Scan(&status); err != nil || status != "running" {
			t.Errorf("write was not durably marked running: %s, %v", status, err)
		}
	}
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "new-user=invited:invitation_sent member=unchanged:already_member pending=unchanged:already_invited company=failed:not_a_user missing=failed:user_not_found")
	a.run(t.Context(), t, id)
	writes, _ := f.recorded()
	if len(writes) != 1 || !strings.Contains(writes[0], `POST /orgs/acme/invitations {"invitee_id":20,"role":"direct_member"}`) {
		t.Fatalf("invitation writes = %v", writes)
	}
}

func TestAdministrationTeamPreservesMaintainersAndSeparatesPending(t *testing.T) {
	f := newOrgGitHub()
	for i, login := range []string{"maintainer", "pending", "active", "outsider"} {
		f.user(login, int64(i+20), "User")
	}
	f.team["maintainer"] = orgMember{State: "active", Role: "maintainer"}
	f.team["pending"] = orgMember{State: "pending", Role: "member"}
	f.members["active"] = orgMember{ID: 22, State: "active", Role: "member"}
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"team_membership","team_slug":"core","mode":"execute","targets":[{"kind":"login","login":"maintainer"},{"kind":"login","login":"pending"},{"kind":"login","login":"active"},{"kind":"login","login":"outsider"}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "maintainer=unchanged:already_team_member pending=unchanged:already_team_member active=succeeded:team_member_added outsider=invited:team_invitation_sent")
	writes, _ := f.recorded()
	var maintainerRole string
	f.set(func(f *orgGitHub) { maintainerRole = f.team["maintainer"].Role })
	if len(writes) != 2 || strings.Contains(strings.Join(writes, " "), "/maintainer") || maintainerRole != "maintainer" {
		t.Fatalf("team writes demoted/replayed existing membership: %v", writes)
	}
}

func TestAdministrationRolesRequireActiveMemberAndStableSelfIdentity(t *testing.T) {
	f := newOrgGitHub()
	f.user("renamed-alice", actorGitHubID, "User")
	f.user("owner", 20, "User")
	f.user("member", 21, "User")
	f.user("pending", 22, "User")
	f.user("outsider", 23, "User")
	f.members["renamed-alice"] = orgMember{ID: actorGitHubID, State: "active", Role: "admin"}
	f.members["owner"] = orgMember{ID: 20, State: "active", Role: "admin"}
	f.members["member"] = orgMember{ID: 21, State: "active", Role: "member"}
	f.members["pending"] = orgMember{ID: 22, State: "pending", Role: "member"}
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"organization_role","role":"member","mode":"execute","targets":[{"kind":"login","login":"renamed-alice"},{"kind":"login","login":"owner"},{"kind":"login","login":"member"},{"kind":"login","login":"pending"},{"kind":"login","login":"outsider"}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "renamed-alice=failed:self_demotion_forbidden owner=succeeded:role_changed member=unchanged:role_unchanged pending=failed:active_member_required outsider=failed:active_member_required")
	writes, _ := f.recorded()
	if len(writes) != 1 || !strings.Contains(writes[0], "PUT /orgs/acme/memberships/owner") {
		t.Fatalf("role change invited/demoted another account: %v", writes)
	}
	promote := a.submit(t, `{"kind":"organization_role","role":"admin","mode":"execute","targets":[{"kind":"login","login":"member"}]}`)
	a.run(t.Context(), t, promote)
	assertAdminResults(t, a, promote, "completed", "member=succeeded:role_changed")
}

func TestAdministrationStopsWithoutReplayingAmbiguousWrites(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		status                          int
		wantStatus, wantCode, remaining string
		interrupted                     bool
	}{
		{"disconnect", dropWrite, "unknown", "outcome_unknown", "github_unavailable", true},
		{"upstream outage", 503, "unknown", "outcome_unknown", "github_unavailable", true},
		{"rate limit", 429, "failed", "github_rate_limited", "github_rate_limited", true},
		{"revoked token", 401, "failed", "github_reauthentication_required", "github_reauthentication_required", true},
		{"lost permission", 403, "failed", "github_forbidden", "github_forbidden", true},
		{"invalid target", 422, "failed", "github_invalid", "", false},
		{"missing target", 404, "failed", "user_not_found", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("first", 20, "User")
			f.user("second", 21, "User")
			f.writeStatus["first"] = tc.status
			a := newAdminFixture(t, f)
			id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
			a.run(t.Context(), t, id)
			status, rest := "completed", "second=invited:invitation_sent"
			wantWrites := 2
			if tc.interrupted {
				status, rest, wantWrites = "interrupted", "second=not_attempted:"+tc.remaining, 1
			}
			assertAdminResults(t, a, id, status, "first="+tc.wantStatus+":"+tc.wantCode+" "+rest)
			a.run(t.Context(), t, id)
			writes, _ := f.recorded()
			if len(writes) != wantWrites {
				t.Fatalf("write count = %d, want %d (including duplicate delivery)", len(writes), wantWrites)
			}
			var messages string
			rows, err := a.pool.Query(t.Context(), `SELECT coalesce(code,'') FROM administration_targets WHERE operation_id=$1`, id)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var code string
				if err := rows.Scan(&code); err != nil {
					t.Fatal(err)
				}
				messages += adminstore.OutcomeMessage(code)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(messages, "private-detail") || strings.Contains(messages, actorToken) {
				t.Fatalf("private upstream data in outcomes: %s", messages)
			}
		})
	}
}

func TestAdministrationReauthorizesEachTarget(t *testing.T) {
	for _, reason := range []string{"owner", "token", "session", "grant", "deleted", "suspended"} {
		t.Run(reason, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("first", 20, "User")
			f.user("second", 21, "User")
			a := newAdminFixture(t, f)
			code := "not_owner"
			f.onWrite = func(string) {
				switch reason {
				case "owner":
					f.ownerRole = "member"
				case "token":
					f.ownerRole = "revoked"
				case "session":
					_, err := a.pool.Exec(t.Context(), `DELETE FROM sessions WHERE id_hash=$1`, secure.Hash(actorSession))
					if err != nil {
						t.Error(err)
					}
				case "grant":
					_, err := a.pool.Exec(t.Context(), `DELETE FROM user_installations WHERE user_id=$1`, a.userID)
					if err != nil {
						t.Error(err)
					}
				case "deleted":
					if _, err := a.pool.Exec(t.Context(), `UPDATE installations SET deleted_at = now() WHERE github_id = $1`, instID); err != nil {
						t.Error(err)
					}
				case "suspended":
					if _, err := a.pool.Exec(t.Context(), `UPDATE installations SET suspended_at = now() WHERE github_id = $1`, instID); err != nil {
						t.Error(err)
					}
				}
			}
			if reason == "token" {
				code = "github_reauthentication_required"
			}
			if reason == "session" {
				code = "session_expired"
			}
			if reason == "grant" || reason == "deleted" {
				code = "organization_not_found"
			}
			if reason == "suspended" {
				code = "installation_suspended"
			}
			id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
			a.run(t.Context(), t, id)
			assertAdminResults(t, a, id, "interrupted", "first=invited:invitation_sent second=not_attempted:"+code)
			writes, _ := f.recorded()
			if len(writes) != 1 {
				t.Fatalf("wrote after actor authorization loss: %v", writes)
			}
		})
	}
}

func TestAdministrationCancellationFinalizesAttemptAndRemainder(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.user("second", 21, "User")
	f.writeStatus["first"] = blockWrite
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- a.worker.Work(ctx, &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: id, InstallationID: instID}})
	}()
	select {
	case <-f.writing:
	case <-time.After(10 * time.Second):
		t.Fatal("worker never attempted write")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil && (strings.Contains(err.Error(), actorToken) || strings.Contains(err.Error(), "private-detail")) {
			t.Fatalf("unsafe error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not finish cancellation")
	}
	assertAdminResults(t, a, id, "interrupted", "first=unknown:outcome_unknown second=not_attempted:interrupted")
	a.run(t.Context(), t, id)
	writes, _ := f.recorded()
	if len(writes) != 1 {
		t.Fatalf("cancelled write replayed: %v", writes)
	}
}

func TestAdministrationPreviouslyClaimedOperationCannotReplay(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.user("second", 21, "User")
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
	claimed, err := adminstore.ClaimOperation(t.Context(), a.pool, id)
	if err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	if err := adminstore.StartTarget(t.Context(), a.pool, id, 0); err != nil {
		t.Fatal(err)
	}
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "interrupted", "first=unknown:outcome_unknown second=not_attempted:interrupted")
	writes, _ := f.recorded()
	if len(writes) != 0 {
		t.Fatalf("interrupted operation replayed: %v", writes)
	}
}

func TestAdministrationGlobalLockSerializesDistinctBatches(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	a := newAdminFixture(t, f)
	first := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"}]}`)
	second := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"}]}`)
	entered, release := make(chan struct{}), make(chan struct{})
	f.onWrite = func(string) { close(entered); <-release }
	done := make(chan error, 1)
	go func() {
		done <- a.worker.Work(t.Context(), &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: first, InstallationID: instID}})
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("first worker never wrote")
	}
	// A separately constructed worker represents another process/replica sharing PostgreSQL.
	replica := *a.worker
	err := replica.Work(t.Context(), &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: second, InstallationID: instID}})
	if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok {
		close(release)
		t.Fatalf("contending batch = %v; want snooze", err)
	}
	status, results := a.results(t, second)
	if status != "queued" || results != "first=queued:" {
		t.Errorf("contender claimed before lock: %s %s", status, results)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.set(func(f *orgGitHub) { f.onWrite = nil })
	a.run(t.Context(), t, second)
	assertAdminResults(t, a, first, "completed", "first=invited:invitation_sent")
	assertAdminResults(t, a, second, "completed", "first=invited:invitation_sent")
}

func TestAdministrationPacesWritesBeforeFreshAuthorization(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.user("second", 21, "User")
	a := newAdminFixture(t, f)
	a.worker.WriteInterval = 100 * time.Millisecond
	var first time.Time
	f.onWrite = func(login string) {
		if login == "first" {
			first = time.Now()
			return
		}
		if delta := time.Since(first); delta < a.worker.WriteInterval {
			t.Errorf("writes only %s apart; need %s", delta, a.worker.WriteInterval)
		}
	}
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "first=invited:invitation_sent second=invited:invitation_sent")
	f.set(func(f *orgGitHub) {
		if len(f.ownerChecks) < 2 || f.ownerChecks[len(f.ownerChecks)-1].Sub(first) < a.worker.WriteInterval {
			t.Errorf("final owner check preceded pacing delay: %v, first write %v", f.ownerChecks, first)
		}
	})
}

func TestAdministrationRevalidatesTeamBeforeEachWrite(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.user("second", 21, "User")
	f.onWrite = func(string) { f.teamMissing = true }
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"team_membership","team_slug":"core","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "interrupted", "first=invited:team_invitation_sent second=failed:team_not_found")
	writes, _ := f.recorded()
	if len(writes) != 1 {
		t.Fatalf("wrote to removed team: %v", writes)
	}
}

func TestAdministrationWriteValidationDoesNotExposeUpstreamError(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.writeStatus["first"] = http.StatusUnprocessableEntity
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "first=failed:github_invalid")
}

func TestAdministrationReadFailuresNeverBecomeAttemptedWrites(t *testing.T) {
	for _, tc := range []struct {
		name, path, code string
		status           int
	}{
		{"target outage", "/users/second", "github_unavailable", 503},
		{"membership outage", "/orgs/acme/memberships/second", "github_unavailable", 503},
		{"rate limit", "/users/second", "github_rate_limited", 429},
		{"credentials", "/users/second", "github_reauthentication_required", 401},
		{"permissions", "/users/second", "github_forbidden", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("first", 20, "User")
			f.user("second", 21, "User")
			f.user("third", 22, "User")
			f.readStatus = map[string]int{tc.path: tc.status}
			a := newAdminFixture(t, f)
			id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"},{"kind":"login","login":"third"}]}`)
			a.run(t.Context(), t, id)
			assertAdminResults(t, a, id, "interrupted", "first=invited:invitation_sent second=not_attempted:"+tc.code+" third=not_attempted:"+tc.code)
			writes, _ := f.recorded()
			if len(writes) != 1 {
				t.Fatalf("read failure allowed writes: %v", writes)
			}
		})
	}
}

func TestAdministrationDurableBoundaryFailureNeverReplaysWrite(t *testing.T) {
	for _, boundary := range []string{"start", "finish"} {
		t.Run(boundary, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("first", 20, "User")
			f.user("second", 21, "User")
			a := newAdminFixture(t, f)
			id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
			condition := "NEW.status = 'running'"
			if boundary == "finish" {
				condition = "OLD.status = 'running' AND NEW.status = 'invited'"
			}
			_, err := a.pool.Exec(t.Context(), `
				CREATE FUNCTION reject_admin_boundary() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RAISE EXCEPTION 'private-detail token-alice'; END; $$;
				CREATE TRIGGER reject_admin_boundary BEFORE UPDATE ON administration_targets
				FOR EACH ROW WHEN (`+condition+`) EXECUTE FUNCTION reject_admin_boundary()`)
			if err != nil {
				t.Fatal(err)
			}
			err = a.worker.Work(t.Context(), &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: id, InstallationID: instID}})
			if err == nil {
				t.Fatal("durable boundary failure was not reported")
			}
			if strings.Contains(err.Error(), actorToken) || strings.Contains(err.Error(), "private-detail") {
				t.Fatalf("database error leaked into River: %v", err)
			}
			want, writeCount := "first=not_attempted:interrupted second=not_attempted:interrupted", 0
			if boundary == "finish" {
				want, writeCount = "first=unknown:outcome_unknown second=not_attempted:interrupted", 1
			}
			assertAdminResults(t, a, id, "interrupted", want)
			a.run(t.Context(), t, id)
			writes, _ := f.recorded()
			if len(writes) != writeCount {
				t.Fatalf("write count = %d; want %d", len(writes), writeCount)
			}
		})
	}
}

func TestAdministrationMembershipChangedDuringRoleWriteIsUnknown(t *testing.T) {
	for _, response := range []string{"removed", "malformed"} {
		t.Run(response, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("first", 20, "User")
			f.user("second", 21, "User")
			f.members["first"] = orgMember{ID: 20, State: "active", Role: "member"}
			f.members["second"] = orgMember{ID: 21, State: "active", Role: "member"}
			if response == "removed" {
				// GitHub's role PUT invites an account removed after the active-member GET.
				f.onWrite = func(string) { delete(f.members, "first") }
			} else {
				f.writeStatus["first"] = http.StatusOK
			}
			a := newAdminFixture(t, f)
			id := a.submit(t, `{"kind":"organization_role","role":"admin","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
			a.run(t.Context(), t, id)
			assertAdminResults(t, a, id, "interrupted", "first=unknown:membership_changed second=not_attempted:membership_changed")
			a.run(t.Context(), t, id)
			writes, _ := f.recorded()
			if len(writes) != 1 {
				t.Fatalf("ambiguous role write replayed: %v", writes)
			}
		})
	}
}

func TestAdministrationLockDoesNotBlockAnotherInstallation(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	a := newAdminFixture(t, f)
	ctx := t.Context()
	other := int64(20)
	if err := tenancy.UpsertInstallation(ctx, a.pool, &models.Installation{ID: other, RepositorySelection: "all", Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}); err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, a.pool, a.userID, []int64{instID, other}); err != nil {
		t.Fatal(err)
	}
	first := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"}]}`)
	req, err := administration.ParseRequest([]byte(`{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	secondID := secure.RandomToken()
	err = store.WithInstallation(ctx, a.pool, a.userID, other, func(tx pgx.Tx) error {
		_, _, err := adminstore.InsertOperation(ctx, tx, adminstore.NewOperation{
			ID: secondID, InstallationID: other, AccountID: 200, ActorUserID: a.userID, SessionHash: secure.Hash(actorSession),
			IdempotencyKey: "00000000-0000-4000-8000-0000000000aa", Fingerprint: req.Fingerprint(),
			Kind: req.Kind, Mode: req.Mode, Targets: adminTargetInputs(req.Targets),
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	f.onWrite = func(string) { close(entered); <-release }
	done := make(chan error, 1)
	go func() {
		done <- a.worker.Work(ctx, &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: first, InstallationID: instID}})
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("first worker never wrote")
	}
	replica := *a.worker
	err = replica.Work(ctx, &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: secondID, InstallationID: other}})
	if _, ok := errors.AsType[*river.JobSnoozeError](err); ok {
		close(release)
		t.Fatalf("another installation's batch was snoozed by the lock: %v", err)
	}
	status, _ := a.results(t, secondID)
	if status == "queued" {
		close(release)
		t.Fatal("another installation's batch never started while the first was running")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAdministrationNewResourceActions(t *testing.T) {
	for _, tc := range []struct {
		name, body, result, method string
		setup                      func(*orgGitHub)
	}{
		{"member removal", `{"kind":"member_removal","mode":"execute","targets":[{"kind":"login","login":"selected"}]}`, "selected=succeeded:member_removed", "DELETE /orgs/acme/members/selected", func(f *orgGitHub) { f.members["selected"] = orgMember{ID: 20, State: "active", Role: "admin"} }},
		{"maintainer removal", `{"kind":"team_member_removal","mode":"execute","team_slug":"core","targets":[{"kind":"login","login":"selected"}]}`, "selected=succeeded:team_member_removed", "DELETE /orgs/acme/teams/core/memberships/selected", func(f *orgGitHub) { f.team["selected"] = orgMember{State: "active", Role: "maintainer"} }},
		{"null invitee cancellation", `{"kind":"invitation_cancellation","mode":"execute","targets":[{"kind":"invitation","id":82}]}`, "82=succeeded:invitation_cancelled", "DELETE /orgs/acme/invitations/82", func(f *orgGitHub) {
			f.invitations[1] = []models.OrganizationInvitation{{ID: 81}}
			f.invitations[2] = []models.OrganizationInvitation{{ID: 82, Login: nil}}
		}},
		{"team name with spaces", `{"kind":"team_create","mode":"execute","targets":[],"payload":{"name":"Research People","privacy":"secret"}}`, "Research People=succeeded:team_created", "POST /orgs/acme/teams", nil},
		{"sparse team update", `{"kind":"team_update","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{"description":""}}`, "core=succeeded:team_updated", "PATCH /orgs/acme/teams/core", func(f *orgGitHub) {
			team := f.resources["core"]
			team.Description = new("before")
			f.resources["core"] = team
		}},
		{"team deletion", `{"kind":"team_delete","mode":"execute","targets":[{"kind":"team","slug":"core"}]}`, "core=succeeded:team_deleted", "DELETE /orgs/acme/teams/core", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("selected", 20, "User")
			if tc.setup != nil {
				tc.setup(f)
			}
			a := newAdminFixture(t, f)
			id := a.submit(t, tc.body)
			a.run(t.Context(), t, id)
			a.run(t.Context(), t, id)
			assertAdminResults(t, a, id, "completed", tc.result)
			writes, _ := f.recorded()
			if len(writes) != 1 || !strings.HasPrefix(writes[0], tc.method+" ") {
				t.Fatalf("writes: %v", writes)
			}
			if tc.name == "sparse team update" && !strings.HasSuffix(writes[0], `{"description":""}`) {
				t.Fatalf("update overwrote omitted fields: %s", writes[0])
			}
			if tc.name == "team name with spaces" {
				var resultID *int64
				var slug *string
				if err := a.pool.QueryRow(t.Context(), `SELECT result_id,result_slug FROM administration_targets WHERE operation_id=$1`, id).Scan(&resultID, &slug); err != nil {
					t.Fatal(err)
				}
				if resultID == nil || *resultID != 91 || slug == nil || *slug != "github-returned-slug" {
					t.Fatalf("invented/lost identity: %v %v", resultID, slug)
				}
			}
			var auditCount, followups int
			if err := a.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action='organization.administration_item' AND target=$1`, "administration_operation:"+id).Scan(&auditCount); err != nil {
				t.Fatal(err)
			}
			if err := a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind='sync_people'`).Scan(&followups); err != nil {
				t.Fatal(err)
			}
			if auditCount != 1 || followups != 1 {
				t.Fatalf("terminal audit/followup counts %d/%d", auditCount, followups)
			}
		})
	}
}

func TestAdministrationPlansAllKindsWithoutWriting(t *testing.T) {
	for _, body := range []string{
		`{"kind":"invite","mode":"plan","targets":[{"kind":"login","login":"selected"}]}`,
		`{"kind":"team_membership","mode":"plan","team_slug":"core","targets":[{"kind":"login","login":"selected"}]}`,
		`{"kind":"organization_role","mode":"plan","role":"admin","targets":[{"kind":"login","login":"selected"}]}`,
		`{"kind":"member_removal","mode":"plan","targets":[{"kind":"login","login":"selected"}]}`,
		`{"kind":"team_member_removal","mode":"plan","team_slug":"core","targets":[{"kind":"login","login":"selected"}]}`,
		`{"kind":"invitation_cancellation","mode":"plan","targets":[{"kind":"invitation","id":82}]}`,
		`{"kind":"team_create","mode":"plan","targets":[],"payload":{"name":"Research People","privacy":"closed"}}`,
		`{"kind":"team_update","mode":"plan","targets":[{"kind":"team","slug":"core"}],"payload":{"name":"Renamed Core"}}`,
		`{"kind":"team_delete","mode":"plan","targets":[{"kind":"team","slug":"core"}]}`,
	} {
		req, err := administration.ParseRequest([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		t.Run(req.Kind, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("selected", 20, "User")
			f.members["selected"] = orgMember{ID: 20, State: "active", Role: "member"}
			f.team["selected"] = orgMember{State: "active", Role: "maintainer"}
			f.invitations[1] = []models.OrganizationInvitation{{ID: 82}}
			a := newAdminFixture(t, f)
			id := a.submit(t, body)
			a.run(t.Context(), t, id)
			a.run(t.Context(), t, id)
			var status, targetStatus, prediction, code string
			var duration time.Duration
			var ready, expires time.Time
			if err := a.pool.QueryRow(t.Context(), `SELECT o.status,o.completed_at,o.plan_expires_at,t.status,t.predicted_status,t.predicted_code FROM administration_operations o JOIN administration_targets t ON t.operation_id=o.id WHERE o.id=$1`, id).Scan(&status, &ready, &expires, &targetStatus, &prediction, &code); err != nil {
				t.Fatal(err)
			}
			duration = expires.Sub(ready)
			writes, _ := f.recorded()
			if status != "ready" || targetStatus != "queued" || prediction == "" || code == "" || duration != time.Hour || len(writes) != 0 {
				t.Fatalf("plan %s %s %s:%s expiry %s writes %v", status, targetStatus, prediction, code, duration, writes)
			}
			var count int
			if err := a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind='sync_people'`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatal("plan enqueued a mutation followup")
			}
		})
	}
}

func TestAdministrationPrechecksNoopsSelfRemovalAndConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, body, result string
		setup              func(*orgGitHub)
	}{
		{"stable self", `{"kind":"member_removal","mode":"execute","targets":[{"kind":"login","login":"renamed-actor"}]}`, "renamed-actor=failed:self_removal_forbidden", func(f *orgGitHub) { f.user("renamed-actor", actorGitHubID, "User") }},
		{"absent member", `{"kind":"member_removal","mode":"execute","targets":[{"kind":"login","login":"selected"}]}`, "selected=unchanged:not_member", nil},
		{"absent team member", `{"kind":"team_member_removal","mode":"execute","team_slug":"core","targets":[{"kind":"login","login":"selected"}]}`, "selected=unchanged:not_team_member", nil},
		{"absent invitation", `{"kind":"invitation_cancellation","mode":"execute","targets":[{"kind":"invitation","id":82}]}`, "82=unchanged:invitation_absent", nil},
		{"absent team", `{"kind":"team_delete","mode":"execute","targets":[{"kind":"team","slug":"missing"}]}`, "missing=unchanged:team_not_found", nil},
		{"create conflict", `{"kind":"team_create","mode":"execute","targets":[],"payload":{"name":"core","privacy":"closed"}}`, "core=failed:team_conflict", nil},
		{"update conflict", `{"kind":"team_update","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{"name":"Existing People"}}`, "core=failed:team_conflict", func(f *orgGitHub) {
			f.resources["other"] = models.TeamResource{ID: 8, Name: "Existing People", Slug: "other"}
		}},
		{"update noop", `{"kind":"team_update","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{"privacy":"closed"}}`, "core=unchanged:team_unchanged", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOrgGitHub()
			f.user("selected", 20, "User")
			if tc.setup != nil {
				tc.setup(f)
			}
			a := newAdminFixture(t, f)
			id := a.submit(t, tc.body)
			a.run(t.Context(), t, id)
			assertAdminResults(t, a, id, "completed", tc.result)
			writes, _ := f.recorded()
			if len(writes) != 0 {
				t.Fatalf("precheck wrote: %v", writes)
			}
		})
	}
}

func TestAdministrationOwnerLostDuringPrecheckPreventsWrite(t *testing.T) {
	f := newOrgGitHub()
	f.user("selected", 20, "User")
	f.onRead = func(path string) {
		if path == "/orgs/acme/memberships/selected" {
			f.ownerRole = "member"
		}
	}
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"selected"}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "interrupted", "selected=not_attempted:not_owner")
	writes, _ := f.recorded()
	if len(writes) != 0 {
		t.Fatalf("stale authorization wrote: %v", writes)
	}
}

func TestAdministrationDurableCancellationBetweenTargets(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.user("second", 21, "User")
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
	f.onWrite = func(string) {
		err := pgx.BeginFunc(t.Context(), a.pool, func(tx pgx.Tx) error {
			_, err := adminstore.CancelOperation(t.Context(), tx, a.userID, instID, id, "cancel-fixture")
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
	a.run(t.Context(), t, id)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "interrupted", "first=invited:invitation_sent second=not_attempted:cancelled")
	writes, _ := f.recorded()
	if len(writes) != 1 {
		t.Fatalf("cancelled target wrote: %v", writes)
	}
}

func TestAdministrationMissingSuccessfulTeamIdentityIsUnknownAndNeverReplayed(t *testing.T) {
	for _, kind := range []string{"team_create", "team_update"} {
		t.Run(kind, func(t *testing.T) {
			f := newOrgGitHub()
			f.omitTeamIdentity = true
			a := newAdminFixture(t, f)
			body := `{"kind":"team_create","mode":"execute","targets":[],"payload":{"name":"Research People","privacy":"closed"}}`
			ref := "Research People"
			if kind == "team_update" {
				body = `{"kind":"team_update","mode":"execute","targets":[{"kind":"team","slug":"core"}],"payload":{"name":"Renamed Core"}}`
				ref = "core"
			}
			id := a.submit(t, body)
			a.run(t.Context(), t, id)
			a.run(t.Context(), t, id)
			assertAdminResults(t, a, id, "interrupted", ref+"=unknown:outcome_unknown")
			writes, _ := f.recorded()
			if len(writes) != 1 {
				t.Fatalf("unknown resource write replayed: %v", writes)
			}
		})
	}
}

func TestAdministrationConfirmedPlanRechecksChangedMembershipAndIdempotency(t *testing.T) {
	f := newOrgGitHub()
	f.user("selected", 20, "User")
	a := newAdminFixture(t, f)
	planID := a.submit(t, `{"kind":"invite","mode":"plan","targets":[{"kind":"login","login":"selected"}]}`)
	a.run(t.Context(), t, planID)
	ctx := t.Context()
	confirm := func() (adminstore.Operation, bool, error) {
		var op adminstore.Operation
		var created bool
		err := store.WithInstallation(ctx, a.pool, a.userID, instID, func(tx pgx.Tx) error {
			var err error
			op, created, err = adminstore.ConfirmPlan(ctx, tx, adminstore.Confirmation{
				ID: secure.RandomToken(), PlanID: planID, InstallationID: instID, AccountID: 100, ActorUserID: a.userID,
				SessionHash: secure.Hash(actorSession), IdempotencyKey: "00000000-0000-4000-8000-0000000000ee",
			})
			return err
		})
		return op, created, err
	}
	first, created, err := confirm()
	if err != nil || !created {
		t.Fatalf("first confirmation: %v %v", created, err)
	}
	second, created, err := confirm()
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("confirmation replay: %v %v %s/%s", created, err, first.ID, second.ID)
	}
	f.set(func(f *orgGitHub) { f.members["selected"] = orgMember{ID: 20, State: "active", Role: "member"} })
	a.run(ctx, t, first.ID)
	assertAdminResults(t, a, first.ID, "completed", "selected=unchanged:already_member")
	writes, _ := f.recorded()
	if len(writes) != 0 {
		t.Fatalf("execution trusted stale plan: %v", writes)
	}
}

func TestAdministrationTeamWriteConflictDoesNotChooseExistingResource(t *testing.T) {
	f := newOrgGitHub()
	f.writeStatus["team"] = http.StatusUnprocessableEntity
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"team_create","mode":"execute","targets":[],"payload":{"name":"New People","privacy":"secret"}}`)
	a.run(t.Context(), t, id)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "New People=failed:team_conflict")
	writes, _ := f.recorded()
	if len(writes) != 1 {
		t.Fatalf("conflict replayed: %v", writes)
	}
	var count int
	if err := a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind='sync_people'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("conflict was treated as a successful write")
	}
}

func TestAdministrationInvitationCancellationRequiresCompleteLiveLookup(t *testing.T) {
	f := newOrgGitHub()
	f.invitations[1] = []models.OrganizationInvitation{{ID: 82, Login: nil}}
	f.invitations[2] = []models.OrganizationInvitation{{ID: 83, Login: nil}}
	f.readStatus = map[string]int{}
	pages := 0
	f.onRead = func(path string) {
		if path == "/orgs/acme/invitations" {
			pages++
			if pages == 2 {
				f.readStatus[path] = http.StatusServiceUnavailable
			}
		}
	}
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invitation_cancellation","mode":"execute","targets":[{"kind":"invitation","id":82}]}`)
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "interrupted", "82=not_attempted:github_unavailable")
	writes, _ := f.recorded()
	if pages != 2 || len(writes) != 0 {
		t.Fatalf("trusted partial invitation lookup: pages=%d writes=%v", pages, writes)
	}
}

func TestAdministrationJobCannotDiscoverOrExecuteAnotherInstallation(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"}]}`)
	for _, tc := range []struct {
		name         string
		installation int64
		wantError    bool
	}{
		{name: "missing installation", installation: 0, wantError: true},
		{name: "different installation", installation: instID + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := a.worker.Work(t.Context(), &river.Job[queue.AdministerOrganization]{
				Args: queue.AdministerOrganization{OperationID: id, InstallationID: tc.installation},
			})
			if (err != nil) != tc.wantError {
				t.Fatalf("work error = %v, wantError = %v", err, tc.wantError)
			}
			status, _ := a.results(t, id)
			if status != "queued" {
				t.Fatalf("unbound receipt changed to %q", status)
			}
			writes, _ := f.recorded()
			if len(writes) != 0 {
				t.Fatalf("unbound receipt issued writes: %v", writes)
			}
		})
	}
	a.run(t.Context(), t, id)
	assertAdminResults(t, a, id, "completed", "first=invited:invitation_sent")
}

// endsAfterWrite reports an ended context from Err without closing Done, so an in-flight GitHub
// call still completes; this models the job deadline passing just after GitHub applied a write.
type endsAfterWrite struct {
	context.Context
	ended atomic.Bool
}

func (c *endsAfterWrite) Err() error {
	if c.ended.Load() {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestAdministrationKeepsWriteOutcomeWhenJobEndsRightAfter(t *testing.T) {
	f := newOrgGitHub()
	f.user("first", 20, "User")
	f.user("second", 21, "User")
	a := newAdminFixture(t, f)
	id := a.submit(t, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"first"},{"kind":"login","login":"second"}]}`)
	ctx := &endsAfterWrite{Context: t.Context()}
	f.onWrite = func(string) { ctx.ended.Store(true) }
	_ = a.worker.Work(ctx, &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: id, InstallationID: instID}})
	assertAdminResults(t, a, id, "interrupted", "first=invited:invitation_sent second=not_attempted:interrupted")
	if writes, _ := f.recorded(); len(writes) != 1 {
		t.Fatalf("writes = %v, want only the first invitation", writes)
	}
}
