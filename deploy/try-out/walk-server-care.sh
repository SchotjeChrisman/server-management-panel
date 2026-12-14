#!/bin/bash
# Walks milestone 10 (server care and usage) through a fresh try-out container, as start.sh
# leaves it: the services, the firewall, SSH keys, operating system updates, the logs, and the
# count with the limits, through the pages over HTTPS and against the real programs behind them.
# Each check prints "held" or "BROKEN"; the script ends with the count and fails when one broke.
#
# It needs curl and nsenter on this machine, and changes the container as a test does: a second
# network namespace with two addresses that stands in for machines outside, a listener on port
# 8080, throw-away SSH keys made inside the container, a program that changes rows the pages
# cannot (sql/main.go), the operating system's waiting updates installed, and log lines of today
# moved to yesterday, because the container shares this machine's clock and cannot move it past
# midnight. The firewall is off again at the end, and the panel's own port is never closed, so
# port 2222 stays reachable from this machine throughout. It takes about fifteen minutes. Run
# start.sh again for a clean container.
set -u

container=server-panel-try
hostname=server-panel.dev.internal
panel=https://$hostname:2222
password_end=-Password-1
ftp_password=Ftp-Password-1
mail_password=Mail-Password-1
outside=192.0.2.9
other_outside=192.0.2.10
listener_port=8080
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
entry_has_ended() { local result="$(entry_result "$1")"; [ -n "$result" ] && [ "$result" != running ]; }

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

# opens_from <address> <port>: a TCP connection from that address outside to the server's port
# is answered. curl's telnet:// opens it and ends at once on the closed standard input.
opens_from() {
    on_outside curl --silent --output /dev/null --interface "$1" --connect-timeout 4 --max-time 5 \
        --write-out '%{time_connect}' "telnet://$server_address:$2" </dev/null 2>/dev/null | grep -qv '^0\.0*$'
}
refused_from() { ! opens_from "$1" "$2"; }
panel_from() {
    local from=$1
    shift
    on_outside curl --silent --insecure --interface "$from" --resolve "$hostname:2222:$server_address" --max-time 10 "$@"
}
panel_answers_from() { [ "$(panel_from "$1" --output /dev/null --write-out '%{http_code}' "$panel/sign-in")" = 200 ]; }
signs_in_from() {
    [ "$(panel_from "$1" --output /dev/null --write-out '%{redirect_url}' --header "Origin: $panel" \
        --data-urlencode "username=$2" --data-urlencode "password=$3" "$panel/sign-in")" = "$panel/" ]
}
ftp_from() { on_outside curl --silent --insecure --ssl-reqd --interface "$1" --max-time 20 --user "$2" "ftp://$server_address/" >/dev/null; }
is_blocked() { inside nft list set inet server_panel blocked4 2>/dev/null | grep -q "$1"; }
has_table() { inside nft list table inet server_panel >/dev/null 2>&1; }

# send_to_root <json>: one request over panel-root's socket as panel-web's user; prints the answer.
send_to_root() { printf '%s\n' "$1" | inside runuser -u panel -- socat -t 30 - UNIX-CONNECT:/run/server-panel/root.sock; }

echo "Setting up the machines outside and the listener."
inside sh -s "$outside" "$other_outside" "$listener_port" <<'EOF'
set -eu
ip netns add outside
ip link add v-server type veth peer name v-outside
ip link set v-outside netns outside
ip addr add 192.0.2.1/24 dev v-server
ip link set v-server up
nsenter --net=/run/netns/outside sh -c "ip addr add $1/24 dev v-outside; ip addr add $2/24 dev v-outside; ip link set v-outside up; ip link set lo up; ip route add default via 192.0.2.1"
: >/root/walk-received
systemd-run --unit walk-listener --quiet socat "TCP-LISTEN:$3,fork,reuseaddr" SYSTEM:'cat >>/root/walk-received'
EOF

