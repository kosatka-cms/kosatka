---
title: Import sources
description: Write a module that brings content in from elsewhere with app import or from the admin - the source, its page, the core's writes, the records of what came, dry runs and redirects, the way back with app export.
sidebar:
  order: 4
---

An import source brings content into a site from elsewhere: another
CMS's export, a comments service, a catalog. The source is a module's;
the core runs it as `app import <source>`, and from [a page in the
admin](#a-page-in-the-admin) if the source describes one, and gives it
what every import needs. The source reads its format, and the core
writes the rows the site's way: a content item's address follows its
type's pattern, a text is sanitized by its text format, a comment as
the site's are, a redirect doesn't hide a page of the site. The core
also records what came, so a second run brings only what is new.

The source is built on `modulekit/importkit` (see [The module
SDK](./sdk.md)). The package is light, like `manifestkit`: it holds the
source's types and the `Import` interface, and the core implements
`Import`. A source's code can therefore be registered from the module's
manifest.

## The source

A module registers its source in its manifest's steps, so that `app
import` sees it without starting the site:

```go
func RegisterSteps() {
	importkit.Register(importkit.Source{
		Name:    "shopcsv",              // app import shopcsv
		Module:  Name,                   // refused while the module is off
		Summary: "products from a shop's CSV export",
		Args:    "<products.csv>",
		New: func(fs *flag.FlagSet) importkit.Runner {
			typ := fs.String("type", "product", "the content type of the products")
			return func(ctx context.Context, imp importkit.Import, args []string) error {
				if len(args) != 1 {
					return errors.New("one CSV file")
				}
				return run(ctx, imp, *typ, args[0])
			}
		},
	})
}
```

`New` adds the source's own flags to the command's flag set and returns
the run they configure. Every source also takes `-dry-run` and `-user`.
`app import` lists the sources and `app import <source> -h` shows a
source's flags.

`app import` checks these before the run starts:

- the source's module is on;
- the core's migrations and the module's own are applied;
- the account it imports as exists (`-user`, else the first
  administrator, `imp.User()`).

After the run, `app import` rebuilds the search index if anything was
written and reports the redirects added.

## A page in the admin

With `Page`, the source has a page in the admin at
`/admin/config/import/<source>`, for those with full access:

```go
importkit.Register(importkit.Source{
	Name: "shopcsv", Module: Name, New: newRunner,
	// …
	Page: &importkit.Page{
		Title:       i18n.N("Import from the shop"),
		Description: i18n.N("Brings the products from the shop's CSV export."),
		File: &importkit.FileInput{
			Label:      i18n.N("Products file"),
			Help:       i18n.N("In the shop: Products → Export."),
			Extensions: []string{".csv"},
		},
		Options: []importkit.Option{
			{Flag: "type", Kind: importkit.OptionContentType, Label: i18n.N("Products become")},
		},
	},
})
```

The module only describes the page; the core makes it:

- `File` - the file the source reads. The page uploads it in parts and
  runs the source with its path as the only argument. The file isn't
  under the name it was uploaded with, only its extension is kept. A
  source without a file (`nil`) runs with no arguments.
- `Options` - which of the source's flags the page asks for, and how:
  `OptionText`, `OptionSwitch` (a bool flag), `OptionChoice` (one of its
  `Choices`), `OptionContentType`,
  `OptionVocabulary` (by its slug; the flag's default is offered though
  the site doesn't have it, for a source that creates it). The other
  flags keep their defaults. Leave out a flag that names a file or a
  directory of the server: it is for the command line only.

Every import there starts with a dry run. Its report is shown, and only
then can the import be started, with the same file and options. Both run
in the background, one import at a time on the site. The page shows the
last `Progress` line, then what the source wrote to `Out()`. After the
import the site takes the redirects and the text formats at once.

The run's context is cancelled when the administrator stops the import
or the site stops, so pass `ctx` on and return its error: a file that
wasn't downloaded for that reason isn't a missing one. The import can
then be gone on with, as after an error.

Write the progress and the report in the context's language
(`i18n.T(ctx, …)`): the page is in the administrator's, the command
prints English. An error for the person - the file is of another kind,
say - is an `i18n.Errorf`: the page shows it as it is, and it isn't
logged as an error of the site.

The page has no link by itself. Name it in the module's manifest, among
its pages in the admin:

```go
AdminMenu: []manifestkit.ModuleMenuItem{{
	Section: manifestkit.AdminSectionConfiguration,
	Item: manifestkit.AdminMenuItem{
		Label: i18n.N("Shop import"), Path: importkit.PagePath("shopcsv"),
		Permission: manifestkit.PermFullAccess, Keywords: i18n.N("products, catalog, migrate"),
	},
}},
```

It becomes a tab of **Configuration → Import and export**, with those of
the other modules: the core gathers there the pages of every import and
export by their addresses. `Label` is the tab's name; the admin's search
finds the tab by it and by `Keywords`. The page's `Description` goes
under the tabs.

### When the file is a table

A source that makes an item of each row of a table asks for more: where
each column goes, and what becomes of each row. With `Table` the core's
page goes in four steps - the file, the columns, the check, the import -
and shows the rows in lists instead of the written report:

```go
Page: &importkit.Page{
	// Title, File…
	Options: []importkit.Option{
		{Flag: "type", Kind: importkit.OptionContentType, Place: importkit.PlaceFile, Label: i18n.N("Products become")},
		{Flag: "encoding", Kind: importkit.OptionChoice, Place: importkit.PlaceReading, Label: i18n.N("Encoding"), Choices: encodings},
		{Flag: "key", Kind: importkit.OptionColumn, Label: i18n.N("Know a row by the column"), None: i18n.N("Add every row")},
	},
	Table: &importkit.TablePage{Read: readColumns, Map: "map", Failed: "failed", Sample: sample},
},
```

- `Place` says at which step an option is asked for: with the file
  (`PlaceFile`), with how the file was read (`PlaceReading`), or among
  the settings (the default). The settings and the places of the columns
  are kept for the next table with the same `PlaceFile` options.
- `OptionColumn` is a column of the table, chosen by its name.
- `Read` is called to show the columns: it opens the file and returns
  each column with a few values and the target it goes to - as chosen
  before (`TableInput.Columns`) or by its name - and the targets to
  choose from, those of `Import.Targets`. Its error is shown on the page
  beside the reading options. `TableColumns.Locked` names the options
  that would change nothing for this table, with why;
  `TableColumns.Defaults` - what an option is for this table while the
  person hasn't chosen it.
- `Map` is the flag the choices are given with: it is set once for each
  column as `Column=target`, or `Column=` for nowhere. `Failed`, if there
  is one, is the flag naming a file to write the skipped rows to; the
  page offers it for download.
- `Sample` returns an empty table to fill in.

The run tells the page about the rows: `Rows(total)` before the first
one, then `Row(importkit.RowResult{…})` after each, with its number in
the table and what `SaveItem` returned. The command ignores both, so
write the report to `Out()` as well.

## What came, and a second run

An import is run again with a newer export, and it must not bring the
same content twice. The core keeps a record of each thing that came:
its kind, its ID at the source and the ID it got here.

- `imp.Origin(ctx, origin)` - the site the source reads (its address,
  say). The records are kept per source and origin, so two different
  sites imported with the same source don't mix. Call it first.
- `imp.Imported(kind, id)` - the ID here of what a run brought before,
  and whether there is one.
- `imp.Record(ctx, kind, id, target)` - records that the source's `id`
  of `kind` became `target`. The kinds are the source's own words
  (`"post"`, `"comment"`). An ID is at most 191 characters, and a
  database may take `A1` and `a1` for one: pass what people made up - a
  product's code, an address - through `importkit.Key`.

`CreateNode` and the other methods of the table below only add: what was
brought before is left alone. A source can still use the earlier IDs. For
example, a new comment can be filed under a post brought by an earlier
run. To update what came, save it with [`SaveItem`](#whole-items).

## Writing

Every write goes through `imp`:

| Method | What it writes |
|---|---|
| `FindUser`, `CreateUser` | An account: the one with the person's email, or a new member's with an unknown password (they reset it to sign in) |
| `Vocabulary`, `Term`, `SetTermParent`, `TermByID` | A vocabulary (created with public term pages), a term at the vocabulary's address prefix (an existing one at the same address is used), its parent |
| `ContentType`, `TermField` | A content type and its body and picture fields; a taxonomy field of a vocabulary on it (an existing one is used) |
| `TextFormat`, `CreateTextFormat`, `AllowTextFormat` | A text format, a new one with its allowed tags (edited as HTML), the type's body allowed to use it |
| `CreateNode` | Content: its address from its type's pattern (`PathTitle` gives the words), the body sanitized by its format, a picture, terms, the page's SEO title and description, published, scheduled (`PublishOn`) or not |
| `CreateComment` | A comment: an account's, or a guest's under their name (`AuthorName`); a reply (`Parent`); waiting for approval (`Pending`). A comment with no text left after sanitizing is skipped (ID 0) |
| `StoreFile`, `Files`, `Fetch` | A file among the public ones, under `content/images/<source>/` or `content/files/<source>/` (a picture with its size); the files of earlier runs; a download through the site's outgoing client (redirects followed, the server's own and private addresses refused unless allowed) |
| `Redirect` | Redirects (301) from the old addresses to the new one, with and without the trailing slash; an address another redirect has, or the site answers itself, is skipped and reported |

The writes don't fire the content's hooks. Webhooks, subscriptions'
mail and the action log don't hear of imported content: it is the old
site's history, not news.

`imp.Tx(ctx, fn)` runs `fn` in a transaction. Import one item with its
parts in one, say a post with its comments: if the run stops, the item
is there whole or not at all, and a second run goes on from it.
`imp.Progress(line)` tells a line about the progress, and `imp.Out()` is
where the source writes its report.

## Whole items

`CreateNode` knows an article: a body, a picture, terms. `SaveItem` fills
any field of any type, from values as people write them - a date
`17.01.2027 19:00`, a price `1 200,50`, a term's name, a picture's
address - and changes an item that is there:

```go
targets, err := imp.Targets(ctx, ct) // title, path, author… field_price, field_date, field_date:end…

id, _ := imp.Imported("product", importkit.Key(code)) // 0 - a new one
res, err := imp.SaveItem(ctx, importkit.Item{
	Type: ct, ID: id, Kind: "product", Key: importkit.Key(code),
	Values: map[string][]string{
		"title":       {"Garden chair"},
		"field_price": {"1 200,50"},
		"field_kind":  {"Chairs", "Garden"},
	},
	ItemOptions: importkit.ItemOptions{NewTerms: true},
})
```

- The values are checked as the site's own form checks them. With a
  mistake in any of them the item isn't saved: `res.State` is
  `ItemRefused`, and `res.Problems` tells every one, by its target, in
  the context's language.
- Only the targets in `Values` change, and only what differs is written
  (`ItemSame` - nothing did); `res.Changes` tells what it was and what it
  is. An empty value changes nothing, unless `ClearEmpty`.
- Files are downloaded from their addresses by the field's rules, each
  once. One that couldn't be is left out and told in `res.Warnings`.
- With a `Key` the item is recorded, as `Record` does.
- An item deleted on the site isn't brought back (`ItemGone`): save it
  with no `ID` to add it again.
- The type's history keeps the change. The hooks don't fire, as with the
  other writes.
- It saves in a transaction of its own: don't call it inside `Tx`.

`Targets` lists where the values may go, with a label, the kind of the
values and a list field's choices; a field that can't be filled from text
(blocks) isn't there. A location field's own target takes the latitude
and the longitude together (`59.9386, 30.3141`); `<field>:lat` and
`<field>:lng` take them apart, and `<field>:address` the address.

`FindItems(ctx, ct, target, value)` finds the items with a value in a
target that `Finds` - a product made by hand, by its code.

A source whose cells have several values gives `SaveItem` the whole cell
and the sign between them (`ItemOptions.Separator`):
`importkit.SplitValues` and `importkit.JoinValues` are how such a cell is
read and written, with a backslash before a value's own sign.

In a dry run `SaveItem` doesn't return `ErrDryRun`: it tells the same
result and writes nothing.

## The way back: an export

A source can write what it reads. With `Export` the site's content goes
out with `app export <source>`, to be corrected and brought back, or
taken to another site:

```go
importkit.Register(importkit.Source{
	Name: "shopcsv", Module: Name, New: newRunner,
	Export: &importkit.Exporter{
		Summary: "the products as the shop's CSV",
		New: func(fs *flag.FlagSet) importkit.ExportRunner {
			typ := fs.String("type", "product", "the content type of the products")
			return func(ctx context.Context, exp importkit.Export, w io.Writer) error {
				return write(ctx, exp, *typ, w)
			}
		},
	},
})
```

`Items` gives the items of a type one by one, with the values of the
targets asked for, written as `SaveItem` reads them: terms by name,
content by address, people by username, files by their whole web address.

```go
err := exp.Items(ctx, importkit.ItemQuery{
	Type: ct, Targets: []string{"path", "title", "field_price"}, Only: importkit.OnlyPublished,
}, func(it importkit.ItemValues) error {
	return writeProduct(w, it.Values) // map[string][]string, as importkit.Item's
})
```

- Of the targets `exp.Targets` lists, those with `Exports` can be asked
  for. `exp.LeftOut` names the fields that can't, each with why.
- What `Items` gives, `SaveItem` brings back without a change: a value
  that is what the item has now isn't written again.
- The items come in the order they were added, read in batches: write each as it
  comes instead of keeping them.
- `w` is the file or the output, `exp.Out()` is for what there is to tell.
  After an error the file isn't left half-written.
- The module and the migrations are checked as before an import.

### Its page in the admin

An export whose file is a table, the items of a content type in its rows,
can have a page as well: the type and which of its items, the columns
with an example of each, the table to download. Tell the core which flags
it sets and how to read the columns:

```go
Page: &importkit.ExportPage{
	Title: i18n.N("Export the products"), Description: i18n.N("Writes the products as the shop's CSV."),
	Type: "type", Only: "only", Columns: "columns", // the exporter's flags
	Read: func(ctx context.Context, exp importkit.Export, contentType string) (*importkit.ExportColumns, error) {
		return columns(ctx, exp, contentType)
	},
	Extension: ".csv", MIME: "text/csv; charset=utf-8",
},
```

- The page is at `importkit.ExportPagePath(<source>)`: name it in the
  module's manifest, as the import's, and it is a tab beside it. It is for
  those with full access. The source's import page links to it.
- `Read` gives the columns in the table's order. `Usual` ones are chosen
  when the page opens, an `Always` one can't be left out.
- The examples are the cells of one item, so that they read as a row of
  the table; the result's `ExampleOf` is its title. If it has nothing for a
  column, show another item's cell, with that one's title in the column's
  `ExampleOf`. Read a few of the latest items with `Items` and `Limit`.
- The page tells how many items there are of each kind (`exp.Count`) and
  what `exp.LeftOut` names.
- `New` is run with the flags chosen, its `w` is the browser. If it fails
  at once, the page tells the error; later the download breaks off, so
  that half a table isn't taken for a whole one.

## A dry run

With `-dry-run`, `imp.DryRun()` is true and every write returns
`importkit.ErrDryRun`. The source reads its input and tells what it
would import without writing anything. What changes nothing is still
allowed: `Imported`, `FindUser`, `ContentType`, `TextFormat`, `Targets`,
`FindItems`.

## Tests

`Import` is an interface, so a source's own logic can be tested against
a fake of it. A test of the real writes needs a site's database. The
engine's `TestImport` (in `internal/app`) runs a made-up source as `app
import` does and checks the rows it wrote; `TestImportPage` runs one
from its page in the admin; `TestSaveItem` saves an item with a field of
every kind; `TestCSVExport` exports such items and brings them back.
