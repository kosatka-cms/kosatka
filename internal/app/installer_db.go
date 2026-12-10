package app

import (
	"context"
	coreSQL "database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/config"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The database step's TLS choices: the default (encrypted to a remote
// server), off, on without checking the certificate, on checking it.
const (
	tlsDefault = ""
	tlsOff     = "off"
	tlsOn      = "on"
	tlsVerify  = "verify"
)

// dbTLS - the db.tls value of a TLS choice for driver.
func dbTLS(choice, driver string) string {
	postgres := strings.EqualFold(driver, config.DriverPostgres)
	switch choice {
	case tlsOff:
		if postgres {
			return "disable"
		}
		return "false"
	case tlsOn:
		if postgres {
			return "require"
		}
		return "skip-verify"
	case tlsVerify:
		if postgres {
			return "verify-full"
		}
		return "true"
	}
	return ""
}

// databaseData - the database step's fields (the answers, else the
// environment's DB_* values), the database connected and the config
// written once it is done, the config to save when it couldn't be.
func (in *installer) databaseData(data map[string]any) {
	in.mu.Lock()
	defer in.mu.Unlock()
	d := in.ans.DB
	if d.Driver == "" {
		c := in.cfg.DB
		d = installDB{Driver: strings.ToLower(c.Driver), Host: c.Host, Name: c.Scheme, User: c.Username}
		if c.Port != 0 && c.Port != 3306 && c.Port != 5432 {
			d.Port = strconv.Itoa(c.Port)
		}
	}
	if d.Driver != config.DriverPostgres {
		d.Driver = config.DriverMySQL
	}
	d.Password = ""
	data["db"], data["hasPassword"] = d, in.ans.DB.Password != ""
	data["writeTo"] = absPath(in.writeTo)
	if in.db != nil {
		data["connected"], data["wrote"] = describeDB(in.cfg), absPath(in.wrote)
	}
}

// absPath - path made absolute when it can be ("" stays "").
func absPath(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// submitDatabase - the database given: connected to (empty, no site in
// it), then the site's config written with it and new keys; a config that
// can't be written is shown to save by hand (configSaved).
func (in *installer) submitDatabase(r *http.Request) map[string]string {
	ctx := in.requestContext(r)
	in.mu.Lock()
	connected, previous, base := in.db != nil, in.ans.DB.Password, *in.cfg
	in.mu.Unlock()
	if connected {
		return nil
	}
	d := installDB{Driver: r.PostFormValue("driver"), Host: strings.TrimSpace(r.PostFormValue("host")), Port: strings.TrimSpace(r.PostFormValue("port")),
		Name: strings.TrimSpace(r.PostFormValue("name")), User: strings.TrimSpace(r.PostFormValue("user")), Password: r.PostFormValue("password"), TLS: r.PostFormValue("tls")}
	if d.Password == "" {
		d.Password = previous
	}
	in.mu.Lock()
	in.ans.DB = d
	in.mu.Unlock()
	errs := map[string]string{}
	if d.Driver != config.DriverMySQL && d.Driver != config.DriverPostgres {
		errs["driver"] = i18n.T(ctx, "Choose the database server")
	}
	if d.Host == "" {
		errs["host"] = i18n.T(ctx, "Enter the database server's address")
	}
	port := 0
	if d.Port != "" {
		var err error
		if port, err = strconv.Atoi(d.Port); err != nil || port < 1 || port > 65535 {
			errs["port"] = i18n.T(ctx, "A port is a number from 1 to 65535")
		}
	}
	if d.Name == "" {
		errs["name"] = i18n.T(ctx, "Enter the database's name")
	}
	if d.User == "" {
		errs["user"] = i18n.T(ctx, "Enter the database user's name")
	}
	if len(errs) > 0 {
		return errs
	}
	cfg := base
	cfg.DB.Driver, cfg.DB.Host, cfg.DB.Port, cfg.DB.Scheme, cfg.DB.Username, cfg.DB.Password = d.Driver, d.Host, port, d.Name, d.User, d.Password
	cfg.DB.TLS = dbTLS(d.TLS, d.Driver)
	cfg.ApplyDBDefaults()
	db, _, err := openInstallDB(ctx, &cfg.DB)
	if err != nil {
		return map[string]string{"form": dbError(ctx, err)}
	}
	_ = db.Close()

	secrets, session := base.SecretsKey, base.Session.SecretKey
	for _, key := range []*string{&secrets, &session} {
		if strings.TrimSpace(*key) == "" {
			if *key, err = newSecretsKey(); err != nil {
				return map[string]string{"form": err.Error()}
			}
		}
	}
	written := cfg.DB
	written.TLS = dbTLS(d.TLS, d.Driver) // the default stays the default
	written.Port = port
	content := config.NewSite{Port: base.Port, DB: written, SecretsKey: secrets, SessionKey: session, SessionSecure: httputil.IsHTTPS(r)}.YAML()
	if err := config.WriteNew(in.writeTo, content); err != nil {
		in.log.Warn("the installer couldn't write the config", "path", in.writeTo, "error", err)
		return map[string]string{"config": err.Error(), "configContent": string(content)}
	}
	in.log.Info("the installer wrote the config", "path", absPath(in.writeTo))
	if errs := in.useConfig(ctx); errs != nil {
		return errs
	}
	return nil
}

// configSaved - the config the installer couldn't write, saved by hand:
// read and connected to.
func (in *installer) configSaved(w http.ResponseWriter, r *http.Request) {
	if errs := in.useConfig(in.requestContext(r)); errs != nil {
		in.renderPage(w, r, http.StatusUnprocessableEntity, pageDatabase, map[string]any{"errors": errs})
		return
	}
	in.mu.Lock()
	in.done[pageDatabase] = true
	next := in.nextPage()
	in.mu.Unlock()
	http.Redirect(w, r, "/install/"+next, http.StatusSeeOther)
}

// useConfig reads the config at the installer's writeTo (the environment
// over it, as the server will on its next start) and opens its database:
// the installer's config and database from now on.
func (in *installer) useConfig(ctx context.Context) map[string]string {
	cfg, err := config.LoadPath(in.writeTo)
	if err != nil {
		return map[string]string{"form": err.Error()}
	}
	db, drv, err := openInstallDB(ctx, &cfg.DB)
	if err != nil {
		return map[string]string{"form": dbError(ctx, err)}
	}
	in.mu.Lock()
	in.cfg, in.db, in.drv, in.wrote = cfg, db, drv, in.writeTo
	in.mu.Unlock()
	in.srv.useDB(db)
	return nil
}

// errHasSite - the database given has a site already.
var errHasSite = errors.New("the database has a site already")

// dbError - why the database step can't use the database, for its page.
func dbError(ctx context.Context, err error) string {
	if errors.Is(err, errHasSite) {
		return i18n.T(ctx, "The database has a site already: give an empty one. To run that site, start the server with a config that names its database.")
	}
	return i18n.T(ctx, "Can't connect to the database: @error", "@error", err.Error())
}

// openInstallDB opens the database of c for the installer: it answers
// (within its connect timeout) and has no site.
func openInstallDB(ctx context.Context, c *config.DBConfig) (*coreSQL.DB, *sql.Driver, error) {
	db, drv, err := NewEntConn(c)
	if err != nil {
		return nil, nil, err
	}
	timeout := config.Seconds(c.ConnectTimeout)
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	r := migrations.Runner{DB: db, Dialect: sqldialect.Dialect(c.Dialect())}
	installed, err := r.Installed(ctx, migrations.CoreSet)
	if err == nil && installed {
		err = errHasSite
	}
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, drv, nil
}

// describeDB - the site's database, as the pages name it.
func describeDB(cfg *config.Config) string {
	server := "MySQL"
	if cfg.DB.IsPostgres() {
		server = "PostgreSQL"
	}
	return fmt.Sprintf("%s, %s:%d, %s", server, cfg.DB.Host, cfg.DB.Port, cfg.DB.Scheme)
}

// installCheck - a requirement the requirements step checks: OK, a
// warning (the site works, something is worth fixing), an error (the
// install can't go on).
type installCheck struct {
	Label, Detail string
	Level         string
}

// The levels of installCheck.
const (
	checkOK      = "ok"
	checkWarning = "warning"
	checkError   = "error"
)

// checks - the requirements: the database, the config, the session's and
// the secrets' keys, the file directories writable, the styles built.
func (in *installer) checks(ctx context.Context) []installCheck {
	in.mu.Lock()
	cfg, wrote := in.cfg, in.wrote
	in.mu.Unlock()
	out := []installCheck{{Label: i18n.T(ctx, "Database"), Detail: describeDB(cfg) + " - " + i18n.T(ctx, "connected, no site in it"), Level: checkOK}}

	conf := installCheck{Label: i18n.T(ctx, "Config"), Level: checkOK}
	switch path, _ := configPath(); {
	case wrote != "":
		conf.Detail = i18n.T(ctx, "@path, written by the installer: keep it private, it holds the database password and the site's keys", "@path", absPath(wrote))
	case path != "":
		conf.Detail = absPath(path)
	default:
		conf.Detail = i18n.T(ctx, "The environment's settings, no config file")
	}
	out = append(out, conf)

	session := installCheck{Label: i18n.T(ctx, "Session key"), Detail: i18n.T(ctx, "Set"), Level: checkOK}
	if strings.TrimSpace(cfg.Session.SecretKey) == "" {
		key, _ := newSecretsKey()
		session.Level, session.Detail = checkError, i18n.T(ctx, "session.secret_key (SESSION_SECRET_KEY) isn't set: the site doesn't start without it. Set it in the environment or the config and start the server again - a random one: @key", "@key", key)
		if cfg.IsLocal() {
			session.Level, session.Detail = checkWarning, i18n.T(ctx, "session.secret_key (SESSION_SECRET_KEY) isn't set: every start of the server signs everyone out")
		}
	}
	out = append(out, session)

	secrets := installCheck{Label: i18n.T(ctx, "Secrets key"), Detail: i18n.T(ctx, "Set"), Level: checkOK}
	if strings.TrimSpace(cfg.SecretsKey) == "" {
		secrets.Level, secrets.Detail = checkWarning, i18n.T(ctx, "secrets_key (SECRETS_KEY) isn't set: the installer gives you one at the end, for the environment or the config")
	}
	out = append(out, secrets)

	for _, dir := range []struct{ label, path string }{
		{i18n.T(ctx, "Public files"), paths.PublicFilesDir()},
		{i18n.T(ctx, "Private files"), paths.PrivateFilesDir()},
	} {
		if dir.path == "" {
			continue
		}
		c := installCheck{Label: dir.label, Detail: absPath(dir.path), Level: checkOK}
		if err := writable(dir.path); err != nil {
			c.Level, c.Detail = checkError, i18n.T(ctx, "@dir can't be written to: @error", "@dir", absPath(dir.path), "@error", err.Error())
		}
		out = append(out, c)
	}

	styles := installCheck{Label: i18n.T(ctx, "Styles and scripts"), Detail: i18n.T(ctx, "Built"), Level: checkOK}
	if _, err := os.Stat(filepath.Join(paths.StaticDir(), "css", "admin.min.css")); err != nil {
		styles.Level, styles.Detail = checkWarning, i18n.T(ctx, "Not built: the site's pages show without their styles. Build them with scripts/minify_css.sh and scripts/minify_js.sh")
	}
	return append(out, styles)
}

// configPath - the config file the server read ("" - none: the
// environment's settings).
func configPath() (string, bool) {
	path, given := config.Path()
	if _, err := os.Stat(path); err != nil {
		return "", given
	}
	return path, given
}

// writable - dir made when missing and a file written to it.
func writable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".install-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

// submitCheck - on with no error among the requirements.
func (in *installer) submitCheck(r *http.Request) map[string]string {
	ctx := in.requestContext(r)
	for _, c := range in.checks(ctx) {
		if c.Level == checkError {
			return map[string]string{"form": i18n.T(ctx, "Fix the errors above, then check again")}
		}
	}
	return nil
}
