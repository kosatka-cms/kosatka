package app

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/app/starter"
	"github.com/kosatka-cms/kosatka/internal/domain/accounts"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/themes"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// showPage - a step's page; one not reachable yet leads to the next step.
func (in *installer) showPage(w http.ResponseWriter, r *http.Request) {
	page := r.PathValue("page")
	in.mu.Lock()
	ok, running := in.reachable(page), in.run != nil
	next := in.nextPage()
	in.mu.Unlock()
	switch {
	case running:
		http.Redirect(w, r, "/install/progress", http.StatusSeeOther)
		return
	case !ok:
		http.Redirect(w, r, "/install/"+next, http.StatusSeeOther)
		return
	}
	in.renderPage(w, r, http.StatusOK, page, nil)
}

// submitPage - a step's form: its answers checked and kept, then the
// next step; else the page again with the errors.
func (in *installer) submitPage(w http.ResponseWriter, r *http.Request) {
	page := r.PathValue("page")
	in.mu.Lock()
	ok, running := in.reachable(page), in.run != nil
	in.mu.Unlock()
	if !ok || running {
		http.Redirect(w, r, "/install", http.StatusSeeOther)
		return
	}
	var errs map[string]string
	switch page {
	case pageLanguage:
		errs = in.submitLanguage(r)
	case pageDatabase:
		errs = in.submitDatabase(r)
	case pageCheck:
		errs = in.submitCheck(r)
	case pageSite:
		errs = in.submitSite(r)
	case pageAdmin:
		errs = in.submitAdmin(r)
	case pageContent:
		errs = in.submitContent(r)
	default:
		http.NotFound(w, r)
		return
	}
	if len(errs) > 0 {
		in.renderPage(w, r, http.StatusUnprocessableEntity, page, map[string]any{"errors": errs})
		return
	}
	in.mu.Lock()
	in.done[page] = true
	next := in.nextPage()
	in.mu.Unlock()
	http.Redirect(w, r, "/install/"+next, http.StatusSeeOther)
}

// renderPage - a step's page with its data (and data's: errors, a
// config to save).
func (in *installer) renderPage(w http.ResponseWriter, r *http.Request, status int, page string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	ctx := in.requestContext(r)
	in.mu.Lock()
	ans := in.ans
	in.mu.Unlock()
	data["ans"] = ans
	switch page {
	case pageLanguage:
		in.languageData(ctx, r, data)
	case pageDatabase:
		in.databaseData(data)
		// A config the installer couldn't write: shown to save by hand.
		if errs, ok := data["errors"].(map[string]string); ok && errs["configContent"] != "" {
			data["configContent"], data["configError"] = errs["configContent"], errs["config"]
			delete(data, "errors")
		}
	case pageCheck:
		data["checks"] = in.checks(ctx)
	case pageSite:
		in.mu.Lock()
		siteDone := in.done[pageSite]
		in.mu.Unlock()
		if ans.BaseURL == "" && !siteDone {
			scheme := "http"
			if httputil.IsHTTPS(r) {
				scheme = "https"
			}
			ans.BaseURL = scheme + "://" + r.Host
			data["ans"] = ans
		}
		data["zones"] = sitetime.ZoneOptions(ans.Zone)
	case pageContent:
		in.contentData(ctx, data)
	case pageReview:
		in.reviewData(ctx, data)
	}
	in.render(w, r, status, page, data)
}

// errorsOf - an installInputError as the page's errors by field (another
// error - under "form").
func errorsOf(ctx context.Context, err error) map[string]string {
	var input *installInputError
	if errors.As(err, &input) {
		return map[string]string{input.Field: input.Msg(ctx)}
	}
	return map[string]string{"form": err.Error()}
}

// languageChoice - a language the site can have.
type languageChoice struct {
	Code, Name string
	// Draft - machine translated, not reviewed.
	Draft bool
}

