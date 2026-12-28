package database

import "testing"

func TestHashCallLogAPIKeyIsStableAndPrefixed(t *testing.T) {
	secret := "sf_log_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	first := HashCallLogAPIKey(secret)
	second := HashCallLogAPIKey(secret)
	if first != second {
		t.Fatal("expected stable hash")
	}
	if first == secret {
		t.Fatal("hash must not equal the secret")
	}
	if !CallLogAPIKeyHashMatches(secret, first) {
		t.Fatal("expected hash match")
	}
	if CallLogAPIKeyHashMatches(secret+"x", first) {
		t.Fatal("expected hash mismatch for a different secret")
	}
	if got := CallLogAPIKeyDisplayPrefix(secret); got != "sf_log_012345678" {
		t.Fatalf("prefix = %q", got)
	}
	if !IsCallLogAPIKey(secret) {
		t.Fatal("expected call log key prefix")
	}
	if IsCallLogAPIKey("sk_live_abc") {
		t.Fatal("source upload keys must not be treated as call log keys")
	}
}
