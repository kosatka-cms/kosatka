package admin

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/internal/transfer"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Settings transfer (/admin/config/settings-transfer): the site's settings
// downloaded as a file; another site's file uploaded, compared with this
// one section by section, and applied in the background
// (settingsrun.Runs, internal/transfer).

// settingsSections - the sections as the pages list them: what the site is
// made of first, who may do what last.
var settingsSections = []string{
	transfer.SectionContentTypes, transfer.SectionVocabularies, transfer.SectionViews, transfer.SectionMenus,
	transfer.SectionBlocks, transfer.SectionImageStyles, transfer.SectionTextFormats, transfer.SectionDateFormats,
	transfer.SectionSEO, transfer.SectionBreadcrumbs, transfer.SectionSearch, transfer.SectionProfileFields,
	transfer.SectionFrontPage, transfer.SectionRoles,
}

// settingsChoice - a section, or a vocabulary whose terms go too, to choose
// for the file: Count - how many it has, in words.
type settingsChoice struct {
	Name, Label, Count string
}

// transferData - the data every page of the transfer has; title - the
// page's, as the breadcrumbs show it.
func (c *Controller) transferData(r *http.Request, st settingsrun.State, title string) map[string]any {
	ctx := r.Context()
	data := c.getAdminData(r)
	data["title"] = title
	data["pageSEO"] = entity.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", title)}
	data["url"] = settingsrun.PagePath
	data["state"] = st
	data["running"] = st.Stage == settingsrun.StageRunning
	return data
}

// transferState - the state of the transfer; false - it can't be read, the
// answer is sent.
func (c *Controller) transferState(w http.ResponseWriter, r *http.Request) (settingsrun.State, bool) {
	st, err := c.settingsRuns.State()
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading the state of the settings transfer")
		return st, false
	}
	return st, true
}

// SettingsTransferPage handles GET /admin/config/settings-transfer: a file
// to upload, this site's to download.
func (c *Controller) SettingsTransferPage(w http.ResponseWriter, r *http.Request) {
	c.renderTransferPage(w, r, http.StatusOK, nil)
}

// renderTransferPage renders the first page, with what went wrong with the
// request (problem), if anything.
func (c *Controller) renderTransferPage(w http.ResponseWriter, r *http.Request, status int, problem error) {
	ctx := r.Context()
	st, ok := c.transferState(w, r)
	if !ok {
		return
	}
	f, err := c.settingsRuns.Read(ctx, transfer.ReadOptions{AllTerms: true})
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading the site's settings")
		return
	}
	data := c.transferData(r, st, i18n.T(ctx, "Settings transfer"))
	data["sections"] = sectionChoices(ctx, f)
	data["vocabularies"] = vocabularyChoices(ctx, f)
	if problem != nil {
		data["problems"] = errorTexts(ctx, problem)
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	c.RenderOrFail(w, r, "admin/config/settings_transfer.html", data)
}

// errorTexts - the messages of an error in the request's language: of a
// file with several mistakes - each.
func errorTexts(ctx context.Context, err error) []string {
	var messages transfer.Messages
	if !errors.As(err, &messages) {
		messages = transfer.Messages{err}
	}
	return sentences(messages.Texts(ctx))
}

// sectionChoices - the sections of f, the site's settings, to choose from.
func sectionChoices(ctx context.Context, f *transfer.File) []settingsChoice {
	counts := map[string]string{
		transfer.SectionContentTypes: i18n.Plural(ctx, len(f.ContentTypes), "@count type", "@count types") + ", " +
			i18n.Plural(ctx, len(f.Fields), "@count field", "@count fields"),
	}
	for section, n := range map[string]int{
		transfer.SectionVocabularies:  len(f.Vocabularies),
		transfer.SectionViews:         len(f.ViewDisplays),
		transfer.SectionMenus:         len(f.Menus),
		transfer.SectionBlocks:        len(f.BlockPlacements),
		transfer.SectionImageStyles:   len(f.ImageStyles),
		transfer.SectionTextFormats:   len(f.TextFormats),
		transfer.SectionDateFormats:   len(f.DateFormats),
		transfer.SectionSEO:           len(f.SEOTemplates) + len(f.SEORules),
		transfer.SectionBreadcrumbs:   len(f.Breadcrumbs),
		transfer.SectionProfileFields: len(f.ProfileFields),
		transfer.SectionRoles:         len(f.Roles),
	} {
		counts[section] = strconv.Itoa(n)
	}
	out := make([]settingsChoice, len(settingsSections))
	for i, s := range settingsSections {
		out[i] = settingsChoice{Name: s, Label: transfer.SectionLabel(ctx, s), Count: counts[s]}
	}
	return out
}

