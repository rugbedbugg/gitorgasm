package integration_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

const administrationEventsBase = "/v2/organizations/acme/administration/operations"

func submitEventsOperation(t *testing.T, h *harness, session string) adminOperation {
	t.Helper()
	rec := h.do(http.MethodPost, administrationEventsBase, session,
		[]byte(`{"kind":"organization_role","mode":"execute","role":"admin","targets":[{"kind":"login","login":"octo"}]}`),
		adminHeaders("00000000-0000-4000-8000-000000000001"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit = %d %s", rec.Code, rec.Body)
	}
	return decode[struct {
		Data adminOperation `json:"data"`
	}](t, rec).Data
}

func openAdministrationEvents(t *testing.T, server *httptest.Server, session, id string) *bufio.Reader {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 22*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+administrationEventsBase+"/"+id+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "__Host-gitorgasm_session", Value: session})
	req.Header.Set("Last-Event-ID", "this-is-not-a-replay-log")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := res.Body.Close(); err != nil {
			t.Errorf("close event stream: %v", err)
		}
	})
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Cache-Control") != "no-cache" {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("events = %d %v %s", res.StatusCode, res.Header, body)
	}
	return bufio.NewReader(res.Body)
}

func readAdministrationEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	for {
		var event, data string
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read events: %v", err)
			}
			if line == "\n" {
				break
			}
			if after, ok := strings.CutPrefix(line, "event: "); ok {
				event = strings.TrimSpace(after)
			}
			if after, ok := strings.CutPrefix(line, "data: "); ok {
				data = strings.TrimSpace(after)
			}
		}
		if event != "" {
			return event, data
		}
	}
}

func readAdministrationReceipt(t *testing.T, reader *bufio.Reader, status string) adminOperation {
	t.Helper()
	event, data := readAdministrationEvent(t, reader)
	var op adminOperation
	if event != "receipt" {
		t.Fatalf("event = %s, want receipt", event)
	}
	if err := json.Unmarshal([]byte(data), &op); err != nil {
		t.Fatal(err)
	}
	if op.ID == "" || op.Status != status {
		t.Fatalf("receipt = %+v, want %s", op, status)
	}
	if strings.Contains(data, "session_hash") || strings.Contains(data, "token-owner") {
		t.Fatal("receipt exposed credentials")
	}
	return op
}

func TestAdministrationEventsTransportAndIdlePool(t *testing.T) {
	h, gh := newAdminHarness(t)
	owner := h.seedActor(1, "owner", "token-owner")
	gh.set(func(f *adminGitHub) { f.roles["token-owner"] = "admin" })
	op := submitEventsOperation(t, h, owner)
	server := httptest.NewUnstartedServer(h.srv)
	server.Config.WriteTimeout = 30 * time.Second
	server.Start()
	t.Cleanup(server.Close)
	reader := openAdministrationEvents(t, server, owner, op.ID)
	initial := readAdministrationReceipt(t, reader, "queued")
	if initial.ID != op.ID || len(initial.Results) != 1 {
		t.Fatalf("initial = %+v", initial)
	}

	// Holding every pool slot while the stream is idle proves it retained no transaction or connection.
	func() {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		var held []*pgxpool.Conn
		defer func() {
			for _, conn := range held {
				conn.Release()
			}
		}()
		for _, pool := range []*pgxpool.Pool{h.api, h.system} {
			for range pool.Config().MaxConns {
				conn, err := pool.Acquire(ctx)
				if err != nil {
					t.Fatalf("idle stream retained a pool connection: %v", err)
				}
				held = append(held, conn)
			}
		}
	}()

	h.exec(`WITH running AS (
		UPDATE administration_operations SET status = 'running', started_at = now() WHERE id = $1 RETURNING id
	) UPDATE administration_targets SET status = 'succeeded', code = 'role_changed'
		WHERE operation_id IN (SELECT id FROM running)`, op.ID)
	changed := readAdministrationReceipt(t, reader, "running")
	if changed.Results[0].Status != "succeeded" {
		t.Fatalf("changed target = %+v", changed.Results[0])
	}
	h.exec(`UPDATE administration_operations SET status = 'completed', completed_at = now() WHERE id = $1`, op.ID)
	readAdministrationReceipt(t, reader, "completed")
	if event, _ := readAdministrationEvent(t, reader); event != "end" {
		t.Fatalf("terminal event = %s", event)
	}
	if rest, err := io.ReadAll(reader); err != nil || len(rest) != 0 {
		t.Fatalf("end = %q %v", rest, err)
	}
	reconnected := openAdministrationEvents(t, server, owner, op.ID)
	readAdministrationReceipt(t, reconnected, "completed")
	if event, _ := readAdministrationEvent(t, reconnected); event != "end" {
		t.Fatalf("reconnect event = %s", event)
	}
}

