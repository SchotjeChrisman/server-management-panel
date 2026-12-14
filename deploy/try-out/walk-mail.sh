#!/bin/bash
# Walks milestone 7 (e-mail) through a fresh try-out container, as start.sh leaves it: the pages
# over HTTPS as admin, reseller and user, and the real Exim and Dovecot over IMAP, POP3 and SMTP.
# Each check prints "held" or "BROKEN"; the script ends with the count and fails when one broke.
#
# It needs curl, perl and nsenter on this machine, and changes the container as a test does: a
# second machine at 192.0.2.9 (a network namespace with a stand-in mail server for remote.test,
# which keeps what it gets in /root/sink.mbox), the container's own name server as its resolver,
# and accounts made through the pages. Run start.sh again for a clean container.
set -u

container=server-panel-try
hostname=server-panel.dev.internal
panel=https://$hostname:2222
second_machine=192.0.2.9
password_end=-Password-1
mail_password=Mail-Password-1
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
# on_server and on_second_machine run a program of this machine in the container's network or
# in that of the second machine: the container has no curl.
on_server() { podman unshare nsenter --net="/proc/$(container_pid)/ns/net" "$@"; }
on_second_machine() { podman unshare nsenter --net="/proc/$(container_pid)/root/run/netns/second" "$@"; }

server_address="$(inside ip -4 -o addr show scope global | awk '{ sub("/.*", "", $4); print $4; exit }')"

# The pages ---------------------------------------------------------------------------------------

# request <who> <method> <path> <curl options...>: one request with the person's cookie jar. The
# page lands in $work/page.html and the status and redirect in $work/status.
request() {
    local who=$1 method=$2 path=$3
    shift 3
    curl --silent --insecure --resolve "$hostname:2222:127.0.0.1" --cookie "$work/$who.jar" --cookie-jar "$work/$who.jar" \
        --header "Origin: $panel" --output "$work/page.html" --write-out '%{http_code} %{redirect_url}' \
        --request "$method" "$@" "$panel$path" >"$work/status"
}
get() { request "$1" GET "$2" "${@:3}"; }
post() { request "$1" POST "$2" "${@:3}"; }
status_is() { [ "$(cut -d' ' -f1 "$work/status")" = "$1" ]; }
redirected_to() { [ "$(cut -d' ' -f2 "$work/status")" = "$panel$1" ]; }
page_says() { grep --quiet --fixed-strings -- "$1" "$work/page.html"; }

sign_in() {
    rm -f "$work/$1.jar"
    post "$1" /sign-in --data-urlencode "username=$1" --data-urlencode "password=$2"
    redirected_to /
}

# seed <command...>: a step the walk cannot go on without.
seed() {
    "$@" && return
    echo "The walk stopped at: $*" >&2
    sed -E 's/<[^>]+>/ /g; s/[[:space:]]+/ /g' "$work/page.html" | grep -iE 'error|warning|refused' | head -5 >&2
    exit 1
}

# Mail clients ------------------------------------------------------------------------------------

imap() {
    local mailbox=$1
    shift
    on_server curl --silent --insecure --max-time 20 --user "$mailbox:$mail_password" "imaps://$server_address/INBOX" "$@"
}
can_sign_in_over_imap() { imap "$1" --request 'EXAMINE INBOX' >/dev/null; }
can_sign_in_over_pop3() { on_server curl --silent --insecure --max-time 20 --user "$1:$mail_password" "pop3s://$server_address/" >/dev/null; }
# sign_ins_after_answer <mailbox> <who> <path> <curl options...>: posts while a loop keeps signing
# the mailbox in over IMAP, and prints how many sign-ins that began after the answer went through.
sign_ins_after_answer() {
    local mailbox=$1 tries="$work/tries"
    shift
    : >"$tries"
    (while :; do
        local began
        began=$(date +%s.%N)
        can_sign_in_over_imap "$mailbox" && echo "$began" >>"$tries"
    done) &
    local loop=$!
    sleep 2
    post "$@"
    local answered
    answered=$(date +%s.%N)
    sleep 2
    kill "$loop"
    wait "$loop" 2>/dev/null
    awk -v answered="$answered" '$1 > answered' "$tries" | wc -l
}
messages_in() { imap "$1" --request 'SEARCH ALL' | tr -d '\r' | awk '/^\* SEARCH/ { print NF - 2 }'; }
inbox_holds() { [ "$(messages_in "$1")" = "$2" ]; }
headers_of_last() { imap "$1" --request 'FETCH * (BODY.PEEK[HEADER])'; }
quota_of() { imap "$1" --request 'GETQUOTAROOT INBOX' | tr -d '\r' | awk '/^\* QUOTA / { print $NF }' | tr -d ')'; }

