package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	coreSQL "database/sql"
	"encoding/hex"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/config"
	"github.com/kosatka-cms/kosatka/internal/domain/assets"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	router "github.com/kosatka-cms/kosatka/internal/http"
	"github.com/kosatka-cms/kosatka/internal/interfaces/middleware"
	"github.com/kosatka-cms/kosatka/internal/modules"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// installer - the web installer: a server whose database has no site yet
// (or that has no database yet) serves it in place of the site. Whoever
// opens it gives the installation code first (the server's log, or
// install_code); then the steps (installerPages) gather what app install's
// flags give - and, with no database named, the database, written to a
// new config file - and the site is installed (planInstall, run) and
// served by the same process (siteServer.start), no restart.
type installer struct {
	srv *siteServer
	log *slog.Logger
	// writeTo - where the database step writes the config ("" - the
	// database is named already, no such step).
	writeTo string
	// key - the process's: signs the cookie of those who gave the code
	// and the forms' token; code - the installation code, normalized.
	key  []byte
	code string
	mux  *http.ServeMux
	// tries - the wrong codes, by client.
	tries attempts

	mu  sync.Mutex
	cfg *config.Config
	db  *coreSQL.DB
	drv *sql.Driver
	// wrote - the config file the database step wrote ("" - none).
	wrote string
	ans   installAnswers
	done  map[string]bool
	// base - the translator of the engine's strings and the modules'
	// catalogs; packs - the translations catalog, its language downloaded
	// into memory for the installer's pages.
	base  *i18n.Translator
	packs *service.InterfaceStrings
	run   *installRun
	// site - the site's handler once it is installed and started.
	site http.Handler
}

// installAnswers - what the steps gathered.
type installAnswers struct {
	Lang                                 string
	DB                                   installDB
	SiteName, SiteEmail, BaseURL, Zone   string
	AdminName, AdminEmail, AdminPassword string
	// Demo - the demo set ("" - none); Theme - "" the default.
	Demo, Theme string
	// Modules - "" the standard ones, "all", or "choose" (Chosen).
	Modules string
	Chosen  []string
}

// installDB - the database step's answers.
type installDB struct {
	Driver, Host, Port, Name, User, Password, TLS string
}

// The installer's pages, in their order (installerPages).
const (
	pageLanguage = "language"
	pageDatabase = "database"
	pageCheck    = "check"
	pageSite     = "site"
	pageAdmin    = "admin"
	pageContent  = "content"
	pageReview   = "review"
)

// installCookie - the cookie of those who gave the installation code.
const installCookie = "kosatka_install"

