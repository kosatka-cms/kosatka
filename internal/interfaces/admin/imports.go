package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"

	"github.com/kosatka-cms/kosatka/internal/domain/audit"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The imports' pages (/admin/config/import/{source}, importkit.Page): the
// source's file uploaded in parts by admin_import.js (whole, with the
// form, without it), a dry run, then the import - both in the background
// (importrun.Runs); the page shows the progress and the report.

// importChoice - a value an option of an import may have; Own - its label
// is the site's or the file's own word, not an interface string.
type importChoice struct {
	Value, Label string
	Own          bool
}

// importOption - an option of an import as the form shows it: Choices -
// what is chosen from (none - typed or switched); Locked - why it can't be
// chosen ("" - it can).
type importOption struct {
	importrun.OptionValue
	Choices []importChoice
	Locked  string
}

// importSource - the source the request's page is of; none (or its module
// is off) - the page isn't found.
func (c *Controller) importSource(w http.ResponseWriter, r *http.Request) (importkit.Source, bool) {
	src, ok := importrun.PageSource(r.PathValue("source"))
	if !ok || c.imports == nil {
		c.RenderNotFound(w, r)
		return importkit.Source{}, false
	}
	return src, true
}

// ImportPage handles GET /admin/config/import/{source}: the run under way
// or what came of the last one, and the form of the next.
func (c *Controller) ImportPage(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	c.renderImportPage(w, r, src, http.StatusOK, nil)
}

// renderImportPage renders src's page, with what went wrong with the
// request (problem), if anything.
func (c *Controller) renderImportPage(w http.ResponseWriter, r *http.Request, src importkit.Source, status int, problem error) {
	ctx := r.Context()
	st, err := c.imports.State(src)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading an import's state", "source", src.Name)
		return
	}
	data := c.getAdminData(r)
	title := i18n.T(ctx, src.Page.Title)
	data["title"] = title
	data["pageSEO"] = entity.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", title)}
	data["page"] = src.Page
	data["url"] = importkit.PagePath(src.Name)
	data["state"] = st
	data["running"] = st.Stage == importrun.StageRunning
	if problem != nil {
		data["problem"] = i18n.ErrorText(ctx, problem)
	}
	if src.Page.Table != nil {
		c.renderImportTable(w, r, src, st, status, data)
		return
	}
	if data["options"], err = c.importOptions(ctx, src, st); err != nil {
		c.RenderLoadFailure(w, r, err, "error listing an import's options", "source", src.Name)
		return
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	c.RenderOrFail(w, r, "admin/config/import.html", data)
}

