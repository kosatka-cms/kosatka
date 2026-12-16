---
title: Install on a server
description: One command on a clean Debian or Ubuntu server - nginx, PostgreSQL, HTTPS and the engine; the site is then set up in the browser.
sidebar:
  order: 2
---

On a server of your own, one command installs everything a site needs
and leaves you a link to set the site up in the browser:

```bash
curl -fsSL https://kosatka-cms.github.io/kosatka/install.sh | sudo bash
```

It asks for the site's domain and an e-mail for the certificate's
notices, shows what it will do and asks to go on.

Logged in as root - many servers come without `sudo` - run it without
`sudo`:

```bash
curl -fsSL https://kosatka-cms.github.io/kosatka/install.sh | bash
```

To read the script before it runs, download it first, then run the
file:

```bash
curl -fsSLO https://kosatka-cms.github.io/kosatka/install.sh
less install.sh
sudo bash install.sh
```

## What you need

- A server with **Debian 12** or newer, or **Ubuntu 22.04** or newer, on
  amd64 or arm64, and root access to it (`sudo`). A small VPS will do: 1
  GB of memory is enough for a site.
- A **domain** (or a subdomain) whose DNS record - `A`, or `AAAA` for
  IPv6 - points at the server. The certificate is issued for it, so set
  the record first and wait until it resolves.
- Ports **80 and 443** open to the internet, with nothing but nginx on
  them.

## What it does

1. Installs nginx, PostgreSQL and certbot from the system's
   repositories.
2. Downloads the newest release of the engine from GitHub, checks it
   against the release's `SHA256SUMS` and puts it in
   `/opt/kosatka/releases/`.
3. Creates a PostgreSQL user and database for the site, with a random
   password.
4. Adds the site with [`app sites add`](../guides/multisite.md#add-a-site):
   its directory `/opt/kosatka/sites/<name>`, its config and secrets, its
   systemd service `kosatka-site@<name>`, started in the web installer.
   The name comes from the domain: `blog.example.com` -
   `blog-example-com`. The site listens on `127.0.0.1` only: nginx is in
   front of it.
5. Gets a Let's Encrypt certificate for the domain (certbot renews it on
   its own) and sets up the site's nginx site.
6. Installs the `kosatka-update` command (see [Updates](#updates)).

At the end it prints the link to the [web installer](./web-installer.md)
with its code:

```text
Kosatka is running. Install the site in your browser:

  https://blog.example.com/install?code=K7QM-2XWD-9FHP-4TNC
```

Open it to choose the site's language, name, administrator, theme and
demo content. The code opens the installer until the site is installed:
use it soon, and keep it to yourself. Then see
[After installation](./first-steps.md); to send e-mail (sign-up,
password resets), set up the mail server in the admin
([Email](../guides/mail.md)).

## Options

Give them after `bash -s --`, or after `install.sh` when you run the
downloaded file:

```bash
curl -fsSL https://kosatka-cms.github.io/kosatka/install.sh | sudo bash -s -- --domain blog.example.com --email you@example.com --yes
```

| Option | |
|---|---|
| `--domain <name>` | the site's domain (asked when not given) |
| `--email <address>` | where Let's Encrypt sends its notices about the certificate (asked; empty - none) |
| `--http` | plain HTTP, no certificate: a server on a local network, a test |
| `--version <vX.Y.Z>` | this release instead of the newest |
| `--archive <file>` | a release archive already on the server instead of a download |
| `--yes` | don't ask to go on |

Run it again with **another domain** to add another site to the same
server: each site has its own database, files and service, and they
share the engine (see [Several sites on one server](../guides/multisite.md)).
Run it again with **the same domain** to finish what a failed run left -
a certificate that couldn't be issued, say: it doesn't touch the site
itself.

It doesn't change what isn't its own: it stops with an explanation if
another web server listens on port 80 or 443, if another nginx site
serves the domain, or if PostgreSQL has a database or user of the site's
name it didn't create.

## Updates

```bash
sudo kosatka-update
```

It downloads the newest release (checked against its `SHA256SUMS`, like
the install) and moves the sites to it one by one with
[`app sites update`](../guides/multisite.md#update-the-sites): a dump of
the site's database, its migrations, its restart and a health check. A
site that fails goes back to the release it ran, and the update stops
there. `--version <vX.Y.Z>` updates to that release instead.

Before updating, read the release's notes on
[GitHub](https://github.com/kosatka-cms/kosatka/releases) for what a
site has to do. To go back to the release the sites ran before, see
[Roll back](../guides/multisite.md#roll-back).

## Backups

The installer sets up no backups: copies on the same server are lost
with it. Take them off the server - your provider's snapshots of the
server are the simplest way, or copy the files below to another machine
regularly.

A site is its database and its directory. Its directory holds:

- `site.yaml` and `site.env` - its config and secrets. Keep `site.env`
  with the backups: its `SECRETS_KEY` seals the keys saved in the admin
  and the two-factor secrets, and a site restored without it loses them;
- `web/uploads/` and `private/` - its files;
- `themes/` - themes added to it;
- `backups/` - the dumps of its database `kosatka-update` makes before
  each update.

A copy of the site `blog-example-com` by hand:

```bash
sudo -u postgres pg_dump -Fc blog_example_com > blog.dump
sudo tar -czf blog-files.tar.gz -C /opt/kosatka/sites/blog-example-com site.yaml site.env web/uploads private themes
```

Restoring it on a server set up the same way, its service stopped:

```bash
sudo systemctl stop kosatka-site@blog-example-com
sudo -u postgres pg_restore --clean --if-exists --no-owner --role=blog_example_com -d blog_example_com blog.dump
sudo tar -xzf blog-files.tar.gz -C /opt/kosatka/sites/blog-example-com
sudo systemctl start kosatka-site@blog-example-com
```

## Where things are

| | |
|---|---|
| `/opt/kosatka/releases/<version>/` | the engine's releases |
| `/opt/kosatka/sites/<name>/` | a site: its config, secrets, files and dumps |
| `/opt/kosatka/install-<name>.log` | what `app sites add` printed for the site |
| `/etc/nginx/sites-available/kosatka-<name>` | its nginx site (`app sites nginx <name>` prints it again) |
| `/etc/systemd/system/kosatka-site@.service` | the sites' service |
| `/usr/local/sbin/kosatka-update` | the update command |

The site's log: `journalctl -u kosatka-site@<name>`. The engine's
commands for the sites - list them, update or roll them back - are in
[Several sites on one server](../guides/multisite.md).

## Other systems

The script is for Debian and Ubuntu. Elsewhere, or to choose MySQL,
another web server or another layout, set the site up by hand:
[Running in production](../guides/production.md) for one site,
[Several sites on one server](../guides/multisite.md) for several, or
[Run in Docker](./docker.md).