# message <subject> [<body bytes>]: writes a message to send into $work/message. Without a size
# it is an ordinary note with the headers a mail program writes: SpamAssassin marks a message
# without them as spam, and an autoresponder does not answer spam.
message() {
    printf 'From: <someone@remote.test>\r\nTo: <someone@alice.test>\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s.%s@remote.test>\r\n\r\n' \
        "$1" "$(date -R)" "$RANDOM" "$SECONDS" >"$work/message"
    if [ -n "${2:-}" ]; then
        head -c "$2" /dev/zero | tr '\0' 'a' >>"$work/message"
    else
        printf 'Hello, a short note to see where this message goes.\r\nRegards, Someone' >>"$work/message"
    fi
    printf '\r\n' >>"$work/message"
}

# submit <mailbox> <sender> <recipient...>: sends $work/message on 587 after STARTTLS and
# sign-in, and prints the server's answers to the recipients.
submit() {
    local mailbox=$1 sender=$2
    shift 2
    local recipients=()
    for recipient in "$@"; do recipients+=(--mail-rcpt "$recipient"); done
    on_second_machine curl --silent --verbose --insecure --ssl-reqd --max-time 120 "smtp://$server_address:587" --user "$mailbox:$mail_password" \
        --mail-from "$sender" "${recipients[@]}" --mail-rcpt-allowfails --upload-file "$work/message" 2>&1 | tr -d '\r' | grep -E '^< [245][0-9]{2} '
}

# deliver <sender> <recipient>: sends $work/message from the second machine on port 25, as
# another mail server does, and prints the last answer.
deliver() {
    on_second_machine curl --silent --verbose --max-time 60 "smtp://$server_address:25" --mail-from "$1" --mail-rcpt "$2" \
        --upload-file "$work/message" 2>&1 | tr -d '\r' | grep -E '^< [245][0-9]{2} ' | tail -1
}
delivered_to() { deliver "$1" "$2" | grep --quiet '^< 250'; }
refused_with() { deliver "$1" "$2" | grep --quiet -- "$3"; }
# deliver_on_server <host> <sender> <recipient> <curl options...>: as deliver, from a process of
# the server itself to port 25 of the host, and prints every answer.
deliver_on_server() {
    local host=$1 sender=$2 recipient=$3
    shift 3
    on_server curl --silent --verbose --max-time 60 "smtp://$host:25" --mail-from "$sender" --mail-rcpt "$recipient" \
        --upload-file "$work/message" "$@" 2>&1 | tr -d '\r' | grep -E '^< [245][0-9]{2} '
}

# The stand-in mail server of remote.test keeps every message after a line "=== from=<..> to=<..>".
sink() { inside cat /root/sink.mbox 2>/dev/null | perl -MMIME::QuotedPrint -0777 -ne 'print decode_qp($_)'; }
sink_got() { sink | grep --quiet --fixed-strings -- "$1"; }
sink_got_line() { sink | grep --quiet -E -- "$1"; }

# The second machine ------------------------------------------------------------------------------

inside sh -s "$second_machine" <<'EOF'
set -eu
if [ ! -e /run/netns/second ]; then
    ip netns add second
    ip link add v-host type veth peer name v-second
    ip link set v-second netns second
    ip addr add 192.0.2.1/24 dev v-host
    ip link set v-host up
    nsenter --net=/run/netns/second sh -c "ip addr add $1/24 dev v-second; ip link set v-second up; ip link set lo up; ip route add default via 192.0.2.1"