(cd "$project" && CGO_ENABLED=0 tools/go build -o deploy/build/try-sql ./deploy/try-out/sql)
podman cp "$project/deploy/build/try-sql" "$container:/usr/local/bin/try-sql"

# Accounts, through the pages ---------------------------------------------------------------------

echo "Seeding the panel through its pages."
seed post admin1 /first-run --data-urlencode username=admin1 --data-urlencode email=admin1@remote.test \
    --data-urlencode "password=admin1$password_end" --data-urlencode "password_repeat=admin1$password_end" \
    --data-urlencode "setup_code=$(inside cat /var/lib/server-panel/setup-code)"
seed sign_in admin1 "admin1$password_end"
seed post admin1 /admin/settings/server -d return_to=/admin/settings -d hostname=$hostname -d ns1= -d ns2= -d timeout_seconds=60 \
    -d session_timeout_minutes=60 -d max_upload_bytes=1048576 -d apache_log_backups=3 -d lost_password_recovery=on \
    -d failed_sign_ins_before_block=3 -d partition_warning_percent=90 -d partition_check_every=day
seed post admin1 /admin/ips/add -d address="$server_address" -d netmask=255.255.255.0
seed post admin1 /admin/reseller-packages/add -d package_name=res -d name_servers=none -d domains=10 -d subdomains=10 \
    -d domain_pointers=10 -d ips=1 -d ftp_accounts=8 -d mysql_databases=3 -d email_accounts=20 -d forwarders=20 \
    -d autoresponders=20 -d share_server_ip=on -d dns_control=on -d ssh=on -d ssh_for_users=on
seed redirected_to /admin/reseller-packages?notice=package-added
post admin1 /admin/resellers/create -d username=hostco -d email=hostco@remote.test -d "password=hostco$password_end" -d package=res \
    -d domain=hostco.test -d domain_ip=server
seed status_is 200
seed sign_in hostco "hostco$password_end"
# user_package <add|edit/name> <name> <fields...>: the user packages of the walk, all but the
# fields given alike.
user_package() {
    local action=$1 name=$2
    shift 2
    post hostco "/reseller/user-packages/$action" -d package_name="$name" -d domains=3 -d subdomains=5 -d domain_pointers=5 \
        -d ftp_accounts=3 -d mysql_databases=1 -d email_accounts=3 -d forwarders=2 -d autoresponders=1 "$@"
    status_is 303
}
seed user_package add shell -d ssh=on
seed user_package add plain -d disk_space=10
post hostco /reseller/users/create -d username=alice -d email=alice@remote.test -d "password=alice$password_end" -d package=shell \
    -d domain=alice.test -d ip="$server_address"
seed status_is 200
post hostco /reseller/users/create -d username=bobby -d email=bobby@remote.test -d "password=bobby$password_end" -d package=plain \
    -d domain=bobby.test -d ip="$server_address"
seed status_is 200
seed sign_in alice "alice$password_end"
seed sign_in bobby "bobby$password_end"
seed post alice /user/domains/alice.test/ftp/create -d local=web -d password=$ftp_password -d access=domain
seed post alice /user/domains/alice.test/mail/accounts/create -d name=info -d password=$mail_password -d size=0

# Services (021, 072, 087) ------------------------------------------------------------------------

