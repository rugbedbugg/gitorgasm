package config

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var vapidKeys = []string{"VAPID_PUBLIC_KEY", "VAPID_PRIVATE_KEY", "VAPID_SUBJECT"}

// loadVAPID returns nil when no VAPID variable is set, which turns Web Push off. Partial configuration is an error.
func loadVAPID(get func(string, string) string) (*VAPID, []error) {
	var set, missing []string
	for _, k := range vapidKeys {
		if get(k, "") != "" {
			set = append(set, k)
		} else {
			missing = append(missing, k)
		}
	}
	if len(set) == 0 {
		return nil, nil
	}
	if len(missing) > 0 {
		return nil, []error{fmt.Errorf("VAPID configuration is partial; missing %s", strings.Join(missing, ", "))}
	}
	v := &VAPID{
		PublicKey:  get("VAPID_PUBLIC_KEY", ""),
		PrivateKey: get("VAPID_PRIVATE_KEY", ""),
		Subject:    get("VAPID_SUBJECT", ""),
	}
	var errs []error
	if err := v.Validate(); err != nil {
		errs = append(errs, err)
	}
	if !strings.HasPrefix(v.Subject, "mailto:") && !strings.HasPrefix(v.Subject, "https://") {
		errs = append(errs, errors.New("VAPID_SUBJECT must start with mailto: or https://"))
	}
	return v, errs
}

// Validate checks that both keys decode and that the public key belongs to the private key.
func (v *VAPID) Validate() error {
	pub, err := base64.RawURLEncoding.DecodeString(v.PublicKey)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		return errors.New("VAPID_PUBLIC_KEY must be an unpadded base64url uncompressed P-256 point (65 bytes)")
	}
	raw, err := base64.RawURLEncoding.DecodeString(v.PrivateKey)
	if err != nil || len(raw) != 32 {
		return errors.New("VAPID_PRIVATE_KEY must be an unpadded base64url 32-byte P-256 scalar")
	}
	priv, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return errors.New("VAPID_PRIVATE_KEY is not a valid P-256 scalar")
	}
	if !bytes.Equal(priv.PublicKey().Bytes(), pub) {
		return errors.New("VAPID_PUBLIC_KEY does not match VAPID_PRIVATE_KEY")
	}
	return nil
}

// parseAdminIDs reads a comma-separated list of GitHub user ids. An empty value is allowed.
func parseAdminIDs(raw string) ([]int64, error) {
	var ids []int64
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("ADMIN_GITHUB_IDS must be a comma-separated list of positive GitHub user ids")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9-_.]+/[A-Za-z0-9-_.]+$`)

func validRepository(s string) error {
	if !repositoryPattern.MatchString(s) {
		return errors.New("RELEASE_REPOSITORY must look like owner/repository")
	}
	return nil
}