// languageData - the languages: English, the catalog's (its error when it
// can't be read); the one chosen, else the browser's.
func (in *installer) languageData(ctx context.Context, r *http.Request, data map[string]any) {
	choices := []languageChoice{{Code: i18n.SourceLanguage, Name: i18n.NativeName(i18n.SourceLanguage)}}
	if in.packs.CatalogURL() == "" {
		data["noCatalog"] = true
	} else if index, _, err := in.packs.Catalog(ctx, false); err != nil {
		data["catalogError"] = err.Error()
	} else {
		for _, l := range index.Languages {
			choices = append(choices, languageChoice{Code: l.Code, Name: i18n.NativeName(l.Code), Draft: l.Draft})
		}
	}
	slices.SortStableFunc(choices[1:], func(a, b languageChoice) int { return strings.Compare(a.Name, b.Name) })
	in.mu.Lock()
	chosen := in.ans.Lang
	if !in.done[pageLanguage] {
		codes := make([]string, len(choices))
		for i, c := range choices {
			codes[i] = c.Code
		}
		chosen = preferredLanguage(r.Header.Get("Accept-Language"), codes)
	}
	in.mu.Unlock()
	data["languages"], data["chosen"] = choices, chosen
}

// preferredLanguage - the first of the Accept-Language header's languages
// (by their base: "pt-BR" is "pt") among codes, else English.
func preferredLanguage(header string, codes []string) string {
	type pref struct {
		code string
		q    float64
	}
	var prefs []pref
	for _, part := range strings.Split(header, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			} else {
				q = 0
			}
		}
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag != "" && q > 0 {
			prefs = append(prefs, pref{tag, q})
		}
	}
	slices.SortStableFunc(prefs, func(a, b pref) int { return cmp.Compare(b.q, a.q) })
	for _, p := range prefs {
		for _, cand := range []string{p.code, strings.SplitN(p.code, "-", 2)[0]} {
			if slices.Contains(codes, cand) {
				return cand
			}
		}
	}
	return i18n.SourceLanguage
}

// submitLanguage - the language chosen: one not built in downloaded for
// the installer's pages (the site gets it when installed).
func (in *installer) submitLanguage(r *http.Request) map[string]string {
	ctx := in.requestContext(r)
	lang := strings.TrimSpace(r.PostFormValue("language"))
	tr := in.base
	if lang == "" {
		return map[string]string{"language": i18n.T(ctx, "Choose a language")}
	}
	if !slices.Contains(builtInLanguages(), lang) {
		if _, err := in.packs.Download(ctx, lang); err != nil {
			return map[string]string{"language": i18n.T(ctx, "The translation couldn't be downloaded: @error", "@error", err.Error())}
		}
		entries, err := in.packs.PackEntries(ctx)
		if err != nil {
			return map[string]string{"language": err.Error()}
		}
		tr = in.base.WithPacks(entries)
	}
	i18n.SetTranslator(tr)
	in.mu.Lock()
	in.ans.Lang = lang
	in.mu.Unlock()
	return nil
}

// submitSite - the site's name, e-mail, address and time zone.
func (in *installer) submitSite(r *http.Request) map[string]string {
	req := trimRequest(installRequest{SiteName: r.PostFormValue("site_name"), SiteEmail: r.PostFormValue("site_email"),
		BaseURL: r.PostFormValue("base_url"), Timezone: r.PostFormValue("timezone")})
	in.mu.Lock()
	in.ans.SiteName, in.ans.SiteEmail, in.ans.BaseURL, in.ans.Zone = req.SiteName, req.SiteEmail, req.BaseURL, req.Timezone
	in.mu.Unlock()
	if err := checkSite(req); err != nil {
		return errorsOf(in.requestContext(r), err)
	}
	return nil
}

