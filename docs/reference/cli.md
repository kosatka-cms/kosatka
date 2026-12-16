---
title: The app commands
description: Every command of the engine's binary, with its flags.
sidebar:
  order: 1
---

The engine's binary is `app` (`go run ./cmd/app`, or the binary built
from `./cmd/app`; a site with modules of its own builds its own binary,
which has the same commands). Without a command it serves the site; with
one it runs the command and exits. `app help` lists them.

The server and the commands take their config file from `-config <file>`
before the command (`app -config site.yaml migrate`), from
`CONFIG_PATH`, else `config.yaml` in the working directory (see
[the configuration](./configuration.md)); its `engine_dir` applies to
the commands too. Without one, the commands that need it say so and
exit with code 1; the server runs on the environment's settings (see
below).

## `app`

```bash
app [-config <file>]
```

Serves the site on the config's `port`. Run it from a directory with the
engine's `web/` and `themes/`, or - a site sharing the engine - from the
site's directory with `ENGINE_DIR` set (see
[Several sites on one server](../guides/multisite.md)). It stops on
`SIGINT` or `SIGTERM`, waiting for the requests in flight and then for
its background jobs (the cache's refresh, the scheduled ones) before
closing the database, within `timeouts.shutdown`. If it can't serve -
its port taken, say - it exits with code 1, so its service manager sees
it. A request whose handler panics gets a 500, and the log gets the
panic with its stack.

On a database with no site yet - or with no config file and no database
in the environment - it serves the
[web installer](../getting-started/web-installer.md) in place of the
site, its link and code in the log, and serves the site once it is
installed, without a restart. A database named that doesn't answer
stops it, as before.

## `app install`

```bash
app install -site-name <name> -admin-name <user> -admin-email <e-mail> \
  [-language en [-translations <url>]] [-demo | -demo-set <set>] [-theme <theme>] [-modules <list>]
```

A new site on an empty database: the schema of the core and of the
site's modules, their starter settings, the site's name and language, the
first administrator and the starter content (the *Article* and *Page*
content types, the front page list, the main menu, a copyright block in
the footer, the `kosatka` theme and its logo). The starter content is
data, `internal/app/starter/starter.yaml`; its labels are translated into
the site's language. It prints the
administrator's generated password once, and, when `SECRETS_KEY` isn't
set, a newly generated one to put in the site's env file. The site's name, its
administrator and the starter content are saved in one transaction: if
it fails, none of them is. On a database that has a site already it
refuses with exit code 3 (other failures exit 1, a wrong flag 2):
updates go through `app migrate`. A failed install leaves its schema:
start again on an empty database.

| Flag | |
|---|---|
| `-site-name` | the site's name (required) |
| `-admin-name` | the administrator's username (required) |
| `-admin-email` | the administrator's e-mail, also the site's (required) |
| `-language` | the site's language and that of the starter content: `en` (the default, the only one built in) or one of the translations catalog - downloaded first, as `app translations add` does, and refused before anything is installed when the catalog hasn't it |
| `-translations` | the translations catalog a `-language` that isn't built in comes from (an `index.json`'s address or file); by default the config's `translations_catalog_url` |
| `-demo` | add the demo content: articles with covers, sections, tags, comments from demo users, sidebar blocks, an *About* page in the menu, a footer menu, and the installed modules' own demo content |
| `-demo-set` | the demo content of another demo set (implies `-demo`): `blog` (the one above), a set of `internal/app/demoset/sets` or a theme's own demo site, by the theme's directory (`themes/<theme>/demo/<lang>.yaml`; the site gets that theme unless the set names another). A set is in the languages it has files for; another `-language` is refused. See [Demo sets](../contributing/demo-sets.md) |
| `-theme` | the site's theme, a directory of `themes/`: the starter's (and the demo's) blocks and menus go in its regions. Empty - the demo set's, else `kosatka` |
| `-modules` | the site's modules: names separated by commas, `all` or `none`. Empty - the standard ones (forms, private messages, subscriptions, video embeds, maps, the action log, the 404 log, the WordPress import and the CSV import and export) and, with `-demo-set`, the modules the set has content for. A module a listed one requires is added. The others are installed later, when enabled on the Modules page |

## `app migrate`

```bash
app migrate                    # list what would run
app migrate -apply             # run it
app migrate -apply -additive   # run what the binary still running is fine with
app migrate -baseline          # record everything as applied, running nothing
app migrate -apply -if-installed   # nothing on a database with no site yet
```

The schema migrations of the core and of every module that is enabled or
already installed; a module that is switched off and was never installed
is skipped. Migrations are built into the binary and recorded in the
`schema_migrations` table. A module enabled but not installed yet (switched
on in the database, say) is installed by `-apply` as the Modules page
installs it: its tables, its install step, its blocks placed in the site's
theme, its labels in the site's language. A module installed in the
database that the binary doesn't have is listed
(`<name>: installed in the database, not in this binary`) and left as
it is: see
[Using modules](../modules/using-modules.md#a-module-installed-in-the-database-but-not-in-the-binary).

The list names the data a step deletes, so look at it before `-apply`:

```text
core: pending schema 20261113002726_drop_alt_title - deletes: column content_types.title_display, column content_types.alt_title_field
migrate: 1 of them would delete data - back the database up first; run with -apply to apply them
```

Only the schema files are looked into: what a data step (`pending data`)
does to the rows isn't listed.

`-additive` (with `-apply`) runs, in each set, only the steps before its
first schema file that drops or changes something (a table, a column or
an index dropped, a column renamed or changed, rows deleted): what the
older binary, still serving the site, is fine with. Run it before you
restart with the new binary, so the new code finds its new columns at
once, and `-apply` after the restart for the rest. A set stopped early
is listed.

`-baseline` is for a database that already has the schema but no record
of it (for example one moved from another installation); run it once.

`-if-installed` does nothing (exit code 0) on a database with no site
yet: a start script runs migrate before the server, and the server's web
installer makes the site (the container's start does).

A database whose recorded migrations the binary doesn't know, without
its first one (the baseline) - set up by an engine whose migrations were
squashed since - stops `migrate` with a message saying so, before
anything runs. A database for trying the engine out is started again
empty (`docker compose down -v` for [Docker](../getting-started/docker.md)).

## `app theme`

Themes kept in their own git repositories. These commands need neither
the config nor the database; run them from the directory with `themes/`.
Installed versions and checksums are kept in `themes/themes.lock`.

| Command | |
|---|---|
| `app theme new <name> [-label <label>] [-dir <dir>]` | start a theme: a manifest with the engine's regions and an accent colour setting, a stylesheet, a Russian catalog of its strings and a README, in `themes/<name>` (or `-dir`, e.g. `../kosatka-theme-<name>` for a repository of its own). `-label` - its name on the Appearance page (by default from `<name>`: `sea-breeze` - *Sea breeze*). It passes `app theme check`; see [Create a theme](../themes/create-a-theme.md#a-quick-start) |
| `app theme list [-updates]` | the themes under `themes/`: those installed from a repository with their version and source, the others as shipped with the project; `-updates` also asks each installed theme's repository for a newer release |
| `app theme add <repository>[@v1.2.0] [-name <dir>]` | install a theme from its git repository: its newest release, or the one given. `-name` - the directory under `themes/` (by default the repository's name) |
| `app theme update <name>[@v1.2.0]` | move an installed theme to a release (its newest by default) |
| `app theme remove <name>` | delete an installed theme |
| `app theme verify` | check the installed themes are what `themes/themes.lock` says |
| `app theme check [dir]` | check a theme before its release (by default the current directory): its manifest and the files it names, its own files its templates and stylesheets refer to, resources from other servers, each language's catalog against the theme's strings, its `version` against its repository's latest tag. Prints problems and warnings; exits with 1 when there is a problem. See [Distributing a theme](../themes/distribute.md#checking-a-theme) |
| `app theme search [words] [-catalog <url>]` | search the themes' catalog (by default `$THEMES_CATALOG_URL`) |
| `app theme index -list themes.txt -out index.json` | build a catalog from a list of themes' repositories, one a line. With `$GITHUB_TOKEN` it reads the repositories' stars without the anonymous rate limit |

## `app module`

Modules from outside the engine: Go modules that register themselves. A
site that has one builds its own binary (its `main` calls
`kosatka.Main()`), and `add` and `remove`, run in the directory of that
site's main package, edit its `go.mod` and `kosatka_modules.go`.
Rebuild the binary after them.

| Command | |
|---|---|
| `app module new <path> [-name <name>] [-dir <dir>]` | start a module in a Go module of its own (`<path>`, e.g. `github.com/you/kosatka-module-notes`): a page with its test, a stylesheet, a Russian catalog, a README and GitHub workflows (the tests, a release on each `vX.Y.Z` tag), requiring the engine release the binary is of. `-name` - its machine name (by default from the path: `notes`), `-dir` - where to write it (by default the path's last part). Needs no site; see [Write a module](../modules/write-a-module.md#a-quick-start) |
| `app module list` | the modules the binary has: the engine's and those from outside it, with their Go modules' versions; then its [file storages](../guides/file-storage.md) |
| `app module add <path>[@version]` | add a module, or a file storage (`go get`; the latest version without one) |
| `app module remove [-force] <path>` | remove it. It refuses while the module is installed in the site's database (the config: `-config` or `CONFIG_PATH`): uninstall it on the Modules page first; a storage - while `files.storage` or `files.private_storage` names it. When the database or the config can't be checked it warns and removes it; `-force` removes it anyway |

## `app assets`

```bash
app assets export <dir>
```

Writes the static files of the modules built into the binary to
`<dir>/modules/<name>/` and the themes' (`themes/<name>/static`) to
`<dir>/themes/<name>/`, for a web server that serves `/static/` itself
(for example nginx with `<dir>` = `web/static`). Each directory it writes
replaces what was there. A `.css` or `.js` without its `.min` copy gets
one (the same file): the pages link the minified files, and a module or
theme may ship none. Without such a web server the application serves
them all.

## `app config`

```bash
app config [-json]
```

Prints the site's settings as the engine reads them - the config file
with the environment over it - without the secrets: the environment, the
port, the site address, the theme, the engine directory, the metrics
server's address (`metrics.listen`), the database
(driver, host, port, name), the file directories and where the files
are kept (`local`, or what the storage says: `s3://<bucket>/<prefix>/`).
`-json` prints them as JSON.

## `app backup`

```bash
app backup <file>
```

Dumps the site's database into `<file>` (compressed when it ends in
`.gz`) with the database's tool - `mysqldump` or `pg_dump`, which must be
installed - reading the password from its environment, never the
command line. It never overwrites a file that exists, and a failed dump
leaves no file.

## `app files`

```bash
app files migrate [-private] [-to-local] [-derivatives] [-jobs 8] [-dry-run]
```

Copies the public files from their directory (`files.public_dir`) to the
storage of `files.storage` (a bucket, a container) or back with
`-to-local`: those the destination has already with the same size are
skipped, so it resumes; the image styles' derivatives and dotfiles are
left out (`-derivatives` - the derivatives copied too); nothing is
removed. `-private` copies the private files (`files.private_dir` and
the storage of `files.private_storage`). `-jobs` - how many files are
copied at once (8 by default); `-dry-run` counts what it would copy. See
[Files in object storage](../guides/file-storage.md#existing-files).

## `app search`

```bash
app search reindex
```

Writes the search index again: the words of every content item's title
and text fields. The site writes them itself as content is saved, and
a new site gets them with its starter and demo content; this is for
content changed past the site (rows imported into the database) or an
index to mend. The search keeps working meanwhile. See
[Search](../guides/search.md#the-search-index).

## `app import`

```bash
app import <source> [-dry-run] [-user <name>] [source flags] <arguments>
app import <source> -h
```

Brings content in from elsewhere - another site's export, a service -
through a source a module brings (a module's import source, see [Import
sources](../modules/import-sources.md)). `app import` alone lists the
sources the binary has; `app import <source> -h` - a source's flags.
Every source takes:

- `-dry-run` - read and tell what would be imported, change nothing;
- `-user <name>` - the account the import is done as: what has no
  author of its own is its (default: the first administrator).

What an import brought is recorded (`import_items`): run again, it
brings only what is new (a table with a key also updates what it brought
before). It refuses while the source's module is off,
and a database with pending migrations. A source that adds redirects
says so: restart the site after it (the redirects are read at start).
Exits with code 1 on an error: what was imported stays, and a second
run goes on.

A source may have a page in the admin too, where its file is uploaded:
there the redirects work without a restart.

The engine's sources:

- `app import wordpress [-uploads <dir>] [-post-type article] [-page-type page]
  [-categories category] [-tags tag] [-format wordpress_html] <export.xml>` -
  a WordPress site from its export (WXR, *Tools → Export* in WordPress):
  its authors, categories and tags, media, posts and pages with their
  comments; the old addresses redirect to the new ones. The media are
  read from `-uploads` (a copy of `wp-content/uploads`), or downloaded
  from the old site. The [WordPress import](../modules/builtin/wordpress-import.md)
  module's; see [Moving from WordPress](../guides/import-wordpress.md).
- `app import csv -type <type> [-key <column>] [-map "<column>=<target>"]…
  [-publish] [-failed <file>] [other flags] <table.csv>` - the rows of a
  table saved as CSV as items of a content type; with `-key` the same
  table again updates them. `-fields` lists where the columns may go. The
  [CSV import and export](../modules/builtin/csv-import.md) module's, with
  all its flags there.

## `app export`

```bash
app export <source> [flags] [<file>]
app export <source> -h
```

Writes the site's content in the format `app import <source>` reads: to
bring it back corrected, or to another site. Without a file, or with `-`,
it writes to the output; a file that is there is replaced when the export
ends well. It changes nothing on the site. `app export` alone lists the
sources that export. It refuses while the source's module is off, and a
database with pending migrations.

The engine's source:

- `app export csv -type <type> [-columns <names>|all] [-only published]
  [-limit <number>] [<table.csv>]` - the items of a content type as a
  table, each a row; the same as the **CSV export** tab in the admin. See
  [CSV import and export](../modules/builtin/csv-import.md#export).

## `app settings`

```bash
app settings export [-only <sections>] [-terms <vocabularies>|all] <file>
app settings import [-apply] [-only <sections>] [-user <name>] <file>
```

Moves the site's settings - date formats, image styles, text formats,
roles, profile fields, vocabularies, content types with their fields,
Views, menus, blocks, the front page's list, the SEO, breadcrumb and
search settings - to another site as a YAML file that names everything by
its machine name. The same is done in the admin, at *Configuration →
Settings transfer*. See [Moving settings between
sites](../guides/settings-transfer.md).

| Command | What it does |
|---|---|
| `export` | writes the settings to a new file (`-` - to the output; a file that is there is not written over). No secrets, accounts, content or files are in it; what it leaves out of the settings is told |
| `import` | compares the file with the site: what would be added (`+`), changed (`~`), can't be applied and why (`!`), is only on the site and stays (`=`). Changes nothing without `-apply` |

- `-only` - the sections to write or to take, comma-separated:
  `date_formats`, `image_styles`, `text_formats`, `roles`,
  `profile_fields`, `vocabularies`, `content_types`, `views`, `menus`,
  `blocks`, `front_page`, `seo`, `breadcrumbs`, `search` (default: all;
  an import takes `roles` only when they are named).
- `-terms` - the vocabularies, by slug, whose terms go into the file;
  `all` - every one's (default: none).
- `-apply` - make the changes, in one transaction, nothing deleted. The
  settings as they were are saved beside the file first
  (`<file>.before-<time>.yaml`), and the pictures made in the changed
  image styles are cleared. Restart the site after it.
- `-user` - the account new things are created as (default: the first
  administrator).

Exits with code 1 on an error, and when something of the file can't be
applied - the rest is applied all the same. Refuses a database with
pending migrations and a file of a later engine's format.

## `app translations`

```bash
app translations list [-catalog <url>]
app translations add <lang> [-catalog <url>]
app translations update [<lang>] [-catalog <url>]
app translations remove <lang>
app translations index [-src .] [-out dist] [-sources <file,…>] [-complete <lang,…>]
```

The interface's languages downloaded from the translations catalog,
as on the *Languages* tab of *Interface translations* - for deploy
scripts and sites run without the admin.

| Command | What it does |
|---|---|
| `list` | the languages: English (the source strings), the built-in ones, the downloaded ones (their version; `0.1.0 -> 0.2.0` - an update in the catalog), one only a module's or a theme's catalogs translate (`available` when the catalog has it, else `partial`), the catalog's others; how much of the site's interface each translates, a draft marked |
| `add <lang>` | downloads the language and installs it: its file checked against the catalog's checksum, each string checked, the ones that don't pass left out (the output says how many) |
| `update [<lang>]` | moves the downloaded languages with an update in the catalog (or the one given) to the catalog's version |
| `remove <lang>` | removes a downloaded language; the site's own changes of its strings stay. The site's interface language isn't removed |
| `index` | builds a translations catalog from a translations repository (`-src`): `index.json` and a file per language in `-out`. Each string is checked against the code's strings - the binary's, or the `strings.json` files of `-sources`: one that isn't the code's any more is left out, one that can't stand for its English string fails the build, and so does a `-complete` language missing a string. Needs no site |

For `list`, `add`, `update` and `remove` the catalog is `-catalog` (an
`index.json`'s `https://` address or a file), else the config's
`translations_catalog_url`. A running site
takes a change made here up when it starts again; the admin's page
applies one at once. See
[Downloading a language](../guides/languages.md#downloading-a-language).

## `app sites`

```bash
app sites list   [-root <dir>]
app sites add    <name> -url <address> -db-name <name> [-port <n>] [-site-name … -admin-name … -admin-email …] [flags]
app sites nginx  <name> [-root <dir>]
app sites update   [-root <dir>] [-only <site,…>] [-restart '<command>'] [-wait <duration>] [-backup=false] [-keep <n>]
app sites rollback [-root <dir>] [-only <site,…>] [-restart '<command>'] [-wait <duration>]
```

The sites sharing the engine on a server (see
[Several sites on one server](../guides/multisite.md)): a site is a
directory of the sites root with its config `site.yaml`, its secrets
`site.env` and its `engine` link to the release it runs
(`<home>/releases/<name>`). The sites root is `<home>/sites` for a
release's binary, `sites/` beside any other binary, or `-root`.

| Command | |
|---|---|
| `list` | each site's address, release, pending migrations and `/healthz` |
| `add` | a new site: checks its name, address and port (no other site's, nothing listening; without `-port` - the first such from 3333), writes its directory (`site.yaml`, `site.env` with generated session and secrets keys, its themes and file directories), installs it (`-site-name`, `-admin-name`, `-admin-email`, `-language`, `-demo` and `-modules`, as for `app install`) or, without those, leaves that to the [web installer](../getting-started/web-installer.md) (a new installation code in `site.env`, its link printed), starts it (`-start`, default `systemctl enable --now kosatka-site@{site}`) and waits for `/healthz`, then prints its nginx site. The database password comes from `DB_PASSWORD` in the environment. A failed install removes the directory. See [the guide](../guides/multisite.md#add-a-site) |
| `nginx` | a site's nginx server blocks, as `add` prints them: over HTTPS with a Let's Encrypt certificate for an `https://` address, plain HTTP for an `http://` one |
| `update` | moves each site in turn to the release whose binary runs it: a dump of its database into its `backups/` (`-backup=false` - none; `-keep`, default 5 - the dumps it keeps; none for a site on this release already), its `engine` link to the release (the old one becomes `engine.previous`), `app migrate -apply`, its restart, then `/healthz` within `-wait` (default `1m`). The first failure stops it: that site goes back to its release, its dump is named, the sites after it aren't touched. `-restart` - the restart command, `{site}` - the site's name (default `systemctl restart kosatka-site@{site}`; `''` - none); `-only` - just these sites, in this order (one first - a canary) |
| `rollback` | each site (or `-only` ones) back to its `engine.previous`, restarted and checked; its database isn't changed - its newest dump is named |

Each step runs the engine binary for the site as its service does: in
its directory, with its config, its `site.env` and `ENGINE_DIR`, and
nothing else of the calling environment but `PATH`, `HOME`, `TMPDIR`,
`TZ` and the locale.

## Other commands

The repository has a few more binaries:

- `go run ./cmd/i18n-extract -sources` - writes the list of the code's
  interface strings (`translations/sources/strings.json`, built into the
  binary); for those who change the engine's strings. A language's
  missing strings are listed by [`app translations
  index`](#app-translations) in the translations repository.
- `./scripts/migrations_gen.sh <name>` (`cmd/migrations-gen`) - writes
  the database migrations from the ent schemas; for those who change the
  engine (see [the database](../contributing/database.md)).
