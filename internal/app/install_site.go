package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/config"
	"github.com/kosatka-cms/kosatka/internal/domain/accounts"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/themes"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/sqldialect"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// installRequest - a new site as app install's flags or the web
// installer's form give it.
type installRequest struct {
	SiteName string
	// SiteEmail - the site's e-mail; "" - the administrator's.
	SiteEmail             string
	AdminName, AdminEmail string
	// AdminPassword - the administrator's password; "" - a generated
	// one (installResult.Password).
	AdminPassword string
	// Language - the site's language: its default language and that of
	// the starter content; "" - English.
	Language string
	// TranslationsURL - the catalog a language that isn't built in is
	// downloaded from; "" - translations_catalog_url.
	TranslationsURL string
	// Demo - the demo content of DemoSet ("" - the default set's).
	Demo    bool
	DemoSet string
	// Theme - the site's theme; "" - the demo set's, else the starter's.
	Theme string
	// Modules - the modules the site has (installModules: "" - the
	// standard ones, "all", "none", names separated by commas).
	Modules string
	// BaseURL, Timezone - the site's address and time zone in Site
	// information; "" - not set.
	BaseURL, Timezone string
}

// installInputError - a value of the request install refuses: app
// install exits 2, the web installer shows Msg by the field (Field: the
// app install flag - "site-name", "admin-email"…). Msg - the message in
// ctx's language (English for app install).
type installInputError struct {
	Field string
	Msg   func(ctx context.Context) string
}

func (e *installInputError) Error() string { return e.Field + ": " + e.Msg(context.Background()) }

// inputError - an installInputError of field.
func inputError(field string, msg func(ctx context.Context) string) error {
	return &installInputError{Field: field, Msg: msg}
}

// inputErrorf - an installInputError of field with an untranslated
// message: a value app install's flags give, the web installer offers
// as choices.
func inputErrorf(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return inputError(field, func(context.Context) string { return msg })
}

// errInstalledAlready - the database has the core already: updates go
// through migrate.
var errInstalledAlready = errors.New("the site is installed already (the core is in schema_migrations); updates go through \"migrate\"")

// errPartialInstall - the install failed after the schema: the database
// holds a part of a site and is to be emptied before trying again.
var errPartialInstall = errors.New("the database is installed only in part: start again on an empty one")

// installPlan - a request checked against the database and the build:
// what run installs.
type installPlan struct {
	req  installRequest
	lang string
	// packs - downloads lang (nil - a built-in language).
	packs  *service.InterfaceStrings
	opts   siteOptions
	chosen map[string]bool
	// Skipped - the demo set's modules the build hasn't: their demo
	// content is left out.
	Skipped []string
}

// installStep - a step of an install: a set's schema installed (Name -
// the set, Count - its steps), a module's set left for the Modules page,
// the site's language downloaded (Name - it, Count - its strings), the
// site made (its information, administrator and content).
type installStep struct {
	Kind  string
	Name  string
	Count int
}

// The kinds of installStep.
const (
	stepSchema      = "schema"
	stepSkipped     = "skipped"
	stepTranslation = "translation"
	stepSite        = "site"
)

// installResult - what an install gives back once: the administrator's
// password when it was generated, a secrets key when the config has
// none (to keep in the site's env file).
type installResult struct {
	Password   string
	SecretsKey string
}

