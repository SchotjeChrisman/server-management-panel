#!/bin/bash
# Walks milestone 9 (backups, cron jobs and deployments) through a fresh try-out container, as
# start.sh leaves it: the pages over HTTPS as admin, reseller and user, the API with its tokens,
# and the real cron, git, ssh, sftp, MariaDB, Dovecot, ProFTPD and Apache behind them.
# Each check prints "held" or "BROKEN"; the script ends with the count and fails when one broke.
#
# It needs curl and nsenter on this machine, and changes the container as a test does: the
# names git.walk.test and storage.walk.test for the container's own SSH server, the users git
# (a git server with one repository) and store (an SFTP storage), a program that changes rows
# the pages cannot (sql/main.go), and accounts made through the pages. It takes about ten
# minutes, most of it waiting for cron and the schedule's minute. Run start.sh again for a clean
# container.
set -u

container=server-panel-try
hostname=server-panel.dev.internal
panel=https://$hostname:2222
password_end=-Password-1
old_password=Old-Password-1
new_password=New-Password-2
project="$(cd "$(dirname "$0")/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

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
container_pid() { podman inspect --format '{{.State.Pid}}' "$container"; }
# on_server runs a program of this machine in the container's network: the container has no curl.
on_server() { podman unshare nsenter --net="/proc/$(container_pid)/ns/net" "$@"; }
sql() { inside try-sql /var/lib/server-panel/panel.db "$1"; }

server_address="$(inside ip -4 -o addr show scope global | awk '{ sub("/.*", "", $4); print $4; exit }')"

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
page_says() { grep --quiet --fixed-strings -- "$1" "$work/page.html"; }
# page_text is the page without its tags and with its entities read, one line.
page_text() { sed -E 's/<[^>]+>/ /g; s/&#39;/'"'"'/g; s/&#43;/+/g; s/&#61;/=/g; s/&amp;/\&/g; s/&lt;/</g; s/&gt;/>/g; s/&#34;/"/g' "$work/page.html" | tr -s '[:space:]' ' '; }
page_text_says() { page_text | grep --quiet --fixed-strings -- "$1"; }

