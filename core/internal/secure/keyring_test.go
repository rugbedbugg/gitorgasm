package secure

import (
	"bytes"
	"testing"
)

func TestKeyringReadsPreviousKeyAndSealsOnlyWithActiveKey(t *testing.T) {
	t.Parallel()
	oldKey := bytes.Repeat([]byte{1}, 32)
	newKey := bytes.Repeat([]byte{2}, 32)
	old, err := NewKeyring(1, oldKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := NewKeyring(2, newKey, map[int16][]byte{1: oldKey})
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("123")
	previous := old.Seal([]byte("old-token"), aad)
	if got, err := current.Open(1, previous, aad); err != nil || string(got) != "old-token" {
		t.Fatalf("old-key token = %q, %v", got, err)
	}
	sealed := current.Seal([]byte("new-token"), aad)
	activeOnly, err := NewKeyring(2, newKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	if current.Version() != 2 {
		t.Fatal("incorrect active version")
	}
	if got, err := activeOnly.Open(2, sealed, aad); err != nil || string(got) != "new-token" {
		t.Fatalf("active-key token = %q, %v", got, err)
	}
	for _, tc := range []struct {
		name       string
		version    int16
		value, aad []byte
	}{
		{"unknown version", 3, sealed, aad},
		{"wrong version", 1, sealed, aad},
		{"wrong owner", 2, sealed, []byte("456")},
		{"short ciphertext", 2, []byte{1}, aad},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := current.Open(tc.version, tc.value, tc.aad); err == nil {
				t.Fatal("invalid ciphertext accepted")
			}
		})
	}
}

func TestNewKeyringRejectsInvalidKeysAndVersions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		version  int16
		key      []byte
		previous map[int16][]byte
	}{
		{"zero active", 0, make([]byte, 32), nil},
		{"negative active", -1, make([]byte, 32), nil},
		{"short active", 1, make([]byte, 31), nil},
		{"duplicate active", 1, make([]byte, 32), map[int16][]byte{1: make([]byte, 32)}},
		{"zero previous", 1, make([]byte, 32), map[int16][]byte{0: make([]byte, 32)}},
		{"short previous", 2, make([]byte, 32), map[int16][]byte{1: make([]byte, 31)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewKeyring(tc.version, tc.key, tc.previous); err == nil {
				t.Fatal("invalid keyring accepted")
			}
		})
	}
}