// planInstall checks req for a new site on db: the database empty
// (errInstalledAlready), the values given (installInputError), the
// language built in or in the translations catalog, the demo set, the
// modules and the theme known.
func planInstall(ctx context.Context, cfg *config.Config, db *sql.DB, req installRequest) (*installPlan, error) {
	r := migrations.Runner{DB: db, Dialect: sqldialect.Dialect(cfg.DB.Dialect())}
	installed, err := r.Installed(ctx, migrations.CoreSet)
	if err != nil {
		return nil, err
	}
	if installed {
		return nil, errInstalledAlready
	}
	req = trimRequest(req)
	if err := checkRequest(req); err != nil {
		return nil, err
	}
	p := &installPlan{req: req, lang: cmp.Or(strings.ToLower(req.Language), i18n.SourceLanguage)}
	// A language that isn't built in comes from the translations catalog:
	// checked there before anything is installed, downloaded after the
	// schema, before the starter content written in it.
	if langs := builtInLanguages(); !slices.Contains(langs, p.lang) {
		catalogURL := cmp.Or(req.TranslationsURL, cfg.TranslationsCatalogURL)
		if catalogURL == "" {
			return nil, inputErrorf("language", "%q isn't built in (%s): give the translations catalog (-translations <url> or translations_catalog_url)", p.lang, strings.Join(langs, ", "))
		}
		p.packs = installTranslations(db, catalogURL)
		index, _, err := p.packs.Catalog(ctx, false)
		if err != nil {
			return nil, fmt.Errorf("the translations catalog: %w", err)
		}
		if _, ok := index.Language(p.lang); !ok {
			return nil, inputErrorf("language", "unknown language %q: not built in (%s), not in the translations catalog", p.lang, strings.Join(langs, ", "))
		}
	}
	p.opts = siteOptions{theme: req.Theme, password: req.AdminPassword, siteEmail: req.SiteEmail, baseURL: req.BaseURL, timezone: req.Timezone}
	var setModules []string
	if req.Demo || req.DemoSet != "" {
		p.opts.demoSet = cmp.Or(req.DemoSet, defaultDemoSet)
		if setModules, p.Skipped, err = demoSetModules(p.opts.demoSet, p.lang); err != nil {
			return nil, inputErrorf("demo-set", "%v", err)
		}
	}
	if p.chosen, err = installModules(req.Modules, setModules); err != nil {
		return nil, inputErrorf("modules", "%v", err)
	}
	p.opts.modules = p.chosen
	if req.Theme != "" {
		if _, err := themes.LoadInfoFor(req.Theme); err != nil {
			return nil, inputErrorf("theme", "%q: %v", req.Theme, err)
		}
	}
	return p, nil
}

// trimRequest - req with its values' spaces trimmed (the password's
// kept).
func trimRequest(req installRequest) installRequest {
	for _, v := range []*string{&req.SiteName, &req.SiteEmail, &req.AdminName, &req.AdminEmail, &req.Language,
		&req.TranslationsURL, &req.DemoSet, &req.Theme, &req.Modules, &req.Timezone} {
		*v = strings.TrimSpace(*v)
	}
	req.BaseURL = service.NormalizeBaseURL(req.BaseURL)
	return req
}

// checkRequest - the request's own values: the site's (checkSite) and
// the administrator's (checkAdmin).
func checkRequest(req installRequest) error {
	if err := checkSite(req); err != nil {
		return err
	}
	return checkAdmin(req)
}

// translated - a message in ctx's language.
func translated(source string, args ...any) func(ctx context.Context) string {
	return func(ctx context.Context) string { return i18n.T(ctx, source, args...) }
}

// checkSite - the site's name given, its e-mail (when given), address
// and time zone valid.
func checkSite(req installRequest) error {
	switch {
	case req.SiteName == "":
		return inputError("site-name", translated(i18n.N("Enter the site's name")))
	case utf8.RuneCountInString(req.SiteName) > maxSiteNameLength:
		return inputError("site-name", translated(i18n.N("The site's name is longer than @max characters"), "@max", maxSiteNameLength))
	}
	if req.SiteEmail != "" {
		if _, err := mail.ParseAddress(req.SiteEmail); err != nil {
			return inputError("site-email", translated(i18n.N("Enter a valid email address")))
		}
	}
	if !service.ValidBaseURL(req.BaseURL) {
		return inputError("base-url", translated(i18n.N("Enter the site's address as https://example.com: no path after the host")))
	}
	if req.Timezone != "" {
		if _, err := time.LoadLocation(req.Timezone); err != nil {
			return inputError("timezone", translated(i18n.N("Unknown time zone")))
		}
	}
	return nil
}

