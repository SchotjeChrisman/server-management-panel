#!/bin/bash
# Walks Panel updates (024) through a fresh try-out container, as start.sh leaves it, against a
# stand-in for GitHub Releases (releases/main.go) on localhost:8443 inside the container. The
# releases are try-out builds (GOFLAGS=-tags=tryout) made with deploy/release/build.sh in a
# throw-away clone of this folder, one commit per release with its own commit time, and signed
# by hand with a key made for this run inside the container. Two releases carry a stand-in
# panel-web that does not keep running (stub-panel-web/main.go). No service outside this machine
# is reached: a try-out build knows only the stand-in.
# Each check prints "held" or "BROKEN"; the script ends with the count and fails when one broke.
#
# It needs curl, git, python3 (to write tarballs no tar program writes) and nsenter on this
# machine. It replaces the container's two programs, ending on a try-out build of 0.14.0, and
# takes about forty minutes. Run start.sh again for a clean container.
set -u

container=server-panel-try
hostname=server-panel.dev.internal
panel=https://$hostname:2222
password_end=-Password-1
project="$(cd "$(dirname "$0")/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
clone=$work/clone
built=$work/built
# Inside the container: the walk's keys, the releases before they are published, and the
# stand-in's folder, one folder per tag.
keys=/root/walk-release
staging=/root/walk-built
releases=/root/releases
request_log=/root/releases-requests.log
fetched=/var/lib/server-panel/update
update_folder=/var/lib/server-panel-update

held=0
broken=0

# check <name> <command...>: runs the command and counts it as held when it succeeds.
check() {
    local name=$1
    shift
    if "$@"; then
        held=$((held + 1))
        echo "held:   $name"
    else
        broken=$((broken + 1))
        echo "BROKEN: $name"
    fi
}

# within <seconds> <command...>: retries the command once a second until it succeeds.
within() {
    local seconds=$1
    shift
    local deadline=$((SECONDS + seconds))
    until "$@"; do
        [ "$SECONDS" -lt "$deadline" ] || return 1
        sleep 1
    done
}

inside() { podman exec --interactive "$container" "$@"; }
sql() { inside try-sql /var/lib/server-panel/panel.db "$1"; }

# The pages ---------------------------------------------------------------------------------------

# request <who> <method> <path> <curl options...>: one request with the person's cookie jar. The
# page lands in $work/page.html and the status and redirect in $work/status.
request() {
    local who=$1 method=$2 path=$3
    shift 3
    curl --silent --insecure --resolve "$hostname:2222:127.0.0.1" --cookie "$work/$who.jar" --cookie-jar "$work/$who.jar" \
        --header "Origin: $panel" --output "$work/page.html" --write-out '%{http_code} %{redirect_url}' --max-time 300 \
        --request "$method" "$@" "$panel$path" >"$work/status"
}
get() { request "$1" GET "$2" "${@:3}"; }
post() { request "$1" POST "$2" "${@:3}"; }
status_is() { [ "$(cut -d' ' -f1 "$work/status")" = "$1" ]; }
redirected_to() { [ "$(cut -d' ' -f2 "$work/status")" = "$panel$1" ]; }
# page_text is the page without its tags and with its entities read, one line.
page_text() { sed -E 's/<[^>]+>/ /g; s/&#39;/'"'"'/g; s/&#43;/+/g; s/&#61;/=/g; s/&amp;/\&/g; s/&lt;/</g; s/&gt;/>/g; s/&#34;/"/g' "$work/page.html" | tr -s '[:space:]' ' '; }
page_text_says() { page_text | grep --quiet --fixed-strings -- "$1"; }

sign_in() {
    rm -f "$work/$1.jar"
    post "$1" /sign-in --data-urlencode "username=$1" --data-urlencode "password=$2"
    redirected_to /
}

# seed <command...>: a step the walk cannot go on without.
seed() {
    "$@" && return
    echo "The walk stopped at: $*" >&2
    cat "$work/status" >&2
    echo >&2
    page_text | cut -c1-600 >&2
    exit 1
}

# Panel updates -----------------------------------------------------------------------------------

