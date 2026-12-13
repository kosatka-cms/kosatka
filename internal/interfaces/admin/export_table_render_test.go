package admin

import (
	"context"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// zzExportTable - what a table of events may have.
func zzExportTable() *importrun.ExportTable {
	column := func(name, label, kind, example string) importkit.ExportColumn {
		return importkit.ExportColumn{Target: importkit.Target{Name: name, Label: label, Kind: kind}, Name: label, Example: example, Usual: name != "author", Always: name == "path"}
	}
	other := column("field_city", "City", importkit.KindTerm, "Riga")
	other.ExampleOf = "Fern <2>"
	return &importrun.ExportTable{
		ExportColumns: importkit.ExportColumns{ExampleOf: "Moss & <fern>", Columns: []importkit.ExportColumn{
			column("title", "Title", importkit.KindText, "Moss & <fern>"), column("path", "Address", importkit.KindPath, "events/moss"), column("author", "Author", importkit.KindUser, "ada"),
			other, column("field_photo", "Photo", importkit.KindImage, ""),
		}},
		LeftOut: []importkit.LeftOut{{Label: "Programme", Why: "blocks aren't a text"}},
		All:     214, Published: 206, Unpublished: 8,
	}
}

// zzExportPage - the page of a made-up export with data; its text with
// spaces as one.
func zzExportPage(t *testing.T, data map[string]any) string {
	t.Helper()
	all := map[string]any{
		"page": &importkit.ExportPage{Title: "Export a sheet", Description: "Writes a table."}, "url": importkit.ExportPagePath("sheet"),
		"types": entity.ContentTypeDefs{{MachineName: "article", Label: "Article"}, {MachineName: "event", Label: "Event"}}, "type": "event", "typeLabel": "Event & <co>",
		"importURL": importkit.PagePath("sheet"), "settingsURL": "/admin/config/settings-transfer", "noAddress": false,
	}
	for k, v := range data {
		all[k] = v
	}
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	var buf strings.Builder
	if err := ts.RenderPageBlock(&buf, "admin/config/export_table.html", "content", all); err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(buf.String()), " ")
}

// TestExportPage - the type and its items to choose from, how many of
// each; the columns in two groups with an example and what to know of
// them, whose the examples are, the address always there; what isn't in the
// table; what it is for.
func TestExportPage(t *testing.T) {
	ctx := context.Background()
	table := newExportTable(ctx, zzExportTable(), "", nil)
	if table.Rows != 214 || table.Chosen != 4 || len(table.Item) != 3 || len(table.Fields) != 2 || !table.Files {
		t.Errorf("the usual table: %+v", table)
	}
	out := zzExportPage(t, map[string]any{"table": table})
	zzHas(t, out, []string{
		`action="/admin/config/export/sheet/file"`, `<option value="event" selected>Event</option>`, `value="" data-count="214" checked`, `value="published" data-count="206">`,
		`name="column" value="title" checked>`, `name="column" value="path" checked disabled>`, `<input type="hidden" name="column" value="path">`, `name="column" value="author">`,
		"Moss &amp; &lt;fern&gt;", `admin-export-example is-empty">empty<`, `Example: <span class="admin-export-item">Moss &amp; &lt;fern&gt;</span>`, `From the item "Fern &lt;2&gt;".</span> <span class="admin-setting-help">The names. One of several with the same name`, "Another site downloads it.", `The fields of the type "Event &amp; &lt;co&gt;"`,
		`"Programme" (blocks aren&#39;t a text), comments, the history of changes.`, "Rows: 214, columns: 4", `href="/admin/config/import/sheet"`, `href="/admin/config/settings-transfer"`,
	}, []string{"alert-danger", "address isn't set"})

	// What was asked for and wasn't made stays chosen; the files' links are
	// no use to another site without this one's address.
	table = newExportTable(ctx, zzExportTable(), importkit.OnlyUnpublished, []string{"author"})
	out = zzExportPage(t, map[string]any{"table": table, "problem": "No <luck>", "noAddress": true})
	zzHas(t, out, []string{"No &lt;luck&gt;", "Rows: 8, columns: 2", `name="column" value="author" checked>`, `value="unpublished" data-count="8" checked`, "address isn't set"}, []string{`value="title" checked`})

	// No items yet, nothing to choose from; a source whose import has no
	// page.
	empty := newExportTable(ctx, &importrun.ExportTable{}, "", nil)
	zzHas(t, zzExportPage(t, map[string]any{"table": empty}), []string{"What it has", "Rows: 0, columns: 0"}, []string{"Example:"})
	zzHas(t, zzExportPage(t, map[string]any{"types": entity.ContentTypeDefs(nil)}), []string{"The site has no content types yet."}, []string{"<select", "Download the table"})
	zzHas(t, zzExportPage(t, map[string]any{"table": table, "importURL": nil}), []string{"Take it to another site"}, []string{"Open the import"})
	zzHas(t, zzExportPage(t, map[string]any{"problem": "There is no such type."}), []string{"There is no such type.", "<select"}, []string{"Download the table"})
}

// TestExportURL - the import's first step leads to the export of the type
// chosen; a source that has none - nowhere.
func TestExportURL(t *testing.T) {
	options := []importOption{
		{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "rows", Kind: importkit.OptionContentType}}, Choices: []importChoice{{Value: "article"}, {Value: "event"}}},
		{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "note"}, Value: "x"}},
	}
	src := importkit.Source{Name: "sheet", Export: &importkit.Exporter{}}
	if got := exportURL(src, options); got != "" {
		t.Errorf("no page: %s", got)
	}
	src.Export.Page = &importkit.ExportPage{}
	if got := exportURL(src, options); got != "/admin/config/export/sheet?type=article" {
		t.Errorf("the first type: %s", got)
	}
	options[0].Value = "event"
	if got := exportURL(src, options); got != "/admin/config/export/sheet?type=event" {
		t.Errorf("the type chosen: %s", got)
	}
}
