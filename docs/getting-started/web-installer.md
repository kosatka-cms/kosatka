---
title: Install in the browser
description: The web installer - a new site set up in the browser, without commands.
sidebar:
  order: 5
---

A server whose database has no site yet serves the web installer in
place of the site: every page leads to `/install`, where a few steps
gather what [`app install`](../reference/cli.md#app-install) takes as
flags - and, if the server has no database yet, the database too. Once
the site is installed, the same server serves it: no restart, no
commands.

The installer opens when the server starts:

- on an empty database named in its config or environment - the
  container without `SITE_NAME` (see [Run in Docker](./docker.md)), a
  site [`app sites add`](../guides/multisite.md#add-a-site) made without
  its name and administrator, a server whose config is ready;
- with no config file at all (`-config`, `CONFIG_PATH` or `config.yaml`
  in the working directory) and no database in the environment
  (`DB_NAME`) - a binary started on its own. The installer then asks for
  the database and writes the config.

A database that is named but doesn't answer stops the server, as it
always did: an installed site whose database is down never shows the
installer.

## The installation code

The installer opens only with its code. The server writes it to its log
when it starts, with a link that gives it:

```text
  The site isn't installed yet. To install it, open in a browser
    http://localhost:3333/install?code=K7QM-2XWD-9FHP-4TNC
  (or /install on the site's address, with the code K7QM-2XWD-9FHP-4TNC).
```

The link is on `public_base_url` (`PUBLIC_BASE_URL`) when it is set,
else on `localhost` and the server's port. Elsewhere - behind a domain,
a container's port mapped to another - open `/install` on the site's
address and type the code.

Each start of the server makes a new code. To know it beforehand - a
hosting panel where you set the environment but don't read the log -
set your own in `install_code` (`INSTALL_CODE`), at least 8 characters.
`app sites add` does that: it writes a new code to the site's
`site.env` and prints the link with it.

The code is a key to the site until it is installed: whoever has it
creates the administrator. Install soon after the server starts, over
HTTPS when the site is on the internet. Ten wrong codes from one address
close the installer to it for ten minutes.

## The steps

| Step | |
|---|---|
| Language | the site's language: English, or one of the [translations catalog](../guides/languages.md#downloading-a-language) (`translations_catalog_url`). The installer speaks it from the next step on; the browser's language is offered first |
| Database | only when the server has none: MySQL or PostgreSQL, its address, the database's name, the user and password, the encryption (by default encrypted to another host). The installer connects, checks there's no site in it, and writes the config (below) |
| Requirements | the database, the config, the session and secrets keys, the file directories writable, the styles and scripts built. An error stops the install until it is fixed |
| Site | the name, the e-mail its mail comes from (empty - the administrator's), its address (the one you opened the installer at), the time zone (the browser's) |
| Administrator | the first account: name, e-mail and a password you choose |
| Content | the demo content (none, the blog, a theme's demo site), the theme, the modules (the standard ones, all, or chosen - the modules they need come along) |
| Install | what will be made, then the install. Its progress shows step by step; when it's done the site starts and the last page links to it |

Every answer can be changed later in the admin: Site information, the
Appearance page, the Modules page.

## The config the installer writes

When the installer asks for the database, it writes the site's config
where the server looked for one: the `-config` or `CONFIG_PATH` path,
else `config.yaml` in the working directory. The file holds the
database, a new session key (`session.secret_key`) and a new secrets
key (`secrets_key`), and is readable by its owner only. The installer
never replaces a file that's there. The server finds it on its next
start, and so do the commands run from the same directory
(`app migrate`, `app backup`…).

If the server can't write there (a read-only directory), the installer
shows the file's text: save it at the path given, then go on.

Keep the config private, and keep a copy of `secrets_key` with the
backups: it seals the keys saved in the admin and the two-factor
secrets, and a site restored from a backup needs the same one.

With the database in the environment instead (`DB_*`, a container), no
file is written. If `SECRETS_KEY` isn't set, the last page shows a new
one, once: put it in the environment and restart the server. The
session key can't wait: on a live site (`env: prod`) the requirements
step stops until `SESSION_SECRET_KEY` (`session.secret_key`) is set.

## When the install fails

If it fails before anything is written to the database (the translation
couldn't be downloaded, say), the progress page leads back to the
last step. If it fails later, the database holds part of a site: empty it
(drop its tables) and start the server again to install afresh. If the
site is installed but the server can't start it, the page says why: fix
that and restart the server - it serves the site then.

## Without the browser

`app install` makes the same site from the command line, for scripts
and for `app sites add` given the site's name and administrator; the
container runs it when `SITE_NAME` is set.