panel_answers() { get admin1 /admin/panel && status_is 200; }
# restart_panel restarts both programs and waits until 024 answers again.
restart_panel() {
    inside systemctl restart panel-root.service panel-web.service
    within 60 panel_answers
}
# choose_channel <stable|testing|rolling> [<more fields>]: saves the first card of Administrator
# settings with that channel.
choose_channel() {
    post admin1 /admin/settings/administrator -d return_to=/admin/settings -d notify_admins_of_down_service=on \
        -d resellers_back_up_users=on -d release_channel="$1" -d backup_max_disk_usage_percent=60 "${@:2}"
    status_is 303
}
# check_now is Check now. Within 60 seconds of the last check the panel shows that one again, so
# it waits that out first.
last_check=-60
check_now() {
    local wait=$((last_check + 61 - SECONDS))
    [ "$wait" -le 0 ] || sleep "$wait"
    last_check=$SECONDS
    post admin1 /admin/panel/check && redirected_to '/admin/panel?notice=panel-checked'
}
offers() { get admin1 /admin/panel && page_text_says "$1 is available"; }
checks_and_offers() { check_now && offers "$1"; }
update_entry() { sql "SELECT max(id) FROM activity WHERE what = 'Update the panel to $1'"; }
update_result() { sql "SELECT result FROM activity WHERE id = (SELECT max(id) FROM activity WHERE what = 'Update the panel to $1')"; }
update_has_ended() { local result="$(update_result "$1")"; [ -n "$result" ] && [ "$result" != running ]; }
entry_output() { sql "SELECT line FROM activity_output WHERE entry = $(update_entry "$1")"; }
# update_to <version>: Update panel, then waits until the entry has ended and 024 answers.
update_to() {
    post admin1 /admin/panel/update -d version="$1"
    redirected_to '/admin/panel?notice=panel-update-started' || return 1
    within 400 update_has_ended "$1" && within 60 panel_answers
}
program_version() { inside "$1" version | cut -d' ' -f1; }
runs() { [ "$(program_version /usr/local/bin/panel-web)" = "$1" ] && [ "$(program_version /usr/local/bin/panel-root)" = "$1" ]; }
page_shows_versions() { get admin1 /admin/panel && page_text_says "Version $1" && page_text_says "Root service $1"; }
messages_to_admins() { sql "SELECT count(*) FROM message_copies c JOIN messages m ON m.number = c.number WHERE m.subject = '$1'"; }
programs_sum() { inside sha256sum /usr/local/bin/panel-web /usr/local/bin/panel-root; }
staged_is_empty() { [ -z "$(inside find $update_folder/staged -mindepth 1 2>/dev/null)" ]; }
schema_is_ten() { [ "$(sql 'PRAGMA user_version')" = 10 ] && [ "$(sql "SELECT count(*) FROM sqlite_master WHERE name = 'stand_in_of_a_newer_panel'")" = 0 ]; }

# send_to_root <json>: one request over panel-root's socket as panel-web's user; prints the answer.
send_to_root() { printf '%s\n' "$1" | inside runuser -u panel -- socat -t 60 - UNIX-CONNECT:/run/server-panel/root.sock; }
answer_refused() { printf '%s' "$1" | grep -q '"ok":false'; }
# put_fetched <release folder>: the release's three files where panel-web leaves what it fetched.
put_fetched() { inside sh -c "rm -rf $fetched/* && install -o panel -g panel -m 0600 $staging/$1/* $fetched/"; }
stage_by_hand() { send_to_root "{\"operation\":\"stage_panel_update\",\"fields\":{\"version\":\"$1\",\"entry\":1}}"; }

# Releases ----------------------------------------------------------------------------------------

# build.sh calls go: this one is the project's toolchain with its caches, as tools/go, but leaves
# GOFLAGS to the caller.
mkdir -p "$work/bin" "$clone" "$built"
cat >"$work/bin/go" <<EOF
#!/bin/sh
export GOROOT="$project/.toolchain/go" GOPATH="$project/.toolchain/gopath" GOCACHE="$project/.toolchain/cache"
export GOTOOLCHAIN=local XDG_CONFIG_HOME="$project/.toolchain/config"
exec "\$GOROOT/bin/go" "\$@"
EOF
chmod 0755 "$work/bin/go"
tar -C "$project" --exclude=./.git --exclude=./.toolchain --exclude=./.claude --exclude=./deploy/build -cf - . | tar -C "$clone" -xf -
git -C "$clone" init --quiet --initial-branch=main
git -C "$clone" add --all
# The releases are a few days old, an hour apart, in the order of their versions.
first_moment=$(($(date +%s) - 3 * 86400))
commit_at() {
    GIT_COMMITTER_DATE="@$((first_moment + $1)) +0000" GIT_AUTHOR_DATE="@$((first_moment + $1)) +0000" \
        git -C "$clone" -c user.name=walk -c user.email=walk@walk.test commit --quiet --allow-empty --message "$2"
}
# build <version> [<folder>]: an unsigned try-out release of the clone's last commit.
build() {
    (cd "$clone" && PATH="$work/bin:$PATH" GOFLAGS="-buildvcs=false -tags=tryout" deploy/release/build.sh "$1" "$built/${2:-$1}") >/dev/null ||
        { echo "build.sh failed for $1" >&2; exit 1; }
}
rolling_version() { (cd "$clone" && deploy/release/kind.sh refs/heads/main | cut -d' ' -f1); }