// vocabularyChoices - the vocabularies of f that have terms.
func vocabularyChoices(ctx context.Context, f *transfer.File) []settingsChoice {
	var out []settingsChoice
	for _, v := range f.Vocabularies {
		if n := len(v.Terms); n > 0 {
			out = append(out, settingsChoice{Name: v.Name, Label: v.Label, Count: i18n.Plural(ctx, n, "@count term", "@count terms")})
		}
	}
	slices.SortStableFunc(out, func(a, b settingsChoice) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return out
}

// errNoSections - the form was sent with nothing chosen.
var errNoSections = i18n.Errorf("Choose at least one section.")

// knownSections - those of names that are sections.
func knownSections(names []string) []string {
	return slices.DeleteFunc(slices.Clone(transfer.Sections()), func(s string) bool { return !slices.Contains(names, s) })
}

// SettingsTransferExport handles GET
// /admin/config/settings-transfer/export: the sections named (section),
// with the terms of no vocabulary, of those named (vocabulary) or of all
// (terms: none, chosen, all), as a file.
func (c *Controller) SettingsTransferExport(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	opts := transfer.ReadOptions{Sections: knownSections(q["section"])}
	if len(opts.Sections) == 0 {
		c.renderTransferPage(w, r, http.StatusUnprocessableEntity, errNoSections)
		return
	}
	switch q.Get("terms") {
	case "all":
		opts.AllTerms = true
	case "chosen":
		opts.Terms = q["vocabulary"]
	}
	var buf bytes.Buffer
	f, err := c.settingsRuns.Read(ctx, opts)
	if err == nil {
		err = f.Write(&buf)
	}
	if err != nil {
		c.LogFailure(err, "error exporting the site's settings")
		c.renderTransferPage(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	settingsFileHeaders(w, siteFileName(r.Host)+"-settings-"+time.Now().Format("20060102-1504")+".yaml")
	_, _ = w.Write(buf.Bytes())
}

// siteFileName - the request's host as a part of a file's name.
func siteFileName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.Trim(strings.Map(func(r rune) rune {
		if r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, host), "-.")
}

// settingsFileHeaders - the headers of a file of settings to save.
func settingsFileHeaders(w http.ResponseWriter, name string) {
	h := w.Header()
	h.Set("Content-Type", "application/yaml; charset=utf-8")
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	h.Set("Cache-Control", "no-store")
}

// SettingsTransferUpload handles POST /admin/config/settings-transfer/file:
// the file taken, its comparison shown.
func (c *Controller) SettingsTransferUpload(w http.ResponseWriter, r *http.Request) {
	file, header, err := r.FormFile("file")
	switch {
	case errors.Is(err, http.ErrMissingFile):
		err = settingsrun.ErrNoFile
	case err != nil:
		c.LogFailure(err, "error reading an uploaded file of settings")
		err = settingsrun.ErrUpload
	default:
		err = c.settingsRuns.Upload(header.Filename, file)
		_ = file.Close()
	}
	if err != nil {
		if !i18n.IsUserError(err) {
			c.LogFailure(err, "error taking a file of settings")
		}
		c.renderTransferPage(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	http.Redirect(w, r, settingsrun.PagePath+"/compare", http.StatusSeeOther)
}

// SettingsTransferCompare handles GET
// /admin/config/settings-transfer/compare: what applying the sections
// chosen (section, once chosen is sent; every one but the roles at first)
// would change. Nothing is changed by it.
func (c *Controller) SettingsTransferCompare(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	st, ok := c.transferState(w, r)
	if !ok {
		return
	}
	var chosen []string
	if q.Get("chosen") == "1" {
		chosen = knownSections(q["section"])
	} else {
		chosen = slices.DeleteFunc(slices.Clone(st.Sections), func(s string) bool { return s == transfer.SectionRoles })
	}
	c.renderTransferComparison(w, r, chosen, http.StatusOK, nil)
}

// renderTransferComparison renders the comparison of the sections chosen,
// with why it is shown again (problem), if it is.
func (c *Controller) renderTransferComparison(w http.ResponseWriter, r *http.Request, chosen []string, status int, problem error) {
	ctx := r.Context()
	st, ok := c.transferState(w, r)
	if !ok {
		return
	}
	if st.Stage == settingsrun.StageRunning {
		http.Redirect(w, r, settingsrun.PagePath+"/result", http.StatusSeeOther)
		return
	}
	if !st.HasFile {
		http.Redirect(w, r, settingsrun.PagePath, http.StatusSeeOther)
		return
	}
	plan := &transfer.Plan{}
	if chosen = slices.DeleteFunc(chosen, func(s string) bool { return !st.Has(s) }); len(chosen) > 0 {
		var err error
		if plan, st, err = c.settingsRuns.Compare(ctx, chosen); err != nil {
			if !i18n.IsUserError(err) {
				c.LogFailure(err, "error comparing settings")
			}
			c.renderTransferPage(w, r, http.StatusUnprocessableEntity, err)
			return
		}
	}
	data := c.transferData(r, st, i18n.T(ctx, "Comparison of settings"))
	data["comparison"] = newSettingsComparison(ctx, plan, st, chosen)
	if problem != nil {
		data["problem"] = i18n.ErrorText(ctx, problem)
	} else if st.Error != "" && st.Stage == settingsrun.StageUploaded {
		data["problem"] = st.Error
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	c.RenderOrFail(w, r, "admin/config/settings_transfer_compare.html", data)
}

// SettingsTransferApply handles POST
// /admin/config/settings-transfer/apply: the sections chosen applied, as
// the comparison sent with them (id, fingerprint) told.
func (c *Controller) SettingsTransferApply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	cfg := settingsrun.StartConfig{
		ID: r.PostForm.Get("id"), Fingerprint: r.PostForm.Get("fingerprint"), Sections: knownSections(r.PostForm["section"]),
		Lang: i18n.FromContext(ctx),
	}
	cfg.UserID, _ = c.authService.GetUserID(r)
	if err := c.settingsRuns.Start(ctx, cfg); err != nil {
		if !i18n.IsUserError(err) {
			c.LogFailure(err, "error applying settings")
		}
		c.renderTransferComparison(w, r, cfg.Sections, http.StatusUnprocessableEntity, err)
		return
	}
	http.Redirect(w, r, settingsrun.PagePath+"/result", http.StatusSeeOther)
}

// SettingsTransferStatus handles GET
// /admin/config/settings-transfer/status: whether the settings are being
// applied and how far it is, for the page's script.
func (c *Controller) SettingsTransferStatus(w http.ResponseWriter, r *http.Request) {
	st, err := c.settingsRuns.State()
	if err != nil {
		c.LogFailure(err, "error reading the state of the settings transfer")
		httputil.JSONError(w, i18n.ErrorText(r.Context(), err), http.StatusInternalServerError)
		return
	}
	httputil.JSON(w, map[string]any{"running": st.Stage == settingsrun.StageRunning, "done": st.Done, "total": st.Total}, http.StatusOK)
}

// SettingsTransferResult handles GET
// /admin/config/settings-transfer/result: the run under way, or what came
// of the last one.
func (c *Controller) SettingsTransferResult(w http.ResponseWriter, r *http.Request) {
	st, ok := c.transferState(w, r)
	if !ok {
		return
	}
	switch st.Stage {
	case settingsrun.StageUploaded:
		// Not applied yet, or the site has changed since the comparison:
		// here is another, of the sections chosen for it.
		to := settingsrun.PagePath + "/compare"
		if len(st.Chosen) > 0 {
			to += "?" + url.Values{"chosen": {"1"}, "section": st.Chosen}.Encode()
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	case "":
		http.Redirect(w, r, settingsrun.PagePath, http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	data := c.transferData(r, st, i18n.T(ctx, "Settings applied"))
	data["refused"] = refusedRows(ctx, st)
	data["leftOut"] = leftOutRows(ctx, st.LeftOut)
	c.RenderOrFail(w, r, "admin/config/settings_transfer_result.html", data)
}

// SettingsTransferBefore handles GET
// /admin/config/settings-transfer/before: the settings as they were before
// the last file was applied.
func (c *Controller) SettingsTransferBefore(w http.ResponseWriter, r *http.Request) {
	f, name, err := c.settingsRuns.Before()
	if errors.Is(err, settingsrun.ErrNoFile) {
		c.RenderNotFound(w, r)
		return
	}
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading the settings as they were")
		return
	}
	defer func() { _ = f.Close() }()
	settingsFileHeaders(w, siteFileName(r.Host)+"-"+name)
	http.ServeContent(w, r, "", time.Time{}, f)
}

// SettingsTransferReset handles POST
// /admin/config/settings-transfer/reset: the uploaded file deleted.
func (c *Controller) SettingsTransferReset(w http.ResponseWriter, r *http.Request) {
	if err := c.settingsRuns.Reset(); err != nil {
		if !i18n.IsUserError(err) {
			c.LogFailure(err, "error deleting the uploaded file of settings")
		}
		c.renderTransferPage(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	http.Redirect(w, r, settingsrun.PagePath, http.StatusSeeOther)
}
