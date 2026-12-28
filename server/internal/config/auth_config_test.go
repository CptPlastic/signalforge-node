package config

import "testing"

func TestLoadTrimsBootstrapPasswordAndEnablesPasswordLogin(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("AUTH_BOOTSTRAP_EMAIL", " Admin@Example.COM ")
	t.Setenv("AUTH_BOOTSTRAP_PASSWORD", "  bootstrap-secret  ")
	t.Setenv("AUTH_PASSWORD_LOGIN_ENABLED", "false")
	t.Setenv("AUTH_BOOTSTRAP_RESET_PASSWORD", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthBootstrapEmail != "admin@example.com" {
		t.Fatalf("email = %q", cfg.AuthBootstrapEmail)
	}
	if cfg.AuthBootstrapPassword != "bootstrap-secret" {
		t.Fatalf("password = %q", cfg.AuthBootstrapPassword)
	}
	if !cfg.AuthPasswordLoginEnabled {
		t.Fatal("bootstrap credentials should enable password login")
	}
	if !cfg.AuthBootstrapResetPassword {
		t.Fatal("expected AUTH_BOOTSTRAP_RESET_PASSWORD to parse")
	}
}

func TestLoadPasswordLoginDisabledWithoutBootstrapOrFlag(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("AUTH_BOOTSTRAP_EMAIL", "")
	t.Setenv("AUTH_BOOTSTRAP_PASSWORD", "")
	t.Setenv("AUTH_PASSWORD_LOGIN_ENABLED", "")
	t.Setenv("AUTH_BOOTSTRAP_RESET_PASSWORD", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthPasswordLoginEnabled {
		t.Fatal("password login should stay off by default")
	}
}