echo "Building the releases (a few minutes)."
commit_at 0 "0.10.0" && build 0.10.0
commit_at 1800 "an old rolling build" && old_rolling="$(rolling_version)" && build "$old_rolling"
commit_at 3600 "0.11.0-alpha.1" && build 0.11.0-alpha.1
commit_at 7200 "0.11.0-beta.1" && build 0.11.0-beta.1
commit_at 10800 "0.11.0" && build 0.11.0
commit_at 14400 "rolling" && rolling="$(rolling_version)" && build "$rolling"
commit_at 18000 "0.12.0-alpha.1" && build 0.12.0-alpha.1
commit_at 21600 "0.12.0" && build 0.12.0
commit_at 25200 "0.13.0" && build 0.13.0
commit_at 28800 "0.14.0" && build 0.14.0
deploy_number="$(sed -n 's/^const DeployNumber = \([1-9][0-9]*\)$/\1/p' "$clone/internal/version/version.go")"
sed -i "s/^const DeployNumber = $deploy_number\$/const DeployNumber = $((deploy_number + 1))/" "$clone/internal/version/version.go"
git -C "$clone" add --all
commit_at 32400 "0.12.0 with a higher deploy number" && build 0.12.0 0.12.0-higher-deploy
for variant in exit schema; do
    (cd "$project" && CGO_ENABLED=0 tools/go build -ldflags "-X main.variant=$variant" -o "$work/stub-$variant" ./deploy/try-out/stub-panel-web)
done

tarball_name() { echo "server-panel-$1-linux-amd64.tar.gz"; }
# variant <name> <change>: a copy of 0.12.0 whose tarball is written anew with one change, and
# its sums file to match, so that only the change can refuse it.
variant() {
    local name=$1 change=$2 tarball
    tarball="$(tarball_name 0.12.0)"
    mkdir -p "$built/$name"
    python3 -I - "$built/0.12.0/$tarball" "$built/$name/$tarball" "$change" "$work" <<'EOF'
import io, sys, tarfile
source, target, change, work = sys.argv[1:5]
with tarfile.open(source) as old, tarfile.open(target, "w:gz", format=tarfile.GNU_FORMAT) as new:
    top = old.getmembers()[0].name.rstrip("/").split("/")[0]
    for member in old.getmembers():
        data = old.extractfile(member) if member.isfile() else None
        if member.name == top + "/build/panel-web":
            if change.startswith("stub-"):
                content = open(f"{work}/{change}", "rb").read()
                member.size, data = len(content), io.BytesIO(content)
            elif change == "link":
                member.type, member.linkname, member.size, data = tarfile.SYMTYPE, "/bin/sh", 0, None
        if member.name == top + "/build/panel-root" and change == "no-panel-root":
            continue
        new.addfile(member, data)
    if change == "dot-dot":
        extra = tarfile.TarInfo("../x")
        extra.size = 1
        new.addfile(extra, io.BytesIO(b"x"))
    if change == "hard-link":
        extra = tarfile.TarInfo(top + "/build/panel-web-again")
        extra.type, extra.linkname = tarfile.LNKTYPE, top + "/build/panel-web"
        new.addfile(extra)
EOF
    (cd "$built/$name" && sha256sum "$tarball" >SHA256SUMS && tail -n 2 "$built/0.12.0/SHA256SUMS" >>SHA256SUMS)
}
variant stub-exit stub-exit
variant stub-schema stub-schema
variant dot-dot dot-dot
variant link link
variant hard-link hard-link
variant no-panel-root no-panel-root
mkdir -p "$built/other-version"
cp "$built/0.12.0/$(tarball_name 0.12.0)" "$built/other-version/"
sed "s/$(tarball_name 0.12.0)/$(tarball_name 0.13.0)/" "$built/0.12.0/SHA256SUMS" >"$built/other-version/SHA256SUMS"

# The stand-in and the keys -----------------------------------------------------------------------