// submitAdmin - the administrator: name, e-mail, password (twice).
func (in *installer) submitAdmin(r *http.Request) map[string]string {
	ctx := in.requestContext(r)
	password, confirm := r.PostFormValue("password"), r.PostFormValue("password_confirm")
	req := trimRequest(installRequest{AdminName: r.PostFormValue("admin_name"), AdminEmail: r.PostFormValue("admin_email"), AdminPassword: password})
	in.mu.Lock()
	in.ans.AdminName, in.ans.AdminEmail = req.AdminName, req.AdminEmail
	in.mu.Unlock()
	errs := map[string]string{}
	if err := checkAdmin(req); err != nil {
		errs = errorsOf(ctx, err)
	}
	if pwErr, confirmErr := accounts.ValidatePassword(ctx, password, confirm); pwErr != "" || confirmErr != "" {
		if pwErr != "" {
			errs["admin-password"] = pwErr
		}
		if confirmErr != "" {
			errs["password-confirm"] = confirmErr
		}
	}
	if len(errs) > 0 {
		return errs
	}
	in.mu.Lock()
	in.ans.AdminPassword = password
	in.mu.Unlock()
	return nil
}

// demoChoice, themeChoice, moduleChoice - the content step's choices.
type demoChoice struct {
	Name, Label, Help string
}

type themeChoice struct {
	Dir, Name, Description, Screenshot string
}

type moduleChoice struct {
	Name, Label, Description string
	Standard, Chosen         bool
	Requires                 []string
}

type moduleChoiceGroup struct {
	Label   string
	Modules []moduleChoice
}

// contentData - the demo sets, the themes, the modules by category.
func (in *installer) contentData(ctx context.Context, data map[string]any) {
	in.mu.Lock()
	ans := in.ans
	in.mu.Unlock()
	demos := []demoChoice{{Name: "", Label: i18n.T(ctx, "No demo content"), Help: i18n.T(ctx, "The front page, the main menu and the content types to start with")}}
	for _, name := range demoSetNames() {
		if name == defaultDemoSet {
			demos = append(demos, demoChoice{Name: name, Label: i18n.T(ctx, "Blog"), Help: i18n.T(ctx, "Articles with covers and comments on the front page, an About page in the main menu")})
			continue
		}
		label := name
		if info, err := themes.LoadInfoFor(name); err == nil && info.Name != "" {
			label = info.Name
		}
		demos = append(demos, demoChoice{Name: name, Label: label, Help: i18n.T(ctx, "The demo content of the @theme theme, in the theme", "@theme", label)})
	}
	data["demos"] = demos

	defaultTheme := ""
	if set, err := starter.Load(); err == nil {
		defaultTheme = set.Site.Theme
	}
	var choices []themeChoice
	if available, err := themes.Available(); err == nil {
		for _, o := range available {
			if o.Dir == "" || !o.Compatible {
				continue
			}
			choices = append(choices, themeChoice{Dir: o.Dir, Name: o.Name, Description: o.Description, Screenshot: o.Screenshot})
			if o.Dir == defaultTheme {
				defaultTheme = o.Name
			}
		}
	}
	data["themes"], data["defaultTheme"] = choices, defaultTheme

	byCat := map[string][]moduleChoice{}
	for _, m := range entity.Modules {
		chosen := m.InstallByDefault
		switch ans.Modules {
		case "all":
			chosen = true
		case "choose":
			chosen = slices.Contains(ans.Chosen, m.Name)
		}
		var requires []string
		for _, req := range m.Requires {
			if rm, ok := entity.ModuleByName(req); ok {
				requires = append(requires, i18n.T(ctx, rm.Label))
			}
		}
		byCat[m.CategoryName()] = append(byCat[m.CategoryName()], moduleChoice{Name: m.Name, Label: i18n.T(ctx, m.Label),
			Description: i18n.T(ctx, m.Description), Standard: m.InstallByDefault, Chosen: chosen, Requires: requires})
	}
	var groups []moduleChoiceGroup
	for _, c := range entity.ModuleCategories() {
		if len(byCat[c.Name]) > 0 {
			groups = append(groups, moduleChoiceGroup{Label: i18n.TC(ctx, entity.ModuleCategoryContext, c.Label), Modules: byCat[c.Name]})
		}
	}
	data["moduleGroups"] = groups
}

