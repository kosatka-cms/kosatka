//go:build dbintegration

package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// installerFormToken - the installer's forms' token.
var installerFormToken = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// TestWebInstaller - the server with no config file and nothing in the
// environment naming a database serves the web installer: the code (a
// wrong one refused, every page closed without it), the steps in order
// (the database step writes config.yaml, a step's errors keep it), the
// install in the background; then the same process serves the site, the
// administrator signs in with the password chosen, and the server started
// again reads the config written and serves the site. migrate
// -if-installed, run first by the container's start, leaves the empty
// database to the installer and updates the site made.
func TestWebInstaller(t *testing.T) {
	bin := buildApp(t)
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		dir, port := t.TempDir(), freePort(t)
		const code = "TEST-CODE-1234"
		jar, _ := cookiejar.New(nil)
		s := &site{t: t, base: fmt.Sprintf("http://127.0.0.1:%d", port), bin: bin, dir: dir, env: installerEnv(t, port, code),
			client: &http.Client{Jar: jar, Timeout: 30 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
		migrate := func(dir string, env []string, want string) {
			t.Helper()
			cmd := exec.Command(bin, "migrate", "-apply", "-if-installed")
			cmd.Dir, cmd.Env = dir, env
			if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), want) {
				t.Errorf("migrate -apply -if-installed: %v, want %q\n%s", err, want, out)
			}
		}
		migrate(repoRoot(t), siteEnv(t, db, port), "no site in the database yet")
		s.serve()

		do := func(method, path string, form url.Values) (int, string, string) {
			t.Helper()
			req, err := http.NewRequest(method, s.base+path, strings.NewReader(form.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			if method == http.MethodPost {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			resp, err := s.client.Do(req)
			if err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, resp.Header.Get("Location"), string(body)
		}
		expect := func(method, path string, form url.Values, status int, location string) string {
			t.Helper()
			got, loc, body := do(method, path, form)
			if got != status || (location != "" && loc != location) {
				t.Fatalf("%s %s: %d → %q, want %d → %q\n%s", method, path, got, loc, status, location, body)
			}
			return body
		}

		// Closed without the code; the health check answers.
		expect(http.MethodGet, "/", nil, http.StatusSeeOther, "/install")
		expect(http.MethodGet, "/install/language", nil, http.StatusSeeOther, "/install")
		if body := expect(http.MethodGet, "/healthz", nil, http.StatusOK, ""); body != "installing\n" {
			t.Errorf("/healthz: %q", body)
		}
		expect(http.MethodPost, "/install/code", url.Values{"code": {"WRONG-CODE"}}, http.StatusForbidden, "")
		expect(http.MethodGet, "/install?code="+url.QueryEscape(strings.ToLower(code)), nil, http.StatusSeeOther, "/install")
		expect(http.MethodGet, "/install", nil, http.StatusSeeOther, "/install/language")

		page := expect(http.MethodGet, "/install/language", nil, http.StatusOK, "")
		m := installerFormToken.FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no form token:\n%s", page)
		}
		token := m[1]
		form := func(kv ...string) url.Values {
			v := url.Values{"csrf": {token}}
			for i := 0; i+1 < len(kv); i += 2 {
				v.Add(kv[i], kv[i+1])
			}
			return v
		}
		// A later step leads back to the next one; a form without the token
		// is refused.
		expect(http.MethodGet, "/install/review", nil, http.StatusSeeOther, "/install/language")
		expect(http.MethodPost, "/install/language", url.Values{"language": {"en"}}, http.StatusForbidden, "")
		expect(http.MethodPost, "/install/language", form("language", "en"), http.StatusSeeOther, "/install/database")

		driver := "mysql"
		if db.Driver == "pgx" {
			driver = "postgres"
		}
		dbForm := func(password string) url.Values {
			return form("driver", driver, "host", db.Conn.Host, "port", strconv.Itoa(db.Conn.Port), "name", db.Conn.Name,
				"user", db.Conn.User, "password", password, "tls", tlsOff)
		}
		if body := expect(http.MethodPost, "/install/database", dbForm("not-the-password"), http.StatusUnprocessableEntity, ""); !strings.Contains(body, "Can&#39;t connect to the database") {
			t.Errorf("a wrong database password:\n%s", body)
		}
		if _, err := os.Stat(filepath.Join(dir, "config.yaml")); !os.IsNotExist(err) {
			t.Fatalf("a config written for a database that refused: %v", err)
		}
		expect(http.MethodPost, "/install/database", dbForm(db.Conn.Password), http.StatusSeeOther, "/install/check")
		if fi, err := os.Stat(filepath.Join(dir, "config.yaml")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("config.yaml: %v (%v)", fi, err)
		}

		if body := expect(http.MethodGet, "/install/check", nil, http.StatusOK, ""); strings.Contains(body, "is-error") {
			t.Fatalf("the requirements failed:\n%s", body)
		}
		expect(http.MethodPost, "/install/check", form(), http.StatusSeeOther, "/install/site")
		if body := expect(http.MethodPost, "/install/site", form("site_name", "Wizard Site", "base_url", s.base+"/blog"), http.StatusUnprocessableEntity, ""); !strings.Contains(body, "no path after the host") {
			t.Errorf("an address with a path:\n%s", body)
		}
		expect(http.MethodPost, "/install/site", form("site_name", "Wizard Site", "base_url", s.base, "timezone", "Europe/Berlin"), http.StatusSeeOther, "/install/admin")
		expect(http.MethodPost, "/install/admin", form("admin_name", "editor", "admin_email", "editor@example.com",
			"password", "wizard-pass-1", "password_confirm", "wizard-pass-2"), http.StatusUnprocessableEntity, "")
		expect(http.MethodPost, "/install/admin", form("admin_name", "editor", "admin_email", "editor@example.com",
			"password", "wizard-pass-1", "password_confirm", "wizard-pass-1"), http.StatusSeeOther, "/install/content")
		expect(http.MethodPost, "/install/content", form("demo", "", "theme", "", "modules", "choose", "module", "forms", "module", "ratings"),
			http.StatusSeeOther, "/install/review")
		if body := expect(http.MethodGet, "/install/review", nil, http.StatusOK, ""); !strings.Contains(body, "Wizard Site") {
			t.Errorf("the review:\n%s", body)
		}
		expect(http.MethodPost, "/install/run", form(), http.StatusSeeOther, "/install/progress")

		deadline := time.Now().Add(3 * time.Minute)
		for {
			status, loc, body := do(http.MethodGet, "/install/progress", nil)
			if status == http.StatusSeeOther && loc == "/install/done" {
				break
			}
			if status != http.StatusOK || strings.Contains(body, "alert-danger") {
				t.Fatalf("the progress: %d → %q\n%s\n%s", status, loc, body, s.log.String())
			}
			if time.Now().After(deadline) {
				t.Fatalf("the install didn't end:\n%s", body)
			}
			time.Sleep(300 * time.Millisecond)
		}
		if body := expect(http.MethodGet, "/install/done", nil, http.StatusOK, ""); !strings.Contains(body, "Wizard Site") || strings.Contains(body, "install-key") {
			t.Errorf("the last page (a config with its keys written - no key to keep):\n%s", body)
		}

		// The site, in the same process.
		if status, body := s.get("/"); status != http.StatusOK || !strings.Contains(body, "Wizard Site") {
			t.Errorf("the front page: %d", status)
		}
		jar2, _ := cookiejar.New(nil)
		guest := &http.Client{Jar: jar2, Timeout: 30 * time.Second}
		if resp, err := guest.Get(s.base + "/install"); err != nil || resp.StatusCode != http.StatusNotFound {
			t.Errorf("/install for a guest once installed: %v %v", resp, err)
		} else {
			_ = resp.Body.Close()
		}
		s.password = "wizard-pass-1"
		resp := s.post("/login", url.Values{"login": {"editor"}, "pass": {s.password}, "csrf_token": {s.csrf("/login")}})
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("sign-in: %d", resp.StatusCode)
		}
		if status, _ := s.get("/admin/config/modules"); status != http.StatusOK {
			t.Errorf("/admin/config/modules: %d", status)
		}
		var zone, base string
		if err := db.DB.QueryRow(`SELECT timezone, base_url FROM site_information WHERE id = 1`).Scan(&zone, &base); err != nil || zone != "Europe/Berlin" || base != s.base {
			t.Errorf("site information: %q %q (%v)", zone, base, err)
		}
		for name, want := range map[string]bool{"forms": true, "ratings": true, "polls": false} {
			var enabled bool
			if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT enabled FROM modules WHERE name = ?`), name).Scan(&enabled); err != nil || enabled != want {
				t.Errorf("module %s: enabled %v (%v), want %v", name, enabled, err, want)
			}
		}
		s.checkLog()

		// Started again: the config written, the site.
		s.serve()
		if status, body := s.get("/"); status != http.StatusOK || !strings.Contains(body, "Wizard Site") {
			t.Errorf("the front page after a restart: %d", status)
		}
		if status, _ := s.get("/install"); status != http.StatusNotFound {
			t.Errorf("/install after a restart: %d", status)
		}
		s.checkLog()
		migrate(dir, s.env, "migrate: nothing to do")
	})
}

// installerEnv - the environment of a server with no config: none named,
// no database or keys in it; the engine's files from the repository, the
// installation code given.
func installerEnv(t *testing.T, port int, code string) []string {
	t.Helper()
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == "CONFIG_PATH" || name == "APP_PORT" || name == "APP_ENV" || name == "SECRETS_KEY" || name == "INSTALL_CODE" ||
			strings.HasPrefix(name, "DB_") || strings.HasPrefix(name, "SESSION_") || strings.HasPrefix(name, "FILES_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "ENGINE_DIR="+repoRoot(t), "APP_PORT="+strconv.Itoa(port), "INSTALL_CODE="+code)
}