echo "Starting the stand-in for GitHub and seeding the panel."
(cd "$project" && CGO_ENABLED=0 tools/go build -o deploy/build/try-sql ./deploy/try-out/sql &&
    CGO_ENABLED=0 tools/go build -o deploy/build/try-releases ./deploy/try-out/releases)
podman cp "$project/deploy/build/try-sql" "$container:/usr/local/bin/try-sql"
podman cp "$project/deploy/build/try-releases" "$container:/usr/local/bin/try-releases"
inside sh -s <<EOF
set -eu
mkdir -p $releases $staging /root/releases-tls
: >$request_log
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj /CN=localhost \
    -addext subjectAltName=DNS:localhost,IP:127.0.0.1 -keyout /root/releases-tls/key.pem -out /root/releases-tls/cert.pem 2>/dev/null
cp /root/releases-tls/cert.pem /usr/local/share/ca-certificates/walk-releases.crt
update-ca-certificates >/dev/null 2>&1
systemd-run --unit walk-releases --quiet /usr/local/bin/try-releases -folder $releases -log $request_log
(umask 077 && mkdir -p $keys && openssl genpkey -algorithm ed25519 -out $keys/key.pem && openssl genpkey -algorithm ed25519 -out $keys/other-key.pem)
EOF
podman cp "$built/." "$container:$staging/"
# sign <folder> [<key>]: signs the release's sums file as build.sh does, with the walk's key.
sign() { inside openssl pkeyutl -sign -rawin -inkey "$keys/${2:-key}.pem" -in "$staging/$1/SHA256SUMS" -out "$staging/$1/SHA256SUMS.sig"; }
for release in 0.10.0 "$old_rolling" 0.11.0-alpha.1 0.11.0-beta.1 0.11.0 "$rolling" 0.12.0-alpha.1 0.12.0 0.13.0 0.14.0 0.12.0-higher-deploy \
    stub-exit stub-schema dot-dot link hard-link no-panel-root other-version; do
    sign "$release"
done
inside sh -c "mkdir -p $staging/other-key $staging/short-signature $staging/changed-byte && cp $staging/0.12.0/* $staging/other-key/ && cp $staging/0.12.0/* $staging/short-signature/ && cp $staging/0.12.0/* $staging/changed-byte/"
sign other-key other-key
inside truncate --size=63 "$staging/short-signature/SHA256SUMS.sig"
inside sh -c "printf 'x' | dd of=$staging/changed-byte/$(tarball_name 0.12.0) bs=1 seek=4096 conv=notrunc status=none"
# publish <release folder> <tag>: the stand-in lists it, newest first, in place of any before
# under that tag.
publish() { inside sh -c "rm -rf $releases/$2 && cp -r $staging/$1 $releases/$2"; }
tag_of() { case "$1" in rolling-*) echo rolling ;; *) echo "v$1" ;; esac; }

seed post admin1 /first-run --data-urlencode username=admin1 --data-urlencode email=admin1@remote.test \
    --data-urlencode "password=admin1$password_end" --data-urlencode "password_repeat=admin1$password_end" \
    --data-urlencode "setup_code=$(inside cat /var/lib/server-panel/setup-code)"
seed sign_in admin1 "admin1$password_end"
seed post admin1 /admin/admins/create -d username=admin2 -d email=admin2@remote.test -d "password=admin2$password_end"

# 0.10.0, by the README's steps, and no key yet -----------------------------------------------------

echo "0.10.0, installed by hand."
inside sh -c "mkdir -p /root/walk-0.10.0 && tar -xzf $staging/0.10.0/$(tarball_name 0.10.0) -C /root/walk-0.10.0 --strip-components=1 \
    && install -m 0755 /root/walk-0.10.0/build/panel-root /root/walk-0.10.0/build/panel-web /usr/local/bin/"
seed restart_panel
check "024 shows 0.10.0 for both programs" page_shows_versions 0.10.0
check "without the key file 024 says so" page_text_says "Updates cannot be checked because the panel holds no release key."
post admin1 /admin/panel/check
check "and Check now is refused" status_is 422
check "and no request reached the stand-in" eval "[ -z \"\$(inside cat $request_log)\" ]"

inside sh -c "mkdir -p /etc/server-panel/try-out && openssl pkey -in $keys/key.pem -pubout -out /etc/server-panel/try-out/release-key.pem && chmod 0644 /etc/server-panel/try-out/release-key.pem"
seed restart_panel

# The channels ------------------------------------------------------------------------------------

