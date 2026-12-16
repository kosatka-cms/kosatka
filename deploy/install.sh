#!/usr/bin/env bash
# Kosatka on a server in one command (docs/getting-started/install-script.md):
#
#   curl -fsSL https://kosatka-cms.github.io/kosatka/install.sh | sudo bash
#
# Its options: usage below (--help). It refuses rather than changes what
# isn't its own: another web server on port 80 or 443, an nginx site of
# another for the domain, a database of the site's name it didn't create.
# The functions are written into kosatka-update as they are (declare -f):
# they use nothing outside them but the constants below.
set -Eeuo pipefail
trap 'failed "$BASH_COMMAND" "$LINENO"' ERR

readonly KOSATKA_REPO=kosatka-cms/kosatka
readonly KOSATKA_HOME=/opt/kosatka
readonly KOSATKA_UPDATE=/usr/local/sbin/kosatka-update
readonly KOSATKA_DOCS=https://kosatka-cms.github.io/kosatka/getting-started/install-script/

say() { printf '==> %s\n' "$*"; }
note() { printf '    %s\n' "$*"; }
die() {
  printf '\nkosatka: %s\n' "$*" >&2
  exit 1
}
# failed <command> <line> - a command that failed unexpectedly (the ERR
# trap): named, so a stop is never silent.
failed() {
  printf '\nkosatka: failed (line %s): %s\n' "$2" "$1" >&2
}

# has_tty - whether there is a terminal to ask on (the script itself
# comes on standard input).
has_tty() { { true </dev/tty; } 2>/dev/null; }

# ask <prompt> - a line typed on the terminal.
ask() {
  local answer
  read -r -p "$1" answer </dev/tty
  printf '%s' "$answer"
}

usage() {
  cat <<'USAGE'
Kosatka on a Debian 12+ or Ubuntu 22.04+ server (amd64, arm64):

  curl -fsSL https://kosatka-cms.github.io/kosatka/install.sh | sudo bash
  curl -fsSL https://kosatka-cms.github.io/kosatka/install.sh | sudo bash -s -- --domain blog.example.com

It installs nginx, PostgreSQL and certbot, the newest engine release (its
SHA256 checked), a site for the domain - its database, its service, its
nginx site and its Let's Encrypt certificate - and the kosatka-update
command; the site is then installed in the browser, by the link it
prints. Run it again with another domain for another site on the same
server; with the same one it finishes what a failed run left.

  --domain <name>     the site's domain (asked when not given)
  --email <address>   for Let's Encrypt's notices (asked; empty - none)
  --http              plain HTTP, no certificate (a local network, a test)
  --version <vX.Y.Z>  this release instead of the newest
  --archive <file>    a release archive on disk instead of a download
  --yes               don't ask to go on
  --update            what kosatka-update does: the sites to the newest
                      release (or --version, --archive)
USAGE
}

# check_system - root, a supported system and architecture, systemd.
check_system() {
  [ "$(id -u)" = 0 ] || die "run it as root: curl -fsSL … | sudo bash"
  [ -r /etc/os-release ] || die "no /etc/os-release: Debian 12+ or Ubuntu 22.04+ only"
  local id version
  # shellcheck disable=SC1091 # the system's, read here
  id="$(. /etc/os-release && printf '%s' "${ID:-}")"
  # shellcheck disable=SC1091
  version="$(. /etc/os-release && printf '%s' "${VERSION_ID:-}")"
  case "$id" in
    debian) [ "${version%%.*}" -ge 12 ] 2>/dev/null || die "Debian $version: 12 or newer only" ;;
    ubuntu) [ "${version%%.*}" -ge 22 ] 2>/dev/null || die "Ubuntu $version: 22.04 or newer only" ;;
    *) die "${id:-this system}: Debian 12+ or Ubuntu 22.04+ only (other systems: $KOSATKA_DOCS)" ;;
  esac
  ARCH="$(dpkg --print-architecture)"
  case "$ARCH" in
    amd64 | arm64) ;;
    *) die "$ARCH: amd64 or arm64 only" ;;
  esac
  [ -d /run/systemd/system ] || die "systemd isn't running: the sites run as its services"
}

