---
title: CSV import and export
description: Make content of a table saved as CSV, in the admin or with app import csv - the rows become items of any content type, the columns their fields - update it from the same table later, and write a type's content as such a table, in the admin or with app export csv.
sidebar:
  order: 20
---

The *CSV import and export* module (`csv_import`) makes content of a table: events,
staff, branches, a catalog, articles. Each row becomes an item of a
content type, each column one of its fields. The table comes from Excel,
Google Sheets, an accounting system or another CMS, saved as CSV.

Run it again with the same table, and the items are updated instead of
added twice. Nothing is ever deleted.

The other way works too: [the items of a type are written as a
table](#export) this import reads - to correct many at once, or to take
them to another site.

It has two tabs in the admin's **Configuration → Import and export**.
**CSV import**: the file, where its columns go, a check of every row, the
import. **CSV export**: the type, the columns, the table. The guide
[Importing a table](../../guides/import-csv.md) goes through them. This
page is about what the module reads and writes, and about its commands,
which take the same settings as flags:

```bash
app import csv -type event -key "Code" -dry-run events.csv
app import csv -type event -key "Code" events.csv
```

The first command is a dry run: it reads the table, checks every row and
tells what would be added and changed, and what is wrong. The second one
imports. The flags go before the file's name.

The module has no tables of its own. It is on by default and does nothing
until an import is run; if it is disabled, its pages are gone and the
commands refuse (see
[Using modules](../using-modules.md)).

## The table

- The first row names the columns. Two columns can't have the same name.
- The encoding is found out: UTF-8, UTF-16, or else the usual one of the
  site's language (Windows-1251 for Russian, Windows-1252 for English,
  German, Spanish). `-encoding` names another one.
- The sign between the cells is found out from the first row: a comma, a
  semicolon, a tab or `|`. `-delimiter` names another one.
- A cell with that sign, a quote or a line break in it is in quotes, and
  a quote in it is doubled. Spreadsheets do this themselves.
- An Excel workbook (`.xlsx`) isn't read: save the sheet as *CSV UTF-8*.

## Where the columns go

A column goes where its name says: a field's label or machine name, or
one of the item's own parts. The names are known in the site's language
and in English. For the rest, say it with `-map`, once for each column:

```bash
app import csv -type event -key "Code" \
  -map "Name=title" -map "Starts=field_date" -map "Our notes=" \
  events.csv
```

On the page of the admin each column has a list to choose from, and what
was chosen is kept for the next table of the type. The page also guesses
a little more: *Price, EUR* goes to *Price*, *Name* to the title.

An empty target (`"Our notes="`) leaves the column out. A column that
goes nowhere isn't an error: the report lists every column with where it
goes.

`app import csv -type event -fields` lists where the columns may go in
the type. Besides the type's fields, these are an item's own parts:

| Target | What the cell has |
|---|---|
| `title` | The title. A new item needs one |
| `path` | The address on the site. Without it a new item gets one by its type's pattern |
| `old_path` | The address the page had before, whole or from the site's root: it will redirect to the new one |
| `author` | The username or email of an account of the site |
| `created` | The creation date |
| `published`, `promote`, `sticky` | Yes or no: published, on the front page, at the top of lists |
| `seo_title`, `seo_description` | The page's title and description for search engines |

and the parts of a field's value, when it has them: a date's
`field_date:time`, `field_date:end` and `field_date:end_time`, a link's
`field_site:title`, a picture's `field_photo:alt` (the alternative text),
a location's `field_place:address` - and `field_place:lat` with
`field_place:lng`, when the table has the latitude and the longitude in
two columns.

Several columns may go to one field that takes several values: *Photo 1*,
*Photo 2*, *Photo 3*.

## What the cells have

A cell is written as a person would write it. The rules of the field -
required, its length, its least and greatest number, the roles of its
users - are those of the site's own form.