echo "Services."
control() { post admin1 /admin/services/control -d unit="$1" -d action="$2" "${@:3}"; }
unit_state() { inside systemctl is-active "$1"; }
get admin1 /admin/services
check "021 lists proftpd as running" eval "status_is 200 && page_text_says proftpd && page_text_says Running"
check "021 lists ssh with its package's version" page_text_says "$(inside dpkg-query -W -f '${Version}' openssh-server | sed 's/^[0-9]*://; s/[-+~].*//')"
control proftpd.service stop
check "Stop asks first and stops nothing" eval "status_is 200 && page_text_says 'Stop' && [ \"\$(unit_state proftpd)\" = active ]"
control proftpd.service stop -d confirmed=yes
check "Stop with the answer stops proftpd" eval "redirected_to '/admin/services?notice=service-stopped' && [ \"\$(unit_state proftpd)\" = inactive ]"
get alice /user/services
check "087 shows it stopped, with no menu" eval "page_text_says Stopped && ! page_says '/admin/services/control'"
get hostco /reseller/services
check "072 shows it stopped too" page_text_says Stopped
control proftpd.service start
check "Start brings it back" eval "redirected_to '/admin/services?notice=service-started' && within 10 eval '[ \"\$(unit_state proftpd)\" = active ]'"
control proftpd.service restart
check "Restart restarts it" eval "redirected_to '/admin/services?notice=service-restarted' && [ \"\$(unit_state proftpd)\" = active ]"
control panel-web.service stop -d confirmed=yes
check "a unit outside the list is refused" eval "status_is 422 && [ \"\$(unit_state panel-web)\" = active ]"
control proftpd.service reload
check "an action outside the list is refused" status_is 422
post alice /admin/services/control -d unit=proftpd.service -d action=stop -d confirmed=yes
check "a user cannot control a service" eval "status_is 403 && [ \"\$(unit_state proftpd)\" = active ]"
post hostco /reseller/services -d unit=proftpd.service -d action=stop
check "072 takes no POST" status_is 405

# The firewall (028, 149) -------------------------------------------------------------------------

echo "The firewall."
received() { inside grep -qx "$1" /root/walk-received; }
get admin1 /admin/firewall
check "028 says the firewall is off and blocks nothing" eval "status_is 200 && page_text_says 'The firewall is off, so no address is blocked here.'"
check "while it is off, a port outside the rules is reached from outside" opens_from $outside $listener_port
post admin1 /admin/firewall/blocked/add -d address=$outside -d seconds=3600
check "a block while it is off is refused" eval "status_is 422 && page_text_says 'Turn the firewall on first.'"
post admin1 /admin/firewall/switch -d on=on
check "the firewall is turned on" eval "redirected_to '/admin/firewall?notice=firewall-on' && has_table"
check "its file is the panel's" eval "inside head -1 /etc/server-panel/firewall/ruleset.nft | grep -q 'Written by the server panel'"
check "a port outside the rules is refused from outside" refused_from $outside $listener_port
check "a port of a rule (80) is reached" opens_from $outside 80
check "the panel's own port is reached" panel_answers_from $outside
check "and from this machine through the published port" eval "get admin1 /admin/firewall && status_is 200"
post admin1 /admin/firewall/rules/add -d ports=$listener_port -d protocol=tcp -d source= -d note=Walk
check "a rule for 8080 is added" redirected_to '/admin/firewall?notice=rule-added'
check "and 8080 is reached from outside" within 5 opens_from $outside $listener_port
post admin1 /admin/firewall/rules/add --data-urlencode 'ports=80; flush ruleset' -d protocol=tcp -d source= -d note=
check "a rule '80; flush ruleset' is refused at its field" status_is 422
post admin1 /admin/firewall/rules/add -d ports=9090 -d protocol=tcp -d source="$other_outside" -d note='From one'
check "a rule from one address is added, shown without /32" eval "redirected_to '/admin/firewall?notice=rule-added' && get admin1 /admin/firewall && page_text_says '$other_outside' && ! page_text_says '$other_outside/32'"
check "the file holds it with its source" eval "inside grep -q 'ip saddr $other_outside/32 tcp dport { 9090 } accept' /etc/server-panel/firewall/ruleset.nft"

# An open connection, then a block of its address: what it sends after the block never arrives.
inside nsenter --net=/run/netns/outside sh -c \
    "(echo before-the-block; sleep 6; echo after-the-block) | timeout 20 socat - TCP:$server_address:$listener_port,bind=$outside" &
