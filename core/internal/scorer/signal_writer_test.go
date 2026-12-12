package scorer

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestSignalWriterEnvelope(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	sw, err := beginSignals(&buf, `acme "org"`, json.RawMessage(`{"view":"contributors"}`))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, id := range []int64{1, 2} {
		if err := sw.write(signal{UserID: id, UserLogin: "u", Type: "commit", Repo: "acme/a", EventTimestamp: at, Metadata: json.RawMessage(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := sw.endWithoutPeople(); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Organization string            `json:"organization"`
		Query        json.RawMessage   `json:"query"`
		Signals      []signal          `json:"signals"`
		Teams        []json.RawMessage `json:"teams"`
		Memberships  []json.RawMessage `json:"memberships"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("envelope is not JSON: %v\n%s", err, buf.String())
	}
	if got.Organization != `acme "org"` || string(got.Query) != `{"view":"contributors"}` || len(got.Signals) != 2 || got.Signals[1].UserID != 2 || got.Teams == nil || got.Memberships == nil {
		t.Fatalf("envelope = %+v", got)
	}
}
