---
title: Moving settings between sites
description: Set content types, Views, menus, blocks, roles and SEO up on a test site and move them to the live one as a file - what goes into it, what is compared, what is never touched.
sidebar:
  order: 24
---

A change to how a site is built - a new content type, a View, a menu, a
sidebar - is easier to try on a copy than on the live site. Its settings
then move to the live site as a file: download them from one, look at what
they would change on the other, apply.

It is done in the admin, at **Configuration → Settings transfer**
(administrators with full access), or [from the command
line](#from-the-command-line). It needs no module and works between MySQL
and PostgreSQL sites.

## What a file has

| Section | In the file | What is in it |
|---|---|---|
| Content types and fields | `content_types` | the [content types and field sets](./content-types.md), their fields, the form's and the page's settings; a vocabulary's [fields](./taxonomy.md#term-fields) too, as a field set naming its vocabulary |
| Vocabularies and terms | `vocabularies` | the [vocabularies](./taxonomy.md), and the terms of those you choose with their values of the vocabulary's fields |
| Views (lists) | `views` | the [Views](./views.md): every display with its filters, sorts and fields, and what the displays of one View share |
| Menus | `menus` | the [menus](./menus.md) and their links |
| Blocks | `blocks` | the [blocks](./blocks.md) with a text of their own, and the places of every block in the themes' regions: who sees it and on which pages |
| Image styles | `image_styles` | the [image styles](./files-and-images.md) |
| Text formats | `text_formats` | the text formats: allowed tags, the editor, uploads, filters |
| Date formats | `date_formats` | the [date formats](./languages.md) |
| SEO | `seo` | the [templates](./urls-and-seo.md#seo-titles-and-descriptions) of titles, descriptions, pictures and schema.org markup - everywhere, by content type, by vocabulary, of the front page - and the rules by term |
| Breadcrumbs | `breadcrumbs` | the [breadcrumb rules](./urls-and-seo.md#breadcrumb-rules): which menu link the pages of a type, or of a term, are below |
| Search | `search` | how the [search](./search.md) takes each content type, the categories menu and the picture of a result without one |
| User fields | `profile_fields` | your own fields of the users' [profiles](./users-and-permissions.md#profile-fields) - not what people wrote in them |
| Front page | `front_page` | which View the front page lists |
| Roles and permissions | `roles` | the [roles](./users-and-permissions.md#roles) and what each may do. Taken on the other site only when you [ask for it](#roles) |

The modules' own settings are not in a file yet: set them up on each
site. Nor does a file turn modules, or the search, on and off.

A file never has content, accounts, passwords and keys, or what is the
site's own: its address, name, logo and mail. Files stay too - a field's
default picture, the pictures a block's text shows, a term's pictures
and files: the comparison lists each under **Left to do by hand**, and
you upload it on the other site.

A term's values go with it: texts, numbers, dates, yes/no, lists,
e-mails, phones, links and locations. Its pictures and files stay on
the other site as they are; the values of its fields that name other
terms, content, users or components are listed under **Left to do by
hand**, as the numbers they hold are another site's.

## Moving the settings

1. On the site you have set up, open **Configuration → Settings
   transfer**. Under **Download this site's settings** leave on the
   sections to take. The vocabularies go without their terms: tags are
   usually each site's own. Choose **Choose vocabularies** to take the
   terms of some - sections, say. **Download the file**.
2. On the other site, upload the file on the same page and press **Compare
   with the site**. Nothing changes yet.
3. Read what would change. The file's sections are listed with what is
   new, what will change - each setting as it is and as it will be - and
   what can't be applied, with the reason. The buttons above show only one
   of these, or only what has a warning.

   A section's switch takes it into the transfer or leaves it out; the
   comparison is made again. The roles are [off at first](#roles). What
   can't be applied may need something from a section that is off.
4. Press **Apply**. It runs on the server: the page shows how far it is,
   and may be closed. The site works with the new settings at once, no
   restart is needed.
5. The result tells what is next: what couldn't be applied, what to bring
   by hand, and the roles, if the file has them. Give the roles their
   permissions on what is new: until then only administrators may create
   content of a new type or use a new text format. Take them from the file
   (**Compare the roles**) or set them on the [Permissions
   page](./users-and-permissions.md#permissions).

Compare the file again and there is nothing to change. The order of work
is the same the next time: change the test site, download, compare, apply.

Only the plan you saw is applied. If the site has changed since - someone
edited a menu - nothing is, and the page shows the new comparison. The
uploaded file is kept for a week, or until you delete it.

## From the command line

The same on the server, with the same file. The flags are in [the
reference](../reference/cli.md#app-settings).

1. On the site you have set up, write the file:

   ```bash
   app settings export site.yaml
   ```

   To take the terms of some vocabularies, name these by their slugs:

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

4. Take the roles as well, if you want to:

   ```bash
   app settings import -only roles site.yaml
   app settings import -apply -only roles site.yaml
   ```

To move a part, give `-only` with the sections, on the export or on the
import: `-only image_styles,text_formats`. Better on the import: a full
file tells more about what its parts refer to.

## Roles

A file has the roles and their permissions, but they are left alone until
you switch their section on (`-only roles` on the command line): one
mistake there lets people do what they shouldn't. Take them after the
rest: a permission for a content type is there once the type is.

A role then gets on the other site what it has in the file, and loses
what it hasn't. The comparison names each permission a role gets and
loses, a new role's too.

Only the permissions the first site knows are compared. What a role may
do with a content type or a module that only this site has stays as it is.

Full access moves too, with a note. It is never taken from the last role
that has it and an account: the site would be left without an
administrator. Who has which role is never in a file.

## What applying does

- **It adds and changes, never deletes.** What only the other site has
  is listed under **Only on this site** (`=` on the command line) and
  stays. Delete it in the admin if it should go.
- **All or nothing.** The changes are made in one transaction: an error
  on the way leaves the site as it was.
- **The settings as they were** are saved to a file first. The result's
  page has it at **Download the settings as they were**; the command puts
  it beside the file, as `site.before-<time>.yaml`. Applying that file
  brings the changed settings back; what was added stays until you delete
  it. The server keeps the last ten in its private files directory,
  `settings-transfer/`.
- **What can't be applied is skipped with what needs it**, and the rest
  goes. The reason is under each; the command marks these with `!` and
  exits with code 1.
- **The action log** has who applied which file in the admin and what
  sections.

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
  follow, and so does a View of terms' *Terms link to*. Name the
  displays you move often: then nothing is guessed.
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
  site nor the file has - take its section too. A role only the file has
  comes with the roles' section, before what names it;
- a vocabulary's fields when the other site hasn't the vocabulary, or
  has other fields for it: they stay their vocabulary's. A term's value
  needs its field among the vocabulary's;
- a menu's link to a content item, or a block that shows one (a poll, a
  form), when the other site has nothing at that address - bring the
  content first, then apply the file again;
- a View's filter, an SEO or a breadcrumb rule by a term the other site
  hasn't - take the terms of its vocabulary - or a filter by
  an author with no account there, or a View of terms' filter by a
  vocabulary it hasn't;
- a View of terms that counts the items of a content type the other
  site hasn't, or whose terms link to a list that isn't a page of
  content there;
- a breadcrumb rule whose menu link isn't there or can't be applied;
- a text longer than the site takes, such as a term named with more than
  100 characters: an old site may still have some;
- a View's page whose address is taken there.

The places of blocks in a theme the other site hasn't are passed over,
and the comparison names the theme.

A warning under a change tells what to know before applying: options of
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

The page may change every setting a file has, so only a role with full
access opens it.