echo "The channels."
for release in 0.10.0 0.11.0-alpha.1 0.11.0-beta.1 0.11.0 "$rolling"; do
    publish "$release" "$(tag_of "$release")"
done
check "Stable offers 0.11.0" checks_and_offers 0.11.0
check "the list was read over two pages" eval "inside grep -q 'page=2' $request_log"
check "no request asked for compressed answers" eval "! inside grep -v 'Accept-Encoding=\"\"' $request_log | grep -q ."
publish 0.12.0-alpha.1 v0.12.0-alpha.1
seed choose_channel testing
check "Testing offers 0.12.0-alpha.1" checks_and_offers 0.12.0-alpha.1
seed choose_channel stable
check "Stable still offers 0.11.0" checks_and_offers 0.11.0
seed choose_channel rolling
check "Rolling offers the rolling build" checks_and_offers "$rolling"
seed choose_channel stable
seed checks_and_offers 0.11.0

# An update that works ----------------------------------------------------------------------------

echo "Update panel to 0.11.0."
check "Update panel to 0.11.0 runs and ends" update_to 0.11.0
check "the entry is done with its four steps" eval "[ \"\$(update_result 0.11.0)\" = done ] && [ \"\$(sql \"SELECT count(*) FROM activity_steps WHERE entry = \$(update_entry 0.11.0) AND state = 'done'\")\" = 4 ]"
check "both programs are 0.11.0" runs 0.11.0
check "024 shows Version and Root service 0.11.0" page_shows_versions 0.11.0
check "and the last update" page_text_says "Updated from 0.10.0 to 0.11.0"
check "each admin has one message" eval "[ \"\$(messages_to_admins 'The panel was updated to 0.11.0')\" = 2 ]"
check "previous holds the 0.10.0 programs" eval "[ \"\$(program_version $update_folder/previous/panel-web)\" = 0.10.0 ] && [ \"\$(program_version $update_folder/previous/panel-root)\" = 0.10.0 ]"
check "staged is empty" staged_is_empty

# Two panel-webs that do not keep running ---------------------------------------------------------

for stub in stub-exit stub-schema; do
    echo "A 0.12.0 whose panel-web ends at once ($stub)."
    publish "$stub" v0.12.0
    seed checks_and_offers 0.12.0
    check "Update panel to 0.12.0 ($stub) runs and ends" update_to 0.12.0
    check "the entry failed" eval "[ \"\$(update_result 0.12.0)\" = failed ]"
    check "with the journal lines of the stand-in" eval "entry_output 0.12.0 | grep -q 'as planned'"
    check "0.11.0 is back for both programs" eval "runs 0.11.0 && page_shows_versions 0.11.0"
    check "the database is the one from before" schema_is_ten
    check "each admin is told" eval "[ \"\$(messages_to_admins 'The panel could not be updated to 0.12.0. 0.11.0 runs again')\" -ge 2 ]"
    check "staged is empty" staged_is_empty
done

# A release that needs its install steps ----------------------------------------------------------

echo "A 0.12.0 with a higher deploy number."
publish 0.12.0-higher-deploy v0.12.0
check_now
check "024 says it needs its install steps" eval "get admin1 /admin/panel && page_text_says '0.12.0 needs its install steps run by hand: read its README.'"
before="$(programs_sum)"
post admin1 /admin/panel/update -d version=0.12.0
check "Update panel refuses it" status_is 422
put_fetched 0.12.0-higher-deploy
check "stage_panel_update sent by hand refuses it" answer_refused "$(stage_by_hand 0.12.0)"
check "and changes no program" eval "[ \"\$(programs_sum)\" = '$before' ] && staged_is_empty"
inside sh -c "rm -rf $fetched/*"

# Releases that must be refused -------------------------------------------------------------------

for refused in other-key short-signature other-version changed-byte dot-dot link hard-link no-panel-root; do
    echo "A 0.12.0 that must be refused ($refused)."
    publish "$refused" v0.12.0
    before="$(programs_sum)"
    check_now
    get admin1 /admin/panel
    # A check that reads the signature refuses to offer; otherwise Update panel refuses it.
    if page_text_says "The release 0.12.0 was not offered"; then
        check "$refused is not offered" true
    else
        update_to 0.12.0
        check "$refused is not installed, with its sentence" eval "[ \"\$(update_result 0.12.0)\" = failed ] && entry_output 0.12.0 | grep -q 'The release 0.12.0 was not installed'"
    fi
    check "the programs are the same bytes and staged is empty" eval "[ \"\$(programs_sum)\" = '$before' ] && staged_is_empty"
done