// checkAdmin - the administrator's name (as a user's) and e-mail given
// and valid, the password (when given) long enough.
func checkAdmin(req installRequest) error {
	switch {
	case req.AdminName == "":
		return inputError("admin-name", translated(i18n.N("Username is required")))
	case !accounts.UsernameRegex.MatchString(req.AdminName):
		return inputError("admin-name", translated(i18n.N("Spaces are allowed; punctuation is not allowed except for periods, hyphens, apostrophes, and underscores")))
	case req.AdminEmail == "":
		return inputError("admin-email", translated(i18n.N("Email address is required")))
	}
	if _, err := mail.ParseAddress(req.AdminEmail); err != nil {
		return inputError("admin-email", translated(i18n.N("Enter a valid email address")))
	}
	if req.AdminPassword != "" && utf8.RuneCountInString(req.AdminPassword) < entity.MinPasswordLength {
		return inputError("admin-password", func(ctx context.Context) string {
			return i18n.Plural(ctx, entity.MinPasswordLength, "Password must be at least @count character", "Password must be at least @count characters")
		})
	}
	return nil
}

// maxSiteNameLength - the longest site name (site_information.site_name).
const maxSiteNameLength = 255

// steps - what run does, in order: each set's schema (or a module's left
// for the Modules page), the language's download, the site.
func (p *installPlan) steps() []installStep {
	var out []installStep
	for _, set := range migrations.Sets() {
		kind := stepSchema
		if set.Name != migrations.CoreSet && !p.chosen[set.Name] {
			kind = stepSkipped
		}
		out = append(out, installStep{Kind: kind, Name: set.Name})
	}
	if p.packs != nil {
		out = append(out, installStep{Kind: stepTranslation, Name: p.lang})
	}
	return append(out, installStep{Kind: stepSite})
}

// run installs the plan on db: the schema of the core and of the chosen
// modules (their install steps), the language when it isn't built in,
// the site with its administrator and starter content (createSite);
// progress is told of each step done (steps' order). An error after the
// schema wraps errPartialInstall; with the administrator made, the
// result has the password still.
func (p *installPlan) run(ctx context.Context, cfg *config.Config, db *sql.DB, drv *entsql.Driver, progress func(installStep)) (installResult, error) {
	if progress == nil {
		progress = func(installStep) {}
	}
	var res installResult
	// The demo covers go to the public files' store.
	if err := setupFiles(cfg.Files); err != nil {
		return res, err
	}
	r := migrations.Runner{DB: db, Dialect: sqldialect.Dialect(cfg.DB.Dialect())}
	// In the site's language: the starter's and the demo's nodes get it.
	ctx = i18n.WithLang(ctx, p.lang)
	schema := false
	for _, step := range p.steps() {
		switch step.Kind {
		case stepSkipped:
			progress(step)
		case stepSchema:
			steps, err := r.Install(ctx, step.Name)
			if err != nil {
				if schema {
					err = fmt.Errorf("%w: %w", errPartialInstall, err)
				}
				return res, fmt.Errorf("%s: %w", step.Name, err)
			}
			schema = true
			step.Count = len(steps)
			progress(step)
		case stepTranslation:
			got, err := p.packs.Download(ctx, p.lang)
			if err != nil {
				return res, fmt.Errorf("the %s translation: %w: %w", p.lang, errPartialInstall, err)
			}
			step.Count = got.Kept
			progress(step)
		case stepSite:
			client := generated.NewClient(generated.Driver(drv))
			password, err := createSite(ctx, r, client, p.req.SiteName, p.req.AdminName, p.req.AdminEmail, p.lang, p.opts)
			if p.req.AdminPassword == "" {
				res.Password = password
			}
			if err != nil {
				return res, fmt.Errorf("%w: %w", errPartialInstall, err)
			}
			progress(step)
		}
	}
	if strings.TrimSpace(cfg.SecretsKey) == "" {
		key, err := newSecretsKey()
		if err != nil {
			return res, err
		}
		res.SecretsKey = key
	}
	return res, nil
}
