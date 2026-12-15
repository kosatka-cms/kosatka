package admin

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The page of an import whose file is a table (importkit.TablePage): the
// file and what its rows become, the columns and where they go, what the
// check found row by row, the import - a step each. The steps are states
// of one address (?step= goes back to an earlier one).

// The steps of a table's import.
const (
	importStepFile    = "file"
	importStepColumns = "columns"
	importStepCheck   = "check"
	importStepRun     = "run"
)

// csvMIME - the content type of a table to download.
const csvMIME = "text/csv; charset=utf-8"

// importStep - a step as the page names it: State - "done", "now" or ""
// (ahead); URL - a done one's, while one may go back to it.
type importStep struct {
	Label, State, URL string
	Number            int
}

// importPlace - where a column may go: Hint - what its cells have; Field -
// it is a field's own (not a part of its value, nor of the item); Fills -
// the field's own place a part fills too: a location's latitude and
// longitude are it in two columns.
type importPlace struct {
	Name, Label, Hint string
	Fills             string
	Field, Required   bool
}

// importColumn - a column of the table, with its place chosen.
type importColumn struct {
	importkit.TableColumn
	Hint string
}

// importTable - the columns' step: Item, Fields - the places to choose
// from; Empty - the fields no column goes to, Missing - those a new item
// isn't saved without.
type importTable struct {
	Read           string
	Rows           int
	Columns        []importColumn
	Item, Fields   []importPlace
	Empty, Missing string
}

// importRows - the rows of a kind in the report (importrun.Runs.Rows):
// the first ones, Next - where the list goes on (0 - all are here).
type importRows struct {
	Kind  string
	Count int
	Rows  []importkit.RowResult
	Next  int
}

// importShownRows, importMoreRows - how many rows of a kind the report
// shows at first, how many "Show more" adds.
const (
	importShownRows = 10
	importMoreRows  = 100
)

// importTableStep - the step of the page in the state st; asked - the one
// the address names. ended - an import ended: the page tells what came of
// it.
func importTableStep(st importrun.State, asked string) (step string, ended bool) {
	if st.Stage == importrun.StageRunning {
		if st.DryRun {
			return importStepCheck, false
		}
		return importStepRun, false
	}
	imported := !st.DryRun && (st.Stage == importrun.StageDone || st.Unfinished())
	chosen := st.HasFile && st.Columns != nil
	switch {
	case asked == importStepFile:
		return importStepFile, false
	case asked == importStepColumns && chosen:
		return importStepColumns, false
	case imported:
		return importStepRun, true
	case !chosen:
		return importStepFile, false
	case st.Checked():
		return importStepCheck, false
	}
	return importStepColumns, false
}

// importSteps - the steps' names for the page at the step now; ended - the
// last one is done too.
func importSteps(ctx context.Context, src importkit.Source, st importrun.State, now string, ended bool) []importStep {
	names := []string{importStepFile, importStepColumns, importStepCheck, importStepRun}
	labels := []string{i18n.T(ctx, "File"), i18n.T(ctx, "Columns"), i18n.TC(ctx, "Import step", "Check"), i18n.TC(ctx, "Import step", "Import")}
	at := slices.Index(names, now)
	steps := make([]importStep, len(names))
	for i, name := range names {
		steps[i] = importStep{Label: labels[i], Number: i + 1}
		switch {
		case i < at || ended:
			steps[i].State = "done"
			if st.Stage != importrun.StageRunning && st.HasFile && i < 2 {
				steps[i].URL = importkit.PagePath(src.Name) + "?step=" + name
			}
		case i == at:
			steps[i].State = "now"
		}
	}
	return steps
}

