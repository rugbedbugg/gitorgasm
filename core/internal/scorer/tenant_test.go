package scorer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeBinary blocks every invocation whose stdin contains "hold" until the returned release func runs.
func fakeBinary(t *testing.T) (bin string, release func()) {
	t.Helper()
	dir := t.TempDir()
	gate := filepath.Join(dir, "release")
	bin = filepath.Join(dir, "score")
	script := "#!/bin/sh\ninput=$(cat)\ncase \"$input\" in\n*hold*) while [ ! -e '" + gate + "' ]; do sleep 0.01; done;;\nesac\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var once bool
	release = func() {
		if !once {
			once = true
			if err := os.WriteFile(gate, nil, 0o600); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(release)
	return bin, release
}

var (
	hold = json.RawMessage(`{"hold":true}`)
	fast = json.RawMessage(`{}`)
)

// startHolder runs a blocking Validate and returns once it occupies its slots.
func startHolder(t *testing.T, r *Runner, installationID, userID int64) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- r.Validate(t.Context(), installationID, userID, hold) }()
	for deadline := time.Now().Add(2 * time.Second); !r.holds(installationID, userID); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("holder never took its slots")
		}
	}
	return done
}

// holds reports whether a tenant limiter entry exists with a taken slot for the given tenant.
func (r *Runner) holds(installationID, userID int64) bool {
	for _, c := range []struct {
		l   *tenantLimiter
		key tenantKey
	}{{r.users, tenantKey{kindUser, userID}}, {r.installations, tenantKey{kindInstallation, installationID}}} {
		c.l.mu.Lock()
		e := c.l.held[c.key]
		taken := e != nil && len(e.slots) > 0
		c.l.mu.Unlock()
		if !taken {
			return false
		}
	}
	return len(r.slots) > 0
}

func TestOneTenantCannotTakeBothSlots(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		holdInst, holdUser     int64
		greedyInst, greedyUser int64
		otherInst, otherUser   int64
	}{
		{name: "same user", holdInst: 10, holdUser: 1, greedyInst: 11, greedyUser: 1, otherInst: 12, otherUser: 2},
		{name: "same installation", holdInst: 10, holdUser: 1, greedyInst: 10, greedyUser: 2, otherInst: 11, otherUser: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, release := fakeBinary(t)
			r := New(bin, 2, 150*time.Millisecond)
			holder := startHolder(t, r, tc.holdInst, tc.holdUser)

			begin := time.Now()
			err := r.Validate(t.Context(), tc.greedyInst, tc.greedyUser, fast)
			if !errors.Is(err, ErrBusy) {
				t.Fatalf("second request from the same tenant = %v, want ErrBusy", err)
			}
			if len(r.slots) != 1 {
				t.Fatalf("process slots in use = %d, want 1 (one slot must stay free)", len(r.slots))
			}
			if time.Since(begin) > time.Second {
				t.Fatalf("busy took %s", time.Since(begin))
			}
			// Another tenant gets the free slot while the first tenant's call is still running.
			if err := r.Validate(t.Context(), tc.otherInst, tc.otherUser, fast); err != nil {
				t.Fatalf("other tenant = %v, want success", err)
			}
			release()
			if err := <-holder; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTenantWaiterRunsWhenHolderFinishesInTime(t *testing.T) {
	bin, release := fakeBinary(t)
	r := New(bin, 2, 5*time.Second)
	holder := startHolder(t, r, 10, 1)
	result := make(chan error, 1)
	go func() { result <- r.Validate(t.Context(), 10, 1, fast) }()
	time.Sleep(50 * time.Millisecond)
	select {
	case err := <-result:
		t.Fatalf("waiter ran while its tenant held a slot: %v", err)
	default:
	}
	release()
	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatalf("waiter = %v", err)
	}
}

func TestTenantEntriesAreRemovedWhenIdle(t *testing.T) {
	bin, release := fakeBinary(t)
	r := New(bin, 2, 5*time.Second)
	holder := startHolder(t, r, 10, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := r.Validate(ctx, 10, 1, fast); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter = %v, want deadline exceeded", err)
	}
	release()
	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	for _, l := range []*tenantLimiter{r.users, r.installations} {
		l.mu.Lock()
		n := len(l.held)
		l.mu.Unlock()
		if n != 0 || len(r.slots) != 0 {
			t.Fatalf("leaked entries=%d process slots=%d", n, len(r.slots))
		}
	}
}

func TestCalculateReleasesInputAfterEveryOutcome(t *testing.T) {
	for _, tc := range []struct {
		name      string
		script    string
		cancelled bool
		wantError bool
	}{
		{name: "success", script: "#!/bin/sh\nprintf '{}'\n"},
		{name: "failure", script: "#!/bin/sh\nexit 1\n", wantError: true},
		{name: "cancellation", script: "#!/bin/sh\nprintf '{}'\n", cancelled: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "score")
			if err := os.WriteFile(bin, []byte(tc.script), 0o700); err != nil {
				t.Fatal(err)
			}
			runner := New(bin, 1, time.Second)
			release, err := runner.acquire(t.Context(), 10, 1)
			if err != nil {
				t.Fatal(err)
			}
			file, err := os.CreateTemp(t.TempDir(), "input-*")
			if err != nil {
				release()
				t.Fatal(err)
			}
			input := &Input{file: file, release: release}
			defer func() {
				if err := input.Close(); err != nil {
					t.Error(err)
				}
			}()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			_, err = runner.Calculate(ctx, input)
			if (err != nil) != tc.wantError {
				t.Fatalf("calculate error = %v, wantError = %v", err, tc.wantError)
			}
			if _, err := os.Stat(file.Name()); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("input remains after calculation: %v", err)
			}
			if len(runner.slots) != 0 || len(runner.users.held) != 0 || len(runner.installations.held) != 0 {
				t.Fatal("calculation retained scorer or tenant reservations")
			}
		})
	}
}