echo "Sent by hand as panel, with the right files in place."
before="$(programs_sum)"
put_fetched 0.12.0
inside sh -c "rm $fetched/$(tarball_name 0.12.0) && mkfifo -m 0600 $fetched/$(tarball_name 0.12.0) && chown panel:panel $fetched/$(tarball_name 0.12.0)"
check "a FIFO in place of the tarball is refused at once" answer_refused "$(stage_by_hand 0.12.0)"
check "and the next operation is served" eval "send_to_root '{\"operation\":\"read_root_version\",\"fields\":{}}' | grep -q '\"ok\":true'"
put_fetched 0.10.0
check "stage_panel_update of 0.10.0 is refused" answer_refused "$(stage_by_hand 0.10.0)"
put_fetched "$old_rolling"
check "stage_panel_update of a rolling build older than 0.11.0 is refused" answer_refused "$(stage_by_hand "$old_rolling")"
check "none of them changed a program" eval "[ \"\$(programs_sum)\" = '$before' ] && staged_is_empty"
inside sh -c "rm -rf $fetched/*"

# An update cut off -------------------------------------------------------------------------------

echo "An update whose unit is killed during its watch."
publish 0.12.0 v0.12.0
seed checks_and_offers 0.12.0
post admin1 /admin/panel/update -d version=0.12.0
unit_watches() { [ "$(inside systemctl is-active server-panel-update.service)" = activating ] && [ "$(program_version /usr/local/bin/panel-web)" = 0.12.0 ]; }
check "the update reaches its watch" within 120 unit_watches
inside systemctl kill server-panel-update.service
sleep 2
inside systemctl restart panel-web.service
within 60 panel_answers
check "the next panel-web start closes the entry as cut off" eval "within 60 update_has_ended 0.12.0 && [ \"\$(update_result 0.12.0)\" = failed ] && get admin1 /admin/panel && page_text_says 'The update to 0.12.0 was cut off before it ended.'"
publish 0.13.0 v0.13.0
check_now
check "a new update is not refused as busy" update_to 0.13.0
check "and ends with 0.13.0" eval "[ \"\$(update_result 0.13.0)\" = done ] && runs 0.13.0"

# The automatic look ------------------------------------------------------------------------------

echo "The automatic look (it waits a minute after the start)."
seed choose_channel stable -d update_panel_automatically=on
publish 0.14.0 v0.14.0
sql "INSERT INTO panel_update_looks (only_row, last_automatic, last_told) VALUES (1, $(($(date +%s) - 25 * 3600)), '')
    ON CONFLICT (only_row) DO UPDATE SET last_automatic = excluded.last_automatic"
inside systemctl restart panel-web.service
check "a newer release is installed by the look" eval "within 300 update_has_ended 0.14.0 && within 60 panel_answers && [ \"\$(update_result 0.14.0)\" = done ] && runs 0.14.0"
check "started by Panel" eval "[ \"\$(sql \"SELECT started_by FROM activity WHERE id = \$(update_entry 0.14.0)\")\" = Panel ]"

# build.sh's refusals -----------------------------------------------------------------------------

echo "build.sh's refusals."
other_key="$(inside cat $keys/other-key.pem)"
# build_refuses <sentence> <environment...>: build.sh run with the environment stops with the sentence.
build_refuses() {
    local sentence=$1
    shift
    ! (cd "$clone" && env PATH="$work/bin:$PATH" GOFLAGS=-buildvcs=false "$@" deploy/release/build.sh 0.15.0 "$work/refused" >/dev/null 2>"$work/build-error") &&
        grep -q -- "$sentence" "$work/build-error"
}
check "with a key that is not the release key it stops" \
    build_refuses "is not internal/releasesource/release-key.pem" GITHUB_REPOSITORY=try-out/server-panel RELEASE_SIGNING_KEY="$other_key"
check "without GITHUB_REPOSITORY it stops" build_refuses "GITHUB_REPOSITORY is" RELEASE_SIGNING_KEY="$other_key"
inside openssl pkey -in "$keys/other-key.pem" -pubout >"$clone/internal/releasesource/release-key.pem"
check "with the try-out tag it stops" build_refuses "holds the try-out code" \
    GITHUB_REPOSITORY=try-out/server-panel RELEASE_SIGNING_KEY="$other_key" GOFLAGS="-buildvcs=false -tags=tryout"

inside rm -rf "$keys"
inside systemctl stop walk-releases.service

echo
echo "$held held, $broken broken."
[ "$broken" -eq 0 ]
