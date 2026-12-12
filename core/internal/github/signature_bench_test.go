package github

import (
	"bytes"
	"testing"
)

func BenchmarkVerifySignature(b *testing.B) {
	body := bytes.Repeat([]byte(`{"action":"opened"}`), 1<<12)
	b.ReportAllocs()
	for b.Loop() {
		VerifySignature([]byte("secret"), body, "sha256=0000000000000000000000000000000000000000000000000000000000000000")
	}
}