| Field | What is read |
|---|---|
| Text | As it is. A field of formatted text takes HTML, cleaned by its text format; a text without tags becomes paragraphs |
| Number | `1200.50`, `1 200,50`, `1,200`, with the field's unit or a currency sign |
| Date | `17.01.2027`, `2027-01-17`, `17/01/2027`, with a time or without: `17.01.2027 19:00`. `-month-first` reads `01/02/2027` as January 2. The time is the site's |
| Yes or no | `yes`, `no`, `true`, `false`, `1`, `0`, and the same in the site's language |
| List | The choice's label or its value |
| Terms | Names, with the parent before it if you like: `Shoes > Sale`. One that isn't in the vocabulary is added, under its parent if given, and so is a parent that isn't there; `-no-new-terms` makes it a mistake |
| Content | The title, the address or the ID of an item. An earlier row's item can be named |
| User | The username or email. Accounts aren't created |
| Image, file | A web address. The file is downloaded, redirects followed, and checked as an upload in the form is; the same address isn't downloaded twice |
| Link, email, phone | As in the form |
| Location | The latitude and the longitude in degrees: `59.9386, 30.3141` |

Several values in one cell are separated by a comma; `-separator ";"`
changes that. A term or a title with a comma in its name is still
recognised when the whole cell is its name; among others, put a backslash
before that comma: `Music\, dance, Film` is two values. An address with a
comma in it needs the same, and so does the comma inside a location among
others: `59.9386\, 30.3141, 59.95\, 30.3`.

If several terms have the name in the cell, the report lists them as they
can be told apart - `Clothing > Sale`, `Shoes > Sale`, or the term's address
(`catalog/sale-0`) when the parent isn't enough. Write one of these.

Blocks can't be filled from a table.

## The key

`-key` names the column a row is known by: a code, a number, an address -
something that stays the same when the rest changes. The site remembers
which item each key made, and the next import of the row changes that
item:

- Only what the table has changes. The fields without a column stay as
  they are, and so do the address and whether the item is published.
- An empty cell changes nothing. `-clear-empty` makes it empty the field.
- A row with nothing new isn't written. If the type keeps a history, the
  previous version stays in it.
