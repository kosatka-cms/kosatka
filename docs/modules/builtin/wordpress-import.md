---
title: WordPress import
description: Bring a WordPress site in from its export with app import wordpress - authors, terms, media, posts, pages and comments, with redirects from the old addresses.
sidebar:
  order: 19
---

The *WordPress import* module (`wordpress_import`) brings a WordPress
site into a Kosatka site from its export file (WXR, *Tools → Export* in
WordPress). It brings the authors, the categories and tags, the media,
and the posts and pages with their comments. The old addresses redirect
to the new ones.

It adds no pages and no tables. It is a source of the `app import`
command:

```bash
app import wordpress -dry-run -uploads ./uploads export.xml
app import wordpress -uploads ./uploads export.xml
```

What it brought is recorded by the core, so a second run with a newer
export brings only what is new.

The module is on by default and does nothing until the command runs. If
it is disabled, the command refuses: enable it on the **Modules** page
(see [Using modules](../using-modules.md)).

The whole move - the export, the media, what becomes what, the
addresses - is described in [Moving from
WordPress](../../guides/import-wordpress.md). The command's flags are
in [the app commands](../../reference/cli.md#app-import).