// renderImportTable adds to data what the page of a table's import shows
// in the state st: its step; the status changes when the table can't be
// read.
func (c *Controller) renderImportTable(w http.ResponseWriter, r *http.Request, src importkit.Source, st importrun.State, status int, data map[string]any) {
	ctx := r.Context()
	step, ended := importTableStep(st, r.FormValue("step"))
	data["step"], data["ended"], data["steps"] = step, ended, importSteps(ctx, src, st, step, ended)
	data["last"] = st.Stage != "" && st.Stage != importrun.StageRunning

	var columns *importkit.TableColumns
	if step == importStepColumns {
		var err error
		userID, _ := c.authService.GetUserID(r)
		if columns, err = c.imports.Columns(ctx, src, userID); err != nil {
			// The file or how it is read: the person chooses anew.
			if !importRefusal(err) {
				c.LogFailure(err, "error reading a table to import", "source", src.Name)
			}
			status = http.StatusUnprocessableEntity
			data["problem"] = i18n.ErrorText(ctx, err)
		}
	}
	places := map[importkit.OptionPlace][]importOption{}
	options, err := c.importOptions(ctx, src, st)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error listing an import's options", "source", src.Name)
		return
	}
	for _, o := range options {
		if !o.forTable(columns) {
			continue
		}
		places[o.Place] = append(places[o.Place], o)
		if o.Place == importkit.PlaceFile && o.Kind == importkit.OptionContentType {
			data["itemType"] = o.Value
			for _, choice := range o.Choices {
				if choice.Value == o.Value {
					data["itemTypeLabel"] = choice.Label
				}
			}
		}
	}
	data["fileOptions"], data["reading"], data["settings"] = places[importkit.PlaceFile], places[importkit.PlaceReading], places[importkit.PlaceSettings]
	if columns != nil {
		data["table"] = newImportTable(ctx, columns)
	}
	if src.Page.Table.Sample != nil {
		data["sample"] = sampleURL(src, places[importkit.PlaceFile])
	}
	data["export"] = exportURL(src, places[importkit.PlaceFile])
	if step == importStepCheck || ended {
		rows, err := c.importReport(src, st)
		if err != nil {
			c.RenderLoadFailure(w, r, err, "error reading an import's rows", "source", src.Name)
			return
		}
		// The lists are deleted in time, the counts stay.
		listed := map[string]bool{}
		for _, list := range rows {
			listed[list.Kind] = true
		}
		data["rows"], data["listed"] = rows, listed
		if st.Rows != nil {
			data["terms"], data["noRedirect"] = namesLine(st.Rows.Terms, st.Rows.TermCount), namesLine(st.Rows.NoRedirect, st.Rows.NoRedirectCount)
		}
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	c.RenderOrFail(w, r, "admin/config/import_table.html", data)
}

// shown - the value the option's control has: a list with nothing chosen
// shows its first.
func (o importOption) shown() string {
	if len(o.Choices) > 0 && !slices.ContainsFunc(o.Choices, func(c importChoice) bool { return c.Value == o.Value }) {
		return o.Choices[0].Value
	}
	return o.Value
}

// sampleURL - the address of the sample for the options of the file's step
// as chosen.
func sampleURL(src importkit.Source, options []importOption) string {
	query := url.Values{}
	for _, o := range options {
		query.Set(o.Flag, o.shown())
	}
	return importkit.PagePath(src.Name) + "/sample?" + query.Encode()
}

// exportURL - the page that exports the items of the type chosen on the
// file's step as a table src reads; "" - there is none.
func exportURL(src importkit.Source, options []importOption) string {
	if src.Export == nil || src.Export.Page == nil {
		return ""
	}
	query := url.Values{}
	for _, o := range options {
		if o.Kind == importkit.OptionContentType {
			query.Set("type", o.shown())
		}
	}
	return importkit.ExportPagePath(src.Name) + "?" + query.Encode()
}

// forTable fits the option to the table t (nil - not read): the columns to
// choose from, the one this table has for it (Defaults) while none is
// chosen, why it changes nothing (Locked); false - it isn't asked for.
func (o *importOption) forTable(t *importkit.TableColumns) bool {
	if o.Kind == importkit.OptionColumn {
		value := o.Value
		o.Value = ""
		o.Choices = []importChoice{{Value: "", Label: o.None}}
		if t != nil {
			for _, col := range t.Columns {
				o.Choices = append(o.Choices, importChoice{Value: col.Name, Label: col.Name, Own: true})
				if strings.EqualFold(col.Name, value) {
					o.Value = col.Name
				}
			}
			// What the table has for it is taken when none is chosen: none
			// isn't a choice then.
			if own := t.Defaults[o.Flag]; own != "" {
				o.Choices = o.Choices[1:]
				if o.Value == "" {
					o.Value = own
				}
			}
		}
	}
	if t == nil {
		return true
	}
	why, locked := t.Locked[o.Flag]
	o.Locked = why
	return !locked || why != ""
}