held_connection=$!
within 5 received before-the-block
post admin1 /admin/firewall/blocked/add -d address=$outside -d seconds=3600
check "an address is blocked by hand" eval "redirected_to '/admin/firewall?notice=address-blocked' && is_blocked $outside"
wait "$held_connection"
check "a connection open before the block carries nothing more" eval "received before-the-block && ! received after-the-block"
check "the blocked address reaches no port of a rule" refused_from $outside 80
check "nor the panel" eval "! panel_answers_from $outside"
check "another address still reaches it" opens_from $other_outside 80
get admin1 /admin/firewall
check "028 lists the block, by admin1" eval "page_text_says '$outside' && page_text_says 'Blocked by admin1'"
# The address of the server's side of the namespace: this machine's own requests come from
# $server_address through podman, so that one is refused as the requester's.
post admin1 /admin/firewall/blocked/add -d address=192.0.2.1 -d seconds=3600
check "an address the server carries cannot be blocked" eval "status_is 422 && page_text_says 'The server carries this address itself.'"
inside nft delete table inet server_panel
inside systemctl start server-panel-firewall.service
check "the unit started alone loads the rules again" eval "has_table && is_blocked $outside && opens_from $other_outside $listener_port"
post admin1 /admin/firewall/blocked/remove -d ticked=$outside
check "the address is let go" eval "redirected_to '/admin/firewall?notice=address-unblocked' && ! is_blocked $outside && opens_from $outside 80"

rule_number() { sql "SELECT number FROM firewall_rules WHERE ports = '$1'"; }
post admin1 /admin/firewall/rules/delete -d ticked="$(rule_number $listener_port)"
check "the rule for 8080 is deleted, and 8080 is refused again" eval "redirected_to '/admin/firewall?notice=rule-deleted' && refused_from $other_outside $listener_port"
post admin1 /admin/firewall/rules/delete -d ticked=999
check "a rule that does not exist is refused" eval "! redirected_to '/admin/firewall?notice=rule-deleted'"

for attempt in 1 2 3; do
    signs_in_from $outside alice "wrong$attempt"
done
check "three wrong panel passwords block the address at the firewall" within 15 is_blocked $outside
get admin1 /admin/firewall
check "028 lists it as a panel block" page_text_says "$outside"
post admin1 /admin/firewall/blocked/remove -d ticked=$outside
check "let go, the address signs in again with the right password" eval "within 5 eval '! is_blocked $outside' && signs_in_from $outside alice alice$password_end"

for attempt in 1 2 3; do
    ftp_from $outside "web@alice.test:wrong$attempt"
done
check "three wrong FTP passwords block the address within the minute's look" within 90 is_blocked $outside
check "the right password from another address still works" ftp_from $other_outside "web@alice.test:$ftp_password"
check "the FTP block is a row of kind ftp" eval "[ \"\$(sql \"SELECT kind FROM blocked_addresses WHERE address = '$outside'\")\" = ftp ]"
post admin1 /admin/firewall/blocked/remove -d ticked=$outside

answer="$(send_to_root '{"operation":"write_firewall","fields":{"enabled":true,"panel_port":2222,"rules":[{"ports":"80; flush ruleset","protocol":"tcp","source":""}],"blocked":[]}}')"
check "write_firewall with '80; flush ruleset' sent by hand is refused" eval "printf '%s' '$answer' | grep -q '\"ok\":false'"
check "and the loaded rules stay" eval "has_table && opens_from $outside 80 && inside nft list table inet server_panel | grep -q 9090"

post admin1 /admin/firewall/switch
check "the firewall is turned off, and the panel's table goes" eval "redirected_to '/admin/firewall?notice=firewall-off' && ! has_table"
check "8080 is reached again" opens_from $outside $listener_port

# SSH keys (030) ----------------------------------------------------------------------------------