// newInstaller - the installer of srv's site: cfg its config, writeTo
// where the database step writes the config file ("" - db is the site's
// database, opened). Its code is logged (unless install_code gives it).
func newInstaller(srv *siteServer, cfg *config.Config, writeTo string, db *coreSQL.DB, drv *sql.Driver) (*installer, error) {
	in := &installer{srv: srv, log: srv.log.With("component", "installer"), writeTo: writeTo, cfg: cfg, db: db, drv: drv,
		done: map[string]bool{}, ans: installAnswers{Lang: i18n.SourceLanguage}}
	in.key = make([]byte, 32)
	if _, err := rand.Read(in.key); err != nil {
		return nil, err
	}
	code := normalizeCode(cfg.InstallCode)
	given := code != ""
	if given && len(code) < minInstallCodeLength {
		in.log.Error("install_code (INSTALL_CODE) is too short: a random code instead", "min", minInstallCodeLength)
		given = false
	}
	if !given {
		var err error
		if code, err = newInstallCode(); err != nil {
			return nil, err
		}
	}
	in.code = code
	base, err := i18n.Load(modules.Catalogs()...)
	if err != nil {
		return nil, err
	}
	in.base = base
	i18n.SetTranslator(base)
	sources, _ := interfaceSources()
	in.packs = service.NewInterfaceStrings(nil, sources)
	in.packs.SetPacks(&memoryPacks{}, cfg.TranslationsCatalogURL, builtInLanguages())

	in.mux = http.NewServeMux()
	router.RegisterStaticRoutes(in.mux)
	in.mux.HandleFunc("GET "+middleware.HealthPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("installing\n"))
	})
	in.mux.HandleFunc("GET /install", in.index)
	in.mux.HandleFunc("POST /install/code", in.enterCode)
	in.mux.HandleFunc("GET /install/{page}", in.guard(in.showPage))
	in.mux.HandleFunc("POST /install/{page}", in.guard(in.submitPage))
	in.mux.HandleFunc("POST /install/database/saved", in.guard(in.configSaved))
	in.mux.HandleFunc("POST /install/run", in.guard(in.startRun))
	in.mux.HandleFunc("POST /install/retry", in.guard(in.retry))
	in.mux.HandleFunc("GET /install/progress", in.guard(in.progress))
	in.mux.HandleFunc("GET /install/done", in.guard(in.finished))
	in.mux.HandleFunc("/", in.elsewhere)

	// The site's address when the config has it, else this machine's.
	origin := strings.TrimSuffix(cfg.PublicBaseURL, "/")
	if origin == "" {
		origin = fmt.Sprintf("http://localhost:%d", cfg.Port)
	}
	link := origin + "/install?code=" + displayCode(code)
	if given {
		in.log.Warn("The site isn't installed: open /install on its address and give the code of install_code (INSTALL_CODE)", "url", origin+"/install")
	} else {
		in.log.Warn("The site isn't installed: open /install on its address and give the code", "code", displayCode(code), "url", link)
		if cfg.Log.Format != config.LogFormatJSON {
			fmt.Fprintf(os.Stderr, "\n  The site isn't installed yet. To install it, open in a browser\n    %s\n  (or /install on the site's address, with the code %s).\n\n", link, displayCode(code))
		}
	}
	return in, nil
}

