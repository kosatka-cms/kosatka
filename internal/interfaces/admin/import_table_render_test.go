package admin

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// zzImportPage - the page of a made-up table's import in the state st: its
// step asked, as the controller fills it; its text with spaces as one.
func zzImportPage(t *testing.T, st importrun.State, asked string, data map[string]any) string {
	t.Helper()
	ctx := context.Background()
	src := importkit.Source{Name: "sheet", Page: &importkit.Page{
		Title: "Import a sheet", Description: "Brings a table.", File: &importkit.FileInput{Label: "Table", Extensions: []string{".csv"}},
		Table: &importkit.TablePage{Sample: func(context.Context, importkit.Import, map[string]string) (string, []byte, error) {
			return "", nil, nil
		}},
	}}
	step, ended := importTableStep(st, asked)
	all := map[string]any{
		"page": src.Page, "url": importkit.PagePath(src.Name), "state": st, "running": st.Stage == importrun.StageRunning,
		"step": step, "ended": ended, "steps": importSteps(ctx, src, st, step, ended), "last": st.Stage != "" && st.Stage != importrun.StageRunning,
		"itemType": "event", "itemTypeLabel": "Event",
	}
	for k, v := range data {
		all[k] = v
	}
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	var buf strings.Builder
	if err := ts.RenderPageBlock(&buf, "admin/config/import_table.html", "content", all); err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(buf.String()), " ")
}

// zzHas checks that out has all of want, none of not.
func zzHas(t *testing.T, out string, want, not []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("no %s in %s", w, out)
		}
	}
	for _, n := range not {
		if strings.Contains(out, n) {
			t.Errorf("%s in %s", n, out)
		}
	}
}

// TestImportTableSteps - the step the page shows: the furthest one the
// import has come to, an earlier one when asked; never one ahead.
func TestImportTableSteps(t *testing.T) {
	chosen := map[string]string{}
	for name, c := range map[string]struct {
		st    importrun.State
		asked string
		want  string
		ended bool
	}{
		"nothing yet":            {importrun.State{}, "", "file", false},
		"columns without a file": {importrun.State{}, "columns", "file", false},
		"uploaded":               {importrun.State{Stage: importrun.StageUploaded, HasFile: true}, "", "file", false},
		"uploaded, columns":      {importrun.State{Stage: importrun.StageUploaded, HasFile: true}, "columns", "file", false},
		"the file's step sent":   {importrun.State{Stage: importrun.StageUploaded, HasFile: true, Columns: chosen}, "", "columns", false},
		"back to the file":       {importrun.State{Stage: importrun.StageDone, DryRun: true, HasFile: true, Columns: chosen}, "file", "file", false},
		"checking":               {importrun.State{Stage: importrun.StageRunning, DryRun: true, HasFile: true, Columns: chosen}, "file", "check", false},
		"checked":                {importrun.State{Stage: importrun.StageDone, DryRun: true, HasFile: true, Columns: chosen}, "", "check", false},
		"back to the columns":    {importrun.State{Stage: importrun.StageDone, DryRun: true, HasFile: true, Columns: chosen}, "columns", "columns", false},
		"the check failed":       {importrun.State{Stage: importrun.StageFailed, DryRun: true, HasFile: true, Columns: chosen}, "", "columns", false},
		"importing":              {importrun.State{Stage: importrun.StageRunning, HasFile: true, Columns: chosen}, "columns", "run", false},
		"imported":               {importrun.State{Stage: importrun.StageDone, Columns: chosen}, "", "run", true},
		"imported, columns":      {importrun.State{Stage: importrun.StageDone, Columns: chosen}, "columns", "run", true},
		"the import failed":      {importrun.State{Stage: importrun.StageFailed, HasFile: true, Columns: chosen}, "", "run", true},
		"another table":          {importrun.State{Stage: importrun.StageDone, Columns: chosen}, "file", "file", false},
	} {
		if step, ended := importTableStep(c.st, c.asked); step != c.want || ended != c.ended {
			t.Errorf("%s: %s, %v, want %s, %v", name, step, ended, c.want, c.ended)
		}
	}
}

