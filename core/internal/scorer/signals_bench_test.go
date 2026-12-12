package scorer

import (
	"encoding/json"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func BenchmarkWriteSignals(b *testing.B) {
	events := make([]models.Contribution, 5000)
	for i := range events {
		events[i] = models.Contribution{EventID: strconv.Itoa(i), RepositoryID: int64(i % 20), UserID: int64(i % 300),
			Login: "user" + strconv.Itoa(i%300), Kind: "commit", OccurredAt: time.Unix(1_700_000_000+int64(i), 0)}
	}
	repos := map[int64]string{}
	for i := range int64(20) {
		repos[i] = "acme/repo" + strconv.FormatInt(i, 10)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := writeSignals(io.Discard, "acme", json.RawMessage(`{}`), events, repos); err != nil {
			b.Fatal(err)
		}
	}
}
