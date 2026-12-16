#!/usr/bin/env bash
# deploy/install.sh on clean servers: Debian and Ubuntu in Docker with
# systemd (privileged containers), from release archives built here
# (scripts/release_archive.sh; the styles and scripts minified first).
#   ./scripts/test_install.sh                  debian:12 debian:13 ubuntu:22.04 ubuntu:24.04
#   ./scripts/test_install.sh ubuntu:24.04     just these
#   KEEP=1 ./scripts/test_install.sh …         leave a failed one's container to look into
# Over plain HTTP (--http), and one site over HTTPS with a self-signed
# certificate where certbot puts its own: no Let's Encrypt without a public
# domain. It checks the first site's installer link, a foreign nginx site
# for the domain refused, a second site beside the first, the HTTPS one, a
# second run, the site installed (as the web installer would, by app
# install) and served by nginx, and kosatka-update to a newer release.
set -euo pipefail
cd "$(dirname "$0")/.."

images=("$@")
if [ ${#images[@]} -eq 0 ]; then
  images=(debian:12 debian:13 ubuntu:22.04 ubuntu:24.04)
fi
arch="$(docker version -f '{{.Server.Arch}}')"
case "$arch" in
  amd64 | arm64) ;;
  aarch64) arch=arm64 ;;
  x86_64) arch=amd64 ;;
  *) echo "Docker's architecture $arch: amd64 or arm64 only" >&2 && exit 1 ;;
esac

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
echo "==> Release archives v0.0.1 and v0.0.2 ($arch)"
./scripts/release_archive.sh v0.0.1 "$arch" "$work" >/dev/null
./scripts/release_archive.sh v0.0.2 "$arch" "$work" >/dev/null
v1="kosatka-v0.0.1-linux-$arch.tar.gz"
v2="kosatka-v0.0.2-linux-$arch.tar.gz"

