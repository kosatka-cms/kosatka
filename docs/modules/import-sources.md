---
title: Import sources
description: Write a module that brings content in from elsewhere with app import - the source, the core's writes, the records of what came, dry runs and redirects.
sidebar:
  order: 4
---

An import source brings content into a site from elsewhere: another
CMS's export, a comments service, a catalog. The source is a module's;
the core runs it as `app import <source>` and gives it what every import
needs. The source reads its format, and the core writes the rows the
site's way: a content item's address follows its type's pattern, a
text is sanitized by its text format, a comment as the site's are, a
redirect doesn't hide a page of the site. The core also records what
came, so a second run brings only what is new.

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
  (`"post"`, `"comment"`).

What was brought before is left alone: the import adds and never
changes. A source can still use the earlier IDs. For example, a new
comment can be filed under a post brought by an earlier run.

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
| `StoreFile`, `Files`, `Fetch` | A file among the public ones, under `content/images/<source>/` or `content/files/<source>/` (a picture with its size); the files of earlier runs; a download through the site's outgoing client (the server's own and private addresses refused unless allowed) |
| `Redirect` | Redirects (301) from the old addresses to the new one, with and without the trailing slash; an address another redirect has, or the site answers itself, is skipped and reported |

The writes don't fire the content's hooks. Webhooks, subscriptions'
mail and the action log don't hear of imported content: it is the old
site's history, not news.

`imp.Tx(ctx, fn)` runs `fn` in a transaction. Import one item with its
parts in one, say a post with its comments: if the run stops, the item
is there whole or not at all, and a second run goes on from it.
`imp.Progress(format, …)` writes a line about the progress, and
`imp.Out()` is where the source writes its report.

## A dry run

With `-dry-run`, `imp.DryRun()` is true and every write returns
`importkit.ErrDryRun`. The source reads its input and tells what it
would import without writing anything. What changes nothing is still
allowed: `Imported`, `FindUser`, `ContentType`, `TextFormat`.

## Tests

`Import` is an interface, so a source's own logic can be tested against
a fake of it. A test of the real writes needs a site's database. The
engine's `TestImport` (in `internal/app`) runs a made-up source as `app
import` does and checks the rows it wrote.
