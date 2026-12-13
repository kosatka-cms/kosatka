---
title: Importing a table
description: Make content of a table from Excel, Google Sheets or another program - choose where each column goes, check every row, import - and write the site's content as such a table, to correct it and bring it back.
sidebar:
  order: 23
---

A list that lives in a table - events, staff, branches, products, old
articles - can become content without typing it in: each row an item,
each column one of its fields. **Configuration → Import and export**, the
**CSV import** tab, does it in four steps, and nothing changes on the
site until the last one.

The page is for those with full access. It belongs to the [CSV import
and export](../modules/builtin/csv-import.md) module, which is on by
default; if it was disabled, enable it on the **Modules** page. The same
import runs as a command, for a table that comes every night.

## Before you start

- **The content type.** Its fields must be there: the import fills
  fields, it doesn't create them. See [Content
  types](./content-types.md).
- **The table as CSV.** In Excel, *Save as → CSV UTF-8*; in Google
  Sheets, *File → Download → Comma-separated values*. The first row
  names the columns, and no two names are the same.
- **A column of codes**, if you are going to bring the table again: a
  number, an article code, anything that stays the same when the rest of
  the row changes.

No table yet? **Download a sample** on the first step gives an empty one
with the columns of the chosen type. Fill it in and the columns will
find their places by themselves. To correct what is on the site already,
[export it as a table](#the-sites-content-as-a-table) first.

## 1. The file

Choose the content type the rows become and the table. The file goes to
the server in small parts, so the size of a request the server takes
doesn't matter.

## 2. The columns

Each column of the table is shown with a few of its values and the place
it goes to. The columns named as the fields have found theirs; choose
the rest from the lists, or leave *Don't import*. Under the table are the
fields that stay empty, and what a new item can't be saved without.

If there are signs instead of letters, or everything is in one column,
open *Read as…* at the top, choose another encoding or sign between the
cells and press **Read again**.

Then the settings:

- **Know a row by the column** - the column of codes, or that of the
  pages' addresses: it is chosen by itself if the table has one. When the table
  comes again, the row with the same code updates its item. Without it
  the same table again adds nothing, but a row changed in it comes as a
  new item.
- **New items** - left unpublished, to look at them first, or published
  at once. If a column goes to *Published*, it decides for each row.
- **Terms the site doesn't have** - a category or a tag named in the
  table is added to its vocabulary, or the row is skipped as one with a
  mistake.
- **Between several values in a cell** - in *Music, For children* a
  comma separates two terms.
- **An empty cell empties the field** - off: an empty cell changes
  nothing.
- **Bring back what was deleted** - off: an item of an earlier table
  deleted on the site stays deleted.

All of this, and where the columns went, is kept for the next table of
the same type.

## 3. The check

**Check** reads every row by the rules of the site's own form and shows
what the import would do. It changes nothing.

- **Rows with mistakes** - what is wrong with each, by its number in the
  table: a date that doesn't exist, a hall the site doesn't have. These
  rows will be skipped and the others imported. **Download these rows**
  gives them as a table of their own, with a column that tells why.
- **Will change** - the items the rows update, with each value before
  and after.
- **Will be added** - the new items.
- **Along with them** - new terms, files to be downloaded.

If something isn't what you meant, go back to the columns: check as
often as you like.

## 4. The import

Back the site up and press **Import**: there is no undo. It runs on the
server, so the page may be closed and opened again. If it is stopped or
interrupted, what came stays, and **Go on with the import** brings the
rest.

In the end the page tells what was added, changed and skipped, and what
is next:

- look through the new items and publish them together (the link opens
  **Content** with the unpublished ones of the type);
- correct the skipped rows and upload them, or the whole table, again;
- add by hand what didn't come - a picture whose address doesn't answer.

The table is deleted from the server after the import, or in seven days
if it wasn't imported.

## The same table again

Correct the table where it lives, save it as CSV and bring it the same
way. With a column of codes only what differs is written: the check
shows it before you agree. Nothing is ever deleted: an item whose row is
gone from the table stays on the site.

## The site's content as a table

Prices to correct in two hundred products, dates to move, a list to send
to a colleague: the **CSV export** tab of **Configuration → Import and
export** gives the items of a content type as a table, each a row.
Nothing changes on the site.

Choose the type and the items - all of them, the published or the
unpublished ones. Under them are the columns the table may have, with
what one of the latest items has in each; a field it leaves empty shows
another item's value and whose it is. The fields are chosen already; add
the author, the page's SEO and the rest if you need them, or leave only
what you are going to correct. The address is always there: the import
knows an item by it. The bar at the bottom tells how many rows and
columns there will be, and **Download the table** gives the file.

To bring it back:

1. Correct the cells in Excel or Google Sheets. Don't touch the
   addresses: a row with another address is another item.
2. Save the table as CSV and bring it to the **CSV import** tab, to the
   same type. The columns find their places by themselves.
3. Look through the check. **Will change** lists only what you corrected;
   if there is more, the spreadsheet changed some cells by itself - dates
   and codes are what it likes best.

A column that isn't in the table stays as it is on the site, and so does
an item whose row you deleted.

The same table takes the items to another site of yours. First bring the
content type and its terms there with [Settings
transfer](./settings-transfer.md), then import the table; the pictures
and files are downloaded from this site by their addresses.

What exactly each kind of field reads and how the export writes it, the
pictures and the addresses of the old site are in the [module's
reference](../modules/builtin/csv-import.md#what-the-cells-have).
