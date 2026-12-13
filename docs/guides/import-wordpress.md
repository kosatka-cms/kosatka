---
title: Moving from WordPress
description: Bring a WordPress site into Kosatka from its export - authors, categories and tags, media, posts and pages with their comments - with redirects from the old addresses.
sidebar:
  order: 22
---

The [WordPress import](../modules/builtin/wordpress-import.md) module
(`wordpress_import`) brings a WordPress site into a Kosatka site from
its export file - on a page of the admin, or with the command `app
import wordpress`: the authors, the categories and tags, the media, the
posts and pages with their pictures, SEO titles and descriptions, and
their comments. The posts' old addresses redirect to the new ones, and
the links in the texts to the old site's files lead to the files here.
The import can be run again with a newer export: it brings only what is
new.

## What you need

- **The export.** In WordPress's admin, **Tools → Export**, *All
  content*, *Download Export File*: an XML file (WXR) of the posts,
  pages, comments, categories, tags, authors and the media's list - not
  the files themselves.
- **The media files**, one of:
  - nothing: the import downloads each file from the old site, which
    must still be online at its address;
  - or a copy of the old site's `wp-content/uploads` directory on the
    server (from the hosting's file manager, `scp`, `rsync` or a
    backup), given to the command with `-uploads`: for an old site that
    is gone. The admin's page only downloads.

  The server's own and private network addresses are refused unless
  `outbound.allow_private_networks` (see [the
  configuration](../reference/configuration.md)) is on.
- **A Kosatka site** installed, its migrations applied (`app migrate
  -apply`): the import refuses a database with pending ones. The
  *WordPress import* module is on by default; if it was disabled,
  enable it on the **Modules** page. Back it up
  first (`app backup site.sql.gz`): the import adds to it, and there is
  no undo but deleting what it brought.

## From the admin

**Configuration → Import and export**, the **WordPress import** tab (for
those with full access):

1. Choose the export file and, if the defaults don't suit, the content
   types of the posts and the pages and the vocabularies of the
   categories and the tags.
2. **Check** uploads the file and reads it: the page tells what the
   import would bring and what it wouldn't. Nothing is changed. Choose
   other settings and check again as often as you like.
3. Back the site up and press **Import**. The page shows how it goes.
   It runs on the server: the page may be closed and opened again.
4. The report is the command's (see below). The redirects from the old
   addresses work at once, without a restart.

The file goes to the server in small parts, so the size of a request the
server or a proxy takes doesn't matter (up to 2 GB in all). It is kept
in the site's private files directory, and deleted after the import - or
in seven days, if it wasn't imported; **Delete the file** deletes it at
once.

**Stop the import** ends it at the item it is at. What was brought
stays, and **Go on with the import** brings the rest. It is the same
after an error, or a restart of the site in the middle.

## From the command line

### A dry run first

```bash
app import wordpress -dry-run -uploads ./uploads export.xml
```

reads the export and tells what would be imported - the authors,
terms, files (with those missing from the uploads directory), posts,
pages and comments - and what wouldn't: other post types (a shop's
products, a forms plugin's entries, menu items), the trash, other
taxonomies, the plugins' shortcodes left in the text. It changes
nothing.

### The import

```bash
app import wordpress -uploads ./uploads export.xml
```

It prints its steps and then a report, for example:

```text
WordPress site Garden Notes (https://garden.example.com) (WXR 1.2)
  authors: created 2, matched by email 1
  categories and tags: 14
  media: 212 of 214, missing 2
  posts: 96, pages: 5 (unpublished 3, scheduled 1)
  comments: 418 (waiting for approval 2); not imported: spam and trash 37, pingbacks and trackbacks 12
  text format: wordpress_html (created)
  plugins' shortcodes left in the text: contact-form-7 (2)
  redirects from the old addresses: 202
Restart the site: it reads the redirects at start.
```

Then **restart the site**: it reads the redirects when it starts.

Each post is imported whole - with its fields, terms, redirects and
comments - or not at all. If the import stops (a network error while
downloading, say), run it again: what was brought is skipped.

## What becomes what

| WordPress | Kosatka |
|-----------|---------|
| Posts | Content of the *Article* type (`-post-type`) |
| Pages | Content of the *Page* type (`-page-type`) |
| Categories, with their parents | Terms of the `category` vocabulary (`-categories`), on the posts' *Categories* field |
| Tags | Terms of the `tag` vocabulary (`-tags`), on the posts' *Tags* field |
| Authors | Accounts (see below) |
| Media | Files of the site, under `content/images/wordpress/…` (pictures) and `content/files/wordpress/…`, in the media library |
| Featured image | The type's first image field, with the picture's alternative text |
| Post text | The body, in the *WordPress HTML* text format |
| Yoast SEO, Rank Math titles and descriptions | The content's SEO title and description; without them, the excerpt is the description |
| Published / scheduled / draft, pending, private | Published / scheduled to publish then / unpublished |
| Sticky posts | Sticky |
| Comments open / closed | Open / closed (hidden, when it has no comments) |
| Comments | Comments, threaded as they were |