echo "SSH keys."
inside sh -c 'mkdir -m 0700 -p /root/walk-keys && for key in root alice own other; do ssh-keygen -q -t ed25519 -N "" -C "walk $key" -f /root/walk-keys/$key; done'
public_key() { inside cat "/root/walk-keys/$1.pub"; }
# logs_in <user> <key>: a key logs in over SSH and runs id as that user.
logs_in() {
    [ "$(inside timeout 20 ssh -i "/root/walk-keys/$2" -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
        -o LogLevel=ERROR "$1@127.0.0.1" id -un 2>/dev/null)" = "$1" ]
}
add_key() { post admin1 /admin/ssh-keys/add -d name="$1" --data-urlencode "key=$(public_key "$2")" -d login="$3" -d "current_password=admin1$password_end"; }
key_number() { sql "SELECT number FROM ssh_keys WHERE name = '$1'"; }

add_key 'Walk root' root root
check "a key for root is added" redirected_to '/admin/ssh-keys?notice=key-added'
check "and logs in as root" logs_in root root
add_key 'Walk alice' alice alice
check "a key for an account with the tick is added" redirected_to '/admin/ssh-keys?notice=key-added'
check "and logs in as alice" logs_in alice alice
check "the account's key file is root's, of its group, 0640" eval "[ \"\$(inside stat -c '%U %G %a' /etc/server-panel/ssh/accounts/alice)\" = 'root alice 640' ]"
inside sh -c 'install -d -o alice -g alice -m 0700 /home/alice/.ssh && install -o alice -g alice -m 0600 /root/walk-keys/own.pub /home/alice/.ssh/authorized_keys'
check "a key in the account's own authorized_keys does not log in" eval "! logs_in alice own"
add_key 'Walk bobby' other bobby
check "a key for an account without the tick is refused" eval "status_is 422 && page_text_says 'Choose root or an account with shell access.'"
post admin1 /admin/ssh-keys/add -d name='No password' --data-urlencode "key=$(public_key other)" -d login=root -d current_password=wrong
check "Add key with a wrong current password is refused" eval "status_is 422 && [ -z \"\$(key_number 'No password')\" ]"
post admin1 /admin/ssh-keys/add -d name='Command' --data-urlencode "key=command=\"id\" $(public_key other)" -d login=root -d "current_password=admin1$password_end"
check "a key line with an option before the type is refused" status_is 422
get admin1 /admin/ssh-keys
# 030 shortens a fingerprint to its first and last four characters.
fingerprint="$(inside ssh-keygen -lf /root/walk-keys/alice.pub | cut -d' ' -f2)"
check "030 lists both keys with their fingerprints" eval "page_text_says 'Walk root' && page_text_says '${fingerprint:0:11}...${fingerprint: -4} (ed25519)'"

seed user_package edit/shell shell
check "the package loses the tick" redirected_to '/reseller/user-packages?notice=package-saved'
check "and the key no longer logs in" within 20 eval '! logs_in alice alice'
seed user_package edit/shell shell -d ssh=on
check "with the tick back it logs in again" within 20 logs_in alice alice
post hostco /reseller/users/suspend -d ticked=alice
check "suspending alice locks her out of SSH" within 20 eval '! logs_in alice alice'
check "her system user is expired" eval "[ \"\$(inside getent shadow alice | cut -d: -f8)\" = 1 ]"
post hostco /reseller/users/suspend -d ticked=alice
check "unsuspending lets the key in again" within 20 logs_in alice alice

# ssh -N -L as an account without the tick, with its password: no shell, and no tunnel either.
inside sh -c "printf '#!/bin/sh\necho bobby$password_end\n' >/root/walk-keys/askpass && chmod 0700 /root/walk-keys/askpass"
inside sh -c 'SSH_ASKPASS=/root/walk-keys/askpass SSH_ASKPASS_REQUIRE=force setsid timeout 15 ssh -N -L 127.0.0.1:9999:127.0.0.1:80 \
    -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ExitOnForwardFailure=yes -o LogLevel=ERROR bobby@127.0.0.1 </dev/null >/dev/null 2>&1 &'
sleep 5
check "ssh -N -L as an account without the tick opens no tunnel" \
    eval "! inside timeout 5 bash -c 'exec 3<>/dev/tcp/127.0.0.1/9999 && printf \"GET / HTTP/1.0\r\n\r\n\" >&3 && head -c 8 <&3 | grep -q HTTP' 2>/dev/null"

