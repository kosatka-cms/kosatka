package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// NewSite - the config the web installer writes for a new site: the port
// it serves on, its database, the keys it generated, whether the session
// cookies go over HTTPS only. The rest is left to the defaults and the
// environment (docs/reference/configuration.md).
type NewSite struct {
	Port          int
	DB            DBConfig
	SecretsKey    string
	SessionKey    string
	SessionSecure bool
}

// YAML - the config file of the site, with comments.
func (n NewSite) YAML() []byte {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("# The site's config, written by the installer on %s.", time.Now().UTC().Format("2006-01-02"))
	line("# Every setting and its environment variable: docs/reference/configuration.md.")
	line("# It holds the database password and the site's keys: keep it private,")
	line("# and keep a copy of secrets_key with the backups.")
	line("env: prod")
	line("port: %d", n.Port)
	line("db:")
	line("  driver: %s", quote(n.DB.Driver))
	line("  host: %s", quote(n.DB.Host))
	if n.DB.Port != 0 {
		line("  port: %d", n.DB.Port)
	}
	line("  scheme: %s  # the database's name", quote(n.DB.Scheme))
	line("  username: %s", quote(n.DB.Username))
	line("  password: %s", quote(n.DB.Password))
	if n.DB.TLS != "" {
		line("  tls: %s", quote(n.DB.TLS))
	}
	line("# Seals the keys saved in the admin and the two-factor secrets in the")
	line("# database: a site restored from a backup needs the same one.")
	line("secrets_key: %s", quote(n.SecretsKey))
	line("session:")
	line("  secret_key: %s  # signs the session cookies", quote(n.SessionKey))
	line("  secure: %t  # the cookies only over HTTPS", n.SessionSecure)
	return []byte(b.String())
}

// quote - s as a YAML string (JSON's quoting is YAML's).
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// WriteNew writes a config file at path that isn't there: readable by
// its owner only; an existing file is never replaced (os.ErrExist).
func WriteNew(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}
