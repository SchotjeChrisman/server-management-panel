#!/bin/bash
# Walks milestone 11 (monitoring) through a fresh try-out container, as start.sh leaves it: the
# look every minute against the real /proc, logs, services and root service, the site checks, the
# alerts with their mail and webhook, the heartbeat, the daily mail limit, the sign-in blocks and
# the pages over HTTPS. Each check prints "held" or "BROKEN"; the script ends with the count and
# fails when one broke.
#
# It needs curl and nsenter on this machine, and changes the container as a test does: a second
# network namespace stands in for the machines outside, with sign-in addresses of 192.0.2.0/24
# and two addresses of 11.0.0.0/24, which the panel takes for public ones. The container routes
# that block into the namespace and drops the rest of 11.0.0.0/8, so nothing the checks, the
# webhook, the heartbeat or the mail send leaves the container. In the namespace run a web page
# for the checks, an HTTPS receiver for the webhook and the heartbeat with a throw-away CA the
# container trusts, and a mail server that keeps what it gets. The container's own name server
# becomes its resolver, with zones for those names. Loops of shell load the processor, a slow PHP
# page fills a pool, proftpd is stopped by hand four times, five mailboxes send 1000 mails, and a
# program changes rows the pages cannot (sql/main.go). The firewall is off again at the end, and
# the panel's own port is never closed, so port 2222 stays reachable from this machine
# throughout. It takes about twenty minutes. Run start.sh again for a clean container.
set -u

container=server-panel-try
hostname=server-panel.dev.internal
panel=https://$hostname:2222
password_end=-Password-1
mail_password=Mail-Password-1
ssh_from=192.0.2.21
imap_from=192.0.2.22
smtp_from=192.0.2.23
receivers=11.0.0.9
watched=11.0.0.10
watched_moved=11.0.0.11
nowhere=11.0.0.12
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
# on_outside runs it in the namespace that stands in for the machines outside.
on_outside() { podman unshare nsenter --net="/proc/$(container_pid)/root/run/netns/outside" "$@"; }
sql() { inside try-sql /var/lib/server-panel/panel.db "$1"; }
entry_result() { sql "SELECT result FROM activity WHERE what = '$1' ORDER BY id DESC LIMIT 1"; }
is_at_least() { [ -n "$1" ] && [ "$1" -ge "$2" ]; }

server_address="$(inside ip -4 -o addr show scope global | awk '{ sub("/.*", "", $4); print $4; exit }')"

# The pages ---------------------------------------------------------------------------------------

