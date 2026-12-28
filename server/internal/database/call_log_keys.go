package database

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	// CallLogAPIKeyPrefix distinguishes read-only Call Log keys from source upload keys.
	CallLogAPIKeyPrefix    = "sf_log_"
	callLogAPIKeyBytes     = 32
	callLogAPIKeyPrefixLen = 16
)

// HashCallLogAPIKey returns the SHA-256 hex digest stored for a Call Log API key.
func HashCallLogAPIKey(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// CallLogAPIKeyDisplayPrefix returns the non-secret prefix shown in the console.
func CallLogAPIKeyDisplayPrefix(secret string) string {
	secret = strings.TrimSpace(secret)
	if len(secret) <= callLogAPIKeyPrefixLen {
		return secret
	}
	return secret[:callLogAPIKeyPrefixLen]
}

// IsCallLogAPIKey reports whether a presented credential uses the Call Log key prefix.
func IsCallLogAPIKey(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), CallLogAPIKeyPrefix)
}

func generateCallLogAPIKeySecret() (string, error) {
	b := make([]byte, callLogAPIKeyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return CallLogAPIKeyPrefix + hex.EncodeToString(b), nil
}

func encodeStringSlice(values []string) (string, error) {
	cleaned := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		cleaned = append(cleaned, value)
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func decodeStringSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return []string{}
	}
	if values == nil {
		return []string{}
	}
	return values
}

// CreateCallLogAPIKey stores a hashed read-only key and returns the plaintext secret once.
func (d *DB) CreateCallLogAPIKey(userID, label string, sourceIDs, radioSetIDs []string) (CallLogAPIKey, error) {
	secret, err := generateCallLogAPIKeySecret()
	if err != nil {
		return CallLogAPIKey{}, err
	}
	sourceJSON, err := encodeStringSlice(sourceIDs)
	if err != nil {
		return CallLogAPIKey{}, err
	}
	radioJSON, err := encodeStringSlice(radioSetIDs)
	if err != nil {
		return CallLogAPIKey{}, err
	}

	now := time.Now().Unix()
	key := CallLogAPIKey{
		ID:          randomToken("clk_"),
		UserID:      userID,
		Label:       strings.TrimSpace(label),
		KeyPrefix:   CallLogAPIKeyDisplayPrefix(secret),
		APIKey:      secret,
		SourceIDs:   decodeStringSlice(sourceJSON),
		RadioSetIDs: decodeStringSlice(radioJSON),
		CreatedAt:   now,
	}
	_, err = d.db.Exec(`
		INSERT INTO call_log_api_keys
			(id, user_id, label, key_prefix, key_hash, source_ids, radio_set_ids, created_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8)`,
		key.ID, key.UserID, key.Label, key.KeyPrefix, HashCallLogAPIKey(secret), sourceJSON, radioJSON, now)
	if err != nil {
		return CallLogAPIKey{}, err
	}
	return key, nil
}

// ListCallLogAPIKeys returns a user's keys without secrets. Revoked keys are omitted.
func (d *DB) ListCallLogAPIKeys(userID string) ([]CallLogAPIKey, error) {
	rows, err := d.db.Query(`
		SELECT id, user_id, label, key_prefix, source_ids::text, radio_set_ids::text, created_at, last_used_at, revoked_at
		FROM call_log_api_keys
		WHERE user_id = $1 AND revoked_at = 0
		ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := make([]CallLogAPIKey, 0)
	for rows.Next() {
		key, scanErr := scanCallLogAPIKey(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// RevokeCallLogAPIKey marks a user's key as revoked.
func (d *DB) RevokeCallLogAPIKey(userID, keyID string) (bool, error) {
	result, err := d.db.Exec(`
		UPDATE call_log_api_keys
		SET revoked_at = $1
		WHERE id = $2 AND user_id = $3 AND revoked_at = 0`,
		time.Now().Unix(), keyID, userID)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

// AuthenticateCallLogAPIKey looks up an active key by hash and returns the owning user.
func (d *DB) AuthenticateCallLogAPIKey(secret string) (CallLogAPIKey, User, bool, error) {
	secret = strings.TrimSpace(secret)
	if !IsCallLogAPIKey(secret) {
		return CallLogAPIKey{}, User{}, false, nil
	}
	hash := HashCallLogAPIKey(secret)

	var key CallLogAPIKey
	var sourceJSON, radioJSON, storedHash string
	var user User
	err := d.db.QueryRow(`
		SELECT k.id, k.user_id, k.label, k.key_prefix, k.key_hash, k.source_ids::text, k.radio_set_ids::text,
		       k.created_at, k.last_used_at, k.revoked_at,
		       u.id, u.email, u.role, u.status,
		       COALESCE(u.tx_enabled, FALSE), COALESCE(u.dispatcher_enabled, FALSE),
		       u.created_at, u.updated_at
		FROM call_log_api_keys k
		JOIN users u ON u.id = k.user_id
		WHERE k.key_hash = $1
		  AND k.revoked_at = 0
		  AND u.status = 'active'`, hash).Scan(
		&key.ID, &key.UserID, &key.Label, &key.KeyPrefix, &storedHash, &sourceJSON, &radioJSON,
		&key.CreatedAt, &key.LastUsedAt, &key.RevokedAt,
		&user.ID, &user.Email, &user.Role, &user.Status,
		&user.TxEnabled, &user.DispatcherEnabled, &user.CreatedAt, &user.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CallLogAPIKey{}, User{}, false, nil
		}
		return CallLogAPIKey{}, User{}, false, err
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(storedHash)) != 1 {
		return CallLogAPIKey{}, User{}, false, nil
	}
	key.SourceIDs = decodeStringSlice(sourceJSON)
	key.RadioSetIDs = decodeStringSlice(radioJSON)
	_, _ = d.db.Exec(`UPDATE call_log_api_keys SET last_used_at = $1 WHERE id = $2`, time.Now().Unix(), key.ID)
	return key, user, true, nil
}

type callLogKeyScanner interface {
	Scan(dest ...any) error
}

func scanCallLogAPIKey(scanner callLogKeyScanner) (CallLogAPIKey, error) {
	var key CallLogAPIKey
	var sourceJSON, radioJSON string
	if err := scanner.Scan(
		&key.ID, &key.UserID, &key.Label, &key.KeyPrefix, &sourceJSON, &radioJSON,
		&key.CreatedAt, &key.LastUsedAt, &key.RevokedAt,
	); err != nil {
		return CallLogAPIKey{}, err
	}
	key.SourceIDs = decodeStringSlice(sourceJSON)
	key.RadioSetIDs = decodeStringSlice(radioJSON)
	return key, nil
}

// CallLogAPIKeyHashMatches is a helper for tests that need to compare a stored hash.
func CallLogAPIKeyHashMatches(secret, hash string) bool {
	return subtle.ConstantTimeCompare([]byte(HashCallLogAPIKey(secret)), []byte(hash)) == 1
}
