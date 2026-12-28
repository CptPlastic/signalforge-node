package database

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestEnsureUserByEmailNormalizesAndReusesAccount(t *testing.T) {
	db := openTestDB(t)

	first, err := db.EnsureUserByEmail("  Admin@Example.COM ")
	if err != nil {
		t.Fatal(err)
	}
	if first.Email != "admin@example.com" {
		t.Fatalf("email = %q", first.Email)
	}
	if first.Role != "admin" || first.Status != "active" {
		t.Fatalf("first user = %+v, want active admin", first)
	}

	second, err := db.EnsureUserByEmail("admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("created duplicate user %s vs %s", second.ID, first.ID)
	}

	pending, err := db.EnsureUserByEmail("User@Example.COM")
	if err != nil {
		t.Fatal(err)
	}
	if pending.Email != "user@example.com" || pending.Status != "pending" || pending.Role != "user" {
		t.Fatalf("second account = %+v", pending)
	}
}

func TestEnsureUserByEmailFindsLegacyMixedCaseRow(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().Unix()
	if _, err := db.db.Exec(`
		INSERT INTO users (id, email, role, status, created_at, updated_at)
		VALUES ('usr_legacy', 'Legacy@Example.COM', 'user', 'active', $1, $1)
	`, now); err != nil {
		t.Fatal(err)
	}

	user, err := db.EnsureUserByEmail("legacy@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "usr_legacy" {
		t.Fatalf("got user %s, want legacy mixed-case row", user.ID)
	}
}

func TestPasswordStorageLoginAndMagicLinkDoNotClearHash(t *testing.T) {
	db := openTestDB(t)
	user, err := db.EnsureUserByEmail("owner@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateUserRoleStatus(user.ID, "admin", "active"); err != nil {
		t.Fatal(err)
	}
	updated, err := db.SetUserPassword(user.ID, "  correct-horse  ")
	if err != nil || !updated {
		t.Fatalf("SetUserPassword updated=%v err=%v", updated, err)
	}

	loggedIn, err := db.VerifyUserPassword("Owner@Example.COM", "correct-horse")
	if err != nil {
		t.Fatalf("login with trimmed password: %v", err)
	}
	if loggedIn.ID != user.ID {
		t.Fatalf("logged in as %s", loggedIn.ID)
	}
	if _, err := db.VerifyUserPassword("owner@example.com", "  correct-horse  "); err != nil {
		t.Fatalf("login with surrounding space: %v", err)
	}
	if _, err := db.VerifyUserPassword("owner@example.com", "wrong-password"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("wrong password err = %v", err)
	}

	if _, _, _, err := db.CreateMagicLinkToken("OWNER@example.com", 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("owner@example.com", "correct-horse"); err != nil {
		t.Fatalf("magic-link request cleared password: %v", err)
	}

	stored, found, err := db.GetUserByID(user.ID)
	if err != nil || !found {
		t.Fatalf("GetUserByID found=%v err=%v", found, err)
	}
	if !stored.PasswordConfigured {
		t.Fatal("passwordConfigured should stay true after magic-link request")
	}
}

func TestVerifyUserPasswordAcceptsLegacyUntrimmedHash(t *testing.T) {
	db := openTestDB(t)
	user, err := db.EnsureUserByEmail("legacy-pw@example.com")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := bcrypt.GenerateFromPassword([]byte("legacy-secret "), passwordBcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetUserPasswordHash(user.ID, string(legacy)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("legacy-pw@example.com", "legacy-secret "); err != nil {
		t.Fatalf("legacy untrimmed password should still log in: %v", err)
	}
}

func TestBootstrapAdminIsIdempotentAndDoesNotResetChangedPassword(t *testing.T) {
	db := openTestDB(t)
	if err := db.EnsureBootstrapAdmin("Admin@Local.SignalForge", "bootstrap-secret", false); err != nil {
		t.Fatal(err)
	}
	user, err := db.VerifyUserPassword("admin@local.signalforge", "bootstrap-secret")
	if err != nil {
		t.Fatal(err)
	}
	if user.Role != "admin" || user.Status != "active" {
		t.Fatalf("bootstrap user = %+v", user)
	}

	if _, err := db.SetUserPassword(user.ID, "changed-secret"); err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureBootstrapAdmin("admin@local.signalforge", "bootstrap-secret", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("admin@local.signalforge", "changed-secret"); err != nil {
		t.Fatalf("restart bootstrap overwrote admin-set password: %v", err)
	}
	if _, err := db.VerifyUserPassword("admin@local.signalforge", "bootstrap-secret"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("old bootstrap password still worked after admin change: %v", err)
	}

	if err := db.EnsureBootstrapAdmin("admin@local.signalforge", "bootstrap-secret", true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("admin@local.signalforge", "bootstrap-secret"); err != nil {
		t.Fatalf("explicit bootstrap reset failed: %v", err)
	}
}

func TestBootstrapAdminSetsPasswordWhenMissingAndRepairsUntrimmedHash(t *testing.T) {
	db := openTestDB(t)
	user, err := db.EnsureUserByEmail("boot@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureBootstrapAdmin("boot@example.com", "bootstrap-secret", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("boot@example.com", "bootstrap-secret"); err != nil {
		t.Fatalf("bootstrap should set a missing password: %v", err)
	}

	legacy, err := bcrypt.GenerateFromPassword([]byte("bootstrap-secret "), passwordBcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE users SET password_hash = $2 WHERE id = $1`, user.ID, string(legacy)); err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureBootstrapAdmin("boot@example.com", "bootstrap-secret ", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("boot@example.com", "bootstrap-secret"); err != nil {
		t.Fatalf("bootstrap should repair untrimmed stored hash: %v", err)
	}
}

func TestApprovalDoesNotClearPassword(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.EnsureUserByEmail("admin@example.com"); err != nil {
		t.Fatal(err)
	}
	pending, err := db.EnsureUserByEmail("pending@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetUserPassword(pending.ID, "pending-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("pending@example.com", "pending-secret"); !errors.Is(err, ErrPendingUser) {
		t.Fatalf("pending login err = %v", err)
	}
	if _, err := db.UpdateUserRoleStatus(pending.ID, "user", "active"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyUserPassword("pending@example.com", "pending-secret"); err != nil {
		t.Fatalf("approval cleared password: %v", err)
	}
}