func TestTryReserveNeverWaits(t *testing.T) {
	bin, release := fakeBinary(t)
	r := New(bin, 2, 5*time.Second)
	holder := startHolder(t, r, 10, 1)
	begin := time.Now()
	if res := r.TryReserve(10, 1); res != nil {
		t.Fatal("same tenant reserved a second slot")
	}
	if time.Since(begin) > 100*time.Millisecond {
		t.Fatalf("TryReserve waited %s", time.Since(begin))
	}
	other := r.TryReserve(11, 2)
	if other == nil {
		t.Fatal("another tenant could not reserve the free slot")
	}
	if r.TryReserve(12, 3) != nil {
		t.Fatal("reserved more slots than the runner has")
	}
	other.Release()
	other.Release()
	release()
	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	for _, l := range []*tenantLimiter{r.users, r.installations} {
		l.mu.Lock()
		n := len(l.held)
		l.mu.Unlock()
		if n != 0 || len(r.slots) != 0 {
			t.Fatalf("leaked entries=%d process slots=%d", n, len(r.slots))
		}
	}
}

func TestPrepareUserInputRequiresReservation(t *testing.T) {
	r := New("unused", 1, time.Second)
	if _, err := r.PrepareUserInput(t.Context(), nil, nil, 10, 1, "acme", fast); err == nil {
		t.Fatal("input prepared without a reservation")
	}
}

func TestValidateDoesNotWaitForStrayChildPipes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "score")
	// The background sleep inherits stderr, so Wait would block until it exits without WaitDelay.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 30 &\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := New(bin, 1, time.Second)
	begin := time.Now()
	_ = r.Validate(t.Context(), 10, 1, fast)
	if elapsed := time.Since(begin); elapsed > 10*time.Second {
		t.Fatalf("Validate waited %s for a stray child", elapsed)
	}
}