In brackets are the command's flags; the admin's page asks the same.

The vocabularies and the fields are created when missing: a vocabulary
with the slug of `-categories` (or `-tags`) is used if the site has
one, and the posts' type gets a taxonomy field for it unless it has
one. With the default slugs the term pages are `/category/<slug>` and
`/tag/<slug>`, and WordPress's term addresses redirect to them (see
below).

### Authors

An author whose email belongs to an account here becomes that account.
The others get a new account - an ordinary member's, named by their
display name, with the profile address of their login - whose password
nobody knows: an author signs in after resetting it (*Forgot your
password?*) with the email they had on the old site. Raise their role
in **Users → User list** if they are to edit. Content whose author isn't in the
export is the importing administrator's (`-user` picks another
account).

### The text

The posts' HTML is what WordPress showed, not what it stored:

- the classic editor's paragraphs and line breaks;
- the block editor's content as it is, without the block markers; the
  blocks WordPress renders by its code (latest posts, a search form…)
  have no HTML of their own and are dropped - the report counts them;
- `[caption]` - a figure with its caption; `[gallery]` - a figure of
  its pictures; `[embed]`, `[video]`, `[audio]` and the embed blocks -
  the link alone in its paragraph, which the [Video
  embeds](../modules/builtin/video-embeds.md) module shows as a player;
- *Read more* (`<!--more-->`) - the site's cut: the lists show the text
  up to it;
- the plugins' shortcodes (`[contact-form-7 …]`) are left as they are
  and counted in the report: replace them by hand, or remove them.

The links to the old site's files - any size WordPress made of a
picture - lead to the files here; the site makes its own sizes of a
picture. Other links to the old site keep their path (`/2024/05/post/`),
so they work here through the redirects.

The text is sanitized like any text the site saves, by the *WordPress
HTML* text format the import creates: Basic HTML's tags and headings
`h5`-`h6`, figures, tables, code, embeds. It is edited as HTML (the
editor would drop what it doesn't know); the import lets the types'
body use it, after Basic HTML, so new texts stay in Basic HTML. Its
filters are Basic HTML's. Change it in **Configuration → Text formats**,
or give an existing format with `-format`.

### Addresses and redirects

The new address follows the type's address pattern (see [Addresses
and SEO](./urls-and-seo.md)) with WordPress's slug for the title:
`/2024/05/sowing-tomatoes/` becomes, say, `/article/sowing-tomatoes`. A
slug of non-Latin letters is transliterated, as the site's own are.
The old address - with and without its trailing slash - redirects there
(301), in **Configuration → Redirects**. An address another redirect
has already is left to it, and so is one the site answers itself -
content, a term's page, a View's page (`/blog`, say): the report lists
them. The plain permalinks (`/?p=123`) get no
redirect.

The categories' and the tags' addresses redirect to their term pages
the same way: `/category/vegetables/tomatoes/` (a child category's
address carries its parents') and `/category/tomatoes/` to
`/category/tomatoes`, `/tag/spring/` to `/tag/spring`. The export
doesn't say what **Settings → Permalinks** has for the category and
tag bases, so these are WordPress's defaults, `category` and `tag`;
add the redirects for other bases yourself.

### Comments

Comments keep their date, thread and status: approved ones are
published, those waiting for approval wait here too. Spam, trash,
pingbacks and trackbacks are not imported. An author's comment becomes
their account's; a guest's keeps the guest's name, shown without a
profile link. The guests' emails and addresses are not imported.

## Running it again

The import keeps what it brought, by the old site's address
(`import_items`). Run with a newer export, it brings only what is new:
new posts, new comments on the posts brought before, new files. What it
brought before is left as it is - edits made there since are not
copied, and content deleted here is not brought back.

## What isn't imported

Menus, widgets, the theme, the site's settings, the plugins' data
(forms, a shop, galleries of their own), other post types and
taxonomies, the users' passwords and the pages' hierarchy (the pages
are flat; their old nested addresses redirect to the new ones). The
report lists the post types and taxonomies it left.

## After the import

1. Restart the site, if it was the command: from the admin's page it
   isn't needed.
2. Look through the report: the missing media, the plugins' shortcodes.
3. Open a few posts with pictures, galleries and embeds.
4. Build the menus ([Menus](./menus.md)) and the front page.
5. Tell the authors to reset their passwords.

## The command's flags

| Flag | Default | |
|------|---------|-|
| `-dry-run` | | Tell what would be imported, change nothing |
| `-uploads <dir>` | | A copy of `wp-content/uploads`; without it the files are downloaded |
| `-post-type` | `article` | The content type of the posts |
| `-page-type` | `page` | The content type of the pages |
| `-categories` | `category` | The vocabulary (its slug) of the categories |
| `-tags` | `tag` | The vocabulary (its slug) of the tags |
| `-format` | `wordpress_html` | The text format of the texts (an existing one; the default is created) |
| `-user` | the first administrator | The account the import is done as |

See also [the app commands](../reference/cli.md#app-import).