// TestImportTableFile - the file's step: the type and the file, a sample;
// the file there isn't asked for again.
func TestImportTableFile(t *testing.T) {
	types := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "type", Label: "What the rows become", Kind: importkit.OptionContentType}, Value: "event"},
		Choices: []importChoice{{Value: "article", Label: "Article", Own: true}, {Value: "event", Label: "Event", Own: true}}}
	source := importkit.Source{Name: "sheet"}
	data := map[string]any{"fileOptions": []importOption{types}, "sample": sampleURL(source, []importOption{types})}
	types.Value = "gone"
	if got := sampleURL(source, []importOption{types}); got != "/admin/config/import/sheet/sample?type=article" {
		t.Errorf("the sample of a type that isn't there: %s", got)
	}
	out := zzImportPage(t, importrun.State{}, "", data)
	zzHas(t, out, []string{
		`action="/admin/config/import/sheet/columns"`, `data-import-upload="/admin/config/import/sheet/file"`, `name="step" value="file"`, `accept=".csv" required`,
		`<option value="event" selected>Event</option>`, `href="/admin/config/import/sheet/sample?type=event" data-import-sample`, `<li class="is-now" aria-current="step">`,
	}, []string{"/reset", "Uploaded:", `class="is-done"`})

	out = zzImportPage(t, importrun.State{Stage: importrun.StageUploaded, HasFile: true, FileName: "a&b.csv", FileSize: 2048}, "", data)
	zzHas(t, out, []string{"Uploaded: a&amp;b.csv (2.0 KB)", "/reset", "Delete the file"}, []string{"required"})
}

// TestImportTableColumns - the columns' step: each column with its values
// and the places to choose from, its own chosen; what is left empty, what
// a new item can't do without; the settings by their kinds - two choices,
// more, a column, one that changes nothing.
func TestImportTableColumns(t *testing.T) {
	table := newImportTable(context.Background(), &importkit.TableColumns{
		Read: `Read as windows-1251`, Rows: 128,
		Columns: []importkit.TableColumn{
			{Name: `Name "A"`, Samples: []string{"<b>Roses</b>", "Ivy"}, Target: "title"}, {Name: "Start", Target: "field_date"}, {Name: "Code", Samples: []string{"K-1"}}, {Name: "Lat", Target: "field_place:lat"},
		},
		Targets: []importkit.Target{
			{Name: "title", Label: "Title", Required: true}, {Name: "path", Label: "Address"},
			{Name: "field_date", Label: "Date", Kind: importkit.KindDate, Required: true}, {Name: "field_date:time", Label: "Date: time", Kind: importkit.KindTime},
			{Name: "field_hall", Label: "Hall", Kind: importkit.KindReference, Required: true}, {Name: "field_price", Label: "Price", Kind: importkit.KindNumber},
			{Name: "field_age", Label: "Age", Kind: importkit.KindList, Choices: []string{"1", "2", "3", "4", "5", "6"}},
			{Name: "field_place", Label: "Place", Kind: importkit.KindLocation, Required: true}, {Name: "field_place:lat", Label: "Place: latitude", Kind: importkit.KindNumber},
		},
	})
	if table.Missing != "Hall" || table.Empty != "Price, Age" {
		t.Errorf("missing: %q, empty: %q", table.Missing, table.Empty)
	}
	key := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "key", Label: "Know a row by", Kind: importkit.OptionColumn, None: "Don't", NoneNote: "It comes again."}, Value: "code"}}
	locked := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "publish", Label: "New items", Kind: importkit.OptionChoice}}}
	gone := locked
	gone.Flag = "separator"
	columns := &importkit.TableColumns{Columns: []importkit.TableColumn{{Name: "Code"}, {Name: "Title"}}, Locked: map[string]string{"publish": "By the workflow.", "separator": ""}}
	if !key.forTable(columns) || key.Value != "Code" || len(key.Choices) != 3 {
		t.Errorf("the key's choices: %+v", key)
	}
	// The table's own key: taken when none is chosen, and none isn't a
	// choice.
	byAddress := &importkit.TableColumns{Columns: columns.Columns, Defaults: map[string]string{"key": "Title"}}
	for value, want := range map[string]string{"": "Title", "gone": "Title", "code": "Code"} {
		own := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "key", Kind: importkit.OptionColumn, None: "Add every row"}, Value: value}}
		if !own.forTable(byAddress) || own.Value != want || len(own.Choices) != 2 {
			t.Errorf("chosen %q with a key of the table's own: %+v", value, own)
		}
	}
	if !locked.forTable(columns) || gone.forTable(columns) {
		t.Error("an option that changes nothing: told why, or not asked for")
	}
	terms := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "no-new-terms", Label: "Terms", Kind: importkit.OptionChoice}, Value: "true"},
		Choices: []importChoice{{Value: "false", Label: "Add"}, {Value: "true", Label: "Skip the row"}}}
	clearing := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "clear-empty", Label: "Empties", Kind: importkit.OptionSwitch}, Value: "true"}}
	encoding := importOption{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "encoding", Label: "Encoding", Kind: importkit.OptionChoice}, Value: "utf-8"},
		Choices: []importChoice{{Value: "", Label: "Found out"}, {Value: "utf-8", Label: "UTF-8"}, {Value: "utf-16le", Label: "UTF-16"}}}
	data := map[string]any{"table": table, "reading": []importOption{encoding}, "settings": []importOption{key, locked, terms, clearing}}

	st := importrun.State{Stage: importrun.StageUploaded, HasFile: true, FileName: "a.csv", Columns: map[string]string{}}
	zzHas(t, zzImportPage(t, st, "", data), []string{
		`action="/admin/config/import/sheet/check"`, `formaction="/admin/config/import/sheet/columns"`, "Event · 128 rows, 4 columns", "Read as windows-1251",
		`name="column" value="Name &#34;A&#34;"`, "&lt;b&gt;Roses&lt;/b&gt;", `<option value="title" data-hint="" data-required selected>Title</option>`, `<option value="field_date:time" data-hint="19:30">`,
		`<option value="field_place" data-hint="The latitude and the longitude: 59.9386, 30.3141" data-field data-required>`, `<option value="field_place:lat" data-hint="In degrees: 59.9386" data-fills="field_place" selected>`,
		`data-hint="One of: 1, 2, 3, 4, 5…"`, `<optgroup label="The fields of the type &#34;Event&#34;">`, `data-import-column="Code" class="is-off"`,
		"isn't saved without:</span> <strong>Hall</strong>", "Will stay empty:</span> <span>Price, Age</span>",
		`<option value="Code" selected>Code</option>`, "data-import-none hidden", "By the workflow.", `name="no-new-terms" id="import-no-new-terms-1" value="true" checked`,
		`name="has-clear-empty" value="1"`, `name="clear-empty" value="1" checked`, `<option value="utf-8" selected>`, ">Check</button>",
	}, []string{`name="publish"`, "alert-danger"})

	// It can't be read: why, how to read it another way, no check.
	out := zzImportPage(t, st, "", map[string]any{"problem": "It isn't UTF-8.", "reading": []importOption{encoding}, "settings": []importOption{key}})
	zzHas(t, out, []string{"It isn&#39;t UTF-8.", "<details class=\"admin-import-reading\" open>", "Read again"}, []string{">Check</button>", "Where the columns go"})

	st.Stage, st.DryRun, st.Error = importrun.StageFailed, true, "No column goes to the title."
	zzHas(t, zzImportPage(t, st, "", data), []string{"No column goes to the title.", ">Check</button>"}, nil)
}