func (in *installer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	site := in.site
	in.mu.Unlock()
	// Installed: the site; the progress page (it leads on) and the last
	// one for the one who installed it.
	ending := (r.URL.Path == "/install/done" || r.URL.Path == "/install/progress") && in.authorized(r)
	if site != nil && !ending {
		site.ServeHTTP(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	in.mux.ServeHTTP(w, r)
}

// elsewhere - any other address while the site isn't installed: a page
// leads to the installer, anything else waits for it.
func (in *installer) elsewhere(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		http.Redirect(w, r, "/install", http.StatusSeeOther)
		return
	}
	http.Error(w, "The site isn't installed yet.", http.StatusServiceUnavailable)
}

// index - the installer's address: the code asked for (the link in the
// log gives it), else the first step not done.
func (in *installer) index(w http.ResponseWriter, r *http.Request) {
	if code := r.URL.Query().Get("code"); code != "" {
		in.checkCode(w, r, code)
		return
	}
	if !in.authorized(r) {
		in.render(w, r, http.StatusOK, "code", nil)
		return
	}
	in.mu.Lock()
	next := in.nextPage()
	in.mu.Unlock()
	http.Redirect(w, r, "/install/"+next, http.StatusSeeOther)
}

// enterCode - the code given in the form.
func (in *installer) enterCode(w http.ResponseWriter, r *http.Request) {
	in.checkCode(w, r, r.PostFormValue("code"))
}

// checkCode lets the client in with the right code (its cookie), counts
// a wrong one (too many - refused for a while).
func (in *installer) checkCode(w http.ResponseWriter, r *http.Request, code string) {
	ip, now := httputil.ClientIP(r), time.Now()
	if !in.tries.allow(ip, now) {
		in.render(w, r, http.StatusTooManyRequests, "code", map[string]any{"error": i18n.N("Too many wrong codes: try again in a few minutes.")})
		return
	}
	if !hmac.Equal([]byte(normalizeCode(code)), []byte(in.code)) {
		in.tries.fail(ip, now)
		in.log.Warn("a wrong installation code", "ip", ip)
		in.render(w, r, http.StatusForbidden, "code", map[string]any{"error": i18n.N("The code is wrong.")})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: installCookie, Value: in.sign("cookie"), Path: "/install", HttpOnly: true,
		Secure: httputil.IsHTTPS(r), SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/install", http.StatusSeeOther)
}

// authorized - the client gave the code.
func (in *installer) authorized(r *http.Request) bool {
	c, err := r.Cookie(installCookie)
	return err == nil && hmac.Equal([]byte(c.Value), []byte(in.sign("cookie")))
}

// guard - h for those who gave the code; a form's token checked too.
func (in *installer) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !in.authorized(r) {
			http.Redirect(w, r, "/install", http.StatusSeeOther)
			return
		}
		if r.Method == http.MethodPost && !hmac.Equal([]byte(r.PostFormValue("csrf")), []byte(in.sign("form"))) {
			http.Error(w, "The form is out of date: open the installer again.", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// sign - what's signed with the process's key, in hex.
func (in *installer) sign(what string) string {
	m := hmac.New(sha256.New, in.key)
	m.Write([]byte(what))
	return hex.EncodeToString(m.Sum(nil))
}

// navPage - a step in the installer's list.
type navPage struct {
	Key, Label    string
	Number        int
	Done, Current bool
	// Open - it can be opened (done, or the next one).
	Open bool
}

// pages - the steps, in order: the database's when the installer asks for
// it.
func (in *installer) pages() []string {
	out := []string{pageLanguage}
	if in.writeTo != "" {
		out = append(out, pageDatabase)
	}
	return append(out, pageCheck, pageSite, pageAdmin, pageContent, pageReview)
}

// nextPage - the first step not done.
func (in *installer) nextPage() string {
	pages := in.pages()
	for _, p := range pages {
		if !in.done[p] {
			return p
		}
	}
	return pages[len(pages)-1]
}

// reachable - page can be opened: it is a step, the ones before it done.
func (in *installer) reachable(page string) bool {
	pages := in.pages()
	i := slices.Index(pages, page)
	return i >= 0 && i <= slices.Index(pages, in.nextPage())
}

// pageLabels - the steps' names.
var pageLabels = map[string]string{
	pageLanguage: i18n.N("Language"),
	pageDatabase: i18n.N("Database"),
	pageCheck:    i18n.N("Requirements"),
	pageSite:     i18n.N("Site"),
	pageAdmin:    i18n.N("Administrator"),
	pageContent:  i18n.N("Content"),
	pageReview:   i18n.N("Install"),
}

// nav - the list of steps, current the one shown.
func (in *installer) nav(current string) []navPage {
	next := in.nextPage()
	var out []navPage
	reached := true
	for i, p := range in.pages() {
		out = append(out, navPage{Key: p, Label: pageLabels[p], Number: i + 1, Done: in.done[p], Current: p == current, Open: reached && in.run == nil})
		if p == next {
			reached = false
		}
	}
	return out
}

// lang - the installer's language: the one chosen.
func (in *installer) lang() string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.ans.Lang
}

// render writes the installer's page name (web/templates/install/<name>.html
// in its layout) with data; the common keys added.
func (in *installer) render(w http.ResponseWriter, r *http.Request, status int, name string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	lang := in.lang()
	data["csrf"] = in.sign("form")
	data["page"] = name
	if _, ok := data["nav"]; !ok && in.authorized(r) {
		in.mu.Lock()
		data["nav"] = in.nav(name)
		in.mu.Unlock()
	}
	dir, err := paths.TemplatesDir()
	if err != nil {
		httputil.InternalServerError(w, err)
		return
	}
	tr := i18n.Current()
	fm := template.FuncMap{
		"t": func(source string, args ...any) template.HTML {
			return template.HTML(tr.T(lang, "", source, args...))
		},
		"tc": func(msgctx, source string, args ...any) template.HTML {
			return template.HTML(tr.T(lang, msgctx, source, args...))
		},
		"plural": func(count int, singular, plural string, args ...any) template.HTML {
			return template.HTML(tr.Plural(lang, "", count, singular, plural, args...))
		},
		"lang":   func() string { return lang },
		"join":   strings.Join,
		"static": func(p string) string { return "/static/" + strings.TrimPrefix(p, "/") + "?v=" + assets.Version() },
	}
	tmpl, err := template.New("layout.html").Funcs(fm).ParseFiles(
		filepath.Join(dir, "install", "layout.html"), filepath.Join(dir, "install", name+".html"))
	if err != nil {
		httputil.InternalServerError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tmpl.Execute(w, data); err != nil {
		in.log.Error("rendering the installer's page", "page", name, "error", err)
	}
}

// requestContext - r's context in the installer's language.
func (in *installer) requestContext(r *http.Request) context.Context {
	return i18n.WithLang(r.Context(), in.lang())
}

// The installation code: minInstallCodeLength characters at least (a
// given one), installCodeAlphabet's letters and digits in groups of four
// (a random one: 80 bits).
const (
	minInstallCodeLength = 8
	installCodeAlphabet  = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	installCodeLength    = 16
)

// newInstallCode - a random installation code.
func newInstallCode() (string, error) {
	b := make([]byte, installCodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = installCodeAlphabet[int(b[i])%len(installCodeAlphabet)]
	}
	return string(b), nil
}

// normalizeCode - code as compared: upper case, without the spaces and
// dashes one types or copies.
func normalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r':
			return -1
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		}
		return r
	}, code)
}