fi
cat >/etc/bind/try-zones.conf <<ZONES
zone "remote.test" { type primary; file "/etc/bind/try-remote.zone"; };
ZONES
cat >/etc/bind/try-remote.zone <<ZONE
\$TTL 60
@ IN SOA ns.remote.test. root.remote.test. 1 60 60 60 60
@ IN NS ns.remote.test.
@ IN MX 10 mx.remote.test.
ns IN A $1
mx IN A $1
ZONE
grep -q try-zones /etc/bind/named.conf.local || echo 'include "/etc/bind/try-zones.conf";' >>/etc/bind/named.conf.local
systemctl reload named.service
echo "nameserver 127.0.0.1" >/etc/resolv.conf
cat >/root/sink.pl <<'SINK'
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
            open my $kept, '>>', '/root/sink.mbox' or die; print $kept "=== from=<$from> to=<@to>\n$data\n"; close $kept;
            print $client "250 kept\r\n";
        }
        elsif ($line =~ /^QUIT/i) { print $client "221 bye\r\n"; last }
        else { print $client "250 mx.remote.test\r\n" }
    }
    close $client;
}
SINK
: >/root/sink.mbox
systemctl is-active --quiet try-sink.service || systemd-run --unit try-sink --quiet nsenter --net=/run/netns/second perl /root/sink.pl "$1"
EOF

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
seed post admin1 /admin/reseller-packages/add -d package_name=res -d name_servers=none -d domains=10 -d subdomains=10 \
    -d domain_pointers=10 -d ips=1 -d ftp_accounts=8 -d mysql_databases=3 -d email_accounts=20 -d forwarders=20 \
    -d autoresponders=20 -d share_server_ip=on -d dns_control=on
seed redirected_to /admin/reseller-packages?notice=package-added
post admin1 /admin/resellers/create -d username=hostco -d email=hostco@remote.test -d "password=hostco$password_end" -d package=res \
    -d domain=hostco.test -d domain_ip=server -d send_email=on
seed status_is 200
check "the created page names the welcome mail of the reseller" page_says "Welcome message handed to the mail server for hostco@remote.test"
post admin1 /admin/admins/create -d username=admin2 -d email=admin2@remote.test -d "password=admin2$password_end" -d send_email=on
seed redirected_to "/admin/admins?notice=account-created"
seed sign_in hostco "hostco$password_end"
seed post hostco /reseller/user-packages/add -d package_name=basic -d domains=3 -d subdomains=5 -d domain_pointers=5 \
    -d ftp_accounts=3 -d mysql_databases=1 -d email_accounts=3 -d forwarders=2 -d autoresponders=1
post hostco /reseller/users/create -d username=alice -d email=alice@remote.test -d "password=alice$password_end" -d package=basic \
    -d domain=alice.test -d ip="$server_address" -d send_email=on
seed status_is 200
post hostco /reseller/users/create -d username=bobby -d email=bobby@remote.test -d "password=bobby$password_end" -d package=basic \
    -d domain=bobby.test -d ip="$server_address"
seed status_is 200
seed sign_in alice "alice$password_end"
seed sign_in bobby "bobby$password_end"

# The panel's own mail ----------------------------------------------------------------------------

echo "The panel's own mail (Exim's queue runner goes once a minute)."
check "the welcome mail of the reseller reaches its address" within 90 sink_got_line '^=== from=<noreply@server-panel.dev.internal> to=<hostco@remote.test>'
check "the welcome mail of the admin reaches its address" within 30 sink_got 'to=<admin2@remote.test>'
check "the welcome mail of the user reaches its address" within 30 sink_got 'to=<alice@remote.test>'
check "the welcome mail is the filled text, without the password" eval "sink | grep -q 'Username: alice' && ! sink | grep -q 'alice$password_end'"
check "a user created without the tick gets no mail" eval "! sink_got 'to=<bobby@remote.test>'"