// TestImportTableReport - the check's report: the rows by kind, the
// mistakes with the link to their table, what changes from what, "Show
// more" where there is more; the import is offered when it would change
// the site. After the import: the counts, what is next.
func TestImportTableReport(t *testing.T) {
	item := func(n int, title string, mod func(*importkit.ItemResult)) importkit.RowResult {
		row := importkit.RowResult{Number: n, ItemResult: importkit.ItemResult{Title: title}}
		if mod != nil {
			mod(&row.ItemResult)
		}
		return row
	}
	rows := []importRows{
		{Kind: "refused", Count: 1, Rows: []importkit.RowResult{item(3, "", func(r *importkit.ItemResult) {
			r.Problems = []importkit.ItemProblem{{Label: "Date", Text: `"31.02" <is> not a date`}}
		})}},
		{Kind: "warned", Count: 1, Rows: []importkit.RowResult{item(4, "Fern", func(r *importkit.ItemResult) {
			r.ID, r.Path, r.Warnings = 7, "events/fern", []importkit.ItemProblem{{Label: "Photo", Text: "not downloaded"}}
		})}},
		{Kind: "changed", Count: 1, Rows: []importkit.RowResult{item(5, "Moss", func(r *importkit.ItemResult) {
			r.Changes = []importkit.ItemChange{{Label: "Price", Old: "600", New: "750"}, {Label: "Hall", Old: "Small", New: ""}}
		})}},
		{Kind: "new", Count: 109, Next: 10, Rows: []importkit.RowResult{item(2, "Roses", func(r *importkit.ItemResult) { r.About = []string{"2027-01-17", "Big hall"} })}},
	}
	st := importrun.State{Stage: importrun.StageDone, DryRun: true, HasFile: true, FileName: "a.csv", Columns: map[string]string{}, Ended: time.Date(2027, 1, 2, 3, 4, 0, 0, time.UTC),
		Rows: &importrun.Rows{Total: 128, Done: 128, New: 109, Drafts: 109, Changed: 1, Same: 5, Refused: 1, Warned: 1, Files: 97, Terms: []string{"Comedy"}, TermCount: 1}}
	data := map[string]any{"rows": rows, "listed": map[string]bool{"refused": true, "warned": true, "changed": true, "new": true}, "terms": "Comedy"}
	const start = `action="/admin/config/import/sheet/run"`
	zzHas(t, zzImportPage(t, st, "", data), []string{
		"Event · 128 rows", "To be added: 109, changed: 1", "The new ones won't be published.", start, "data-confirm=", `href="/admin/config/import/sheet?step=columns"`,
		"Rows with mistakes", "&#34;31.02&#34; &lt;is&gt; not a date", "(no title)", `href="/admin/config/import/sheet/failed"`,
		"Will change", "<del>600</del>", "<ins>750</ins>", "<del>Small</del>", "Will be added", "2027-01-17 · Big hall", `href="/admin/config/import/sheet/rows?kind=new&amp;from=10"`,
		`href="/events/fern"`, "With mistakes: 1", "Will be added: 109", "New terms: Comedy", "Files to be downloaded: 97", "left as they are: 5",
	}, []string{"disabled", "Imported"})

	nothing := st
	nothing.Rows = &importrun.Rows{Total: 2, Done: 2, Same: 2}
	zzHas(t, zzImportPage(t, nothing, "", map[string]any{"rows": []importRows(nil)}), []string{"Nothing to import", "The site has everything the table has.", "disabled"}, []string{"data-import-filter"})
	nothing.Rows = nil
	zzHas(t, zzImportPage(t, nothing, "", map[string]any{"rows": []importRows(nil)}), []string{"The table has no rows."}, []string{start})

	done := st
	done.DryRun, done.HasFile = false, false
	zzHas(t, zzImportPage(t, done, "", data), []string{
		">Imported</h2>", "<dt>Added</dt><dd>109</dd>", `<div class="is-bad"><dt>Skipped</dt><dd>1</dd>`, "The new items aren't published yet.", `href="/admin/content?type=event&amp;status=0"`,
		"Correct the rows with mistakes", `data-import-open="import-warned"`, "Files downloaded: 97", "Upload another table",
	}, []string{start, "Will be added"})
	// A week later the lists are gone, the counts stay.
	zzHas(t, zzImportPage(t, done, "", map[string]any{"rows": []importRows(nil), "listed": map[string]bool{}}),
		[]string{"<dt>Skipped</dt><dd>1</dd>", "The new items aren't published yet."}, []string{"/failed", "data-import-open"})
	stopped := st
	stopped.DryRun, stopped.Stage = false, importrun.StageStopped
	zzHas(t, zzImportPage(t, stopped, "", data), []string{"The import was stopped", start, "Go on with the import"}, nil)
}