func TestAdministrationEventsCloseOnAuthorizationLoss(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"exact session", "live owner", "grant", "members permission"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			h, gh := newAdminHarness(t)
			owner := h.seedActor(1, "owner", "token-owner")
			// Another valid session must not keep the stream's exact revoked session alive.
			_ = h.addSession(h.userID(1), "token-other-session")
			gh.set(func(f *adminGitHub) { f.roles["token-owner"], f.roles["token-other-session"] = "admin", "admin" })
			op := submitEventsOperation(t, h, owner)
			server := httptest.NewServer(h.srv)
			t.Cleanup(server.Close)
			reader := openAdministrationEvents(t, server, owner, op.ID)
			readAdministrationReceipt(t, reader, "queued")
			switch kind {
			case "exact session":
				h.exec(`DELETE FROM sessions WHERE id_hash = $1`, secure.Hash(owner))
			case "live owner":
				gh.set(func(f *adminGitHub) { f.roles["token-owner"] = "member" })
			case "grant":
				h.exec(`DELETE FROM user_installations WHERE user_id = $1 AND installation_id = $2`, h.userID(1), adminInstallation)
			case "members permission":
				gh.set(func(f *adminGitHub) { f.members = "read" })
			}
			remaining, err := io.ReadAll(reader)
			if err != nil {
				t.Fatalf("authorization loss did not close the stream: %v", err)
			}
			for frame := range strings.SplitSeq(strings.TrimSpace(string(remaining)), "\n\n") {
				if frame != "" && frame != ": heartbeat" {
					t.Fatalf("post-revocation output = %q", remaining)
				}
			}
		})
	}
}

func TestAdministrationEventsPreheaderErrorsRemainJSON(t *testing.T) {
	h, gh := newAdminHarness(t)
	owner := h.seedActor(1, "owner", "token-owner")
	other := h.seedActor(2, "other", "token-other")
	member := h.seedActor(3, "member", "token-member")
	gh.set(func(f *adminGitHub) {
		f.roles["token-owner"], f.roles["token-other"], f.roles["token-member"] = "admin", "admin", "member"
	})
	op := submitEventsOperation(t, h, owner)
	for _, tc := range []struct {
		name, session, suffix, code string
		status                      int
	}{
		{"query", owner, op.ID + "/events?unexpected=1", "invalid_request", http.StatusBadRequest},
		{"invalid ID", owner, "bad/events", "operation_not_found", http.StatusNotFound},
		{"other actor", other, op.ID + "/events", "operation_not_found", http.StatusNotFound},
		{"non-owner", member, op.ID + "/events", "not_owner", http.StatusForbidden},
		{"no session", "", op.ID + "/events", "unauthenticated", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			rec := h.do(http.MethodGet, administrationEventsBase+"/"+tc.suffix, tc.session, nil, nil)
			if rec.Code != tc.status || decode[adminError](t, rec).Error.Code != tc.code || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
				t.Fatalf("preheader error = %d %s", rec.Code, rec.Body)
			}
		})
	}
}