// displayCode - a random code in groups of four (a given one as it is).
func displayCode(code string) string {
	if len(code) != installCodeLength || strings.Trim(code, installCodeAlphabet) != "" {
		return code
	}
	return code[0:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:16]
}

// attempts - the wrong installation codes, by client: maxCodeTries in
// codeTriesWindow, then refused until the oldest is out of it.
type attempts struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

const (
	maxCodeTries    = 10
	codeTriesWindow = 10 * time.Minute
)

// recent - ip's wrong codes in the window ending at now.
func (a *attempts) recent(ip string, now time.Time) []time.Time {
	return slices.DeleteFunc(a.m[ip], func(t time.Time) bool { return now.Sub(t) > codeTriesWindow })
}

func (a *attempts) allow(ip string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		return true
	}
	a.m[ip] = a.recent(ip, now)
	return len(a.m[ip]) < maxCodeTries
}

func (a *attempts) fail(ip string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		a.m = map[string][]time.Time{}
	}
	// The clients gone quiet forgotten: the map stays small.
	for k := range a.m {
		if k != ip && len(a.recent(k, now)) == 0 {
			delete(a.m, k)
		}
	}
	a.m[ip] = append(a.recent(ip, now), now)
}

// memoryPacks - the installer's downloaded translation, kept in memory
// (there is no database yet): entity.InterfacePackRepository.
type memoryPacks struct {
	mu      sync.Mutex
	packs   []entity.InterfacePack
	strings []entity.InterfaceString
}

func (m *memoryPacks) Packs(context.Context) ([]entity.InterfacePack, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.packs), nil
}

func (m *memoryPacks) Strings(context.Context) ([]entity.InterfaceString, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.strings), nil
}

func (m *memoryPacks) Install(_ context.Context, p entity.InterfacePack, strs []entity.InterfaceString) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.packs = append(slices.DeleteFunc(m.packs, func(x entity.InterfacePack) bool { return x.Lang == p.Lang }), p)
	m.strings = append(slices.DeleteFunc(m.strings, func(x entity.InterfaceString) bool { return x.Lang == p.Lang }), strs...)
	return nil
}

func (m *memoryPacks) Delete(_ context.Context, lang string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.packs = slices.DeleteFunc(m.packs, func(x entity.InterfacePack) bool { return x.Lang == lang })
	m.strings = slices.DeleteFunc(m.strings, func(x entity.InterfaceString) bool { return x.Lang == lang })
	return nil
}