// TestImportTableRunning - a run under way: how far it is, Stop.
func TestImportTableRunning(t *testing.T) {
	st := importrun.State{Stage: importrun.StageRunning, HasFile: true, FileName: "a.csv", Columns: map[string]string{}, Progress: "Roses", Rows: &importrun.Rows{Total: 120, Done: 74}}
	zzHas(t, zzImportPage(t, st, "file", nil), []string{"Importing…", "74 of 120", `data-import-run="/admin/config/import/sheet"`, `action="/admin/config/import/sheet/stop"`, "Stop the import"}, []string{`type="file"`, "?step="})
	st.DryRun, st.Rows = true, nil
	zzHas(t, zzImportPage(t, st, "", nil), []string{"Checking…", "Stop the check"}, []string{"data-confirm"})
}

// TestImportRowsPage - more rows of a kind on a page of their own: the
// script takes its table's rows.
func TestImportRowsPage(t *testing.T) {
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	var buf strings.Builder
	if err := ts.RenderPageBlock(&buf, "admin/config/import_rows.html", "content", map[string]any{
		"url": "/admin/config/import/sheet", "state": importrun.State{FileName: "a.csv"},
		"list": importRows{Kind: "new", Rows: []importkit.RowResult{{Number: 12, ItemResult: importkit.ItemResult{Title: "Ivy"}}}, Next: 110},
	}); err != nil {
		t.Fatal(err)
	}
	zzHas(t, strings.Join(strings.Fields(buf.String()), " "), []string{"data-import-rows", `<td class="admin-import-row">12</td>`, "Ivy", `rows?kind=new&amp;from=110" class="admin-settings-fold-all" data-import-more`, "Back to the report"}, nil)
}
