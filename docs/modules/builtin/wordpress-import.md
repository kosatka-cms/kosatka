---
title: WordPress import
description: Bring a WordPress site in from its export, in the admin or with app import wordpress - authors, terms, media, posts, pages and comments, with redirects from the old addresses.
sidebar:
  order: 19
---

The *WordPress import* module (`wordpress_import`) brings a WordPress
site into a Kosatka site from its export file (WXR, *Tools → Export* in
WordPress). It brings the authors, the categories and tags, the media,
and the posts and pages with their comments. The old addresses redirect
to the new ones.

It adds a tab to the admin's **Configuration → Import and export**,
**WordPress import**, for those with full access: the export file is
uploaded there and checked first (a dry run that tells what the import
would bring), then imported in the background. And it is a source of the
`app import` command, for a large site or one whose media are copied to
the server:

```bash
app import wordpress -dry-run -uploads ./uploads export.xml
app import wordpress -uploads ./uploads export.xml
```

The module has no tables of its own. What it brought is recorded by the
core, so a second run with a newer export brings only what is new.

The module is on by default and does nothing until an import is run. If
it is disabled, there is no page and the command refuses: enable it on
the **Modules** page
(see [Using modules](../using-modules.md)).

The whole move - the export, the media, what becomes what, the
addresses - is described in [Moving from
WordPress](../../guides/import-wordpress.md). The command's flags are
in [the app commands](../../reference/cli.md#app-import).