post admin1 /admin/notifications -d email_on=on -d critical_alerts=on -d new_device_sign_ins=on
post admin1 /admin/notifications/test
check "the test notification says the mail server took it" page_says "E-mail handed to the mail server."
check "the test notification reaches the admin" within 90 eval "sink | grep -A8 'to=<admin1@remote.test>' | grep -q 'Subject: Test from the panel'"
sign_in admin2 "admin2$password_end"
check "a sign-in of another admin from a new device is mailed" within 90 eval "sink | grep -A8 'to=<admin1@remote.test>' | grep -q 'Subject: Sign-in from a new device'"

get stranger /sign-in
check "the sign-in page links to Forgot your password?" page_says 'href="/forgot-password"'
post stranger /forgot-password -d username=alice
check "the answer to a lost password is the one sentence" page_says "If this account exists and has an e-mail address, a message with a link is on its way."
post stranger /forgot-password -d username=nobody
check "the answer is the same for a name nobody has" page_says "If this account exists and has an e-mail address, a message with a link is on its way."
check "the link reaches the account's address" within 90 eval "sink | grep -A8 'to=<alice@remote.test>' | grep -q 'Subject: Choose a new password'"
reset_path="$(sink | grep -oE "$panel/reset-password/[A-Za-z0-9_-]+" | tail -1 | sed "s#$panel##")"
get stranger "$reset_path"
check "the link opens Choose a new password" eval "status_is 200 && page_says 'Choose a new password'"
post stranger "$reset_path" -d password=alice-New-Password-2 -d repeat_password=alice-New-Password-2
check "the new password is saved" redirected_to "/sign-in?notice=password-reset"
get alice /user
check "the reset ended the account's session" redirected_to /sign-in
check "the account signs in with the new password" sign_in alice alice-New-Password-2
get stranger "$reset_path"
check "the link works once" status_is 404

post hostco /reseller/messages/copy-address -d copy_enabled=on -d copy_address=hostco-copy@remote.test
post alice /user/messages/copy-address -d copy_enabled=on -d copy_address=alice-copy@remote.test
post alice /user/messages/create -d priority=medium -d subject=Help -d message="Nothing arrives."
check "a ticket is copied to the reseller's copy address" within 90 eval "sink | grep -A8 'to=<hostco-copy@remote.test>' | grep -q 'Subject: \[$hostname\] Help'"
post hostco /reseller/users/message/send -d ticked=alice -d priority=medium -d subject=Maintenance -d message="The server restarts at 02:00."
check "a message is copied to the user's copy address" within 90 eval "sink | grep -A8 'to=<alice-copy@remote.test>' | grep -q 'Subject: \[$hostname\] Maintenance'"

# Mail accounts, quotas and limits ----------------------------------------------------------------

accounts=/user/domains/alice.test/mail/accounts
post alice $accounts/create -d name=info -d password=$mail_password -d size=1
check "a mail account is created" eval "status_is 200 && page_says info@alice.test"
post alice $accounts/create -d name=sales -d password=$mail_password -d size=0
post alice $accounts/create -d name=extra -d password=$mail_password -d size=0
check "the limit counts the account's own mailbox: the third is refused" page_says "This account has as many e-mail accounts as its limit allows."
post alice /user/mail/main -d password=$mail_password
post bobby /user/domains/bobby.test/mail/accounts/create -d name=info -d password=$mail_password -d size=0
check "the size is the quota Dovecot reads" within 30 eval '[ "$(quota_of info@alice.test)" = 1024 ]'
post alice $accounts/info -d password= -d size=2
check "a new size takes effect with no delivery in between" within 30 eval '[ "$(quota_of info@alice.test)" = 2048 ]'

# Sign-ins and delivery ---------------------------------------------------------------------------