# request <who> <method> <path> <curl options...>: one request with the person's cookie jar. The
# page lands in $work/page.html and the status and redirect in $work/status.
request() {
    local who=$1 method=$2 path=$3
    shift 3
    curl --silent --insecure --resolve "$hostname:2222:127.0.0.1" --cookie "$work/$who.jar" --cookie-jar "$work/$who.jar" \
        --header "Origin: $panel" --output "$work/page.html" --write-out '%{http_code} %{redirect_url}' --max-time 120 \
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
page_text_matches() { page_text | grep --quiet -E -- "$1"; }
shows() { get "$1" "$2" && status_is 200 && page_text_says "$3"; }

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

# The machines outside ----------------------------------------------------------------------------

echo "Setting up the machines outside, their names and the receivers."
inside sh -s "$ssh_from" "$imap_from" "$smtp_from" "$receivers" "$watched" "$server_address" "$nowhere" <<'EOF'
set -eu
ip netns add outside
ip link add v-server type veth peer name v-outside
ip link set v-outside netns outside
ip addr add 192.0.2.1/24 dev v-server
ip addr add 11.0.0.1/24 dev v-server
ip link set v-server up
# Whatever in 11.0.0.0/8 is not in the namespace goes nowhere, never out of the container.
ip route add blackhole 11.0.0.0/8
nsenter --net=/run/netns/outside sh -c "for address in $1/24 $2/24 $3/24 $4/24 $5/24; do ip addr add \$address dev v-outside; done
    ip link set v-outside up; ip link set lo up; ip route add default via 192.0.2.1"

cat >/etc/bind/try-walk-zones.conf <<ZONES
zone "outside.test" { type primary; file "/etc/bind/try-outside.zone"; };
zone "remote.test" { type primary; file "/etc/bind/try-remote.zone"; };
zone "nowhere.test" { type primary; file "/etc/bind/try-nowhere.zone"; };
ZONES
write_outside_zone() {
    cat >/etc/bind/try-outside.zone <<ZONE
\$TTL 5
@ IN SOA ns.outside.test. root.outside.test. $2 5 5 5 5
@ IN NS ns.outside.test.
ns IN A $4
hooks IN A $4
watched IN A $1
inward IN A 127.0.0.1
own IN A $3
ZONE
}
write_outside_zone "$5" 1 "$6" "$4"
cat >/etc/bind/try-remote.zone <<ZONE
\$TTL 60
@ IN SOA ns.remote.test. root.remote.test. 1 60 60 60 60
@ IN NS ns.remote.test.
@ IN MX 10 mx.remote.test.
ns IN A $4
mx IN A $4
ZONE
cat >/etc/bind/try-nowhere.zone <<ZONE
\$TTL 60
@ IN SOA ns.nowhere.test. root.nowhere.test. 1 60 60 60 60
@ IN NS ns.nowhere.test.
@ IN MX 10 mx.nowhere.test.
ns IN A $4
mx IN A $7
ZONE
grep -q try-walk-zones /etc/bind/named.conf.local || echo 'include "/etc/bind/try-walk-zones.conf";' >>/etc/bind/named.conf.local
systemctl reload named.service
echo "nameserver 127.0.0.1" >/etc/resolv.conf

# A CA of the walk alone, which the container trusts from now on, for the webhook's receiver.
mkdir -m 0700 /root/walk-ca
cd /root/walk-ca
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj /CN=walk-ca \
    -addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign -keyout ca.key -out ca.crt 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=hooks.outside.test -keyout hooks.key -out hooks.csr 2>/dev/null
printf 'subjectAltName=DNS:hooks.outside.test\n' >hooks.ext
openssl x509 -req -in hooks.csr -CA ca.crt -CAkey ca.key -days 30 -extfile hooks.ext -out hooks.crt 2>/dev/null
cp ca.crt /usr/local/share/ca-certificates/walk-ca.crt
update-ca-certificates >/dev/null 2>&1

# One HTTP request on standard input: kept in the file named first, answered 200 with the text.
cat >/root/walk-http.pl <<'PERL'
use strict; use warnings;
my ($kept_in, $answer) = @ARGV;
my $request = <STDIN> // exit;
my ($headers, $length) = ('', 0);
while (my $line = <STDIN>) {
    last if $line =~ /^\r?\n$/;
    $headers .= $line;
    $length = $1 if $line =~ /^content-length:\s*(\d+)/i;
}
my $body = '';
read STDIN, $body, $length if $length;
open my $kept, '>>', $kept_in or die; print $kept "=== $request$headers$body\n"; close $kept;
print "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: " . length($answer) . "\r\nConnection: close\r\n\r\n$answer";
PERL
cat >/root/walk-sink.pl <<'PERL'
use strict; use warnings; use IO::Socket::INET;
my $server = IO::Socket::INET->new(LocalAddr => "$ARGV[0]:25", Listen => 10, ReuseAddr => 1) or die "listen: $!";
while (my $client = $server->accept) {
    $client->autoflush(1);
    my ($from, @to) = ('');
    print $client "220 mx.remote.test\r\n";
    while (my $line = <$client>) {
        if ($line =~ /^MAIL FROM:\s*<([^>]*)>/i) { ($from, @to) = ($1); print $client "250 ok\r\n" }
        elsif ($line =~ /^RCPT TO:\s*<([^>]*)>/i) { push @to, $1; print $client "250 ok\r\n" }
        elsif ($line =~ /^DATA/i) {
            print $client "354 go on\r\n";
            my $data = '';
            while (my $part = <$client>) { last if $part =~ /^\.\r?\n$/; $data .= $part }
            open my $kept, '>>', '/root/walk-sink.mbox' or die; print $kept "=== from=<$from> to=<@to>\n$data\n"; close $kept;
            print $client "250 kept\r\n";
        }
        elsif ($line =~ /^QUIT/i) { print $client "221 bye\r\n"; last }
        else { print $client "250 mx.remote.test\r\n" }
    }
    close $client;
}
PERL
: >/root/walk-hooks
: >/root/walk-page-visits
: >/root/walk-sink.mbox
in_outside="nsenter --net=/run/netns/outside"
systemd-run --unit walk-page --quiet $in_outside socat "TCP-LISTEN:80,bind=$5,reuseaddr,fork" \
    SYSTEM:'perl /root/walk-http.pl /root/walk-page-visits walk-page'
systemd-run --unit walk-hooks --quiet $in_outside socat \
    "OPENSSL-LISTEN:443,bind=$4,reuseaddr,fork,cert=/root/walk-ca/hooks.crt,key=/root/walk-ca/hooks.key,verify=0" \
    SYSTEM:'perl /root/walk-http.pl /root/walk-hooks taken'
systemd-run --unit walk-sink --quiet $in_outside perl /root/walk-sink.pl "$4"
EOF

# change_outside_zone <address of watched> <serial>: points watched.outside.test elsewhere.
change_outside_zone() {
    inside sh -c "sed -i -E 's/^watched IN A .*/watched IN A $1/; s/(root\\.outside\\.test\\. )[0-9]+/\\1$2/' /etc/bind/try-outside.zone && systemctl reload named.service"
}
hooks_got() { inside grep -q --fixed-strings -- "$1" /root/walk-hooks; }
sink_got() { inside grep -q --fixed-strings -- "$1" /root/walk-sink.mbox; }

(cd "$project" && CGO_ENABLED=0 tools/go build -o deploy/build/try-sql ./deploy/try-out/sql)
podman cp "$project/deploy/build/try-sql" "$container:/usr/local/bin/try-sql"

# panel-web reads the system's authorities and the resolver once; it is started again on them.
# start.sh has just started it several times, which systemd counts against the unit.
inside systemctl reset-failed panel-web
inside systemctl restart panel-web
panel_answers() { curl --silent --insecure --resolve "$hostname:2222:127.0.0.1" --output /dev/null "$panel/sign-in"; }
seed within 60 panel_answers

# Accounts, through the pages ---------------------------------------------------------------------

echo "Seeding the panel through its pages."
seed post admin1 /first-run --data-urlencode username=admin1 --data-urlencode email=admin1@remote.test \
    --data-urlencode "password=admin1$password_end" --data-urlencode "password_repeat=admin1$password_end" \
    --data-urlencode "setup_code=$(inside cat /var/lib/server-panel/setup-code)"
seed sign_in admin1 "admin1$password_end"
seed post admin1 /admin/settings/server -d return_to=/admin/settings -d hostname=$hostname -d ns1= -d ns2= -d timeout_seconds=60 \
    -d session_timeout_minutes=120 -d max_upload_bytes=1048576 -d apache_log_backups=3 -d lost_password_recovery=on \
    -d failed_sign_ins_before_block=3 -d partition_warning_percent=90 -d partition_check_every=day
seed post admin1 /admin/ips/add -d address="$server_address" -d netmask=255.255.255.0
seed post admin1 /admin/reseller-packages/add -d package_name=res -d name_servers=none -d domains=10 -d subdomains=10 \
    -d domain_pointers=10 -d ips=1 -d ftp_accounts=8 -d mysql_databases=3 -d email_accounts=20 -d forwarders=20 \
    -d autoresponders=20 -d share_server_ip=on -d dns_control=on -d ssh=on -d ssh_for_users=on -d ssl=on
seed redirected_to /admin/reseller-packages?notice=package-added
post admin1 /admin/resellers/create -d username=hostco -d email=hostco@remote.test -d "password=hostco$password_end" -d package=res \
    -d domain=hostco.test -d domain_ip=server
seed status_is 200
seed sign_in hostco "hostco$password_end"
seed post hostco /reseller/user-packages/add -d package_name=shell -d domains=3 -d subdomains=5 -d domain_pointers=5 \
    -d ftp_accounts=3 -d mysql_databases=1 -d email_accounts=7 -d forwarders=2 -d autoresponders=1 -d ssh=on -d ssl=on
seed post hostco /reseller/user-packages/add -d package_name=plain -d domains=3 -d subdomains=5 -d domain_pointers=5 \
    -d ftp_accounts=3 -d mysql_databases=1 -d email_accounts=3 -d forwarders=2 -d autoresponders=1
post hostco /reseller/users/create -d username=alice -d email=alice@remote.test -d "password=alice$password_end" -d package=shell \
    -d domain=alice.test -d ip="$server_address"
seed status_is 200
post hostco /reseller/users/create -d username=bobby -d email=bobby@remote.test -d "password=bobby$password_end" -d package=plain \
    -d domain=bobby.test -d ip="$server_address"
seed status_is 200
seed sign_in alice "alice$password_end"
seed sign_in bobby "bobby$password_end"
for number in 1 2 3 4 5 6; do
    post alice /user/domains/alice.test/mail/accounts/create -d name=m$number -d password=$mail_password -d size=0
    seed page_text_says "m$number@alice.test can receive mail now"
done

noticed() { cut -d' ' -f2 "$work/status" | grep -q "notice=$1\$"; }
# account_figure <column> <username>: today's figure of the account in account_days.
account_figure() { sql "SELECT coalesce(sum($1), 0) FROM account_days WHERE username = '$2' AND day = '$(inside date +%F)'"; }
# highest_since <column>: the highest figure of server_minutes since the load began.
highest_since() { sql "SELECT coalesce(max($1), 0) FROM server_minutes WHERE moment > $load_began"; }
# process_of <unit>: the pid and the start (field 22 of its stat) of the unit's main process.
process_of() {
    local pid="$(inside systemctl show --property MainPID --value "$1")"
    echo "$pid $(inside awk '{ print $22 }' "/proc/$pid/stat")"
}
unit_state() { inside systemctl is-active "$1"; }

# The load (040, 041) -----------------------------------------------------------------------------

echo "Loops of shell load the processor; the one of alice runs on, for the busy process."
load_began=$(date +%s)
inside systemd-run --unit walk-busy --quiet -p User=alice sh -c 'while :; do :; done'
for number in 1 2; do
    inside systemd-run --unit walk-load-$number --quiet -p User=bobby sh -c 'while :; do :; done'
done

# Notifications (037) and the heartbeat (050) -----------------------------------------------------

echo "Notifications and the heartbeat."
post admin1 /admin/notifications -d email_on=on -d webhook_on=on -d webhook_address=https://hooks.outside.test/hook \
    -d critical_alerts=on -d warning_alerts=on -d alert_over=on
check "037 keeps the webhook and every alert tick" noticed notifications-saved
post admin1 /admin/notifications/test
check "a test reaches the receiver over HTTPS with the walk's CA" within 30 hooks_got 'POST /hook'
post admin1 /admin/monitoring/heartbeat -d heartbeat_address=https://inward.outside.test/beat -d heartbeat_every=60
check "a heartbeat to a name that points at 127.0.0.1 is saved" noticed heartbeat-saved
heartbeat_says() { get admin1 /admin/monitoring/rules && page_text_says "$1"; }
check "and its call is refused as not public" within 130 heartbeat_says 'points to an address that is not public.'
post admin1 /admin/monitoring/heartbeat -d heartbeat_address=https://hooks.outside.test/beat -d heartbeat_every=60
check "the heartbeat to the receiver is saved" noticed heartbeat-saved
check "it calls once a minute, as ServerPanel-Heartbeat" within 130 eval "hooks_got 'GET /beat' && hooks_got 'User-Agent: ServerPanel-Heartbeat'"
check "050's card says it was answered 200" within 30 heartbeat_says ', answered 200.'
check "Activity names the heartbeat but not its address" eval "[ \"\$(entry_result 'Save the heartbeat')\" = done ] && \
    [ -z \"\$(sql \"SELECT 1 FROM activity WHERE what LIKE '%hooks.outside.test%'\")\" ]"

# Site checks (045, 046, 047, 093) ----------------------------------------------------------------

echo "Site checks: one of each kind, and a user's."
check_fields=(-d every=60 -d seconds=3 -d failures=1)
add_check() { post admin1 /admin/monitoring/checks/add "${check_fields[@]}" "$@"; }
add_check -d kind=web -d name='Walk page' -d address=http://watched.outside.test/ -d expected-status=200 -d page-text=walk-page
check "a Web page check is added" noticed check-added
add_check -d kind=port -d name='Walk port' -d host=watched.outside.test -d port=80
check "a Port check is added" noticed check-added
add_check -d kind=ping -d name='Walk ping' -d host=watched.outside.test
check "a Ping check is added" noticed check-added
add_check -d kind=dns -d name='Walk DNS' -d record-name=watched.outside.test -d record-type=A -d expected=$watched
check "a DNS record check is added" noticed check-added
test_check() { post admin1 /admin/monitoring/checks/test "${check_fields[@]}" -d name=Tried "$@"; }
test_check -d kind=web -d address=http://inward.outside.test/ -d expected-status=200
check "Test now of a page at a name that points at 127.0.0.1 is refused" \
    eval "status_is 200 && page_text_says 'The check fails' && page_text_says 'inward.outside.test points to an address that is not public.'"
test_check -d kind=web -d address=http://own.outside.test/ -d expected-status=200
check "and at the container's own address" page_text_says 'own.outside.test points to an address that is not public.'
test_check -d kind=port -d host=own.outside.test -d port=2222
check "a Port check of the panel's own port there is refused" page_text_says 'own.outside.test points to an address that is not public.'
test_check -d kind=ping -d host=inward.outside.test
check "a Ping of 127.0.0.1 by name is refused" page_text_says 'inward.outside.test points to an address that is not public.'
test_check -d kind=web -d address=http://watched.outside.test/ -d expected-status=200
check "Test now of the page outside passes" page_text_says 'The check passes'
user_checks=/user/domains/alice.test/monitoring
post alice $user_checks/checks/add "${check_fields[@]}" -d kind=web -d name='Alice home' -d address=http://alice.test/ -d expected-status=200
check "alice adds a check of her own site" noticed check-added
post alice $user_checks/checks/add "${check_fields[@]}" -d kind=web -d name='Not hers' -d address=http://bobby.test/ -d expected-status=200
check "and not of another account's site" status_is 422
check_number() { sql "SELECT number FROM checks WHERE name = '$1'"; }
last_run_passed() { [ "$(sql "SELECT failure FROM check_runs WHERE check_number = $(check_number "$1") ORDER BY moment DESC LIMIT 1")" = "" ] && \
    [ -n "$(sql "SELECT 1 FROM check_runs WHERE check_number = $(check_number "$1")")" ]; }
all_checks_up() { local name; for name in 'Walk page' 'Walk port' 'Walk ping' 'Walk DNS' 'Alice home'; do last_run_passed "$name" || return 1; done; }
check "every check runs within a minute and passes" within 100 all_checks_up
get admin1 /admin/monitoring/checks
check "045 lists the five, alice's with her name" eval "page_text_says 'Walk ping' && page_text_says 'Alice home (alice)' && ! page_text_says Down"
get admin1 "/admin/monitoring/checks/$(check_number 'Walk page')"
check "046 shows the page check Up, with its answer time" eval "status_is 200 && page_text_says Up && page_text_matches 'Answer time [0-9]+ ms'"
check "the check asked as ServerPanel-Check" eval "inside grep -q 'User-Agent: ServerPanel-Check' /root/walk-page-visits"
get alice $user_checks
check "093 shows alice's check Up" eval "status_is 200 && page_text_says 'Alice home' && page_text_says Up"
get bobby $user_checks
check "bobby has no monitoring of alice's domain" eval "status_is 404 || status_is 403"

# Services started again (052), in the background -------------------------------------------------

# proftpd is stopped by hand, not on the services page, three times; the panel starts it after two
# looks each time. The fourth time it is left down, since 3 starts in an hour are all it makes.
echo "proftpd is stopped four times while the walk goes on."
proftpd_is() { [ "$(unit_state proftpd)" = "$1" ]; }
stop_proftpd_four_times() {
    local round
    for round in 1 2 3; do
        inside systemctl stop proftpd
        within 200 proftpd_is active && echo "started $round"
        # A look that finds it running ends its outage.
        sleep 70
    done
    inside systemctl stop proftpd
    sleep 200
    proftpd_is inactive && echo "left down"
}
stop_proftpd_four_times >"$work/proftpd" 2>&1 &
proftpd_rounds=$!

# A slow PHP page fills alice's pool --------------------------------------------------------------

echo "A slow PHP page fills alice's pool of 5 workers."
inside sh -c 'printf "<?php sleep(90); echo \"slow\";\n" >/home/alice/domains/alice.test/public_html/slow.php && \
    chown alice:alice /home/alice/domains/alice.test/public_html/slow.php'
for _ in 1 2 3 4 5 6; do
    on_server curl --silent --output /dev/null --max-time 150 --resolve "alice.test:80:$server_address" http://alice.test/slow.php &
done
slow_requests=$(jobs -p | grep -v "^$proftpd_rounds\$")

# The mail queue (055) ----------------------------------------------------------------------------

echo "The mail queue."
inside sh -c 'printf "Subject: Stuck\n\nWalk.\n" | /usr/sbin/sendmail -oi walk@nowhere.test'
stuck_message() { inside exiqgrep -i -r nowhere.test 2>/dev/null | head -1; }
stuck="$(stuck_message)"
queue_row_says() { get admin1 /admin/monitoring/mail-queue && page_text_matches "$stuck [^ ]+ walk@nowhere.test [0-9]+ B [0-9]+ minutes? $1"; }
check "055 lists a message to a mail server that cannot be reached" eval "[ -n '$stuck' ] && within 30 queue_row_says ''"
check "with why it waits, as a fixed phrase" within 60 queue_row_says 'Their server does not answer'
tries_of_stuck() { inside grep -c "$stuck == walk@nowhere.test.*No route to host" /var/log/exim4/mainlog; }
tries_before=$(tries_of_stuck)
post admin1 /admin/monitoring/mail-queue/send -d ticked="$stuck"
check "Send now tries it again" eval "noticed mail-sent-on && within 30 eval '[ \$(tries_of_stuck) -gt $tries_before ]'"
post admin1 /admin/monitoring/mail-queue/send -d ticked=1xcx81-0000000011z-0AAA
check "a message that is not queued is refused" status_is 422
# Exim holds a message it is delivering, and Send now's try may still run.
sleep 5
post admin1 /admin/monitoring/mail-queue/delete -d ticked="$stuck"
check "Delete removes it from the queue" eval "noticed mail-deleted && [ -z \"\$(stuck_message)\" ]"

# Failed sign-ins on SSH, IMAP and SMTP (056, 113) ------------------------------------------------

echo "Failed sign-ins on SSH, IMAP and SMTP, from three addresses outside."
post admin1 /admin/firewall/switch -d on=on
seed noticed firewall-on
is_blocked() { inside nft list set inet server_panel blocked4 2>/dev/null | grep -q "$1"; }
blocked_kind() { sql "SELECT kind FROM blocked_addresses WHERE address = '$1'"; }
inside sh -c 'printf "#!/bin/sh\necho wrong-password\n" >/root/walk-askpass && chmod 0700 /root/walk-askpass'
inside nsenter --net=/run/netns/outside sh -c "SSH_ASKPASS=/root/walk-askpass SSH_ASKPASS_REQUIRE=force setsid timeout 60 \
    ssh -b $ssh_from -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o PubkeyAuthentication=no \
    -o PreferredAuthentications=password -o NumberOfPasswordPrompts=3 -o LogLevel=ERROR walker@$server_address true </dev/null >/dev/null 2>&1"
printf 'Subject: Walk\r\n\r\nWalk.\r\n' >"$work/message"
for attempt in 1 2 3; do
    on_outside curl --silent --insecure --interface $imap_from --max-time 20 --user "m1@alice.test:wrong$attempt" \
        "imaps://$server_address/INBOX" --request 'EXAMINE INBOX' >/dev/null
    on_outside curl --silent --insecure --ssl-reqd --interface $smtp_from --max-time 20 --user "m1@alice.test:wrong$attempt" \
        --mail-from m1@alice.test --mail-rcpt walk@remote.test --upload-file "$work/message" "smtp://$server_address:587" >/dev/null
done
check "three wrong SSH passwords block the address, as an SSH block" within 150 eval "[ \"\$(blocked_kind $ssh_from)\" = ssh ] && is_blocked $ssh_from"
check "three wrong IMAP passwords, as a mailbox block" within 30 eval "[ \"\$(blocked_kind $imap_from)\" = mailboxes ] && is_blocked $imap_from"
check "three wrong SMTP passwords, as a sending block" within 30 eval "[ \"\$(blocked_kind $smtp_from)\" = smtp ] && is_blocked $smtp_from"
check "a blocked address reaches no service" eval "! on_outside curl --silent --insecure --interface $ssh_from --max-time 5 --user m1@alice.test:$mail_password imaps://$server_address/INBOX --request 'EXAMINE INBOX' >/dev/null"
check "the right password from the server still signs in" on_server curl --silent --insecure --max-time 20 --user "m1@alice.test:$mail_password" \
    "imaps://$server_address/INBOX" --request 'EXAMINE INBOX' -o /dev/null
get admin1 /admin/monitoring/sign-ins
check "056 counts the failures by service" eval "page_text_says 'SSH 3 1 1' && page_text_says 'Mailboxes (IMAP and POP3) 3 1 1' && page_text_says 'Sending mail (SMTP) 3 1 1'"
check "and lists the three addresses as blocked until a moment" eval "page_text_says '$ssh_from' && page_text_says '$smtp_from' && page_text_matches 'Blocked until [0-9]{2}:[0-9]{2}'"
check "the name tried is kept for a mailbox" page_text_says 'm1@alice.test'
post admin1 /admin/monitoring/sign-ins/unblock -d ticked=$ssh_from -d ticked=$imap_from -d ticked=$smtp_from
check "Unblock lets the three go" eval "noticed address-unblocked && ! is_blocked $ssh_from && ! is_blocked $imap_from && ! is_blocked $smtp_from"
post admin1 /admin/firewall/switch
seed noticed firewall-off
mailboxes_page_says() { get alice /user/domains/alice.test/mail/accounts && page_text_says "$1"; }
check "113 shows the mailbox's last sign-in" within 90 eval "mailboxes_page_says 'Last sign-in' && page_text_matches 'm1@alice.test [0-9.]+ [KMG]?B Today [0-9]{2}:[0-9]{2}'"

# The load and the processes (040, 041, 042, 092, 044, 078) ---------------------------------------

echo "The load, the processes and the accounts' figures."
inside mariadb --execute 'SELECT SLEEP(3)' >/dev/null
processor_now() { page_text | grep -oE 'Processor [0-9]+%' | head -1 | grep -oE '[0-9]+'; }
check "the minute rows hold the load of three loops on six cores" eval "is_at_least \$(highest_since processor) 2500"
get admin1 /admin/monitoring
check "040's Processor chart shows it now" eval "is_at_least '$(processor_now)' 25"
get admin1 '/admin/monitoring/resources?period=hour'
check "041 shows it, with the nine charts" eval "is_at_least '$(processor_now)' 25 && page_text_says 'Network sent' && page_text_says 'Waiting for the disk'"
get admin1 '/admin/monitoring/resources.csv?period=hour'
check "the CSV has 12 columns and a line per minute of the hour" eval "head -1 '$work/page.html' | awk -F, '{ exit NF != 12 }' && [ \$(wc -l <'$work/page.html') -ge 61 ]"
check "with the load in its processor column" eval "awk -F, 'NR > 1 && \$2 >= 25 { found = 1 } END { exit !found }' '$work/page.html'"
busy_event_of() { sql "SELECT count(*) FROM events WHERE kind = 'busy_process' AND username = '$1' AND ended IS NULL"; }
check "after 10 looks at a whole core alice's loop is a busy process" within 400 eval "[ \"\$(busy_event_of alice)\" = 1 ]"
get admin1 /admin/monitoring
check "040's Processes line asks to look at it, naming alice" eval "page_text_matches 'Processes Look at it .*alice'"

read -r load_pid load_start <<<"$(process_of walk-load-1)"
get admin1 "/admin/monitoring/processes?user=bobby"
check "042 lists bobby's loop with its menu" eval "page_text_says '$load_pid bobby' && page_says 'value=\"$load_start\"'"
post alice /user/resources/stop -d pid="$load_pid" -d start="$load_start"
check "alice cannot stop bobby's process" eval "status_is 403 && [ \"\$(unit_state walk-load-1)\" = active ]"
post admin1 /admin/monitoring/processes/stop -d pid="$load_pid" -d start=$((load_start + 1))
check "a pid with another start is refused" eval "! noticed process-stopped && [ \"\$(unit_state walk-load-1)\" = active ]"
post admin1 /admin/monitoring/processes/stop -d pid="$load_pid" -d start="$load_start"
check "042 stops it" eval "noticed process-stopped && within 10 eval '[ \"\$(unit_state walk-load-1)\" != active ]'"
check "Activity names the process and its account" eval "[ \"\$(entry_result \"Stop process $load_pid of bobby\")\" = done ]"
read -r load_pid load_start <<<"$(process_of walk-load-2)"
post admin1 /admin/monitoring/processes/stop -d pid="$load_pid" -d start="$load_start"
seed noticed process-stopped
init_pid="$(inside awk '{ print $22 }' /proc/1/stat)"
post admin1 /admin/monitoring/processes/stop -d pid=1 -d start="$init_pid"
check "a process of root is refused" eval "! noticed process-stopped"
read -r busy_pid busy_start <<<"$(process_of walk-busy)"
get alice /user/resources
check "092 lists alice's own loop and nobody else's process" eval "page_text_says '$busy_pid /usr/bin/sh -c while' && ! page_text_says 'debian-spamd' && ! page_says 'value=\"$init_pid\"'"
check "092's processor time of today counts the loop" page_text_matches 'Processor time [1-9][0-9]* min today'
get admin1 /admin/monitoring/accounts
check "044 shows alice's and bobby's processor time" eval "page_text_matches 'alice hostco [1-9][0-9]* min' && page_text_matches 'bobby hostco [1-9][0-9]* min'"
get hostco /reseller/usage
check "078 shows its users' processor time today" page_text_matches 'alice [0-9.]+ [KMG]?B [0-9.]+ [KMG]?B [1-9][0-9]* min'

# The web server, PHP, the database server and the disks (053, 054, 043) --------------------------

echo "The web server, PHP, the database server and the disks."
pool_minutes() { sql "SELECT coalesce(sum(minutes_at_limit), 0) FROM site_days WHERE domain = 'alice.test'"; }
check "the slow page's six requests kept alice's pool at its 5 workers" within 120 eval "is_at_least \$(pool_minutes) 1"
check "the look wrote the pool's event" eval "[ -n \"\$(sql \"SELECT 1 FROM events WHERE kind = 'pool_at_limit' AND subject = 'alice.test'\")\" ]"
check "and read the real status listener: six busy workers or more" eval "is_at_least \$(highest_since busy_workers) 6"
for job in $slow_requests; do
    wait "$job"
done
check "the site's log lines in the panel format give the answer time" within 70 eval \
    "[ \"\$(sql \"SELECT requests_with_time > 0 AND answer_microseconds > 1000000 FROM site_days WHERE domain = 'alice.test'\")\" = 1 ]"
get admin1 /admin/monitoring/web-server
check "053 lists alice.test among the busiest sites" page_text_matches 'Busiest sites .*alice.test'
check "and its pool at its limit for minutes today" page_text_matches 'alice.test \(alice\) [0-9.]+ [0-9]+ of 5 [1-9][0-9]* minutes? today'
get alice /user/resources
check "092 says the pool reached its limit" page_text_matches 'Reached the limit: [1-9][0-9]* minutes? today'
check "the database server's slow query is counted" eval "is_at_least \$(highest_since slow_queries) 1"
get admin1 /admin/monitoring/database-server
check "054 takes the slow query's time from the server and counts the query" eval \
    "page_text_says 'A slow query is one that takes more than 2 seconds.' && page_text_matches 'Slow queries [1-9][0-9]* this hour'"
get admin1 /admin/monitoring/disks
check "043 lists the root file system with its inodes" page_text_matches 'overlay / [0-9.]+ [KMGT]?B of [0-9.]+ [KMGT]?B \([0-9]+%\) [0-9]+%'
check "and says the disks report no SMART figures" page_text_says "This server's disks report no SMART figures."
check "the hourly look wrote today's row of the file system" eval "[ -n \"\$(sql \"SELECT 1 FROM file_system_days WHERE mount_point = '/' AND day = '$(inside date +%F)'\")\" ]"

# Checks going down and up, with their alerts' mail and webhook (046, 048, 049, 040, 147) ---------

echo "watched.outside.test points elsewhere: the four checks go down, then up again."
open_alerts_of() { sql "SELECT count(*) FROM alerts WHERE rule = (SELECT number FROM alert_rules WHERE seed = '$1') AND ended IS NULL"; }
change_outside_zone $watched_moved 2
check "the four checks count as down at their next run" within 100 eval "[ \"\$(sql 'SELECT count(*) FROM check_outages WHERE ended IS NULL')\" = 4 ]"
check "and open four critical alerts at the next look" within 70 eval "[ \"\$(open_alerts_of site_check_fails)\" = 4 ]"
check "the webhook is called for each" within 30 eval "hooks_got 'Title: Critical: Walk page is down' && hooks_got 'Title: Critical: Walk DNS is down'"
check "and a mail goes to admin1" within 120 sink_got 'Subject: [server-panel.dev.internal] Critical: Walk ping is down'
get admin1 "/admin/monitoring/checks/$(check_number 'Walk DNS')"
check "046 says Down, and why" eval "page_text_says Down && page_text_says 'The answer is not the one expected'"
get admin1 /admin/monitoring/checks
check "045 lists them Down and alice's check Up" eval "page_text_matches 'Walk port watched.outside.test, port 80 Down' && page_text_matches 'Alice home \(alice\) http://alice.test/ Up'"
get admin1 /admin/monitoring
check "040's banner names the open alerts" eval "page_text_says 'Walk page is down' && page_text_matches 'Site checks Trouble'"
check "the bell counts them" page_text_matches '[0-9]+ alerts are open'
get alice /user
check "a user has no bell" eval "status_is 200 && ! page_says 'Show all alerts'"
change_outside_zone $watched 3
check "every check answers again" within 100 all_checks_up
check "and the alerts close at the next look" within 70 eval "[ \"\$(open_alerts_of site_check_fails)\" = 0 ]"
check "the webhook says it is over" within 30 hooks_got 'Title: Resolved: Walk page is down'
check "and a mail says so" within 120 sink_got 'Subject: [server-panel.dev.internal] Resolved: Walk port is down'
check "each outage has its end and reason" eval "[ \"\$(sql \"SELECT count(*) FROM check_outages WHERE ended IS NOT NULL AND reason <> ''\")\" -ge 4 ]"
page_alert="$(sql "SELECT number FROM alerts WHERE title = 'Walk page is down' ORDER BY number DESC LIMIT 1")"
get admin1 "/admin/monitoring/alerts/$page_alert"
check "049 tells what happened: opened, mail, webhook, closed" eval "page_text_says 'The alert opened' && page_text_says 'Mail sent to admin1@remote.test' && \
    page_text_says 'Webhook of admin1 called, answered 200' && page_text_says 'The alert closed'"
get admin1 /admin/monitoring/alerts
check "048 lists it as Resolved" page_text_matches 'Walk page is down .*Resolved'
get admin1 "/admin/monitoring/checks/$(check_number 'Walk port')"
check "046's 30 days hold a day with an outage" page_says '1 day with an outage'

# The daily mail limit (055, 078) -----------------------------------------------------------------

echo "Five mailboxes of alice send 1000 mails; then her account sends no more today."
# submit <mailbox> <first> <last> <curl options...>: one message on 587 to r<first>..r<last>@remote.test.
submit() {
    local mailbox=$1 recipients=() number
    for number in $(seq "$2" "$3"); do
        recipients+=(--mail-rcpt "r$number@remote.test")
    done
    on_server curl --silent --show-error --insecure --ssl-reqd --max-time 120 "smtp://$server_address:587" --user "$mailbox:$mail_password" \
        --mail-from "$mailbox" "${recipients[@]}" --upload-file "$work/message" "${@:4}" 2>&1
}
check "m1 to m4 send 200 recipients each" eval "submit m1@alice.test 1 200 && submit m2@alice.test 201 400 && submit m3@alice.test 401 600 && submit m4@alice.test 601 800"
check "m5 sends 199" submit m5@alice.test 801 999
check "the look counts 999 for alice" within 130 eval "[ \"\$(account_figure mail_sent alice)\" = 999 ]"
check "999 is below the limit: alice is not held" eval "! inside grep -q alice /etc/exim4/server-panel/held"
check "m5 sends one more" submit m5@alice.test 1000 1000
check "at 1000 her account is held" within 130 eval "[ \"\$(account_figure mail_sent alice)\" = 1000 ] && inside grep -q alice /etc/exim4/server-panel/held"
# answers_of_submit <mailbox> <first> <last>: the server's answers to a submit, one a line.
answers_of_submit() { submit "$@" --verbose | tr -d '\r' | grep -E '^< [245][0-9]{2} '; }
check "the next mail, of another mailbox, is refused" eval "answers_of_submit m6@alice.test 1001 1001 | grep -qx '< 550 This account has sent its mail for today.'"
check "a script of hers is refused too" eval "printf 'Subject: x\n\nx\n' | inside runuser -u alice -- /usr/sbin/sendmail -oi -oep r1@remote.test 2>&1 | grep -q 'This account has sent its mail for today.'"
check "bobby still sends" eval "printf 'Subject: x\n\nx\n' | inside runuser -u bobby -- /usr/sbin/sendmail -oi -oep r1@remote.test"
check "alice is told by a message of the server" eval "[ \"\$(sql \"SELECT count(*) FROM messages WHERE subject = 'Your account sends no more mail today'\")\" = 1 ]"
check "the mail reached the receiver outside" within 300 eval "[ \"\$(inside grep -c '^=== from=<m[1-5]@alice.test>' /root/walk-sink.mbox)\" -ge 5 ]"
get admin1 /admin/monitoring/mail-queue
check "055 counts the 1000 sent today, alice the most" eval "page_text_matches 'Sent today 100[0-9]' && page_text_matches 'Most mail sent today .*alice'"
get hostco /reseller/usage
check "078 shows alice's 1000 mails" page_text_matches 'alice( [^ ]+){1,8} 1000 '

# Certificates (057) ------------------------------------------------------------------------------

echo "Let's Encrypt (pebble) for alice.test, renewed from Certificates."
post alice /user/domains/alice.test/ssl -d choice=lets_encrypt
check "alice.test gets a certificate from Let's Encrypt" redirected_to "/user/domains/alice.test/ssl?notice=certificate-issued"
get admin1 /admin/monitoring/certificates
check "057 lists it beside the panel's own" eval "page_text_says alice.test && page_text_says '$hostname'"
post admin1 /admin/monitoring/certificates/renew -d ticked=alice.test
check "Renew selected starts its renewal" noticed renewal-started
check "which ends done in Activity" within 120 eval "[ \"\$(entry_result 'Renew certificate for alice.test')\" = done ]"
post admin1 /admin/monitoring/certificates/renew -d ticked=bobby.test
check "a domain that serves the server's certificate is refused" eval "status_is 422 && page_text_says 'bobby.test serves the server'"

# Service uptime (052) and the alert of a service -------------------------------------------------

echo "Service uptime, once proftpd has been stopped four times."
wait "$proftpd_rounds"
check "the panel started proftpd three times" eval "[ \"\$(grep -c '^started' '$work/proftpd')\" = 3 ] && [ \"\$(sql \"SELECT count(*) FROM service_starts WHERE unit = 'proftpd.service'\")\" = 3 ]"
check "and left it down the fourth time" grep -qx 'left down' "$work/proftpd"
check "three outages ended and one is open" eval "[ \"\$(sql \"SELECT count(ended) || ' ' || (count(*) - count(ended)) FROM service_outages WHERE unit = 'proftpd.service'\")\" = '3 1' ]"
get admin1 /admin/monitoring/services
check "052 shows proftpd stopped, below 100%, with 3 restarts" page_text_matches 'proftpd Stopped [0-9.]+% 3 '
service_alert="$(sql "SELECT number FROM alerts WHERE subject = 'proftpd.service' AND ended IS NULL")"
check "Service stops has an open critical alert for it" eval "[ -n '$service_alert' ] && hooks_got 'Title: Critical: proftpd is not running'"
post admin1 /admin/monitoring/alerts/acknowledge -d alert="$service_alert"
check "it is acknowledged on 049" eval "noticed alert-acknowledged && get admin1 /admin/monitoring/alerts/$service_alert && page_text_says 'Acknowledged by admin1'"
inside systemctl start proftpd
check "started by hand, the alert closes at a look" within 130 eval "[ -n \"\$(sql \"SELECT ended FROM alerts WHERE number = $service_alert\")\" ]"

# The busy process, stopped by its owner ----------------------------------------------------------

echo "alice stops her own busy loop."
post alice /user/resources/stop -d pid="$busy_pid" -d start="$busy_start"
check "092 stops it" eval "noticed process-stopped && within 10 eval '[ \"\$(unit_state walk-busy)\" != active ]'"
check "and the busy process ends at the next look" within 70 eval "[ \"\$(busy_event_of alice)\" = 0 ]"

inside systemctl stop walk-page walk-hooks walk-sink

echo
echo "$held held, $broken broken."
[ "$broken" -eq 0 ]