// newImportTable - the columns' step of the table t.
func newImportTable(ctx context.Context, t *importkit.TableColumns) importTable {
	out := importTable{Read: t.Read, Rows: t.Rows}
	places := map[string]importPlace{}
	for _, target := range t.Targets {
		p := importPlace{Name: target.Name, Label: target.Label, Hint: importHint(ctx, target), Required: target.Required}
		if importItemPart(target.Name) {
			out.Item = append(out.Item, p)
		} else {
			field, part, _ := strings.Cut(target.Name, ":")
			p.Field = part == ""
			if part == importkit.PartLatitude || part == importkit.PartLongitude {
				p.Fills = field
			}
			out.Fields = append(out.Fields, p)
		}
		places[p.Name] = p
	}
	filled := map[string]bool{}
	var empty, missing []string
	for _, col := range t.Columns {
		filled[col.Target], filled[places[col.Target].Fills] = true, true
		out.Columns = append(out.Columns, importColumn{TableColumn: col, Hint: places[col.Target].Hint})
	}
	for _, p := range slices.Concat(out.Item, out.Fields) {
		switch {
		case filled[p.Name]:
		case p.Required:
			missing = append(missing, p.Label)
		case p.Field:
			empty = append(empty, p.Label)
		}
	}
	out.Empty, out.Missing = strings.Join(empty, ", "), strings.Join(missing, ", ")
	return out
}

// importItemPart - whether the target name is a part of the item itself,
// not a field of its type.
func importItemPart(name string) bool {
	switch name {
	case importkit.TargetTitle, importkit.TargetPath, importkit.TargetOldPath, importkit.TargetAuthor, importkit.TargetCreated, importkit.TargetPublished,
		importkit.TargetPromote, importkit.TargetSticky, importkit.TargetSEOTitle, importkit.TargetSEODescription:
		return true
	}
	return false
}

// importHint - what the cells of a column that goes to the target have.
func importHint(ctx context.Context, t importkit.Target) string {
	switch t.Name {
	case importkit.TargetPath:
		return i18n.T(ctx, "The item's own address. Without it - by the type's pattern")
	case importkit.TargetOldPath:
		return i18n.T(ctx, "It will redirect to the new address")
	}
	switch t.Kind {
	case importkit.KindNumber:
		if strings.Contains(t.Name, ":") {
			// A location's latitude or longitude.
			return i18n.T(ctx, "In degrees: 59.9386")
		}
		return i18n.T(ctx, "1200.50 or 1 200,50")
	case importkit.KindDate:
		return i18n.T(ctx, "17.01.2027 or 2027-01-17, with a time (19:30) or without")
	case importkit.KindTime:
		return i18n.T(ctx, "19:30")
	case importkit.KindBool:
		return i18n.T(ctx, "Yes or no")
	case importkit.KindList:
		const shown = 5
		choices := strings.Join(t.Choices[:min(shown, len(t.Choices))], ", ")
		if len(t.Choices) > shown {
			choices += "…"
		}
		return i18n.T(ctx, "One of: @choices", "@choices", choices)
	case importkit.KindTerm:
		return i18n.T(ctx, "By their names")
	case importkit.KindReference:
		return i18n.T(ctx, "Content of the site, by its title or address")
	case importkit.KindUser:
		return i18n.T(ctx, "A user of the site, by the name or email")
	case importkit.KindImage, importkit.KindFile:
		return i18n.T(ctx, "Downloaded from its web address")
	case importkit.KindLink:
		return i18n.T(ctx, "A web address")
	case importkit.KindLocation:
		return i18n.T(ctx, "The latitude and the longitude: 59.9386, 30.3141")
	}
	return ""
}

// importReport - what came of the table's rows, the first ones of each
// kind: those with mistakes first.
func (c *Controller) importReport(src importkit.Source, st importrun.State) ([]importRows, error) {
	if st.Rows == nil || st.Stage == importrun.StageRunning {
		return nil, nil
	}
	var out []importRows
	for _, kind := range []struct {
		name  string
		count int
	}{
		{string(importkit.ItemRefused), st.Rows.Refused}, {importrun.RowsWarned, st.Rows.Warned}, {string(importkit.ItemChanged), st.Rows.Changed},
		{string(importkit.ItemNew), st.Rows.New}, {string(importkit.ItemGone), st.Rows.Gone},
	} {
		if kind.count == 0 {
			continue
		}
		list, err := c.importRowsOf(src, kind.name, 0, importShownRows)
		if err != nil {
			return nil, err
		}
		if list.Count = kind.count; len(list.Rows) > 0 {
			out = append(out, list)
		}
	}
	return out, nil
}

// namesLine - the names in a line, the first ones of count.
func namesLine(names []string, count int) string {
	line := strings.Join(names, ", ")
	if count > len(names) {
		line += "…"
	}
	return line
}