check "a mailbox signs in over IMAP on 993" can_sign_in_over_imap info@alice.test
check "a mailbox signs in over POP3 on 995" can_sign_in_over_pop3 info@alice.test
check "the account's own mailbox signs in without a domain" can_sign_in_over_imap alice
check "a wrong password is refused" eval "! on_server curl -s -k --max-time 20 --user info@alice.test:wrong imaps://$server_address/INBOX -X 'EXAMINE INBOX' >/dev/null"
message "between accounts"
check "a signed-in mailbox sends on 587 to another account" eval "submit info@alice.test info@alice.test info@bobby.test | grep -q '^< 250'"
check "the message is in the other account's mailbox" within 30 inbox_holds info@bobby.test 1
check "a signed-in mailbox may not send as another account's domain" eval "submit info@alice.test info@bobby.test info@bobby.test | grep -q 'Send from an address of your own domains.'"
message "from outside"
check "mail from another server is delivered" delivered_to someone@remote.test info@alice.test
check "the message is in the mailbox" within 30 inbox_holds info@alice.test 1
check "mail for another server is not relayed" refused_with someone@remote.test other@remote.test "relay not permitted"
check "nor from 127.0.0.1 without a sign-in" eval "deliver_on_server 127.0.0.1 info@alice.test other@remote.test | grep -q 'relay not permitted'"
check "nor from the server's own address without a sign-in" eval "deliver_on_server $server_address info@alice.test other@remote.test | grep -q 'relay not permitted'"

# Forwarders, autoresponders, vacation messages and the catch-all ---------------------------------

mail=/user/domains/alice.test/mail
post alice $mail/forwarders/create -d name=fwd -d destination=r-fwd@remote.test
post alice $mail/forwarders/create -d name=gone -d destination=:blackhole:
post alice $mail/forwarders/create -d name=third -d destination=r-fwd@remote.test
check "the forwarder limit refuses the third" page_says "This account has as many forwarders as its limit allows."
message "to the forwarder"
check "a forwarder takes mail" delivered_to someone@remote.test fwd@alice.test
check "the forwarder hands it on" within 30 sink_got 'to=<r-fwd@remote.test>'

post alice $mail/autoresponders/create -d name=auto -d text="We are closed today."
message "to the autoresponder"
check "an autoresponder without a mailbox is refused while the catch-all fails" refused_with r-auto1@remote.test auto@alice.test "^< 550"
post alice $mail/catch-all -d catch_all=address -d address=r-catch@remote.test
check "with a catch-all address the autoresponder takes it" delivered_to r-auto2@remote.test auto@alice.test
check "the sender gets the reply" within 30 eval "sink | grep -A20 'to=<r-auto2@remote.test>' | grep -q 'We are closed today.'"
check "the catch-all address gets the message" within 30 sink_got 'to=<r-catch@remote.test>'
message "to nobody"
check "the catch-all address takes mail for an unknown name" delivered_to someone@remote.test nosuch@alice.test
post alice $mail/catch-all -d catch_all=ignore
before="$(sink | grep -c '^===')"
check "an ignoring catch-all takes the message" delivered_to someone@remote.test nosuch2@alice.test
check "and throws it away" eval "sleep 5; [ \"\$(sink | grep -c '^===')\" = $before ]"
post alice $mail/catch-all -d catch_all=fail
check "a failing catch-all refuses an unknown name" refused_with someone@remote.test nosuch3@alice.test "^< 550"

post alice $mail/vacations/create -d mailbox=info -d text="I am away this week." -d start_part=Morning \
    -d start_date="$(inside date -d yesterday +%F)" -d end_part=Evening -d end_date="$(inside date -d tomorrow +%F)"
message "while away"
check "a mailbox on vacation still takes mail" delivered_to r-vacation@remote.test info@alice.test
check "the sender gets the vacation message" within 30 eval "sink | grep -A20 'to=<r-vacation@remote.test>' | grep -q 'I am away this week.'"
check "the message is in the mailbox" within 30 inbox_holds info@alice.test 2

# Spam filters and SpamAssassin -------------------------------------------------------------------