// submitContent - the demo set, the theme, the modules: checked as app
// install checks them.
func (in *installer) submitContent(r *http.Request) map[string]string {
	ctx := in.requestContext(r)
	demo, theme, mode := strings.TrimSpace(r.PostFormValue("demo")), strings.TrimSpace(r.PostFormValue("theme")), r.PostFormValue("modules")
	if mode != "all" && mode != "choose" {
		mode = ""
	}
	chosen := r.PostForm["module"]
	in.mu.Lock()
	in.ans.Demo, in.ans.Theme, in.ans.Modules, in.ans.Chosen = demo, theme, mode, chosen
	lang := in.ans.Lang
	in.mu.Unlock()
	var setModules []string
	if demo != "" {
		var err error
		if setModules, _, err = demoSetModules(demo, lang); err != nil {
			return map[string]string{"demo": err.Error()}
		}
	}
	if _, err := installModules(modulesValue(mode, chosen), setModules); err != nil {
		return map[string]string{"modules": err.Error()}
	}
	if theme != "" {
		if _, err := themes.LoadInfoFor(theme); err != nil {
			return map[string]string{"theme": i18n.T(ctx, "The theme can't be used: @error", "@error", err.Error())}
		}
	}
	return nil
}

// modulesValue - app install's -modules for the content step's answer.
func modulesValue(mode string, chosen []string) string {
	switch mode {
	case "all":
		return "all"
	case "choose":
		if len(chosen) == 0 {
			return "none"
		}
		return strings.Join(chosen, ",")
	}
	return ""
}

// request - the answers as app install's request.
func (in *installer) request() installRequest {
	a := in.ans
	return installRequest{SiteName: a.SiteName, SiteEmail: a.SiteEmail, AdminName: a.AdminName, AdminEmail: a.AdminEmail,
		AdminPassword: a.AdminPassword, Language: a.Lang, Demo: a.Demo != "", DemoSet: a.Demo, Theme: a.Theme,
		Modules: modulesValue(a.Modules, a.Chosen), BaseURL: a.BaseURL, Timezone: a.Zone}
}

// reviewData - what will be installed: the modules with the ones they
// need and the demo set's.
func (in *installer) reviewData(ctx context.Context, data map[string]any) {
	in.mu.Lock()
	req, ans, wrote := in.request(), in.ans, in.wrote
	cfg := in.cfg
	in.mu.Unlock()
	data["languageName"] = i18n.NativeName(ans.Lang)
	data["database"] = describeDB(cfg)
	data["wrote"] = wrote
	var setModules []string
	if req.DemoSet != "" {
		setModules, _, _ = demoSetModules(req.DemoSet, ans.Lang)
	}
	chosen, _ := installModules(req.Modules, setModules)
	var names []string
	for _, m := range entity.Modules {
		if chosen[m.Name] {
			names = append(names, i18n.T(ctx, m.Label))
		}
	}
	data["modules"] = names
	data["demoLabel"] = i18n.T(ctx, "No demo content")
	if ans.Demo == defaultDemoSet {
		data["demoLabel"] = i18n.T(ctx, "Blog")
	} else if ans.Demo != "" {
		data["demoLabel"] = ans.Demo
		if info, err := themes.LoadInfoFor(ans.Demo); err == nil && info.Name != "" {
			data["demoLabel"] = info.Name
		}
	}
	data["themeLabel"] = ans.Theme
	if ans.Theme != "" {
		if info, err := themes.LoadInfoFor(ans.Theme); err == nil && info.Name != "" {
			data["themeLabel"] = info.Name
		}
	}
}

// pageOfField - the step a request's field is asked on.
func pageOfField(field string) string {
	switch field {
	case "language":
		return pageLanguage
	case "site-name", "site-email", "base-url", "timezone":
		return pageSite
	case "admin-name", "admin-email", "admin-password":
		return pageAdmin
	}
	return pageContent
}