// importRowsOf - limit rows of the kind from the one at from on.
func (c *Controller) importRowsOf(src importkit.Source, kind string, from, limit int) (importRows, error) {
	rows, more, err := c.imports.Rows(src, kind, from, limit)
	out := importRows{Kind: kind, Rows: rows}
	if more {
		out.Next = from + len(rows)
	}
	return out, err
}

// importTableSource - importSource of a table's import.
func (c *Controller) importTableSource(w http.ResponseWriter, r *http.Request) (importkit.Source, bool) {
	src, ok := c.importSource(w, r)
	if ok && src.Page.Table == nil {
		c.RenderNotFound(w, r)
		return importkit.Source{}, false
	}
	return src, ok
}

// ImportColumns handles POST /admin/config/import/{source}/columns: the
// file's step sent - its options, and the file when no script uploaded it;
// or the columns' step, to read the table another way.
func (c *Controller) ImportColumns(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importTableSource(w, r)
	if !ok {
		return
	}
	var err error
	if r.FormValue("step") == importStepFile {
		if err = c.importFormFile(r, src); err == nil {
			err = c.imports.ChooseKind(src, importrun.FormOptions(src, r.FormValue, importkit.PlaceFile))
		}
	} else {
		options, columns := importTableForm(src, r)
		err = c.imports.ChooseColumns(src, options, columns)
	}
	if err != nil {
		c.refuseImport(w, r, src, err)
		return
	}
	http.Redirect(w, r, importkit.PagePath(src.Name)+"?step="+importStepColumns, http.StatusSeeOther)
}

// importTableForm - the columns' step as its form sent it.
func importTableForm(src importkit.Source, r *http.Request) (options, columns map[string]string) {
	options = importrun.FormOptions(src, r.FormValue, importkit.PlaceReading, importkit.PlaceSettings)
	for flag := range options {
		// One that changes nothing for the table isn't on the form.
		if _, sent := r.Form[flag]; !sent && r.FormValue("has-"+flag) == "" {
			delete(options, flag)
		}
	}
	return options, importrun.FormColumns(r.Form["column"], r.Form["target"])
}

// ImportRows handles GET /admin/config/import/{source}/rows: the rows of a
// kind (?kind=) the last run told, from the one ?from= on; the report's
// script takes them from the page.
func (c *Controller) ImportRows(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importTableSource(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	from, err := strconv.Atoi(r.URL.Query().Get("from"))
	if err != nil || from < 0 {
		from = 0
	}
	st, err := c.imports.State(src)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading an import's state", "source", src.Name)
		return
	}
	list, err := c.importRowsOf(src, r.URL.Query().Get("kind"), from, importMoreRows)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading an import's rows", "source", src.Name)
		return
	}
	if len(list.Rows) == 0 {
		c.RenderNotFound(w, r)
		return
	}
	data := c.getAdminData(r)
	title := i18n.T(ctx, src.Page.Title)
	data["title"] = title
	data["pageSEO"] = entity.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", title)}
	data["url"], data["state"], data["list"] = importkit.PagePath(src.Name), st, list
	c.RenderOrFail(w, r, "admin/config/import_rows.html", data)
}

// ImportFailed handles GET /admin/config/import/{source}/failed: the table
// of the rows that weren't imported, to correct and bring again.
func (c *Controller) ImportFailed(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importTableSource(w, r)
	if !ok {
		return
	}
	file, name, err := c.imports.Failed(src)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error reading the rows not imported", "source", src.Name)
		return
	}
	if file == nil {
		c.RenderNotFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()
	interfaces.DownloadHeaders(w, name, csvMIME)
	if _, err := io.Copy(w, file); err != nil {
		c.LogFailure(err, "error sending the rows not imported", "source", src.Name)
	}
}

// ImportSample handles GET /admin/config/import/{source}/sample: a table to
// fill in, for the options of the file's step.
func (c *Controller) ImportSample(w http.ResponseWriter, r *http.Request) {
	src, ok := c.importTableSource(w, r)
	if !ok {
		return
	}
	if src.Page.Table.Sample == nil {
		c.RenderNotFound(w, r)
		return
	}
	userID, _ := c.authService.GetUserID(r)
	name, data, err := c.imports.Sample(r.Context(), src, userID, importrun.FormOptions(src, r.URL.Query().Get, importkit.PlaceFile))
	if err != nil {
		c.refuseImport(w, r, src, err)
		return
	}
	interfaces.DownloadHeaders(w, name, csvMIME)
	if _, err := w.Write(data); err != nil {
		c.LogFailure(err, "error sending a sample table", "source", src.Name)
	}
}