# release_version - the newest release's tag, from where GitHub sends
# /releases/latest.
release_version() {
  local url
  url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$KOSATKA_REPO/releases/latest")" ||
    die "can't reach github.com to find the newest release"
  url="${url##*/}"
  [[ "$url" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "no release found at github.com/$KOSATKA_REPO"
  printf '%s' "$url"
}

# install_release - the release (VERSION, ARCHIVE, else the newest) in
# KOSATKA_HOME/releases/<version>, a download checked against the
# release's SHA256SUMS; one there already is kept. Sets RELEASE.
install_release() {
  local tmp name dir
  tmp="$(mktemp -d)"
  # shellcheck disable=SC2064 # tmp now, not at exit
  trap "rm -rf '$tmp'" EXIT
  if [ -n "${ARCHIVE:-}" ]; then
    [ -f "$ARCHIVE" ] || die "no file $ARCHIVE"
    name="$(tar -tzf "$ARCHIVE" | awk 'NR == 1')"
    name="${name%%/*}"
    VERSION="${name#kosatka-}"
    VERSION="${VERSION%-linux-*}"
    cp "$ARCHIVE" "$tmp/$name.tar.gz"
  else
    VERSION="${VERSION:-$(release_version)}"
    [[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "--version $VERSION: a release like v1.2.3"
    name="kosatka-$VERSION-linux-$ARCH"
    RELEASE="$KOSATKA_HOME/releases/$VERSION"
    if [ -x "$RELEASE/kosatka" ]; then
      return 0
    fi
    say "Downloading Kosatka $VERSION ($ARCH)"
    local base="https://github.com/$KOSATKA_REPO/releases/download/$VERSION"
    curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz" || die "can't download $base/$name.tar.gz"
    curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || die "can't download $base/SHA256SUMS"
    (cd "$tmp" && grep " $name.tar.gz\$" SHA256SUMS | sha256sum -c --status -) ||
      die "$name.tar.gz doesn't match the release's SHA256SUMS: not installed"
  fi
  [[ "$VERSION" =~ ^v[0-9] ]] || die "$ARCHIVE: not a release archive (kosatka-<version>-linux-<arch>/)"
  RELEASE="$KOSATKA_HOME/releases/$VERSION"
  if [ -x "$RELEASE/kosatka" ]; then
    return 0
  fi
  tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
  dir="$tmp/$name"
  [ -x "$dir/kosatka" ] || die "$name: no kosatka binary in it"
  # The installer needs the site service the release ships.
  [ -f "$dir/systemd/kosatka-site@.service" ] ||
    die "Kosatka $VERSION is older than this installer: install a newer release (--version)"
  mkdir -p "$KOSATKA_HOME/releases"
  mv "$dir" "$RELEASE"
  chown -R root:root "$RELEASE"
  note "release: $RELEASE"
}

# install_unit - the sites' systemd service from the release, when it
# changed.
install_unit() {
  local unit=/etc/systemd/system/kosatka-site@.service
  if ! cmp -s "$RELEASE/systemd/kosatka-site@.service" "$unit"; then
    install -m 644 "$RELEASE/systemd/kosatka-site@.service" "$unit"
    systemctl daemon-reload
  fi
}

# install_update_command - kosatka-update: this script's functions and
# --update.
install_update_command() {
  {
    printf '#!/usr/bin/env bash\n'
    printf '# The Kosatka sites of this server to the newest release (install.sh --update):\n'
    printf '#   kosatka-update [--version <vX.Y.Z>] [--archive <file>]\n'
    printf '# Written by the installer: %s\n' "$KOSATKA_DOCS"
    printf 'set -Eeuo pipefail\n'
    printf '%s\n' "trap 'failed \"\$BASH_COMMAND\" \"\$LINENO\"' ERR"
    declare -p KOSATKA_REPO KOSATKA_HOME KOSATKA_UPDATE KOSATKA_DOCS
    declare -f
    printf 'main --update "$@"\n'
  } >"$KOSATKA_UPDATE.new"
  chmod 755 "$KOSATKA_UPDATE.new"
  mv "$KOSATKA_UPDATE.new" "$KOSATKA_UPDATE"
}

# update_sites - the sites to the release (app sites update: each
# dumped, migrated, restarted and checked in turn; a failed one goes
# back).
update_sites() {
  check_system
  install_release
  install_unit
  say "Updating the sites to $VERSION"
  "$RELEASE/kosatka" sites update
}

# site_name - the site's directory for a domain: blog.example.com ->
# blog-example-com.
site_name() {
  local name
  name="$(printf '%s' "$1" | tr '.' '-' | cut -c1-63)"
  printf '%s' "${name%-}"
}

# listening <port> - whether something listens on the TCP port (the
# kernel's table: no tools needed).
listening() {
  { cat /proc/net/tcp /proc/net/tcp6 2>/dev/null || true; } |
    awk -v p="$(printf ':%04X' "$1")" '$4 == "0A" && substr($2, length($2) - 4) == p { found = 1 } END { exit !found }'
}

# nginx_site_of - an enabled nginx site that isn't the site's, serving
# its domain.
nginx_site_of() {
  local f
  for f in /etc/nginx/sites-enabled/* /etc/nginx/conf.d/*.conf; do
    [ -e "$f" ] || continue
    [ "$(readlink -f "$f")" = "$NGINX_SITE" ] && continue
    if grep -Eq "^[^#]*server_name[^;]*[[:space:]]$DOMAIN_RE([[:space:]]|;)" "$f"; then
      printf '%s' "$f"
      return 0
    fi
  done
  return 1
}

# pg <sql> - a query as PostgreSQL's superuser, its rows.
pg() { runuser -u postgres -- psql -v ON_ERROR_STOP=1 -tAqc "$1"; }

# check_conflicts - what would stop the install, before anything is
# changed.
check_conflicts() {
  local port other
  for port in 80 443; do
    if listening "$port" && ! systemctl is-active --quiet nginx 2>/dev/null; then
      die "something else listens on port $port (another web server?): the site needs nginx there"
    fi
  done
  if [ -f "$NGINX_SITE" ] && [[ "$(head -n 1 "$NGINX_SITE")" != "# The site $SITE of Kosatka"* ]]; then
    die "$NGINX_SITE isn't the installer's: move it away first"
  fi
  if other="$(nginx_site_of)"; then
    die "nginx serves $DOMAIN already ($other): another domain, or remove that site first"
  fi
  if [ "$EXISTING" = 1 ] && ! grep -Eq "^public_base_url: $SCHEME://$DOMAIN_RE/?\$" "$SITE_DIR/site.yaml"; then
    die "$SITE_DIR is the site of another address ($(sed -n 's/^public_base_url: //p' "$SITE_DIR/site.yaml")): this domain needs another name"
  fi
  if [ "$EXISTING" = 0 ] && command -v psql >/dev/null && systemctl is-active --quiet postgresql 2>/dev/null; then
    if [ -n "$(pg "SELECT 1 FROM pg_database WHERE datname = '$DB'")" ] || [ -n "$(pg "SELECT 1 FROM pg_roles WHERE rolname = '$DB'")" ]; then
      die "PostgreSQL has a database or user $DB already, not the installer's: drop it, or another domain"
    fi
  fi
  if [ "$SCHEME" = https ] && ! getent ahosts "$DOMAIN" >/dev/null; then
    die "$DOMAIN doesn't resolve: point its DNS record (A, or AAAA) at this server first, then run this again"
  fi
}

# install_packages - nginx, PostgreSQL and certbot (HTTPS) from the
# system's repositories.
install_packages() {
  local packages=(ca-certificates curl tar gzip nginx postgresql)
  if [ "$SCHEME" = https ]; then
    packages+=(certbot python3-certbot-nginx)
  fi
  say "Installing ${packages[*]}"
  export DEBIAN_FRONTEND=noninteractive
  # A mirror that fails a download now and then is tried again.
  apt-get -o Acquire::Retries=3 update -qq
  apt-get -o Acquire::Retries=3 install -y -qq --no-install-recommends "${packages[@]}" >/dev/null
  local service
  for service in postgresql nginx; do
    systemctl enable --now "$service" >/dev/null 2>&1 || true
    systemctl is-active --quiet "$service" || die "$service doesn't start: systemctl status $service"
  done
}

# random_password - 32 letters and digits.
random_password() {
  local p=""
  while [ "${#p}" -lt 32 ]; do
    p="$p$(head -c 64 /dev/urandom | tr -dc 'A-Za-z0-9')"
  done
  printf '%s' "${p:0:32}"
}

# create_database - the site's PostgreSQL user and database (UTF-8).
create_database() {
  say "Creating the database $DB"
  DB_PASSWORD="$(random_password)"
  local collate locale=""
  collate="$(pg "SELECT datcollate FROM pg_database WHERE datname = 'template1'")"
  case "$collate" in
    C | POSIX | *[Uu][Tt][Ff]8 | *[Uu][Tt][Ff]-8) ;;
    *) locale=" LOCALE 'C.UTF-8'" ;;
  esac
  pg "CREATE ROLE \"$DB\" LOGIN PASSWORD '$DB_PASSWORD'" >/dev/null
  pg "CREATE DATABASE \"$DB\" OWNER \"$DB\" ENCODING 'UTF8' TEMPLATE template0$locale" >/dev/null
}

# drop_database - the user and database create_database made (a failed
# site).
drop_database() {
  pg "DROP DATABASE IF EXISTS \"$DB\"" >/dev/null || true
  pg "DROP ROLE IF EXISTS \"$DB\"" >/dev/null || true
}

# add_site - the site (app sites add): its directory, config, secrets and
# service, started in the web installer.
add_site() {
  say "Adding the site $SITE ($SCHEME://$DOMAIN)"
  local log="$KOSATKA_HOME/install-$SITE.log"
  mkdir -p "$KOSATKA_HOME"
  # Its output has the installation code: readable by root only.
  install -m 600 /dev/null "$log"
  if ! DB_PASSWORD="$DB_PASSWORD" "$RELEASE/kosatka" sites add "$SITE" -url "$SCHEME://$DOMAIN" \
    -db-driver postgres -db-name "$DB" -db-user "$DB" >"$log" 2>&1; then
    sed 's/^/    /' "$log" >&2
    drop_database
    die "the site wasn't added (above; the log: $log)"
  fi
}

# write_nginx_site <file contents> - the site's nginx site, checked
# (nginx -t) and enabled; a failed check puts back the one before.
write_nginx_site() {
  local old=""
  if [ -f "$NGINX_SITE" ]; then
    old="$(cat "$NGINX_SITE")"
  fi
  printf '%s\n' "$1" >"$NGINX_SITE"
  ln -sf "$NGINX_SITE" "/etc/nginx/sites-enabled/kosatka-$SITE"
  if ! nginx -t >/dev/null 2>&1; then
    nginx -t || true
    if [ -n "$old" ]; then
      printf '%s\n' "$old" >"$NGINX_SITE"
    else
      rm -f "$NGINX_SITE" "/etc/nginx/sites-enabled/kosatka-$SITE"
    fi
    die "nginx doesn't accept the site's configuration (above)"
  fi
  systemctl reload nginx
}

# setup_nginx - the certificate (HTTPS: a plain site for certbot first)
# and the site's nginx site (app sites nginx).
setup_nginx() {
  if [ "$SCHEME" = https ] && [ ! -f "/etc/letsencrypt/live/$DOMAIN/fullchain.pem" ]; then
    say "Getting a certificate for $DOMAIN (Let's Encrypt)"
    write_nginx_site "# The site $SITE of Kosatka (install.sh: until it has its certificate).
server {
    listen 80;
    listen [::]:80;
    server_name $DOMAIN;
    location / {
        return 404;
    }
}"
    local contact=(--register-unsafely-without-email)
    if [ -n "$EMAIL" ]; then
      contact=(--email "$EMAIL")
    fi
    certbot certonly --nginx -d "$DOMAIN" --non-interactive --agree-tos "${contact[@]}" \
      --deploy-hook 'systemctl reload nginx' ||
      die "no certificate for $DOMAIN (above): is its DNS record this server's, is port 80 open to the internet? Fix it and run this again - the site is kept"
  fi
  say "Setting up nginx for $DOMAIN"
  write_nginx_site "$("$RELEASE/kosatka" sites nginx "$SITE")"
}

# installer_link - the web installer's link while the site isn't
# installed (its code in site.env), else nothing.
installer_link() {
  local code line
  line="$("$RELEASE/kosatka" sites list 2>/dev/null | awk -v s="$SITE" '$1 == s')" || return 0
  [[ "$line" == *"not installed"* ]] || return 0
  code="$(sed -n 's/^INSTALL_CODE=//p' "$SITE_DIR/site.env" | tr -d '"')"
  [ -n "$code" ] || return 0
  printf '%s://%s/install?code=%s-%s-%s-%s' "$SCHEME" "$DOMAIN" "${code:0:4}" "${code:4:4}" "${code:8:4}" "${code:12:4}"
}

# served - whether nginx serves the site: its /healthz through nginx on
# this host, waited for a little (a reload takes a moment).
served() {
  local port=80
  if [ "$SCHEME" = https ]; then
    port=443
  fi
  for _ in $(seq 20); do
    if curl -fsS -o /dev/null --max-time 5 --resolve "$DOMAIN:$port:127.0.0.1" "$SCHEME://$DOMAIN/healthz" 2>/dev/null; then
      return 0
    fi
    sleep 1
  done
  return 1
}

# finish - what's next.
finish() {
  local link
  if ! served; then
    printf '\nkosatka: nginx doesn'"'"'t answer for %s on this server yet: systemctl status nginx kosatka-site@%s\n' "$DOMAIN" "$SITE" >&2
  fi
  link="$(installer_link)"
  printf '\n'
  if [ -n "$link" ]; then
    printf 'Kosatka is running. Install the site in your browser:\n\n  %s\n\n' "$link"
    printf 'The code in the link opens the installer until the site is installed:\nuse it soon, and keep it to yourself.\n\n'
  else
    printf 'The site is installed: %s://%s\n\n' "$SCHEME" "$DOMAIN"
  fi
  printf '  The site:      %s (site.yaml - its config, site.env - its secrets)\n' "$SITE_DIR"
  printf '  Its service:   systemctl status kosatka-site@%s, journalctl -u kosatka-site@%s\n' "$SITE" "$SITE"
  printf '  Updates:       sudo kosatka-update\n'
  printf '  Backups:       none are made here - see %s#backups\n' "$KOSATKA_DOCS"
  if command -v ufw >/dev/null && [[ "$(ufw status 2>/dev/null)" == *"Status: active"* ]]; then
    printf '\n  The firewall (ufw) is on: open the web ports if it blocks them - sudo ufw allow "Nginx Full"\n'
  fi
}

# install_site - a site for the domain (usage).
install_site() {
  check_system
  if [ -z "${DOMAIN:-}" ]; then
    has_tty || die "no --domain, and no terminal to ask for it"
    DOMAIN="$(ask 'The site'"'"'s domain (blog.example.com): ')"
  fi
  DOMAIN="$(printf '%s' "$DOMAIN" | tr '[:upper:]' '[:lower:]')"
  DOMAIN="${DOMAIN#http://}"
  DOMAIN="${DOMAIN#https://}"
  DOMAIN="${DOMAIN%%/*}"
  [[ "$DOMAIN" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$ ]] || die "$DOMAIN: not a domain"
  DOMAIN_RE="${DOMAIN//./\\.}"
  SCHEME=https
  if [ "${HTTP_ONLY:-}" = 1 ]; then
    SCHEME=http
  elif [ -z "${EMAIL+x}" ] && has_tty && [ "${YES:-}" != 1 ]; then
    EMAIL="$(ask "An e-mail for Let's Encrypt's notices about the certificate (empty - none): ")"
  fi
  EMAIL="${EMAIL:-}"
  SITE="$(site_name "$DOMAIN")"
  SITE_DIR="$KOSATKA_HOME/sites/$SITE"
  DB="$(printf '%s' "$SITE" | tr '-' '_')"
  NGINX_SITE="/etc/nginx/sites-available/kosatka-$SITE"
  EXISTING=0
  if [ -f "$SITE_DIR/site.yaml" ]; then
    EXISTING=1
  fi

  check_conflicts
  if [ "${YES:-}" != 1 ] && has_tty; then
    printf '\nKosatka for %s://%s:\n' "$SCHEME" "$DOMAIN"
    if [ "$EXISTING" = 1 ]; then
      printf '  the site %s is here already: its nginx site%s checked\n' "$SITE" "$([ "$SCHEME" = https ] && printf ' and certificate')"
    else
      printf '  nginx, PostgreSQL%s from the system'"'"'s repositories;\n' "$([ "$SCHEME" = https ] && printf ', certbot')"
      printf '  the engine in %s, the site in %s,\n' "$KOSATKA_HOME" "$SITE_DIR"
      printf '  its database %s, its service kosatka-site@%s, its nginx site%s.\n' "$DB" "$SITE" "$([ "$SCHEME" = https ] && printf ' and certificate')"
    fi
    case "$(ask 'Go on? [Y/n] ')" in
      "" | [Yy]*) ;;
      *) die "stopped: nothing changed" ;;
    esac
  fi

  install_packages
  if [ "$EXISTING" = 1 ]; then
    RELEASE="$(readlink -f "$SITE_DIR/engine")"
    [ -x "$RELEASE/kosatka" ] || die "$SITE_DIR/engine: no release there"
  else
    install_release
    install_unit
    create_database
    add_site
  fi
  setup_nginx
  install_update_command
  finish
}

main() {
  local mode=install_site
  while [ $# -gt 0 ]; do
    case "$1" in
      --domain) DOMAIN="${2:-}" && shift ;;
      --email) EMAIL="${2:-}" && shift ;;
      --http) HTTP_ONLY=1 ;;
      --version) VERSION="${2:-}" && shift ;;
      --archive) ARCHIVE="${2:-}" && shift ;;
      --yes | -y) YES=1 ;;
      --update) mode=update_sites ;;
      --help | -h)
        usage
        return 0
        ;;
      *) die "unknown option $1 (--help)" ;;
    esac
    shift
  done
  "$mode"
}

main "$@"
