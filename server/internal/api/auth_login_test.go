package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/projectseven-co-ltd/p7-scanner/server/internal/config"
	"github.com/projectseven-co-ltd/p7-scanner/server/internal/database"
)

func openAPITestDB(t *testing.T) *database.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		dsn = "postgres://p7scanner@localhost:5432/p7scanner?sslmode=disable"
	}
	unlock, err := database.LockAuthTestsDSN(dsn)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	db, err := database.Open(dsn)
	if err != nil {
		unlock()
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		unlock()
	})
	if err := db.ResetUsersForTest(); err != nil {
		t.Fatalf("reset users: %v", err)
	}
	return db
}

func newAuthTestRouter(cfg config.Config, db *database.DB) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handle := newHandler(cfg, db, newHub(logger), newStreamHub(logger), logger)
	r := chi.NewRouter()
	r.Use(handle.withUserContext)
	r.Post("/api/v1/auth/login", handle.handlePasswordLogin)
	r.Post("/api/v1/auth/magic-link", handle.handleRequestMagicLink)
	return r
}

func TestPasswordLoginLifecycle(t *testing.T) {
	db := openAPITestDB(t)
	if err := db.EnsureBootstrapAdmin("admin@example.com", "bootstrap-secret", true); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{AppEnv: "test", AuthPasswordLoginEnabled: true}
	router := newAuthTestRouter(cfg, db)

	login := func(email, password string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"email": email, "password": password})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	rec := login("Admin@Example.COM", "  bootstrap-secret  ")
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = login("admin@example.com", "wrong-password")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", rec.Code)
	}

	disabled := config.Config{AppEnv: "test", AuthPasswordLoginEnabled: false}
	disabledRouter := newAuthTestRouter(disabled, db)
	body, _ := json.Marshal(map[string]string{"email": "admin@example.com", "password": "bootstrap-secret"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	disabledRouter.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disabled login status = %d", rec.Code)
	}
}

func TestMagicLinkRequestDoesNotRemovePassword(t *testing.T) {
	db := openAPITestDB(t)
	if err := db.EnsureBootstrapAdmin("admin@example.com", "bootstrap-secret", true); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{AppEnv: "test", AuthPasswordLoginEnabled: true}
	router := newAuthTestRouter(cfg, db)

	body, _ := json.Marshal(map[string]string{"email": "Admin@Example.COM"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("magic-link status = %d body=%s", rec.Code, rec.Body.String())
	}

	if _, err := db.VerifyUserPassword("admin@example.com", "bootstrap-secret"); err != nil {
		t.Fatalf("password login failed after magic-link request: %v", err)
	}
}