# A server: the image with systemd as its first process.
server_image() {
  local tag="kosatka-install-test:${1//[:\/]/-}"
  local log
  log="$(mktemp)"
  # Called in $(…), where set -e doesn't reach: a failed build is
  # returned, with the end of its log, not left to the next docker run.
  if ! docker build --progress=plain -t "$tag" - >"$log" 2>&1 <<EOF
FROM $1
RUN apt-get -o Acquire::Retries=3 update -qq && DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=3 install -y -qq --no-install-recommends systemd systemd-sysv dbus ca-certificates curl >/dev/null && rm -rf /var/lib/apt/lists/*
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
EOF
  then
    tail -n 25 "$log" >&2
    rm -f "$log"
    echo "the server image of $1 isn't built" >&2
    return 1
  fi
  rm -f "$log"
  printf '%s' "$tag"
}

failed=()
for image in "${images[@]}"; do
  echo "==> $image"
  tag="$(server_image "$image")"
  cid="$(docker run -d --privileged --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw \
    --tmpfs /run --tmpfs /run/lock "$tag")"
  docker exec "$cid" systemctl is-system-running --wait >/dev/null 2>&1 || true
  docker cp deploy/install.sh "$cid:/root/install.sh"
  docker cp "$work/$v1" "$cid:/root/$v1"
  docker cp "$work/$v2" "$cid:/root/$v2"

  # The checks run on the server; the first failure ends them.
  if docker exec -i -e V1="/root/$v1" -e V2="/root/$v2" "$cid" bash -s <<'CHECKS'; then
set -euo pipefail
step() { printf '  - %s\n' "$*"; }
fail() { printf '  FAILED: %s\n' "$*"; exit 1; }
run_install() { bash /root/install.sh --http --yes --archive "$V1" "$@" >/root/out.log 2>&1; }

step "the first site (http://localhost)"
run_install --domain localhost || { cat /root/out.log; fail "install.sh"; }
link="$(grep -o 'http://localhost/install?code=[A-Z0-9-]*' /root/out.log)" || { cat /root/out.log; fail "no installer link"; }
[ "$(curl -fsS http://localhost/healthz)" = installing ] || fail "/healthz isn't the installer's"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$link")" = 303 ] || fail "the code isn't taken"
[ "$(curl -s -o /dev/null -w '%{http_code}' 'http://localhost/install?code=AAAA-BBBB-CCCC-DDDD')" = 403 ] || fail "a wrong code is taken"
systemctl is-enabled --quiet kosatka-site@localhost || fail "the service isn't enabled"
[ -x /usr/local/sbin/kosatka-update ] || fail "no kosatka-update"

step "a foreign nginx site for the domain is refused"
printf 'server {\n    listen 80;\n    server_name taken.test;\n}\n' >/etc/nginx/sites-enabled/taken
if run_install --domain taken.test; then fail "installed over a foreign nginx site"; fi
grep -q 'nginx serves taken.test already' /root/out.log || { cat /root/out.log; fail "another reason"; }
[ ! -e /opt/kosatka/sites/taken-test ] || fail "left a site behind"
rm /etc/nginx/sites-enabled/taken

step "a second site beside it (second.test)"
run_install --domain second.test || { cat /root/out.log; fail "install.sh"; }
grep -q '^port: 3334$' /opt/kosatka/sites/second-test/site.yaml || fail "not on the next port"
[ "$(curl -fsS -H 'Host: second.test' http://127.0.0.1/healthz)" = installing ] || fail "nginx doesn't serve it"

step "an HTTPS site (its certificate made beforehand, as certbot would)"
echo '127.0.0.1 secure.test' >>/etc/hosts
live=/etc/letsencrypt/live/secure.test
mkdir -p "$live"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=secure.test \
  -keyout "$live/privkey.pem" -out "$live/fullchain.pem" >/dev/null 2>&1 || fail "openssl"
# The two files certbot's nginx plugin writes on its first run.
apt-get -o Acquire::Retries=3 install -y -qq --no-install-recommends python3-certbot-nginx >/dev/null 2>/root/apt.log || { cat /root/apt.log; fail "certbot"; }
cp "$(find /usr/lib/python3/dist-packages/certbot_nginx -name options-ssl-nginx.conf -print -quit)" /etc/letsencrypt/
cp "$(find /usr/lib/python3/dist-packages/certbot -name ssl-dhparams.pem -print -quit)" /etc/letsencrypt/
bash /root/install.sh --yes --archive "$V1" --domain secure.test >/root/out.log 2>&1 || { cat /root/out.log; fail "install.sh"; }
grep -q 'https://secure.test/install?code=' /root/out.log || { cat /root/out.log; fail "no https link"; }
[ "$(curl -fsSk --resolve secure.test:443:127.0.0.1 https://secure.test/healthz)" = installing ] || fail "not served over HTTPS"
[ "$(curl -s -o /dev/null -w '%{http_code}' --resolve secure.test:80:127.0.0.1 http://secure.test/)" = 301 ] || fail "plain HTTP isn't sent to HTTPS"

step "a second run changes nothing"
before="$(ls /opt/kosatka/sites)"
run_install --domain localhost || { cat /root/out.log; fail "install.sh again"; }
grep -q 'http://localhost/install?code=' /root/out.log || fail "no link the second time"
[ "$(ls /opt/kosatka/sites)" = "$before" ] || fail "the sites changed"

step "the site installed (as the web installer would) and served"
systemctl stop kosatka-site@localhost
(
  cd /opt/kosatka/sites/localhost
  set -a && . ./site.env && set +a
  ENGINE_DIR="$PWD/engine" CONFIG_PATH="$PWD/site.yaml" ./engine/kosatka install \
    -site-name 'Install test' -admin-name admin -admin-email admin@example.com -demo >/root/app-install.log 2>&1
) || { cat /root/app-install.log; fail "app install"; }
chown -R www-data:www-data /opt/kosatka/sites/localhost/web/uploads /opt/kosatka/sites/localhost/private
systemctl start kosatka-site@localhost
for _ in $(seq 30); do
  [ "$(curl -s http://localhost/healthz)" = ok ] && break
  sleep 1
done
curl -fsS -o /root/front.html http://localhost/ && grep -q 'Install test' /root/front.html || fail "the front page"
curl -fsS -o /dev/null http://localhost/static/css/base.min.css || fail "nginx doesn't serve the static files"

step "kosatka-update to v0.0.2"
kosatka-update --archive "$V2" >/root/update.log 2>&1 || { cat /root/update.log; fail "kosatka-update"; }
for site in localhost second-test secure-test; do
  [ "$(basename "$(readlink -f /opt/kosatka/sites/$site/engine)")" = v0.0.2 ] || fail "$site isn't on v0.0.2"
done
[ "$(curl -fsS http://localhost/healthz)" = ok ] || fail "the site after the update"
[ "$(curl -fsS -H 'Host: second.test' http://127.0.0.1/healthz)" = installing ] || fail "the second site's installer after the update"
ls /opt/kosatka/sites/localhost/backups/*.sql.gz >/dev/null || fail "no dump before the update"
CHECKS
    echo "  ok"
    docker rm -f "$cid" >/dev/null
  else
    failed+=("$image")
    if [ "${KEEP:-}" = 1 ]; then
      echo "  kept: docker exec -it $cid bash"
    else
      docker exec "$cid" journalctl --no-pager -n 40 -u 'kosatka-site@*' || true
      docker rm -f "$cid" >/dev/null
    fi
  fi
done

if [ ${#failed[@]} -gt 0 ]; then
  echo "failed: ${failed[*]}" >&2
  exit 1
fi
echo "all passed: ${images[*]}"