spam=$mail/spam
post alice $spam/blocks/create -d kind=address -d value=r-blocked@remote.test
post alice $spam/blocks/create -d kind=domain -d value=blocked.test
post alice $spam/blocks/create -d kind=word -d value=casino
post bobby /user/domains/bobby.test/mail/spam/blocks/create -d kind=size -d value=100
message "blocked"
check "a blocked address is refused" refused_with r-blocked@remote.test info@alice.test "does not take mail from this sender"
check "a blocked domain is refused" refused_with someone@blocked.test info@alice.test "does not take mail from this sender"
message "Big casino offer"
check "a message with a blocked word is taken" delivered_to someone@remote.test info@alice.test
check "and not put in the mailbox" eval "sleep 5; inbox_holds info@alice.test 2"
post alice $spam/blocks/create -d kind=word -d value=ab
message "Notes about the plan"
check "a word block catches no longer word that holds it" delivered_to someone@remote.test info@alice.test
check "so the message is in the mailbox" within 30 inbox_holds info@alice.test 3
message "Cheap ab offer"
check "a message with the blocked word itself is taken" delivered_to someone@remote.test info@alice.test
check "and not put in the mailbox either" eval "sleep 5; inbox_holds info@alice.test 3"
message "too large" 150000
check "a message over the size block is refused after DATA" refused_with someone@remote.test info@bobby.test "larger than this domain takes"
check "and nothing is queued" eval "[ -z \"\$(inside exim4 -bp)\" ]"
post alice $spam/adult -d adult=on
check "the adult filter is saved" eval "redirected_to '$spam?notice=adult-filter-saved' || status_is 303"
message "GTUBE"
printf 'XJS*C4JDBQADN1.NSBN3*2IDNEN*GTUBE-STANDARD-ANTI-UBE-TEST-EMAIL*C.34X\r\n' >>"$work/message"
check "a spam message is delivered" delivered_to someone@remote.test info@alice.test
check "and marked by SpamAssassin" within 30 eval "headers_of_last info@alice.test | grep -q 'X-Spam-Flag: YES'"

# PHP mail from a site's pool ---------------------------------------------------------------------

inside sh -c 'cat >/home/alice/domains/alice.test/public_html/mail.php && chown alice:alice /home/alice/domains/alice.test/public_html/mail.php' <<'PHP'
<?php var_dump(mail("r-php@remote.test", "From PHP", "Hello.", "", "-f evil@bobby.test"));
PHP
php_answer="$(on_server curl --silent --max-time 30 --resolve "alice.test:80:$server_address" http://alice.test/mail.php)"
check "mail() in a site's PHP returns true" eval "[ '$php_answer' = 'bool(true)' ]"
check "the message leaves with the account's sender, whatever -f says" within 90 sink_got "=== from=<alice@$hostname> to=<r-php@remote.test>"

# The sending limits ------------------------------------------------------------------------------

message "many"
recipients=()
for _ in $(seq 201); do recipients+=(r-many@remote.test); done
answers="$(submit sales@alice.test sales@alice.test "${recipients[@]}")"
check "a signed-in mailbox has 200 recipients an hour" eval "[ \"\$(grep -c '^< 250 Accepted' <<<\"\$answers\")\" = 200 ]"
check "the 201st is refused" eval "grep -q 'Too many messages. Try again later.' <<<\"\$answers\""
dialog="$work/dialog"
{
    echo "EHLO alice.test"
    echo "MAIL FROM:<alice@alice.test>"
    for _ in $(seq 250); do echo "RCPT TO:<r-script@remote.test>"; done
    printf 'DATA\nSubject: many\n\nHello.\n.\nQUIT\n'
} >"$dialog"
script_answers="$(inside runuser -u alice -- /usr/sbin/sendmail -bs <"$dialog")"
taken=$(grep -c '^250 Accepted' <<<"$script_answers")
check "an account's scripts have 200 recipients an hour, mail() counted" eval "[ $taken = 199 ]"
check "the rest is refused" eval "[ \"\$(grep -c '^550 Too many messages' <<<\"\$script_answers\")\" = 51 ]"
check "a mailbox signed in on port 25 of 127.0.0.1 counts against the same 200" eval \
    "deliver_on_server 127.0.0.1 sales@alice.test r-many@remote.test --user sales@alice.test:$mail_password | grep -q 'Too many messages. Try again later.'"