- A cell that has what [the export](#export) would write now changes
  nothing, though its text was saved by earlier rules of its format.
- If the key's column also goes to a field, the title or the address, an
  item with that value made on the site by hand is found and updated.
- A column that goes to `path` is the key by itself when `-key` names no
  other. A row with no address in it is a new item.
- An item deleted on the site stays deleted, and the report says so.
  `-recreate` adds such items again.
- An item whose row is gone from the table stays on the site.

The keys are kept for the content type. If two tables of one type both
number their rows 1, 2, 3 for different things, give each a name
(`-name shops`, `-name offices`), or the second would change the items of
the first.

Without a key, a row is known by all its cells together. The same table
again adds nothing, but a row changed in it comes as a new item.

## Mistakes

A row with a mistake is skipped and the others are imported. The report
names the row by its number in the spreadsheet and says what is wrong:

```text
Table events.csv (windows-1251, the cells separated by ";")
  columns:
    Code   field_code, the key
    Name   title
    Date   field_date
    Price  field_price
    Notes  not imported
  rows: 214
  added: 198 (not published: 198)
  changed: 12
  left as they are: 2
  skipped, with mistakes: 2
    row 17 "Winter fair": Date: "17.13.2027" is not a date: write it as 17.01.2027 or 2027-01-17
    row 90 "Open day": Price: "from 500" is not a number
  what changed:
    row 4 "Jazz evening": Price: 900 -> 1200
```

On the page of the admin these are lists, and the skipped rows can be
downloaded. `-failed mistakes.csv` writes the skipped rows to a table of the same
columns, with one more that tells why. Correct the rows there and import
that file the same way.

A picture that can't be downloaded doesn't stop its row, unless the field
is required: the item is saved without it, and the report says so. An
address that doesn't answer is tried once an import, however many rows
have it.

## Export

The **CSV export** tab and `app export csv` write the items of a type as
a table, each a row, in the order they were added. The page
shows the columns with an example of each and gives the file to the
browser; the command writes the same table to a file or to the output:

```bash
app export csv -type event events.csv
app export csv -type event -columns title,field_price -only published prices.csv
```

The import reads that table as it is: the columns are named as the fields,
the cells are written as [above](#what-the-cells-have). Brought back
untouched, it changes nothing.

**To correct many items at once**, export them, correct the cells in a
spreadsheet, save it as CSV and import it. The check shows what would
change. A row is known by the item's address, the column that is always
there, so the address itself can't be changed this way.

**To take them to another site**, transfer the content type and its terms
there first (see [Moving settings between
sites](../../guides/settings-transfer.md)), then import the table. The
items come under the same addresses; those the site already has at them
are updated. Both sites should speak one language: the columns' names, the
yes and no are in the site's.

| What | How it is written |
|---|---|
| Address | The path: `events/winter-fair`. An item without one - the whole address it is at: `https://example.com/node/12` |
| Number | With the site's decimal sign, no spaces, no unit: `1200.5` |
| Date | `2027-01-17 19:00`, in the site's time zone |
| Yes or no, list | In the site's language; a choice by its label |
| Terms | By name. One of several with that name - with its parent (`Shoes > Sale`), or by its address |
| Content | By its address: `/events/winter-fair` |
| User, author | The username |
| Image, file | The whole web address. On the same site it stays the same file; another site downloads it |
| Formatted text | HTML, as it is kept. The pictures and links inside it stay as they are |

- **The columns.** All the fields, the title, the address, whether it is
  published and the creation date. `-columns all` adds the author, the
  front page, the top of lists and the page's SEO; `-columns
  title,field_price` takes only those named, with the address. `-fields`
  lists them.
- **What isn't in the table.** Blocks, files kept private, comments, the
  history. The page and the command name the fields left out. It isn't a
  backup: for that, see [Backups](../../guides/production.md#10-backups).
- **Files need the site's address.** Set it on the *Site information*
  page or as `public_base_url`; without it another site can't download
  them.
- **Items that name each other.** An item's reference is found when the
  other one is there already or is above it in the table. If it is below,
  the row is told as one with a mistake: import the table once more and
  it comes.
- **Cells that look like formulas** get an apostrophe before them, so that
  a spreadsheet doesn't run them. The import takes it off.
- **A spreadsheet may spoil cells** as it opens or saves a table: a code's
  leading zeros, a phone's plus, texts longer than it can hold (32,767
  characters in Excel). Look through the check before importing, or export
  only the columns you are going to correct.

## Publishing

New items aren't published: look at them in **Content** first and publish
them together there. `-publish` publishes them at once, and a column for
`published` decides for each row. The items of a type with an [editorial
workflow](https://github.com/kosatka-cms/kosatka-module-workflow) should
be left unpublished: the workflow publishes them.

Webhooks, subscriptions and the action log don't hear of the imported
items.

## A table every night

The command works for a scheduled update too, say from an accounting
system's nightly export. With `-key` only what differs is written:

```cron
30 3 * * * cd /opt/example && ./app import csv -type product -key "Code" -failed mistakes.csv export.csv
```

Skipped rows don't make the command fail: look in `mistakes.csv`. It is
written anew each time, and has only the columns' names when every row
was imported.

## The flags

| Flag | What it does |
|---|---|
| `-type <type>` | The content type (its machine name). Required |
| `-fields` | List where the columns may go, and stop |
| `-key <column>` | The column a row is known by. Without it - the one that goes to `path`, if there is one |
| `-map "<column>=<target>"` | Where a column goes; repeat it for each |
| `-publish` | Publish the new items |
| `-clear-empty` | An empty cell empties the field |
| `-no-new-terms` | A term that isn't there is a mistake |
| `-month-first` | `01/02/2027` is January 2 |
| `-separator <sign>` | What separates several values in a cell (a comma); `""` - a cell is one value |
| `-failed <file>` | Where to write the skipped rows |
| `-recreate` | Add again the items deleted on the site |
| `-name <name>` | The table's own name, for several tables of one type |
| `-encoding`, `-delimiter` | How the file is read, when it isn't found out right |
| `-dry-run`, `-user <name>` | Every import's: change nothing; the account the items are added as |

An interrupted import goes on when it is run again.

Those of `app export csv [flags] [<file>]`, which writes to the output
without a file:

| Flag | What it does |
|---|---|
| `-type <type>` | The content type (its machine name). Required |
| `-fields` | List the columns there may be, and stop |
| `-columns <names>` | The columns, comma-separated, or `all` |
| `-only published` | Only the published items; `unpublished` - only the others |
| `-limit <number>` | Only so many of the items, those added last |
