#!/bin/sh
# Builds one release of the panel: a tarball for amd64 and its signed SHA-256 sums file.
# Usage: deploy/release/build.sh <version> <output folder>
# With RELEASE_SIGNING_KEY set (an ed25519 private key in PEM form) it signs the sums file;
# without it, as in a trial by hand, the release is left unsigned.
set -eu

version="$1"
output="$2"
project="$(cd "$(dirname "$0")/../.." && pwd)"
name="server-panel-$version-linux-amd64"
staging="$(mktemp -d)"
trap 'rm -rf "$staging"' EXIT

cd "$project"
mkdir -p "$staging/$name/build" "$output"

# The tarball holds the deploy folder as deploy/README.md installs from it, with build/ filled in.
# The try-out container is for development only.
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
    -ldflags "-X serverpanel/internal/version.Number=$version" \
    -o "$staging/$name/build/" ./cmd/panel-web ./cmd/panel-root
for binary in panel-web panel-root; do
    # The linker silently ignores -X for a variable that does not exist, so check that it does.
    if ! go tool nm "$staging/$name/build/$binary" | grep ' serverpanel/internal/version\.Number$' > /dev/null; then
        echo "$binary has no serverpanel/internal/version.Number to put the version in" >&2
        exit 1
    fi
done
tar --create --file - --exclude=build --exclude=try-out --exclude=release --exclude=.gitignore deploy \
    | tar --extract --file - --directory "$staging/$name" --strip-components=1

tar --create --gzip --owner=0 --group=0 --numeric-owner \
    --file "$output/$name.tar.gz" --directory "$staging" "$name"
(cd "$output" && sha256sum "$name.tar.gz" > SHA256SUMS)

if [ -n "${RELEASE_SIGNING_KEY:-}" ]; then
    key="$staging/signing-key.pem"
    (umask 077 && printf '%s\n' "$RELEASE_SIGNING_KEY" > "$key")
    openssl pkeyutl -sign -rawin -inkey "$key" -in "$output/SHA256SUMS" -out "$output/SHA256SUMS.sig"
fi
