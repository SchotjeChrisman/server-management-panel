#!/bin/sh
# Builds one release of the panel: a tarball for amd64 and its signed SHA-256 sums file.
# Usage: deploy/release/build.sh <version> <output folder>
# With RELEASE_SIGNING_KEY set (an ed25519 private key in PEM form) it signs the sums file;
# without it, as in a trial by hand, the release is left unsigned.
# GITHUB_REPOSITORY (<owner>/<name>, as GitHub Actions sets it) is where panel-web looks for
# its updates; a release that is signed needs it.
set -eu

version="$1"
output="$2"
project="$(cd "$(dirname "$0")/../.." && pwd)"
name="server-panel-$version-linux-amd64"
staging="$(mktemp -d)"
trap 'rm -rf "$staging"' EXIT
repository="${GITHUB_REPOSITORY:-}"
release_key="$project/internal/releasesource/release-key.pem"

stop() {
    echo "$1" >&2
    exit 1
}

cd "$project"
mkdir -p "$staging/$name/build" "$output"

# A signed release must verify its own successors: the key it ships is the public half of the
# key that signs it, and it knows the repository it looks in.
if [ -n "${RELEASE_SIGNING_KEY:-}" ]; then
    # grep matches line by line; -z makes the whole value one line, so a line feed in it is refused.
    if ! printf '%s' "$repository" | grep -Eqxz '[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+'; then
        stop "GITHUB_REPOSITORY is \"$repository\", not <owner>/<name>: a signed release must know where its updates are"
    fi
    key="$staging/signing-key.pem"
    (umask 077 && printf '%s\n' "$RELEASE_SIGNING_KEY" > "$key")
    openssl pkey -in "$key" -pubout -out "$staging/signing-key-public.pem"
    if ! cmp -s "$staging/signing-key-public.pem" "$release_key"; then
        stop "the public half of RELEASE_SIGNING_KEY is not internal/releasesource/release-key.pem"
    fi
fi

# The build moment is the commit's time, so a build of the same commit has the same one.
built="$(git log -1 --format=%ct)"
deploy="$(sed -n 's/^const DeployNumber = \([1-9][0-9]*\)$/\1/p' internal/version/version.go)"
[ -n "$deploy" ] || stop "internal/version/version.go holds no DeployNumber"

# The tarball holds the deploy folder as deploy/README.md installs from it, with build/ filled in.
# The try-out container is for development only.
stamps="-X serverpanel/internal/version.Number=$version -X serverpanel/internal/version.Built=$built"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$stamps" \
    -o "$staging/$name/build/" ./cmd/panel-root
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
    -ldflags "$stamps -X serverpanel/internal/releasesource.Repository=$repository" \
    -o "$staging/$name/build/" ./cmd/panel-web

# The linker silently ignores -X for a variable that does not exist, so check that each does.
has_symbol() {
    go tool nm "$staging/$name/build/$1" | grep " $2\$" > /dev/null
}
for binary in panel-web panel-root; do
    for symbol in serverpanel/internal/version.Number serverpanel/internal/version.Built; do
        has_symbol "$binary" "$symbol" || stop "$binary has no $symbol to stamp"
    done
done
# A try-out build names its repository itself, and the linker drops the variable from it.
try_out_symbol=serverpanel/internal/releasesource.tryOutKeyFile
if ! has_symbol panel-web "$try_out_symbol" && ! has_symbol panel-web serverpanel/internal/releasesource.Repository; then
    stop "panel-web has no serverpanel/internal/releasesource.Repository to stamp"
fi

tar --create --file - --exclude=build --exclude=try-out --exclude=release --exclude=.gitignore deploy \
    | tar --extract --file - --directory "$staging/$name" --strip-components=1

tar --create --gzip --owner=0 --group=0 --numeric-owner \
    --file "$output/$name.tar.gz" --directory "$staging" "$name"
(cd "$output" && sha256sum "$name.tar.gz" > SHA256SUMS && printf 'built %s\ndeploy %s\n' "$built" "$deploy" >> SHA256SUMS)

# Each program must say of itself what the sums file says of it.
for binary in panel-web panel-root; do
    said="$("$staging/$name/build/$binary" version)"
    [ "$said" = "$version built $built deploy $deploy" ] ||
        stop "$binary says \"$said\", the sums file \"$version built $built deploy $deploy\""
done

if [ -n "${RELEASE_SIGNING_KEY:-}" ]; then
    # A try-out build trusts a key from a file and dials localhost: it is never signed.
    for binary in panel-web panel-root; do
        if has_symbol "$binary" "$try_out_symbol"; then
            stop "$binary holds the try-out code and is not signed"
        fi
    done
    openssl pkeyutl -sign -rawin -inkey "$key" -in "$output/SHA256SUMS" -out "$output/SHA256SUMS.sig"
fi
