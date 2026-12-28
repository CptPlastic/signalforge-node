package database

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestNormalizeEmail(t *testing.T) {
	if got := NormalizeEmail("  Admin@Example.COM "); got != "admin@example.com" {
		t.Fatalf("NormalizeEmail = %q", got)
	}
}

func TestNormalizePasswordTrimsOnlySurroundingSpace(t *testing.T) {
	if got := NormalizePassword("  secret pass  "); got != "secret pass" {
		t.Fatalf("NormalizePassword = %q", got)
	}
}

func TestHashAndComparePasswordTrimConsistently(t *testing.T) {
	hash, err := HashPassword("  hunter2-secret  ")
	if err != nil {
		t.Fatal(err)
	}
	if !PasswordMatchesHash(hash, "hunter2-secret") {
		t.Fatal("trimmed login password should match hash of trimmed stored password")
	}
	if !PasswordMatchesHash(hash, "  hunter2-secret  ") {
		t.Fatal("untrimmed login password should match after normalization")
	}
	if PasswordMatchesHash(hash, "hunter2-secret!") {
		t.Fatal("wrong password matched")
	}
}

func TestComparePasswordHashAcceptsLegacyUntrimmedHash(t *testing.T) {
	legacy, err := bcrypt.GenerateFromPassword([]byte("legacy-secret "), passwordBcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	if !PasswordMatchesHash(string(legacy), "legacy-secret ") {
		t.Fatal("legacy untrimmed password should still match its original hash")
	}
}