answer="$(send_to_root "{\"operation\":\"write_root_keys\",\"fields\":{\"keys\":[{\"type\":\"command=\\\"id\\\" ssh-ed25519\",\"key\":\"$(public_key other | cut -d' ' -f2)\"}]}}")"
check "write_root_keys with command= before the type sent by hand is refused" eval "printf '%s' '$answer' | grep -q '\"ok\":false'"
check "and root's key file is as it was" eval "! inside grep -q command /etc/server-panel/ssh/root && logs_in root root"

post admin1 /admin/ssh-keys/password-logins -d off=on
check "turning password logins off asks first" eval "status_is 200 && page_text_says 'Turn password logins off?'"
post admin1 /admin/ssh-keys/password-logins -d off=on -d confirmed=yes
check "password logins are turned off" eval "redirected_to '/admin/ssh-keys?notice=password-logins-saved' && inside sshd -T | grep -qx 'passwordauthentication no'"
post admin1 /admin/ssh-keys/password-logins -d confirmed=yes
check "and on again" eval "redirected_to '/admin/ssh-keys?notice=password-logins-saved' && inside sshd -T | grep -qx 'passwordauthentication yes'"
post admin1 /admin/ssh-keys/delete -d ticked="$(key_number 'Walk root')"
check "the key of root is deleted and logs in no more" eval "redirected_to '/admin/ssh-keys?notice=key-deleted' && ! logs_in root root"

# Operating system updates (029) ------------------------------------------------------------------

echo "Operating system updates (Install all takes a few minutes)."
updates_running() { get admin1 /admin/updates && { page_text_says 'Updates are being checked for.' || page_text_says 'Updates are being installed.'; }; }
updates_have_ended() { ! updates_running; }
post admin1 /admin/updates/check
check "Check now starts the check" redirected_to '/admin/updates?notice=updates-check-started'
check "the check ends done" eval "within 340 updates_have_ended && [ \"\$(entry_result 'Check for operating system updates')\" = done ]"
waiting="$(inside apt list --upgradable 2>/dev/null | tail -n +2 | cut -d/ -f1 | head -1)"
get admin1 /admin/updates
check "029 lists what waits, such as $waiting" eval "[ -n '$waiting' ] && page_text_says '$waiting'"
get admin1 /admin
check "005 says how many updates wait" eval "page_text | grep -qE 'Updates [0-9]+ waiting'"
post admin1 /admin/updates/install
check "Install all starts the install" redirected_to '/admin/updates?notice=updates-install-started'
post admin1 /admin/updates/check
check "a second job meanwhile answers busy" status_is 503
check "the install ends done" eval "within 1800 updates_have_ended && [ \"\$(entry_result 'Install operating system updates')\" = done ]"
check "nothing waits any more" eval "[ -z \"\$(inside apt list --upgradable 2>/dev/null | tail -n +2)\" ] && get admin1 /admin/updates && ! page_text_says '$waiting'"
check "the panel still answers" eval "get admin1 /admin/updates && status_is 200"
post admin1 /admin/updates/automatic -d install=on
check "the automatic updates are saved" eval "redirected_to '/admin/updates?notice=automatic-updates-saved' && inside apt-config dump | grep -q 'APT::Periodic::Unattended-Upgrade \"1\"'"
check "with the restart off" eval "inside apt-config dump | grep -q 'Unattended-Upgrade::Automatic-Reboot \"false\"'"
post admin1 /admin/restart -d confirmation=wrong
check "Restart with a wrong word asks again and restarts nothing" eval "status_is 422 || status_is 200"

# Logs (033) --------------------------------------------------------------------------------------

