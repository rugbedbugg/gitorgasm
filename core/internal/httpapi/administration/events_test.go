package administration

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

type receiptWriter struct {
	*httptest.ResponseRecorder
	flushed chan string
}

func (*receiptWriter) SetWriteDeadline(time.Time) error { return nil }

func (w *receiptWriter) Flush() {
	w.ResponseRecorder.Flush()
	if w.flushed != nil {
		w.flushed <- w.Body.String()
	}
}

func TestStreamReceiptHeartbeatAndLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), receiptEventsTiming.lifetime)
		defer cancel()
		w := &receiptWriter{ResponseRecorder: httptest.NewRecorder(), flushed: make(chan string, 128)}
		initial := adminstore.Operation{ID: "receipt", Status: "queued"}
		var loads, checks atomic.Int64
		done := make(chan struct{})
		go func() {
			defer close(done)
			streamReceipt(ctx, w, initial, func(context.Context) (adminstore.Operation, error) {
				loads.Add(1)
				return initial, nil
			}, func(context.Context) bool { checks.Add(1); return true }, receiptEventsTiming)
		}()
		takeFrame := func() string {
			t.Helper()
			select {
			case frame := <-w.flushed:
				return frame
			default:
				t.Fatal("expected stream frame was not flushed")
				return ""
			}
		}
		synctest.Wait()
		if strings.Count(takeFrame(), "event: receipt\n") != 1 {
			t.Fatal("the initial receipt was not sent immediately")
		}
		time.Sleep(14 * time.Second)
		synctest.Wait()
		select {
		case <-w.flushed:
			t.Fatal("stream sent a heartbeat before its deadline")
		default:
		}
		if loads.Load() != 14 || checks.Load() != 0 {
			t.Fatalf("before heartbeat: loads=%d checks=%d", loads.Load(), checks.Load())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if strings.Count(takeFrame(), ": heartbeat\n\n") != 1 || checks.Load() != 1 {
			t.Fatalf("15-second heartbeat/recheck: checks=%d", checks.Load())
		}
		time.Sleep(receiptEventsTiming.lifetime - 15*time.Second)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("stream exceeded its 15-minute lifetime")
		}
		if strings.Count(w.Body.String(), "event: receipt\n") != 1 || strings.Contains(w.Body.String(), "event: end") {
			t.Fatal("unchanged polls emitted receipts or lifetime expiry pretended to complete the operation")
		}
	})
}

func TestStreamReceiptAuthorizationLossClosesWithoutJSON(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &receiptWriter{ResponseRecorder: httptest.NewRecorder()}
		initial := adminstore.Operation{Status: "running"}
		done := make(chan struct{})
		go func() {
			defer close(done)
			streamReceipt(t.Context(), w, initial, func(context.Context) (adminstore.Operation, error) {
				return initial, nil
			}, func(context.Context) bool { return false }, receiptEventsTiming)
		}()
		synctest.Wait()
		time.Sleep(15 * time.Second)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("stream did not close at the authorization recheck")
		}
		if strings.Count(w.Body.String(), "event: receipt\n") != 1 || strings.Contains(w.Body.String(), "heartbeat") || strings.Contains(w.Body.String(), "error") {
			t.Fatalf("authorization loss wrote to the established stream: %s", w.Body)
		}
	})
}

func TestStreamReceiptTransportChangesEndAndReconnect(t *testing.T) {
	t.Parallel()
	for _, terminal := range []string{"ready", "completed", "interrupted"} {
		t.Run(terminal, func(t *testing.T) {
			t.Parallel()
			var stage atomic.Int32
			snapshot := func() adminstore.Operation {
				status := "queued"
				switch stage.Load() {
				case 1:
					status = "running"
				case 2:
					status = terminal
				}
				return adminstore.Operation{ID: "receipt", Status: status}
			}
			timing := receiptEventTiming{poll: 5 * time.Millisecond, heartbeat: time.Hour, recheck: time.Hour, lifetime: time.Minute, write: time.Second}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx, cancel := context.WithTimeout(r.Context(), timing.lifetime)
				defer cancel()
				streamReceipt(ctx, w, snapshot(), func(context.Context) (adminstore.Operation, error) {
					return snapshot(), nil
				}, func(context.Context) bool { return true }, timing)
			}))
			t.Cleanup(server.Close)
			client := &http.Client{Timeout: 3 * time.Second}
			connect := func() *bufio.Reader {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Last-Event-ID", "ignored-offset")
				res, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := res.Body.Close(); err != nil {
						t.Errorf("close event stream: %v", err)
					}
				})
				if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
					t.Fatalf("stream headers = %d %v", res.StatusCode, res.Header)
				}
				return bufio.NewReader(res.Body)
			}
			reader := connect()
			assertReceiptFrame(t, reader, "queued")
			stage.Store(1)
			assertReceiptFrame(t, reader, "running")
			stage.Store(2)
			assertReceiptFrame(t, reader, terminal)
			if frame := readReceiptFrame(t, reader); frame != "event: end\ndata: {}\n\n" {
				t.Fatalf("terminal frame = %q", frame)
			}
			if rest, err := io.ReadAll(reader); err != nil || len(rest) != 0 {
				t.Fatalf("terminal EOF = %q, %v", rest, err)
			}
			reconnected := connect()
			assertReceiptFrame(t, reconnected, terminal)
			if frame := readReceiptFrame(t, reconnected); !strings.HasPrefix(frame, "event: end\n") {
				t.Fatalf("reconnect did not end: %q", frame)
			}
		})
	}
}

func readReceiptFrame(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	var frame strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read stream: %v", err)
		}
		frame.WriteString(line)
		if line == "\n" {
			return frame.String()
		}
	}
}

func assertReceiptFrame(t *testing.T, reader *bufio.Reader, status string) {
	t.Helper()
	frame := readReceiptFrame(t, reader)
	const prefix = "event: receipt\ndata: "
	if !strings.HasPrefix(frame, prefix) {
		t.Fatalf("receipt frame = %q", frame)
	}
	var operation adminstore.Operation
	if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(frame, prefix))), &operation); err != nil {
		t.Fatalf("decode receipt: %v", err)
	}
	if operation.ID != "receipt" || operation.Status != status {
		t.Fatalf("receipt = %+v, want %s", operation, status)
	}
}

func TestStreamContextEndsWhenServerDrains(t *testing.T) {
	draining, drain := context.WithCancel(t.Context())
	ctx, cancel := streamContext(t.Context(), draining, time.Hour)
	defer cancel()
	if ctx.Err() != nil {
		t.Fatal("stream ended before the server drained")
	}
	drain()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stream kept running after the server started draining")
	}
}
