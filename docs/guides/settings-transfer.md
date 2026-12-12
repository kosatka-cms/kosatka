---
title: Moving settings between sites
description: Set content types, fields, vocabularies, text formats and image styles up on a test site and move them to the live one as a file - what goes into it, what is compared, what is never touched.
sidebar:
  order: 23
---

A change to how a site is built - a new content type, a field, an image
style - is easier to try on a copy than on the live site. Its settings
then move to the live site as a file: export them from one, look at what
they would change on the other, apply.

The command needs no module and works between MySQL and PostgreSQL sites.
Its flags are in [the reference](../reference/cli.md#app-settings).

## What a file has

| Section | What is in it |
|---|---|
| `date_formats` | the [date formats](./languages.md) |
| `image_styles` | the [image styles](./files-and-images.md) |
| `text_formats` | the text formats: allowed tags, the editor, uploads, filters |
| `vocabularies` | the [vocabularies](./taxonomy.md), and the terms of those you name |
| `content_types` | the [content types and field sets](./content-types.md), their fields, the form's and the page's settings |

Views, menus, blocks, roles and the modules' settings are not in a file
yet: set them up on each site.

A file never has content, accounts, passwords and keys, or what is the
site's own: its address, name, logo and mail. A field's default picture
is a file, so it stays too: the export tells about each, and you upload
it on the other site by hand.

## Moving the settings

1. On the site you have set up, write the file:

   ```bash
   app settings export site.yaml
   ```

   The vocabularies go without their terms: tags are usually each site's
   own. To take the terms of some - sections, say - name the
   vocabularies by their slugs:

   ```bash
   app settings export -terms sections,genres site.yaml
   ```

2. Copy the file to the other site's server and compare. Nothing changes
   yet:

   ```bash
   app settings import site.yaml
   ```

   ```text
   image_styles
     + image style cover (Cover)
   content_types
     ~ content type article (Article)
         show_view_count: false -> true
     ! field field_price
         can't be applied: the field here is of another type: text, not number
     + type's field article.field_tags (Tags)
     = content type event (Event)
   + to add: 2, ~ to change: 1, ! can't be applied: 1, = only on this site, stays: 1
   ```

3. Apply:

   ```bash
   app settings import -apply site.yaml
   ```

   and restart the site: it reads some of the settings at start.

4. Give the roles their permissions on what is new: who may create and
   edit content of a new type, who may use a new text format. Until then
   only administrators can (see [Users and
   permissions](./users-and-permissions.md)).

To move a part, give `-only` with the sections, on the export or on the
import: `-only image_styles,text_formats`.

Run it again and it finds nothing to change. The order of work is the
same the next time: change the test site, export, compare, apply.

## What applying does

- **It adds and changes, never deletes.** What only the other site has
  is listed with `=` and stays. Delete it in the admin if it should go.
- **All or nothing.** The changes are made in one transaction: an error
  on the way leaves the site as it was.
- **The settings as they were** are saved beside the file first, as
  `site.before-<time>.yaml`. Applying that file brings the changed
  settings back; what was added stays until you delete it.
- **What can't be applied is skipped with what needs it**, and the rest
  goes. The reason is under each `!`, and the command exits with code 1.

A thing is the same on both sites when its machine name is the same (a
vocabulary's and a term's - the slug). Give a new machine name on one
site, and the other gets a new thing beside the old one.

What can't be applied, most often:

- a field of the same name and another type;
- a field with several values made single while content has several;
- a vocabulary, a text format, a role or a field set that neither the
  site nor the file has - export its section too, or add the role.

A `note:` under a change tells what to know before applying: options of
a list that go, who may view a type's content, a text format that keeps
scripts, files that become public.

## Before you apply a file

A file sets what visitors may see and what HTML the texts keep, so
applying one is an administrator's work. Apply only files of your own
sites. Read the comparison first, and take
[a backup](./production.md) of a live site, as before any update.

Modules on the first site and not on the second are named at the end of
the comparison. Their fields' formatters and text filters move as names
and start working once the module is on.