echo "Logs."
get admin1 '/admin/logs?log=ssh'
check "033 shows the SSH server's journal" eval "status_is 200 && page_text_says 'Accepted publickey for alice'"
get admin1 '/admin/logs?log=root-service&q=write_firewall'
check "a search keeps the lines that hold it" eval "status_is 200 && page_text_says write_firewall"
get admin1 '/admin/logs?log=mail-rejected'
check "a log the server does not have says so" eval "status_is 200 && page_text_says 'This log does not exist on this server.'"
get admin1 '/admin/logs?log=..%2Fshadow'
check "a key outside the list answers 404" status_is 404
get admin1 "/admin/logs?log=system&q=$(printf 'a%.0s' $(seq 65))"
check "a search of 65 characters is refused" status_is 422
get admin1 '/admin/logs?log=panel&follow=1'
check "Follow new lines reloads the page" eval "status_is 200 && curl --silent --insecure --resolve '$hostname:2222:127.0.0.1' --cookie '$work/admin1.jar' --head '$panel/admin/logs?log=panel&follow=1' | grep -qi '^refresh: 5'"
# Suspending alice above ended her sessions.
seed sign_in alice "alice$password_end"
get alice '/admin/logs?log=ssh'
check "a user cannot read the server's logs" status_is 403

# The count and the limits (082, 022, 069) --------------------------------------------------------

echo "The count and the limits."
# The sessions of the seeding may have timed out during Install all.
for who in admin1 hostco alice bobby; do
    seed sign_in $who "$who$password_end"
done
yesterday="$(inside date -d yesterday +%F)"
inside sh -c 'head -c 300000 /dev/urandom >/home/alice/domains/alice.test/public_html/walk.bin && chown alice:alice /home/alice/domains/alice.test/public_html/walk.bin'
check "a visit" eval "[ \"\$(on_server curl --silent --output /dev/null --write-out '%{http_code}' --resolve alice.test:80:$server_address http://alice.test/walk.bin)\" = 200 ]"
head -c 2097152 /dev/urandom >"$work/upload.bin"
check "an FTP upload of 2 MB" on_server curl --silent --insecure --ssl-reqd --max-time 60 --user "web@alice.test:$ftp_password" \
    --upload-file "$work/upload.bin" "ftp://$server_address/upload.bin"
{
    printf 'From: <someone@remote.test>\r\nTo: <info@alice.test>\r\nSubject: Walk\r\nDate: %s\r\nMessage-ID: <%s@remote.test>\r\n\r\n' "$(date -R)" "$RANDOM"
    head -c 100000 /dev/zero | tr '\0' 'a' | fold -w 76 | sed 's/$/\r/'
} >"$work/message"
check "a mail" eval "on_server curl --silent --max-time 60 smtp://$server_address:25 --mail-from someone@remote.test --mail-rcpt info@alice.test --upload-file '$work/message'"
check "which lands in Exim's log" within 60 eval "inside grep -q 'for info@alice.test' /var/log/exim4/mainlog"
inside sh -c 'head -c 20971520 /dev/zero >/home/bobby/walk-big && chown bobby:bobby /home/bobby/walk-big'
post bobby /user/files/folder -d path= -d name=before-the-count
check "under its disk limit bobby adds a folder" eval "! status_is 422 && ! status_is 500"

