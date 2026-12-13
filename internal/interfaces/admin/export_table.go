package admin

import (
	"context"
	"io"
	"net/http"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// The page of an export whose file is a table (importkit.ExportPage): the
// content type, which of its items, the columns with an example of each;
// the table is written straight into the answer.

// exportColumn - a column as the page shows it: Hint - what its cells
// have; Chosen - the table will have it.
type exportColumn struct {
	importkit.ExportColumn
	Hint   string
	Chosen bool
}

// exportItems - which of the items a table may have: Value - of
// importkit.ItemQuery.Only.
type exportItems struct {
	Value, Label string
	Count        int
	Chosen       bool
}

// exportTable - the page's table of a type's items: Item, Fields - the
// columns of the item itself and of its type's fields; Rows, Chosen - how
// many rows and columns it will have; ExampleOf - the title of the item
// the examples are of; Files - it may have links to files.
type exportTable struct {
	Item, Fields []exportColumn
	Items        []exportItems
	LeftOut      []importkit.LeftOut
	Rows, Chosen int
	ExampleOf    string
	Files        bool
}

// newExportTable - the page's table t of the items only, with the columns
// asked for (the targets' names; none - the usual ones).
func newExportTable(ctx context.Context, t *importrun.ExportTable, only string, asked []string) exportTable {
	out := exportTable{LeftOut: t.LeftOut, ExampleOf: t.ExampleOf, Items: []exportItems{
		{Value: "", Label: i18n.TC(ctx, "Items of an export", "All"), Count: t.All},
		{Value: importkit.OnlyPublished, Label: i18n.TC(ctx, "Items of an export", "Published"), Count: t.Published},
		{Value: importkit.OnlyUnpublished, Label: i18n.TC(ctx, "Items of an export", "Unpublished"), Count: t.Unpublished},
	}}
	at := max(0, slices.IndexFunc(out.Items, func(i exportItems) bool { return i.Value == only }))
	out.Items[at].Chosen, out.Rows = true, out.Items[at].Count
	for _, col := range t.Columns {
		c := exportColumn{ExportColumn: col, Hint: exportHint(ctx, col), Chosen: col.Always || slices.Contains(asked, col.Target.Name) || len(asked) == 0 && col.Usual}
		if c.Chosen {
			out.Chosen++
		}
		if importItemPart(col.Target.Name) {
			out.Item = append(out.Item, c)
		} else {
			out.Fields = append(out.Fields, c)
		}
		out.Files = out.Files || col.Target.Kind == importkit.KindImage || col.Target.Kind == importkit.KindFile
	}
	return out
}

// exportHint - what to know of a column's cells; "" - the example says it.
func exportHint(ctx context.Context, col importkit.ExportColumn) string {
	if col.Always {
		return i18n.T(ctx, "The import knows an item by it, so this column is always there.")
	}
	switch col.Target.Kind {
	case importkit.KindTerm:
		return i18n.T(ctx, "The names. One of several with the same name - with its parent.")
	case importkit.KindReference:
		return i18n.T(ctx, "The address of the content.")
	case importkit.KindUser:
		return i18n.T(ctx, "The username. Another site needs a user with the same one.")
	case importkit.KindImage:
		return i18n.T(ctx, "A link to the picture. Another site downloads it.")
	case importkit.KindFile:
		return i18n.T(ctx, "A link to the file. Another site downloads it.")
	}
	return ""
}

// exportSource - the source whose export the request's page is of; none (or
// its module is off) - the page isn't found.
func (c *Controller) exportSource(w http.ResponseWriter, r *http.Request) (importkit.Source, bool) {
	src, ok := importrun.ExportSource(r.PathValue("source"))
	if !ok || c.imports == nil {
		c.RenderNotFound(w, r)
		return importkit.Source{}, false
	}
	return src, true
}

// ExportPage handles GET /admin/config/export/{source}: what to export of
// the content type (?type=; else the first one).
func (c *Controller) ExportPage(w http.ResponseWriter, r *http.Request) {
	src, ok := c.exportSource(w, r)
	if !ok {
		return
	}
	c.renderExportPage(w, r, src, http.StatusOK, nil)
}

// renderExportPage renders the page of src's export as the request's query
// has it (type, only), with what went wrong with the table it asked for
// (problem), if anything.
func (c *Controller) renderExportPage(w http.ResponseWriter, r *http.Request, src importkit.Source, status int, problem error) {
	ctx, q := r.Context(), r.URL.Query()
	page := src.Export.Page
	data := c.getAdminData(r)
	title := i18n.T(ctx, page.Title)
	data["title"] = title
	data["pageSEO"] = entity.PageSEO{Title: i18n.T(ctx, "@title - Admin panel", "@title", title)}
	data["page"], data["url"] = page, importkit.ExportPagePath(src.Name)
	types, err := c.contentTypeService.ContentTypes(ctx)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "error listing the content types to export", "source", src.Name)
		return
	}
	data["types"] = types
	chosen := q.Get("type")
	if chosen == "" && len(types) > 0 {
		chosen = types[0].MachineName
	}
	data["type"] = chosen
	for _, t := range types {
		if t.MachineName == chosen {
			data["typeLabel"] = t.Label
		}
	}
	if chosen != "" {
		var asked []string
		if problem != nil {
			// The table asked for wasn't made: the choice stays.
			asked = q["column"]
		}
		table, err := c.imports.ExportTable(ctx, src, chosen)
		switch {
		case err == nil:
			data["table"] = newExportTable(ctx, table, q.Get("only"), asked)
		case problem == nil:
			status, problem = c.exportFailure(src, err), err
		}
	}
	if problem != nil {
		data["problem"] = i18n.ErrorText(ctx, problem)
	}
	// What the table is for: the import that reads it, if it has a page;
	// the settings another site needs first.
	if src.Page != nil {
		data["importURL"] = importkit.PagePath(src.Name)
	}
	data["settingsURL"] = settingsrun.PagePath
	data["noAddress"] = entity.NewSystemSettings().Domain == ""
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	c.RenderOrFail(w, r, "admin/config/export_table.html", data)
}

// exportFailure logs a failure of src's export; the status of the page that
// tells of it.
func (c *Controller) exportFailure(src importkit.Source, err error) int {
	if importRefusal(err) {
		return http.StatusUnprocessableEntity
	}
	c.LogFailure(err, "error exporting content", "source", src.Name)
	return http.StatusInternalServerError
}

// ExportFile handles GET /admin/config/export/{source}/file: the table of
// the type's items (type), all or some of them (only), with the columns
// named (column).
func (c *Controller) ExportFile(w http.ResponseWriter, r *http.Request) {
	src, ok := c.exportSource(w, r)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	choice := importrun.ExportChoice{Type: q.Get("type"), Only: q.Get("only"), Columns: q["column"]}
	page := src.Export.Page
	begun, err := interfaces.Download(w, exportFileName(choice.Type, page.Extension), page.MIME, func(out io.Writer) error {
		return c.imports.Export(ctx, src, choice, out)
	})
	if err == nil {
		return
	}
	// The person left or stopped the download.
	if ctx.Err() != nil {
		panic(http.ErrAbortHandler)
	}
	status := c.exportFailure(src, err)
	if begun {
		panic(http.ErrAbortHandler)
	}
	c.renderExportPage(w, r, src, status, err)
}

// exportFileName - the name of a table of the type's items made today.
func exportFileName(contentType, extension string) string {
	return contentType + "-" + sitetime.Now().Format("2006-01-02") + extension
}
