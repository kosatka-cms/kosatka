package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestNewSiteRoundTrip - the installer's config reads back as written,
// odd characters in the password included; an existing file is kept.
func TestNewSiteRoundTrip(t *testing.T) {
	for _, env := range []string{"APP_ENV", "APP_PORT", "DB_DRIVER", "DB_HOST", "DB_PORT", "DB_NAME", "DB_USER", "DB_PASSWORD", "DB_TLS", "SECRETS_KEY", "SESSION_SECRET_KEY", "SESSION_SECURE"} {
		t.Setenv(env, "")
		_ = os.Unsetenv(env)
	}
	n := NewSite{
		Port:          8080,
		DB:            DBConfig{Driver: DriverPostgres, Host: "db.example.com", Port: 5433, Scheme: "site", Username: "kosatka", Password: `p"a: #s\w'd`, TLS: "require"},
		SecretsKey:    "test-secret-key-0123456789abcdef0123456789abcdef",
		SessionKey:    "test-secret-key-fedcba9876543210fedcba9876543210",
		SessionSecure: true,
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := WriteNew(path, n.YAML()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v (%v), want 0600", fi.Mode().Perm(), err)
	}
	cfg, err := LoadPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 || cfg.DB.Driver != DriverPostgres || cfg.DB.Host != "db.example.com" || cfg.DB.Port != 5433 ||
		cfg.DB.Scheme != "site" || cfg.DB.Username != "kosatka" || cfg.DB.Password != n.DB.Password || cfg.DB.TLS != "require" {
		t.Errorf("db read back as %+v", cfg.DB)
	}
	if cfg.SecretsKey != n.SecretsKey || cfg.Session.SecretKey != n.SessionKey || !cfg.Session.Secure || !cfg.IsProd() {
		t.Errorf("keys read back as %q, %q, secure %v, env %q", cfg.SecretsKey, cfg.Session.SecretKey, cfg.Session.Secure, cfg.Env)
	}
	if err := WriteNew(path, []byte("env: local\n")); !errors.Is(err, os.ErrExist) {
		t.Errorf("writing over a config: %v, want os.ErrExist", err)
	}
}

// TestLoadEnv - a config of the environment alone gets the defaults.
func TestLoadEnv(t *testing.T) {
	t.Setenv("APP_PORT", "")
	_ = os.Unsetenv("APP_PORT")
	t.Setenv("DB_NAME", "site")
	cfg, err := LoadEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != DefaultPort || cfg.DB.Scheme != "site" || cfg.DB.Port != 3306 || !cfg.IsProd() {
		t.Errorf("port %d, db %q:%d, env %q", cfg.Port, cfg.DB.Scheme, cfg.DB.Port, cfg.Env)
	}
}
