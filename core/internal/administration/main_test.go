package administration

import (
	"testing"

	"go.uber.org/goleak"
)

// Goroutines started by samplers, collectors and owner probes must end with the test.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
