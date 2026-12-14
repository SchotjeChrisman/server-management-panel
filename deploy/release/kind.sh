#!/bin/sh
# Prints the version and the kind of release (stable, testing or rolling) for a pushed ref, or refuses it.
# Usage: deploy/release/kind.sh <ref, as GITHUB_REF gives it>
# A stable version is never patched: a fix comes as the next minor version, so a stable tag ends in .0.
# Alphas and betas are patched by raising their number. Rolling builds are named by their commit's time.
set -eu

ref="$1"
# At most 9 digits, as maxNumberDigits in internal/releaserules/versions.go.
number='(0|[1-9][0-9]{0,8})'

refuse() {
    echo "$tag is not a release tag: use vX.Y.0 for a stable release, vX.Y.0-alpha.N or vX.Y.0-beta.N for a test release" >&2
    exit 1
}

case "$ref" in
refs/heads/main)
    stamp="$(TZ=UTC0 git log -1 --format=%cd --date=format-local:%Y%m%d%H%M%S)"
    # --short=7 gives more than 7 where 7 would be ambiguous; the version rule wants exactly 7.
    commit="$(git rev-parse HEAD | cut -c 1-7)"
    echo "rolling-$stamp-$commit rolling"
    exit 0
    ;;
refs/tags/v*)
    tag="${ref#refs/tags/}"
    ;;
*)
    echo "no release is made from $ref" >&2
    exit 1
    ;;
esac

# grep matches line by line, so a tag must be one line of the characters a release tag can hold.
case "$tag" in
*[!0-9a-z.v-]*) refuse ;;
esac

if echo "$tag" | grep -Eqx "v$number\.$number\.0"; then
    echo "${tag#v} stable"
elif echo "$tag" | grep -Eqx "v$number\.$number\.0-(alpha|beta)\.[1-9][0-9]{0,8}"; then
    echo "${tag#v} testing"
else
    refuse
fi
