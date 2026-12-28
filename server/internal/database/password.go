package database

import (
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const passwordBcryptCost = 12

// NormalizeEmail trims space and lowercases an account email so create, lookup,
// magic-link, and password login all hit the same user row.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizePassword trims surrounding space from a password. Internal spaces are
// preserved. Callers that hash or compare passwords must use this same form.
func NormalizePassword(password string) string {
	return strings.TrimSpace(password)
}

func comparePasswordHash(hash, password string) error {
	hash = strings.TrimSpace(hash)
	normalized := NormalizePassword(password)
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(normalized)); err == nil {
		return nil
	}
	// Existing hashes may have been created from an untrimmed password before
	// storage and login used the same normalization.
	if password != normalized {
		if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err == nil {
			return nil
		}
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(normalized))
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(NormalizePassword(password)), passwordBcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// HashPassword hashes a password with the same cost and normalization used at login.
func HashPassword(password string) (string, error) {
	return hashPassword(password)
}

// PasswordMatchesHash reports whether password matches a stored bcrypt hash.
func PasswordMatchesHash(hash, password string) bool {
	return comparePasswordHash(hash, password) == nil
}