// importOptions - the options of src's page: the content types and the
// vocabularies to choose from.
func (c *Controller) importOptions(ctx context.Context, src importkit.Source, st importrun.State) ([]importOption, error) {
	var out []importOption
	for _, v := range importrun.Options(src, st) {
		o := importOption{OptionValue: v}
		switch v.Kind {
		case importkit.OptionContentType:
			types, err := c.contentTypeService.ContentTypes(ctx)
			if err != nil {
				return nil, err
			}
			for _, t := range types {
				o.Choices = append(o.Choices, importChoice{Value: t.MachineName, Label: t.Label, Own: true})
			}
			o.addMissing(ctx, v.Value, i18n.N("@name (the site has no such type)"))
		case importkit.OptionVocabulary:
			vocabularies, err := c.taxonomyService.Vocabularies(ctx)
			if err != nil {
				return nil, err
			}
			for _, t := range vocabularies {
				o.Choices = append(o.Choices, importChoice{Value: t.Slug, Label: t.Name, Own: true})
			}
			for _, slug := range []string{v.Default, v.Value} {
				o.addMissing(ctx, slug, i18n.N("@name (the import adds it)"))
			}
		case importkit.OptionChoice:
			for _, choice := range v.Choices {
				o.Choices = append(o.Choices, importChoice{Value: choice.Value, Label: choice.Label})
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// addMissing adds value to the choices when it isn't one, labelled by the
// i18n source label.
func (o *importOption) addMissing(ctx context.Context, value, label string) {
	if value != "" && !slices.ContainsFunc(o.Choices, func(c importChoice) bool { return c.Value == value }) {
		o.Choices = append(o.Choices, importChoice{Value: value, Label: i18n.T(ctx, label, "@name", value), Own: true})
	}
}

// ImportFileBegin handles POST /admin/config/import/{source}/file: the
// upload of a file ({name, size}) begun; the answer's id is its parts'.
func (c *Controller) ImportFileBegin(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.JSONError(w, i18n.T(r.Context(), "Invalid request"), http.StatusBadRequest)
		return
	}
	id, err := c.imports.Begin(src, req.Name, req.Size)
	if err != nil {
		c.importFileError(w, r, src, err)
		return
	}
	httputil.JSON(w, map[string]string{"id": id}, http.StatusOK)
}

// ImportFilePart handles POST /admin/config/import/{source}/file/{upload}:
// the part of the file from offset on, the request's body; received - how
// much of it is there.
func (c *Controller) ImportFilePart(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil {
		httputil.JSONError(w, i18n.T(r.Context(), "Invalid request"), http.StatusBadRequest)
		return
	}
	part, err := io.ReadAll(http.MaxBytesReader(w, r.Body, importrun.MaxPart))
	if err != nil {
		// The connection broke: the script sends the part again.
		httputil.JSONError(w, i18n.ErrorText(r.Context(), importrun.ErrUpload), http.StatusBadRequest)
		return
	}
	received, err := c.imports.Append(src, r.PathValue("upload"), offset, part)
	if err != nil {
		c.importFileError(w, r, src, err)
		return
	}
	httputil.JSON(w, map[string]int64{"received": received}, http.StatusOK)
}

// importFileError answers a refused upload: the reason for the person; a
// failure of the server is logged too.
func (c *Controller) importFileError(w http.ResponseWriter, r *http.Request, src importkit.Source, err error) {
	status := http.StatusConflict
	if !importRefusal(err) {
		c.LogFailure(err, "error uploading a file to import", "source", src.Name)
		status = http.StatusInternalServerError
	}
	httputil.JSONError(w, i18n.ErrorText(r.Context(), err), status)
}

// importRefusal - err is only a message for the person (an i18n.Error
// itself), nothing failed on the server.
func importRefusal(err error) bool {
	_, ok := err.(*i18n.Error) //nolint:errorlint // one wrapping another error is a failure
	return ok
}

// ImportCheck handles POST /admin/config/import/{source}/check: the dry
// run started with the form's options; the form carries the file itself
// when no script uploaded it.
func (c *Controller) ImportCheck(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	if err := c.importFormFile(r, src); err != nil {
		c.refuseImport(w, r, src, err)
		return
	}
	cfg := importrun.StartConfig{DryRun: true, Options: importrun.FormOptions(src, r.FormValue)}
	if src.Page.Table != nil {
		cfg.Options, cfg.Columns = importTableForm(src, r)
	}
	c.startImport(w, r, src, cfg)
}

// importFormFile takes the file the form carries, if any: no script
// uploaded it.
func (c *Controller) importFormFile(r *http.Request, src importkit.Source) error {
	if src.Page.File == nil {
		return nil
	}
	file, header, err := r.FormFile("file")
	switch {
	case errors.Is(err, http.ErrMissingFile), errors.Is(err, http.ErrNotMultipart):
		return nil
	case err != nil:
		return importrun.ErrUpload
	}
	defer func() { _ = file.Close() }()
	return c.imports.Upload(src, header.Filename, header.Size, file)
}

// ImportRun handles POST /admin/config/import/{source}/run: the import
// started, with the options its dry run had.
func (c *Controller) ImportRun(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	c.startImport(w, r, src, importrun.StartConfig{})
}

// startImport starts a run and leads to the page showing it; an import
// (not a dry run) goes to the action log.
func (c *Controller) startImport(w http.ResponseWriter, r *http.Request, src importkit.Source, cfg importrun.StartConfig) {
	ctx := r.Context()
	cfg.UserID, _ = c.authService.GetUserID(r)
	cfg.Lang = i18n.FromContext(ctx)
	if err := c.imports.Start(ctx, src, cfg); err != nil {
		c.refuseImport(w, r, src, err)
		return
	}
	if !cfg.DryRun {
		audit.Record(ctx, audit.Action{Type: audit.ImportRun, Object: audit.Object{
			Kind: audit.KindSettings, ID: src.Name, Label: i18n.T(ctx, src.Page.Title), URL: importkit.PagePath(src.Name),
		}})
	}
	http.Redirect(w, r, importkit.PagePath(src.Name), http.StatusSeeOther)
}

// refuseImport shows src's page with why a run didn't start.
func (c *Controller) refuseImport(w http.ResponseWriter, r *http.Request, src importkit.Source, err error) {
	if !importRefusal(err) {
		c.LogFailure(err, "error starting an import", "source", src.Name)
	}
	c.renderImportPage(w, r, src, http.StatusUnprocessableEntity, err)
}

// ImportStop handles POST /admin/config/import/{source}/stop: the run
// under way is asked to stop.
func (c *Controller) ImportStop(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	c.imports.Stop(src)
	http.Redirect(w, r, importkit.PagePath(src.Name), http.StatusSeeOther)
}

// ImportReset handles POST /admin/config/import/{source}/reset: the file
// and the report deleted.
func (c *Controller) ImportReset(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	if err := c.imports.Reset(src); err != nil {
		c.refuseImport(w, r, src, err)
		return
	}
	http.Redirect(w, r, importkit.PagePath(src.Name), http.StatusSeeOther)
}

// ImportStatus handles GET /admin/config/import/{source}/status: whether
// a run is under way and its progress, for the page's script.
func (c *Controller) ImportStatus(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importSource(w, r)
	if !ok {
		return
	}
	st, err := c.imports.State(src)
	if err != nil {
		c.LogFailure(err, "error reading an import's state", "source", src.Name)
		httputil.JSONError(w, i18n.ErrorText(r.Context(), err), http.StatusInternalServerError)
		return
	}
	answer := map[string]any{"running": st.Stage == importrun.StageRunning, "progress": st.Progress}
	if st.Rows != nil {
		answer["done"], answer["total"] = st.Rows.Done, st.Rows.Total
	}
	httputil.JSON(w, answer, http.StatusOK)
}
