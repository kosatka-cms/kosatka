---
title: Moving settings between sites
description: Set content types, Views, menus, blocks, roles and SEO up on a test site and move them to the live one as a file - what goes into it, what is compared, what is never touched.
sidebar:
  order: 23
---

A change to how a site is built - a new content type, a View, a menu, a
sidebar - is easier to try on a copy than on the live site. Its settings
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
| `roles` | the [roles](./users-and-permissions.md#roles) and what each may do. Taken on the other site only when you [ask for it](#roles) |
| `profile_fields` | your own fields of the users' [profiles](./users-and-permissions.md#profile-fields) - not what people wrote in them |
| `vocabularies` | the [vocabularies](./taxonomy.md), and the terms of those you name |
| `content_types` | the [content types and field sets](./content-types.md), their fields, the form's and the page's settings |
| `views` | the [Views](./views.md): every display with its filters, sorts and fields, and what the displays of one View share |
| `menus` | the [menus](./menus.md) and their links |
| `blocks` | the [blocks](./blocks.md) with a text of their own, and the places of every block in the themes' regions: who sees it and on which pages |
| `front_page` | which View the front page lists |
| `seo` | the [templates](./urls-and-seo.md#seo-titles-and-descriptions) of titles, descriptions, pictures and schema.org markup - everywhere, by content type, by vocabulary - and the rules by term |
| `breadcrumbs` | the [breadcrumb rules](./urls-and-seo.md#breadcrumb-rules): which menu link the pages of a type, or of a term, are below |
| `search` | how the [search](./search.md) takes each content type, the categories menu and the picture of a result without one |

The modules' own settings are not in a file yet: set them up on each
site. Nor does a file turn modules, or the search, on and off.

A file never has content, accounts, passwords and keys, or what is the
site's own: its address, name, logo and mail. Files stay too - a field's
default picture, the pictures a block's text shows: the export tells
about each, and you upload it on the other site by hand.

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
   views
     ~ view display latest (Latest articles)
         fields.field_tags: none -> {field: "field_tags", tags: "badges"}
         settings.page_size: 10 -> 12
   menus
     + menu link main: News / Reviews (Reviews)
   + to add: 3, ~ to change: 2, ! can't be applied: 1, = only on this site, stays: 1
   ```

3. Apply:

   ```bash
   app settings import -apply site.yaml
   ```

   and restart the site: it reads some of the settings at start.

4. Give the roles their permissions on what is new: who may create and
   edit content of a new type, who may use a new text format. Until then
   only administrators can. Do it on the [Permissions
   page](./users-and-permissions.md#permissions), or take the roles from
   the file as well:

   ```bash
   app settings import -only roles site.yaml
   app settings import -apply -only roles site.yaml
   ```

To move a part, give `-only` with the sections, on the export or on the
import: `-only image_styles,text_formats`. Better on the import: a full
file tells more about what its parts refer to.

Run it again and it finds nothing to change. The order of work is the
same the next time: change the test site, export, compare, apply.

## Roles

A file has the roles and their permissions, but an import leaves them
alone until you name them with `-only roles`: one mistake there lets
people do what they shouldn't. Take them after the rest: a permission for
a content type is there once the type is.

A role then gets on the other site what it has in the file, and loses
what it hasn't. The comparison names each permission:

```text
roles
  ~ role editor (Editors)
      permissions.create event content: false -> true
      permissions.publish content: true -> false
      note: permissions are taken away from those who have it: 1
Permissions not here, of a module that isn't on or a content type that isn't here, are passed over: create poll content
```

Only the permissions the first site knows are compared. What a role may
do with a content type or a module that only this site has stays as it is.

Full access moves too, with a note. It is never taken from the last role
that has it and an account: the site would be left without an
administrator. Who has which role is never in a file.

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

## What is the same on both sites

A thing is the same on both sites when its machine name is the same (a
vocabulary's and a term's - the slug). Give a new machine name on one
site, and the other gets a new thing beside the old one.

Some things have no name that lasts:

- **A View's display** is called `view_12`, by its number, until you name
  it in its settings, and the number is another on every site. Such a
  display is found by its address, else by its label and type when only
  one has them. It keeps its name on the other site; a new one is named
  by its label. Menus, blocks and texts in the file that refer to it
  follow. Name the displays you move often: then nothing is guessed.
- **A menu's link** is found by where it leads or by its title in the same
  place of the menu, or by both elsewhere in it. So a link can change its
  title, its target or its place.
- **A block's place** is found by its theme and what is placed there.
- **An SEO or a breadcrumb rule** is found by what it is for - the content
  type, the field, the terms - else by what it does with other terms of
  the same field.

The Views applied are published at once: visitors see them as they are in
the file, changes not published yet included. The comparison tells where
there are such.

## What can't be applied

Most often:

- a field of the same name and another type;
- a field with several values made single while content has several;
- a vocabulary, a text format, a role or a field set that neither the
  site nor the file has - export its section too. A role only the file
  has comes with `-only roles`, before what names it;
- a menu's link to a content item, or a block that shows one (a poll, a
  form), when the other site has nothing at that address - bring the
  content first, then apply the file again;
- a View's filter, an SEO or a breadcrumb rule by a term the other site
  hasn't - export the terms of its vocabulary (`-terms`) - or a filter by
  an author with no account there;
- a breadcrumb rule whose menu link isn't there or can't be applied;
- a text longer than the site takes, such as a term named with more than
  100 characters: an old site may still have some;
- a View's page whose address is taken there.

The places of blocks in a theme the other site hasn't are passed over,
and the comparison names the theme.

A `note:` under a change tells what to know before applying: options of
a list that go, who may view a type's content, a text format that keeps
scripts, files that become public, a block other people will see, a
profile field that becomes required.

## Before you apply a file

A file sets what visitors may see and what HTML the texts keep, so
applying one is an administrator's work. Apply only files of your own
sites. Read the comparison first, and take
[a backup](./production.md) of a live site, as before any update.

Modules on the first site and not on the second are named at the end of
the comparison. Their fields' formatters and text filters move as names
and start working once the module is on.
