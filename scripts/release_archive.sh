#!/usr/bin/env bash
# A release archive, as the release workflow publishes it
# (docs/contributing/releasing.md) and scripts/test_install.sh installs it:
#   ./scripts/release_archive.sh <version> <amd64|arm64> [<dir>]
# writes <dir>/kosatka-<version>-linux-<arch>.tar.gz (default: here), laid
# out as a release directory (docs/guides/multisite.md): the binary with
# <version> as its version, web/templates and web/static (the modules'
# static files exported beside the engine's), themes/, systemd/ (the
# sites' service, for deploy/install.sh), LICENSE, README.md. The styles
# and scripts are minified beforehand (scripts/minify_css.sh,
# scripts/minify_js.sh): the pages link the .min files.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ $# -lt 2 ]; then
  echo "usage: $0 <version> <amd64|arm64> [<dir>]" >&2
  exit 2
fi
version="$1" arch="$2"
out="$(cd "${3:-.}" && pwd)"
name="kosatka-$version-linux-$arch"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
dir="$tmp/$name"
mkdir -p "$dir/web" "$dir/systemd"

GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -trimpath \
  -ldflags "-X github.com/kosatka-cms/kosatka/internal/buildinfo.Version=$version" \
  -o "$dir/kosatka" ./cmd/app
cp -R web/templates web/static "$dir/web/"
# The modules' and the themes' static files beside the engine's, for a
# web server serving /static/ itself (run on this machine's platform).
go run ./cmd/app assets export "$dir/web/static" >/dev/null
cp -R themes "$dir/"
cp deploy/systemd/kosatka-site@.service "$dir/systemd/"
cp LICENSE README.md "$dir/"
# No extended attributes: macOS's tar adds its own, which GNU tar warns
# about on the server.
flags=(--no-xattrs)
if tar --version | grep -q bsdtar; then
  flags+=(--no-mac-metadata)
fi
COPYFILE_DISABLE=1 tar "${flags[@]}" -czf "$out/$name.tar.gz" -C "$tmp" "$name"
echo "$out/$name.tar.gz"