# -oep prints Exim's refusal; by default it is mailed back to the sender.
null_sender="$(printf 'Subject: null\n\nHello.\n' | inside runuser -u alice -- /usr/sbin/sendmail -oi -oep -f '<>' r-null@remote.test 2>&1)"
check "a script cannot send with an empty sender" eval "grep -q 'A script cannot send with an empty sender.' <<<\"\$null_sender\""

# Suspension --------------------------------------------------------------------------------------

sign_ins="$(sign_ins_after_answer info@alice.test hostco /reseller/users/suspend -d ticked=alice)"
check "a suspended domain lets nobody sign in from the moment of the answer" eval "[ $sign_ins = 0 ]"
check "nor over POP3" eval "! can_sign_in_over_pop3 info@alice.test"
message "while suspended"
check "a suspended domain takes no mail" refused_with someone@remote.test info@alice.test "^< 4"
kept_out="$(printf 'Subject: kept out\n\nHello.\n' | inside runuser -u alice -- /usr/sbin/sendmail -oi -oep r-kept@remote.test 2>&1)"
check "a suspended account's scripts send nothing" eval "grep -q 'This account is suspended.' <<<\"\$kept_out\""
check "another account's scripts still send" eval "printf 'Subject: still\n\nHello.\n' | inside runuser -u bobby -- /usr/sbin/sendmail -oi r-still@remote.test"
post hostco /reseller/users/suspend -d ticked=alice
check "after the unsuspend the mailbox signs in" within 30 can_sign_in_over_imap info@alice.test

# The start-up run --------------------------------------------------------------------------------

# The passwd lines hold hashes the panel does not keep, so the run cannot write those back; the
# files Exim reads it writes whole from what the panel stores.
inside sh -c ': >/etc/exim4/server-panel/names; : >/etc/exim4/server-panel/local'
message "after the restart"
check "without its lines the domain takes no mail" refused_with someone@remote.test info@alice.test "relay not permitted"
inside systemctl restart panel-web
check "the start-up run after a restart writes them back" within 60 delivered_to someone@remote.test info@alice.test

# Deletion ----------------------------------------------------------------------------------------

sign_in alice alice-New-Password-2
sign_ins="$(sign_ins_after_answer sales@alice.test alice $accounts/delete -d ticked=sales -d confirmation=sales@alice.test)"
check "a deleted mail account cannot sign in from the moment of the answer" eval "[ $sign_ins = 0 ]"
check "nor over POP3" eval "! can_sign_in_over_pop3 sales@alice.test"
check "its folder is gone" within 30 eval "! inside test -e /home/alice/domains/alice.test/mail/sales"
post alice $accounts/create -d name=cut -d password=$mail_password -d size=0
message "before the cut"
seed delivered_to someone@remote.test cut@alice.test
seed within 30 inbox_holds cut@alice.test 1
(sleep 0.1; inside systemctl restart panel-root) &
post alice $accounts/delete -d ticked=cut -d confirmation=cut@alice.test
wait
cut_folder=/home/alice/domains/alice.test/mail/cut
check "a delete cut off by a restart of panel-root leaves no folder without its row" \
    eval "! inside test -e $cut_folder || { get alice $accounts; page_says cut@alice.test; }"
get alice $accounts
if page_says cut@alice.test; then
    post alice $accounts/delete -d ticked=cut -d confirmation=cut@alice.test
fi
check "the delete done again removes the folder" within 30 eval "! inside test -e $cut_folder"
post alice $accounts/create -d name=cut -d password=$mail_password -d size=0
check "a new mailbox of that name starts empty" within 30 inbox_holds cut@alice.test 0
post hostco /reseller/users/delete -d ticked=bobby -d confirmation=bobby
check "a deleted account's domain is gone from the mail server" within 60 eval "! inside grep -rq bobby.test /etc/exim4/server-panel/names /etc/exim4/server-panel/local /etc/dovecot/server-panel/passwd"
check "and its domain folder" eval "! inside test -e /etc/exim4/server-panel/domains/bobby.test"
check "its mailbox cannot sign in" eval "! can_sign_in_over_imap info@bobby.test"

echo "$held held, $broken broken."
[ "$broken" -eq 0 ]