# The clock cannot pass midnight in the container: today's lines become yesterday's, and the
# count of yesterday is forgotten, so the panel's start counts it from these lines.
count_yesterday_again() {
    inside sh -s <<'EOF'
set -eu
apache_today=$(date +%d/%b/%Y) apache_yesterday=$(date -d yesterday +%d/%b/%Y)
ftp_today=$(date '+%a %b %e') ftp_yesterday=$(date -d yesterday '+%a %b %e')
exim_today=$(date +%F) exim_yesterday=$(date -d yesterday +%F)
# In place, so that the servers, which hold the files open, go on writing into them.
shift_lines() {
    sed "s|$1|$2|" "$3" >/root/walk-shifted
    cat /root/walk-shifted >"$3"
}
for log in /var/log/server-panel/sites/*/*access.log; do
    shift_lines "\[$apache_today:" "[$apache_yesterday:" "$log"
done
shift_lines "^$ftp_today " "$ftp_yesterday " /var/log/proftpd/xferlog
shift_lines "^$exim_today " "$exim_yesterday " /var/log/exim4/mainlog
rm /root/walk-shifted
EOF
    # Stopped first: the running panel-web counts a day it finds uncounted at its next minute.
    inside systemctl stop panel-web
    sql "DELETE FROM usage_days WHERE day = '$yesterday'"
    sql "DELETE FROM bandwidth_days WHERE day = '$yesterday'"
    inside systemctl start panel-web
}
count_ended() { entry_has_ended "Count usage of $yesterday"; }
alice_site_answers() { [ "$(on_server curl --silent --output /dev/null --write-out '%{http_code}' --resolve alice.test:80:$server_address http://alice.test/)" = "$1" ]; }
count_ends_done() { within 120 count_ended && [ "$(entry_result "Count usage of $yesterday")" = done ]; }
sql "DELETE FROM activity WHERE what = 'Count usage of $yesterday'"
count_yesterday_again
check "the count of yesterday ends done" count_ends_done
bytes_of() { sql "SELECT coalesce(sum(bytes), 0) FROM bandwidth_days WHERE day = '$yesterday' AND username = 'alice' AND source = '$1'"; }
check "the visit is counted for alice" eval "[ \"\$(bytes_of web)\" -ge 300000 ]"
check "the FTP upload is counted" eval "[ \"\$(bytes_of ftp)\" -ge 2097152 ]"
check "the mail is counted" eval "[ \"\$(bytes_of mail)\" -ge 100000 ]"
get alice /user/domains/alice.test/statistics
check "082 shows the bandwidth of the domain and of the account" eval "page_text | grep -qE 'Bandwidth [0-9.]+ MB'"
post bobby /user/files/folder -d path= -d name=after-the-count
check "bobby, 20 MB in a 10 MB home, adds nothing" eval "status_is 422 && page_text_says 'Over the disk space limit'"
post bobby /user/files/upload -d path=
check "an upload is refused too" status_is 422
get bobby /user/domains/bobby.test/statistics
check "082 of bobby shows his disk space against the limit" eval "page_text | grep -qE 'Disk space [0-9.]+ MB 20 MB 10 MB'"
get admin1 /admin/usage
check "022 shows the server's totals and its interface" eval "status_is 200 && page_text_says 'Server totals' && page_text_says 'Usage stats for'"
get hostco /reseller/statistics
check "069 sums the reseller and its users" eval "status_is 200 && page_text_says 'Your own site plus all your users.' && page_text | grep -qE 'Bandwidth 2 MB Unlimited Disk space 2[0-9] MB'"

seed user_package edit/shell shell -d ssh=on -d bandwidth=1
sql "DELETE FROM activity WHERE what = 'Count usage of $yesterday'"
count_yesterday_again
check "a count with a bandwidth limit of 1 MB ends done" count_ends_done
check "alice, over her limit, is suspended for bandwidth" eval "[ \"\$(sql \"SELECT count(*) FROM bandwidth_suspensions WHERE username = 'alice'\")\" = 1 ]"
check "and her site answers 503" alice_site_answers 503
get hostco /reseller/users
check "the list reads Suspended (bandwidth)" page_text_says 'Suspended (bandwidth)'

# The first count of the next month: the suspension of an earlier month is lifted. The limit
# goes first, so that the same bytes do not suspend her again.
seed user_package edit/shell shell -d ssh=on
sql "UPDATE bandwidth_suspensions SET month = '$(inside date -d "$(inside date +%Y-%m-01) -1 month" +%Y-%m)'"
sql "DELETE FROM activity WHERE what = 'Count usage of $yesterday'"
count_yesterday_again
check "the next month's count ends done" count_ends_done
check "and lets alice in: her site answers 200" within 30 alice_site_answers 200

inside systemctl stop walk-listener.service

echo
echo "$held held, $broken broken."
[ "$broken" -eq 0 ]