sign_in() {
    rm -f "$work/$1.jar"
    post "$1" /sign-in --data-urlencode "username=$1" --data-urlencode "password=$2"
    redirected_to /
}
sign_in_all() {
    local who
    for who in admin1 hostco alice bobby; do
        sign_in "$who" "$who$password_end" || return 1
    done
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

# The API -----------------------------------------------------------------------------------------

# api <token> <method> <path>: the answer's body and status, one line.
api() {
    curl --silent --insecure --resolve "$hostname:2222:127.0.0.1" --header "Authorization: Bearer $1" \
        --write-out ' %{http_code}' --request "$2" "$panel$3" | tr -d '\n'
}
api_status_is() { [ "$(api "$1" "$2" "$3" | awk '{ print $NF }')" = "$4" ]; }
# make_token <name> <can> <domain>: a new token, read from the page that shows it once.
make_token() {
    post admin1 /admin/api-tokens/create -d name="$1" -d can="$2" -d domain="$3" -d lasts=30 -d "current_password=admin1$password_end"
    grep -oE 'spt_[0-9a-f]+' "$work/page.html" | head -1
}

# Jobs that run in the background -----------------------------------------------------------------

job_state() { sql "SELECT state FROM account_jobs WHERE username = '$1'"; }
job_has_ended() { [ "$(job_state "$1")" != running ]; }
job_ended_as() { within 120 job_has_ended "$1" && [ "$(job_state "$1")" = "$2" ]; }
deployments_running() { sql "SELECT count(*) FROM deployment_runs WHERE result = 'running'"; }
deployments_have_ended() { [ "$(deployments_running)" = 0 ]; }
deployment_result() { sql "SELECT result FROM deployment_runs WHERE number = $1"; }
latest_deployment() { sql "SELECT max(number) FROM deployment_runs"; }
runs_running() { sql "SELECT count(*) FROM backup_runs WHERE state = 'running'"; }
runs_have_ended() { [ "$(runs_running)" = 0 ]; }
latest_run() { sql "SELECT max(number) FROM backup_runs"; }
run_state() { sql "SELECT state FROM backup_runs WHERE number = $1"; }
run_folder() { sql "SELECT run FROM backup_runs WHERE number = $1"; }

# The services behind the pages -------------------------------------------------------------------

can_sign_in_over_imap() { on_server curl --silent --insecure --max-time 20 --user "info@alice.test:$1" "imaps://$server_address/INBOX" --request 'EXAMINE INBOX' >/dev/null; }
can_sign_in_over_ftp() { on_server curl --silent --insecure --ssl-reqd --max-time 20 --user "web@alice.test:$1" "ftp://$server_address/" >/dev/null; }
can_sign_in_to_database() { inside mariadb -ualice_site "-p$1" alice_site -e 'SELECT 1' >/dev/null 2>&1; }
fingerprint_served() { inside sh -c "openssl s_client -connect $server_address:443 -servername $1 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256"; }
# door_is_open: alice_site has the second way in, by the socket for the system user alice.
door_is_open() { inside mariadb --skip-column-names -e "SELECT Priv FROM mysql.global_priv WHERE User = 'alice_site'" | grep -q unix_socket; }
door_is_closed() { ! door_is_open; }
site_file() { inside cat "/home/alice/domains/alice.test/public_html/$1" 2>/dev/null; }
site_file_is() { [ "$(site_file "$1")" = "$2" ]; }
# put_home_file <user> <name>: standard input becomes a file of the account in its home.
put_home_file() { inside runuser -u "$1" -- sh -c "cat >/home/$1/$2"; }
today() { inside date +%b-%-d-%Y; }

# The container's own SSH server stands in for a git server and an SFTP storage -------------------

echo "Setting up the git server and the storage."
inside sh -s <<'EOF'
set -eu
grep -q walk.test /etc/hosts || echo "127.0.0.1 git.walk.test storage.walk.test other.walk.test" >>/etc/hosts
useradd --create-home --shell /bin/sh git
useradd --create-home --shell /bin/sh store
for user in git store; do
    install -d -o $user -g $user -m 0700 /home/$user/.ssh
    install -o $user -g $user -m 0600 /dev/null /home/$user/.ssh/authorized_keys
done
runuser -u git -- sh -c '
set -e
git init -q --bare -b main ~/site.git
git init -q -b main ~/work
cd ~/work
git config user.email walk@walk.test
git config user.name walk
echo one >index.html
git add index.html
git commit -q -m first
git push -q ~/site.git main'
EOF
commit_to_repository() {
    inside runuser -u git -- sh -c "cd ~/work && echo '$1' >index.html && git commit -q -a -m '$2' && git push -q ~/site.git main"
}
inside cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub >"$work/host-key"
inside sh -c 'ssh-keygen -q -t ed25519 -N "" -f /root/not-the-host-key && cut -d" " -f1,2 /root/not-the-host-key.pub' >"$work/wrong-host-key"

CGO_ENABLED=0 "$project/tools/go" build -o "$project/deploy/build/try-sql" "$project/deploy/try-out/sql"
podman cp "$project/deploy/build/try-sql" "$container:/usr/local/bin/try-sql"

# Accounts, through the pages ---------------------------------------------------------------------

echo "Seeding the panel through its pages."
seed post admin1 /first-run --data-urlencode username=admin1 --data-urlencode email=admin1@remote.test \
    --data-urlencode "password=admin1$password_end" --data-urlencode "password_repeat=admin1$password_end" \
    --data-urlencode "setup_code=$(inside cat /var/lib/server-panel/setup-code)"
seed sign_in admin1 "admin1$password_end"
seed post admin1 /admin/settings/server -d return_to=/admin/settings -d hostname=$hostname -d ns1= -d ns2= -d timeout_seconds=60 \
    -d session_timeout_minutes=60 -d max_upload_bytes=1048576 -d apache_log_backups=3 -d lost_password_recovery=on \
    -d failed_sign_ins_before_block=10 -d partition_warning_percent=90 -d partition_check_every=day
seed post admin1 /admin/ips/add -d address="$server_address" -d netmask=255.255.255.0
seed post admin1 /admin/reseller-packages/add -d package_name=res -d name_servers=none -d domains=20 -d subdomains=10 \
    -d domain_pointers=10 -d ips=1 -d ftp_accounts=8 -d mysql_databases=4 -d email_accounts=20 -d forwarders=20 \
    -d autoresponders=20 -d share_server_ip=on -d dns_control=on -d ssl=on
seed redirected_to /admin/reseller-packages?notice=package-added
post admin1 /admin/resellers/create -d username=hostco -d email=hostco@remote.test -d "password=hostco$password_end" -d package=res \
    -d domain=hostco.test -d domain_ip=server
seed status_is 200
seed sign_in hostco "hostco$password_end"
seed post hostco /reseller/user-packages/add -d package_name=full -d domains=5 -d subdomains=5 -d domain_pointers=5 \
    -d ftp_accounts=3 -d mysql_databases=2 -d email_accounts=3 -d forwarders=2 -d autoresponders=1 -d ssl=on
for user in alice bobby; do
    post hostco /reseller/users/create -d username=$user -d email=$user@remote.test -d "password=$user$password_end" -d package=full \
        -d domain=$user.test -d ip="$server_address"
    seed status_is 200
done
seed sign_in alice "alice$password_end"
seed sign_in bobby "bobby$password_end"

# Cron jobs ---------------------------------------------------------------------------------------

echo "Cron jobs."
cron=/user/domains/alice.test/cron-jobs
crontab=/var/spool/cron/crontabs/alice
add_cron_job() {
    post alice $cron/add -d minute="$1" -d hour="$2" -d day="$3" -d month="$4" -d weekday="$5" --data-urlencode "command=$6"
}
get alice $cron
check "135 says whose the jobs are" page_text_says "Jobs run as alice."
add_cron_job '*' '*' '*' '*' '*' 'date +%F > /home/alice/cron-date'
check "a job is added" redirected_to "$cron?notice=cron-job-added"
check "the crontab is written with % as \\%" eval "inside grep -qxF '* * * * * date +\\%F > /home/alice/cron-date' $crontab"
check "with mail off" eval "inside grep -qx 'MAILTO=\"\"' $crontab"
check "cron runs it as the account within the minute" within 75 eval "[ \"\$(inside cat /home/alice/cron-date 2>/dev/null)\" = \"\$(inside date +%F)\" ]"
check "the file it wrote is the account's" eval "[ \"\$(inside stat -c %U /home/alice/cron-date)\" = alice ]"
add_cron_job '*' '*' '*' '*' '*' 'date +%F > /home/alice/cron-date'
check "the same job twice is refused" eval "status_is 422 && page_text_says 'This job is in the list already.'"
add_cron_job 61 '*' '*' '*' '*' 'true'
check "minute 61 is refused" status_is 422
add_cron_job '*' '*' '*' '*' '*' 'echo a\%b'
check "a % behind a backslash is refused" eval "status_is 422 && page_text_says 'Write % without a backslash in front of it.'"
add_cron_job 0 3 '*' '*' 0,7 'true'
seed redirected_to "$cron?notice=cron-job-added"
get alice $cron
second_job="$(grep -oE 'name="ticked" value="[0-9]+"' "$work/page.html" | tail -1 | grep -oE '[0-9]+')"
post bobby /user/domains/bobby.test/cron-jobs/delete -d ticked="$second_job"
check "another account's job cannot be deleted" status_is 403
post alice $cron/delete -d ticked="$second_job"
check "a ticked job is deleted" redirected_to "$cron?notice=cron-jobs-deleted"
check "and gone from the crontab" eval "! inside grep -q 'true' $crontab"

# Source control and deployments ------------------------------------------------------------------

echo "Source control and deployments."
deployments=/user/domains/alice.test/deployments
post admin1 /admin/source-control/add -d host=git.walk.test -d port= --data-urlencode "keys@$work/host-key"
check "a git server is added with its host key" redirected_to "/admin/source-control?notice=git-server-added"
get admin1 /admin/source-control
check "039 shows its fingerprint" page_says "$(inside ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub | cut -d' ' -f2)"
get alice $deployments
check "142 says there is no repository yet" page_text_says "No repository yet."
post alice $deployments/edit -d repository=git@other.walk.test:site.git -d branch=main
check "a host that is not in Source control is refused" eval "status_is 422 && page_text_says 'The administrator has not added other.walk.test to Source control.'"
post alice $deployments/edit -d repository=git@git.walk.test:site.git -d branch=main
check "the repository is saved" redirected_to "$deployments?notice=repository-saved"
get alice $deployments
page_text | grep -oE 'ssh-ed25519 [A-Za-z0-9+/=]+ alice.test deploy key' >"$work/deploy-key"
check "142 shows the domain's deploy key" test -s "$work/deploy-key"
check "which lies in the account's home, 0600" eval "[ \"\$(inside stat -c '%U %a' /home/alice/domains/alice.test/deploy/key)\" = 'alice 600' ]"
inside sh -c 'cat >>/home/git/.ssh/authorized_keys' <"$work/deploy-key"

post alice $deployments/deploy
check "Deploy now starts a deployment" redirected_to "$deployments?notice=deployment-started"
check "which ends well" eval "within 60 deployments_have_ended && [ \"\$(deployment_result 1)\" = 'ended well' ]"
check "the site has the first commit's file" site_file_is index.html one
check "and no .git folder" eval "! inside test -e /home/alice/domains/alice.test/public_html/.git"
commit_to_repository two '<script>alert(1)</script>'
post alice $deployments/deploy
within 60 deployments_have_ended
check "a second commit is deployed" site_file_is index.html two
get alice $deployments
check "142 reads Live and Replaced" eval "page_text_says Live && page_text_says Replaced"
check "a commit's message is escaped" eval "page_says '&lt;script&gt;alert(1)&lt;/script&gt;' && ! page_says '<script>alert(1)</script>'"
post alice $deployments/1/again
within 60 deployments_have_ended
check "Deploy this commit again brings the first commit back" site_file_is index.html one
post bobby /user/domains/bobby.test/deployments/1/again
check "another domain's deployment number is refused" status_is 403
post alice $deployments/script --data-urlencode 'script=echo failing on purpose; exit 3'
seed redirected_to "$deployments?notice=script-saved"
post alice $deployments/deploy
within 60 deployments_have_ended
check "a failing script makes the deployment Failed" eval "[ \"\$(deployment_result $(latest_deployment))\" = failed ]"
get alice "$deployments/$(latest_deployment)"
check "its output names the step" eval "page_text_says 'The step script failed' && page_text_says 'failing on purpose'"
post alice $deployments/script --data-urlencode 'script=sleep 300 & echo left behind'
post alice $deployments/deploy
started_at=$SECONDS
within 60 deployments_have_ended
check "a process the script leaves behind does not hold the deployment" eval "[ $((SECONDS - started_at)) -lt 30 ] && [ \"\$(deployment_result $(latest_deployment))\" = 'ended well' ]"
check "and is gone with the unit" eval "! inside pgrep -u alice -x sleep >/dev/null"
post alice $deployments/script -d script=
post admin1 /admin/source-control/1/edit --data-urlencode "keys@$work/wrong-host-key"
seed redirected_to "/admin/source-control?notice=git-server-saved"
post alice $deployments/deploy
within 60 deployments_have_ended
get alice "$deployments/$(latest_deployment)"
check "a host whose key is not the pinned one is refused" eval "[ \"\$(deployment_result $(latest_deployment))\" = failed ] && page_text_says 'Host key verification failed.'"
post admin1 /admin/source-control/1/edit --data-urlencode "keys@$work/host-key"
post admin1 /admin/source-control/delete -d ticked=1
check "a git server a site deploys from cannot be deleted" eval "status_is 422 && page_text_says '1 site deploys from this server.'"

# The API -----------------------------------------------------------------------------------------

echo "The API."
deploy_token="$(make_token ci deploy alice.test)"
seed test -n "$deploy_token"
get admin1 /admin/api-tokens
check "the token list says what it may do" page_text_says "Deploy alice.test only"
answer="$(api "$deploy_token" POST /api/v1/domains/alice.test/deployments)"
check "a deploy token starts a deployment with 202" grep -qE '^\{"deployment":[0-9]+\} 202$' <<<"$answer"
api_number="$(sed -E 's/[^0-9]*([0-9]+).*/\1/' <<<"$answer")"
within 60 deployments_have_ended
answer="$(api "$deploy_token" GET "/api/v1/domains/alice.test/deployments/$api_number")"
check "and reads how it went" eval "grep -q '\"result\":\"ended well\"' <<<'$answer' && grep -q ' 200$' <<<'$answer'"
check "the row names the token as who started it" eval "sql \"SELECT started_by FROM deployment_runs WHERE number = $api_number\" | grep -q ci"
check "it cannot deploy another domain" api_status_is "$deploy_token" POST /api/v1/domains/bobby.test/deployments 403
check "nor reach any other address" api_status_is "$deploy_token" GET /api/v1/accounts 403
read_token="$(make_token reader read alice.test)"
check "a read token cannot deploy" api_status_is "$read_token" POST /api/v1/domains/alice.test/deployments 403
everything_token="$(make_token all everything alice.test)"
check "a token that can do everything can" api_status_is "$everything_token" POST /api/v1/domains/alice.test/deployments 202
within 60 deployments_have_ended
check "no token is 401" api_status_is "" POST /api/v1/domains/alice.test/deployments 401
seed post alice /user/domains/add -d domain=alice-two.test -d php_version=8.5
two_token="$(make_token two deploy alice-two.test)"
seed post alice /user/domains/delete -d ticked=alice-two.test -d confirmation=alice-two.test
seed post alice /user/domains/add -d domain=alice-two.test -d php_version=8.5
check "a deploy token goes with its domain, also once the name is registered again" api_status_is "$two_token" GET /api/v1/domains/alice-two.test/deployments/1 401

# What a backup holds -----------------------------------------------------------------------------

echo "Filling alice's account."
seed post alice /user/domains/alice.test/mail/accounts/create -d name=info -d password=$old_password -d size=0
seed post alice /user/domains/alice.test/ftp/create -d local=web -d password=$old_password -d access=domain
seed post alice /user/databases/create -d name=site -d user=site -d password=$old_password
seed post bobby /user/databases/create -d name=other -d user=other -d password=$old_password
inside mariadb -ualice_site -p$old_password alice_site <<'EOF'
CREATE TABLE posts (id INT PRIMARY KEY, title VARCHAR(50));
INSERT INTO posts VALUES (1, 'hello');
CREATE TABLE log (id INT AUTO_INCREMENT PRIMARY KEY, note VARCHAR(50));
CREATE VIEW titles AS SELECT title FROM posts;
CREATE TRIGGER posts_logged AFTER INSERT ON posts FOR EACH ROW INSERT INTO log (note) VALUES (NEW.title);
CREATE EVENT tidy ON SCHEDULE EVERY 1 DAY DO DELETE FROM log WHERE id < 0;
EOF
inside sh -c 'cd /root && openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj /CN=alice.test \
    -addext subjectAltName=DNS:alice.test,DNS:www.alice.test -keyout pasted-key.pem -out pasted-cert.pem 2>/dev/null && cat pasted-key.pem pasted-cert.pem' >"$work/pasted.pem"
seed post alice /user/domains/alice.test/ssl/paste --data-urlencode "text@$work/pasted.pem"
pasted_fingerprint="$(inside openssl x509 -in /root/pasted-cert.pem -noout -fingerprint -sha256)"
echo '<p>a page</p>' | put_home_file alice domains/alice.test/public_html/page.html

# Backups of an account ---------------------------------------------------------------------------

echo "A backup of an account."
every_part=()
for part in domains_directory subdomain_lists pop_accounts forwarders autoresponders vacation_messages email_settings ftp_accounts ftp_settings databases; do
    every_part+=(-d "$part=on")
done
backup="backup-$(today)-1.tar.gz"
backup_path=/home/alice/backups/$backup
post alice /user/backups/create "${every_part[@]}"
check "Create backup starts the job" redirected_to "/user/backups?notice=backup-started"
check "which ends well" job_ended_as alice done
check "the backup lies in /backups under its name, 0600 in a folder of 0700" eval \
    "[ \"\$(inside stat -c %a /home/alice/backups) \$(inside stat -c %a $backup_path)\" = '700 600' ]"
check "tar reads it, panel.json first" eval "[ \"\$(inside tar tzf $backup_path | head -1)\" = panel.json ]"
check "with the site, the database's dump and the sealed part" eval "inside tar tzf $backup_path | grep -qx domains/alice.test/public_html/page.html && \
    inside tar tzf $backup_path | grep -qx databases/alice_site.sql.gz && inside tar tzf $backup_path | grep -qx secrets.sealed"
check "without the deploy folder" eval "! inside tar tzf $backup_path | grep -q deploy/"
check "every entry owned by 0" eval "! inside tar tzvf $backup_path | awk '{ print \$2 }' | grep -vqx 0/0"
check "the manifest holds no password or hash" eval "! inside tar xzOf $backup_path panel.json | grep -qiE 'password|hash|\\*[0-9A-F]{40}|BEGIN'"
check "the sealed part is not readable text" eval "! inside tar xzOf $backup_path secrets.sealed | grep -qa 'PRIVATE KEY'"
get alice /user/backups
check "111 lists it with its result" eval "page_text_says '$backup' && page_text_says 'Last result'"

echo "The account emptied and restored."
seed post alice /user/domains/alice.test/mail/accounts/info -d password=$new_password -d size=0
seed post alice /user/domains/alice.test/ftp/accounts/web -d password=$new_password -d access=domain
seed post alice /user/databases/alice_site/users/alice_site/password -d password=$new_password
seed post alice /user/domains/alice.test/ssl -d choice=server
inside rm /home/alice/domains/alice.test/public_html/page.html
inside mariadb alice_site -e 'DROP TABLE posts; DROP EVENT tidy'
seed eval "! can_sign_in_over_imap $old_password && ! can_sign_in_over_ftp $old_password && ! can_sign_in_to_database $old_password"
seed eval "[ \"\$(fingerprint_served alice.test)\" != '$pasted_fingerprint' ]"
get alice "/user/backups/restore?file=$backup"
check "112 lists the parts the backup holds" eval "page_text_says 'Select restore options' && page_text_says 'Files that were added since the backup stay.'"
post alice /user/backups/restore -d file="$backup" "${every_part[@]}"
check "Restore selected items starts the job" redirected_to "/user/backups?notice=restore-started"
check "which ends well" job_ended_as alice done
check "the deleted file is back" site_file_is page.html '<p>a page</p>'
check "the dropped table is back" eval "inside mariadb --skip-column-names alice_site -e 'SELECT title FROM posts' | grep -qx hello"
check "the event is back, enabled" eval "inside mariadb --skip-column-names alice_site -e 'SELECT status FROM information_schema.events' | grep -qx ENABLED"
check "the mailbox signs in with its old password" can_sign_in_over_imap $old_password
check "the FTP account too" can_sign_in_over_ftp $old_password
check "the database user too" can_sign_in_to_database $old_password
check "the pasted certificate is served again" eval "[ \"\$(fingerprint_served alice.test)\" = '$pasted_fingerprint' ]"
get alice /user/backups
check "the result names what was put back" eval "page_text_says 'Mail passwords put back: info@alice.test.' && page_text_says 'Certificates put back: alice.test.'"
check "and leaves no row out" eval "! page_text_says 'was left out'"
check "every door is closed afterwards" door_is_closed

echo "Backups that are not the account's."
inside sh -c "install -d -o bobby -g bobby -m 0700 /home/bobby/backups && install -o bobby -g bobby -m 0600 $backup_path /home/bobby/backups/$backup"
get bobby "/user/backups/restore?file=$backup"
check "a backup of another account is refused" eval "status_is 422 && page_text_says 'This backup was made for the account alice.'"
post bobby /user/backups/restore -d file="$backup" -d domains_directory=on
job_ended_as bobby failed
get bobby /user/backups
check "also when it is sent" page_text_says "This backup was made for the account alice."
check "and nothing of it is written" eval "! inside test -e /home/bobby/domains/alice.test"
post alice /user/backups/delete -d file=../.bashrc
check "a name 111 does not list cannot be deleted" status_is 403
get alice "/user/backups/restore?file=alice_site-Dec-1-2026-1.sql.gz"
check "nor restored" status_is 403

echo "A hostile archive, uploaded."
inside python3 -I - >"$work/backup-hostile.tar.gz" <<'EOF'
import io, json, sys, tarfile
out = tarfile.open(fileobj=sys.stdout.buffer, mode="w:gz", format=tarfile.PAX_FORMAT)
def add(name, data=b"", kind=tarfile.REGTYPE, mode=0o644, link=""):
    info = tarfile.TarInfo(name)
    info.type, info.mode, info.linkname = kind, mode, link
    info.size = len(data) if kind == tarfile.REGTYPE else 0
    out.addfile(info, io.BytesIO(data) if kind == tarfile.REGTYPE else None)
manifest = {"version": 1, "made": "2026-12-12T00:00:00Z", "username": "bobby", "parts": ["domains_directory"], "domains": ["bobby.test"]}
add("panel.json", json.dumps(manifest).encode())
site = "domains/bobby.test/public_html/"
add("../../../tmp/evil-dotdot", b"x")
add("/tmp/evil-absolute", b"x")
add(site + "up", kind=tarfile.SYMTYPE, link="/etc")
add(site + "up/evil-through-link", b"x")
add(site + "hard", kind=tarfile.LNKTYPE, link="/etc/shadow")
add(site + "fifo", kind=tarfile.FIFOTYPE)
add(site + "setuid", b"#!/bin/sh\n", mode=0o4755)
add("backups/evil", b"x")
add(".bashrc", b"evil\n")
add("domains/bobby.test/deploy/key", b"x")
add(site + "kept.html", b"kept\n")
out.close()
EOF
post bobby /user/files/upload -F path=backups -F "files=@$work/backup-hostile.tar.gz;filename=backup-hostile.tar.gz"
seed redirected_to "/user/files?path=backups&notice=files-uploaded"
post bobby /user/backups/restore -d file=backup-hostile.tar.gz -d domains_directory=on
check "a hostile archive restores" job_ended_as bobby done
check "only what lies in the chosen parts" eval "[ \"\$(inside cat /home/bobby/domains/bobby.test/public_html/kept.html)\" = kept ]"
check "nothing outside the home" eval "! inside sh -c 'ls /tmp/evil* /etc/evil-through-link' 2>/dev/null"
check "nothing through a link" eval "! inside test -e /etc/evil-through-link"
check "nothing in the home folder itself, in backups or in deploy" eval \
    "inside grep -q 'bash(1)' /home/bobby/.bashrc && ! inside test -e /home/bobby/backups/evil && ! inside test -e /home/bobby/domains/bobby.test/deploy"
check "no hard link and no FIFO" eval "! inside test -e /home/bobby/domains/bobby.test/public_html/hard && ! inside test -e /home/bobby/domains/bobby.test/public_html/fifo"
check "no set-user-id bit" eval "[ \"\$(inside stat -c %a /home/bobby/domains/bobby.test/public_html/setuid)\" = 755 ]"
get bobby /user/backups
check "the result counts what was skipped" eval "page_text_says 'Skipped for their name: 2' && page_text_says 'Skipped as outside the chosen parts: 3'"
post bobby /user/backups/delete -d file=backup-hostile.tar.gz
check "a backup is deleted" redirected_to "/user/backups?notice=backup-deleted"
check "and gone" eval "! inside test -e /home/bobby/backups/backup-hostile.tar.gz"

# Export and import -------------------------------------------------------------------------------

echo "Export and import."
database=/user/databases/alice_site
post alice $database/export
check "Export starts the job" redirected_to "$database?notice=export-started"
check "which ends well" job_ended_as alice done
check "the export lies in /backups" inside test -f "/home/alice/backups/alice_site-$(today)-1.sql.gz"
check "and holds the tables without USE" eval "inside zcat /home/alice/backups/alice_site-$(today)-1.sql.gz | grep -q 'CREATE TABLE \`posts\`' && \
    ! inside zcat /home/alice/backups/alice_site-$(today)-1.sql.gz | grep -q '^USE '"
get alice $database
check "109 shows the last backup and the result" eval "page_text_says 'Last backup' && ! page_text_says 'Never' && page_text_says 'was written'"
get alice /user/databases
check "107 shows the last backup" eval "! page_text_says 'Never'"
echo "INSERT INTO posts VALUES (2, 'imported');" | put_home_file alice good.sql
post alice $database/import -d path=good.sql
check "Import starts the job" redirected_to "$database?notice=import-started"
check "which ends well" job_ended_as alice done
get alice $database
check "109 says Imported." page_text_says "Imported."
check "the row is there" eval "inside mariadb --skip-column-names alice_site -e 'SELECT title FROM posts WHERE id = 2' | grep -qx imported"
post alice $database/import -d path=/etc/passwd
check "an import from outside the home is refused" status_is 422

# hostile_import <statement>: the import stops at it and says so.
hostile_import() {
    echo "$1" | put_home_file alice hostile.sql
    post alice $database/import -d path=hostile.sql
    job_ended_as alice failed || return 1
    get alice $database
    page_text_says "The import stopped:"
}
for statement in "CREATE TABLE bobby_other.t (i INT);" "USE mysql;" "CREATE DATABASE alice_more;" "CREATE DATABASE bobby_more;" \
    "GRANT ALL ON *.* TO alice_site@localhost;" "CREATE USER evil@localhost;" \
    "CREATE DEFINER=root@localhost VIEW evil_view AS SELECT 1;" \
    "CREATE DEFINER=bobby_other@localhost PROCEDURE evil_procedure() SELECT 1;" \
    "LOAD DATA LOCAL INFILE '/etc/passwd' INTO TABLE log;" "LOAD DATA INFILE '/etc/passwd' INTO TABLE log;" \
    "SELECT 1 INTO OUTFILE '/tmp/evil-outfile';" "SET GLOBAL max_connections = 1;" \
    '\! touch /tmp/evil-shell' "system touch /tmp/evil-system" "source /etc/passwd"; do
    check "an import of: $statement stops" hostile_import "$statement"
done
check "and none of them did anything" eval "! inside sh -c 'ls /tmp/evil-*' 2>/dev/null && \
    [ \"\$(inside mariadb --skip-column-names -e \"SELECT count(*) FROM mysql.user WHERE User = 'evil'\")\" = 0 ] && \
    ! inside mariadb --skip-column-names -e 'SHOW DATABASES' | grep -qE '_more$' && \
    [ \"\$(inside mariadb --skip-column-names -e 'SELECT @@max_connections')\" != 1 ]"

echo "A door left open by a root service that was killed."
echo "SELECT SLEEP(120);" | put_home_file alice slow.sql
post alice $database/import -d path=slow.sql
seed within 30 door_is_open
inside sh -c 'kill -9 "$(systemctl show --property MainPID --value panel-root)"'
check "the door is closed within a minute" within 60 door_is_closed
check "and the job reads failed" job_ended_as alice failed
check "the panel answers again" within 60 sign_in_all

# Who may back up (023) ---------------------------------------------------------------------------

echo "Who may back up."
post admin1 /admin/settings/administrator -d return_to=/admin/settings -d backup_max_disk_usage_percent=60
seed redirected_to "/admin/settings?notice=settings-saved"
rm -f "$work/acting.jar"
post acting /sign-in --data-urlencode username=hostco --data-urlencode "password=hostco$password_end"
seed post acting /reseller/users/alice/sign-in-as
get acting /user/backups
check "a reseller acting as its user is refused while resellers may not back up" eval \
    "status_is 403 && page_text_says 'The administrator does not let resellers back up or restore their users.'"
post acting $database/export
check "also for an export" status_is 403
get alice /user/backups
check "the account itself is not" status_is 200
post admin1 /admin/settings/administrator -d return_to=/admin/settings -d resellers_back_up_users=on -d backup_max_disk_usage_percent=0
seed redirected_to "/admin/settings?notice=settings-saved"
get acting /user/backups
check "allowed again, the reseller may" status_is 200
post alice /user/backups/create -d ftp_settings=on
check "at 0 %, a user may not create a backup" eval "status_is 422 && page_text_says 'The administrator has turned backups by users off.'"
post admin1 /admin/settings/administrator -d return_to=/admin/settings -d resellers_back_up_users=on -d backup_max_disk_usage_percent=60

# Storages and runs -------------------------------------------------------------------------------

echo "Backup storage."
post admin1 /admin/backup-storage/add -d name=Stand-in -d host=storage.walk.test -d port= -d user=store -d folder=panel/runs \
    --data-urlencode "keys@$work/host-key"
check "an SFTP storage is added" redirected_to "/admin/backup-storage/2?notice=storage-added"
get admin1 /admin/backup-storage/2
page_text | grep -oE 'ssh-ed25519 [A-Za-z0-9+/=]+ server-panel backup storage 2' >"$work/storage-key"
check "its page shows its public key and Not checked yet" eval "[ -s '$work/storage-key' ] && page_text_says 'Not checked yet'"
check "the private half is panel-backup's, 0600" eval "[ \"\$(inside stat -c '%U %a' /var/lib/server-panel-backups/keys/2)\" = 'panel-backup 600' ]"
check "and never on a page" eval "! page_says 'PRIVATE KEY'"
post admin1 /admin/backup-storage/2/check
check "a check before the key is placed says Not reachable" eval "status_is 200 && page_text_says 'Not reachable' && page_text_says 'Permission denied'"
inside sh -c 'cat >>/home/store/.ssh/authorized_keys' <"$work/storage-key"
post admin1 /admin/backup-storage/2/check
check "with the key placed it is Reachable" redirected_to "/admin/backup-storage/2?notice=storage-checked"
check "and the folder is made there" inside test -d /home/store/panel/runs

echo "Runs of the server."
post admin1 /admin/backups/run
check "Back up now starts a run" redirected_to "/admin/backups?notice=backup-run-started"
check "which is Complete" eval "within 120 runs_have_ended && [ \"\$(run_state $(latest_run))\" = complete ]"
here_run="$(latest_run)"
here_folder=/var/lib/server-panel-backups/runs/$(run_folder "$here_run")
check "its files lie on this server, 0640 for panel-backup" eval "[ \"\$(inside stat -c '%U:%G %a' $here_folder/alice.tar.gz)\" = 'root:panel-backup 640' ]"
check "one per account" eval "[ \"\$(inside ls $here_folder | wc -l)\" = 4 ]"
get admin1 /admin/backups
check "032 shows the run" eval "page_text_says 'This server' && page_text_says Complete && page_text_says 'sites, 2 databases'"
post admin1 /admin/backups/schedule -d backup_hour=3 -d backup_daily_kept=1 -d backup_weekly_kept=0 -d backup_storage=2
seed redirected_to "/admin/backups?notice=schedule-saved"
post admin1 /admin/backups/run
within 120 runs_have_ended
sent_run="$(latest_run)"
sent_folder="$(run_folder "$sent_run")"
check "a run to the stand-in is Complete" eval "[ \"\$(run_state $sent_run)\" = complete ]"
check "its files lie at the storage" inside test -f "/home/store/panel/runs/$sent_folder-alice.tar.gz"
check "and are removed here" eval "[ -z \"\$(inside ls /var/lib/server-panel-backups/runs/$sent_folder)\" ]"
check "no .part file stays" eval "! inside sh -c 'ls /home/store/panel/runs/*.part' 2>/dev/null"
get admin1 /admin/backup-storage
check "038 shows what the storage holds" eval "page_text | grep -qE 'storage\.walk\.test [1-9][0-9.]* KB'"
post admin1 /admin/backup-storage/2/delete
check "a storage the schedule names cannot be deleted" page_text_says 'The schedule sends its runs to this storage.'

echo "The schedule and what is kept."
hour="$(inside date +%-H)"
post admin1 /admin/backups/schedule -d backup_schedule_on=on -d backup_hour="$hour" -d backup_daily_kept=1 -d backup_weekly_kept=0 -d backup_storage=2
seed redirected_to "/admin/backups?notice=schedule-saved"
scheduled_run_started() { [ -n "$(sql "SELECT number FROM backup_runs WHERE scheduled = 1")" ]; }
check "a scheduled run starts within a minute of its hour" within 75 scheduled_run_started
within 120 runs_have_ended
first_scheduled="$(latest_run)"
first_scheduled_folder="$(run_folder "$first_scheduled")"
check "started by Panel, Complete" eval "[ \"\$(sql \"SELECT started_by, state FROM backup_runs WHERE number = $first_scheduled\")\" = \"$(printf 'Panel\tcomplete')\" ]"
get admin1 /admin/activity
check "Activity has the Nightly backup" page_text_says "Nightly backup"
sleep 61
check "no second one starts the same day" eval "[ \"\$(latest_run)\" = $first_scheduled ]"
# A day later, as far as the schedule can tell.
sql "UPDATE backup_runs SET started = started - 86400000000000, ended = ended - 86400000000000 WHERE number = $first_scheduled" >/dev/null
next_run_ended() { [ "$(latest_run)" != "$first_scheduled" ] && runs_have_ended; }
check "the next day's run starts" within 120 next_run_ended
check "with 1 daily and 0 weekly kept the older scheduled run goes" eval "[ -z \"\$(sql \"SELECT number FROM backup_runs WHERE number = $first_scheduled\")\" ]"
check "with its files at the storage" eval "! inside test -e /home/store/panel/runs/$first_scheduled_folder-alice.tar.gz"
check "runs started by Back up now stay" eval "[ -n \"\$(sql \"SELECT number FROM backup_runs WHERE number = $here_run\")\" ]"
post admin1 /admin/backups/schedule -d backup_hour=3 -d backup_daily_kept=1 -d backup_weekly_kept=0 -d backup_storage=2
post admin1 "/admin/backups/$here_run/delete"
check "a run is deleted" redirected_to "/admin/backups?notice=backup-run-deleted"
check "with its files here" eval "! inside test -e $here_folder"
post admin1 "/admin/backups/$sent_run/delete"
check "and at the storage" eval "! inside test -e /home/store/panel/runs/$sent_folder-alice.tar.gz"

# Suspension and deletion -------------------------------------------------------------------------

echo "Suspension."
seed post hostco /reseller/users/suspend -d ticked=alice
check "a suspended account has no crontab" eval "! inside test -e $crontab"
inside rm -f /home/alice/cron-date
sleep 65
check "and its job runs no more" eval "! inside test -e /home/alice/cron-date"
check "a deploy token of its domain is refused" api_status_is "$deploy_token" POST /api/v1/domains/alice.test/deployments 403
post admin1 /admin/backups/run
within 120 runs_have_ended
suspended_folder="$(run_folder "$(latest_run)")"
check "a run backs it up without its databases" eval "inside test -f /home/store/panel/runs/$suspended_folder-alice.tar.gz && \
    ! inside tar tzf /home/store/panel/runs/$suspended_folder-alice.tar.gz | grep -q '^databases/'"
seed post hostco /reseller/users/suspend -d ticked=alice
check "unsuspended, the crontab is written again" within 30 inside grep -q cron-date $crontab

echo "Deletion."
post hostco /reseller/users/delete -d ticked=alice -d confirmation=alice
check "a deleted account leaves no crontab" within 60 eval "! inside test -e $crontab"
check "no deploy folder" eval "! inside test -e /var/lib/server-panel-deploy/alice"
check "and no database user with a door" eval "[ -z \"\$(inside mariadb --skip-column-names -e \"SELECT User FROM mysql.global_priv WHERE User LIKE 'alice%'\")\" ]"
check "its files in runs of the server stay" inside test -f "/home/store/panel/runs/$suspended_folder-alice.tar.gz"

echo "$held held, $broken broken."
[ "$broken" -eq 0 ]
