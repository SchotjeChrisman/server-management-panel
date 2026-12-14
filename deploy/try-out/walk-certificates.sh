#!/bin/bash
# Walks milestone 8 (certificates) through a fresh try-out container, as start.sh leaves it: the
# pages over HTTPS as admin, reseller and user, with pebble standing in for Let's Encrypt, and the
# real Apache, Exim, Dovecot and ProFTPD with the certificates they serve.
# Each check prints "held" or "BROKEN"; the script ends with the count and fails when one broke.
#
# It needs curl and nsenter on this machine, and changes the container as a test does: the
# container's own name server as its resolver, with a zone for the panel's hostname, a program
# that puts the clock of a row forward (sql/main.go), and accounts made through the pages. Run
# start.sh again for a clean container.
set -u

container=server-panel-try
hostname=server-panel.dev.internal
panel=https://$hostname:2222
password_end=-Password-1
ftp_password=Ftp-Password-1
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

# seed <command...>: a step the walk cannot go on without.
seed() {
    "$@" && return
    echo "The walk stopped at: $*" >&2
    cat "$work/status" >&2
    echo >&2
    page_text | grep -oiE '.{0,120}(error|refused|not |did not|cannot).{0,160}' | head -5 >&2
    exit 1
}

# The sites ---------------------------------------------------------------------------------------

# http <url> <curl options...>: prints the status and the address a redirect leads to, asked of the
# server's address whatever the name.
http() {
    local url=$1
    shift
    local host_port=${url#*://}
    host_port=${host_port%%/*}
    local port=80
    [ "${url%%://*}" = https ] && port=443
    on_server curl --silent --insecure --max-time 20 --output /dev/null --write-out '%{http_code} %{redirect_url}' \
        --resolve "${host_port%%:*}:$port:$server_address" "$@" "$url"
}
answers() { [ "$(http "$1" "${@:3}")" = "$2" ]; }
answers_status() { [ "$(http "$1" | cut -d' ' -f1)" = "$2" ]; }

# fingerprint_served <port> <name> [<starttls protocol>]: the SHA-256 of the first certificate a
# TLS server on the server's address sends for the name.
fingerprint_served() {
    local starttls=()
    [ -n "${3:-}" ] && starttls=(-starttls "$3")
    inside sh -c "openssl s_client -connect $server_address:$1 -servername $2 ${starttls[*]} </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256"
}
fingerprint_stored() { inside openssl x509 -in "$1" -noout -fingerprint -sha256; }
key_served() { inside sh -c "openssl s_client -connect $server_address:$1 -servername $2 </dev/null 2>/dev/null | openssl x509 -noout -pubkey"; }
key_stored() { inside openssl x509 -in "$1" -noout -pubkey; }
issuer_served() { inside sh -c "openssl s_client -connect $server_address:$1 -servername $2 </dev/null 2>/dev/null | openssl x509 -noout -issuer"; }
names_served() { inside sh -c "openssl s_client -connect $server_address:$1 -servername $2 </dev/null 2>/dev/null | openssl x509 -noout -ext subjectAltName" | tail -n +2 | tr -d ' '; }
certificates_sent() { inside sh -c "openssl s_client -connect $server_address:$1 -servername $2 -showcerts </dev/null 2>/dev/null" | grep -c 'BEGIN CERTIFICATE'; }
serves_pair() {
    local served stored
    served="$(fingerprint_served "$1" "$2" "${4:-}")"
    stored="$(fingerprint_stored "$3")"
    [ -n "$served" ] && [ "$served" = "$stored" ]
}
store() { echo "/etc/server-panel/certificates/sites/$1/pair.pem"; }
server_pair=/etc/server-panel/certificates/server/pair.pem
panel_pair=/etc/server-panel/certificates/panel/pair.pem
challenge_token=walk-token
put_challenge_file() {
    inside sh -c "echo walk >/var/lib/server-panel-acme/webroot/.well-known/acme-challenge/$challenge_token && chown panel-acme:panel-acme /var/lib/server-panel-acme/webroot/.well-known/acme-challenge/$challenge_token"
}
challenge_answers() { [ "$(http "http://$1/.well-known/acme-challenge/$challenge_token" | cut -d' ' -f1)" = 200 ]; }

# The resolver ------------------------------------------------------------------------------------

# pebble and panel-web ask the container's resolver; the panel's own name server answers for the
# domains it serves, and a zone of the walk for the panel's hostname, added later. panel-web is
# started again on it, as on a server whose resolver was set before the panel came: a program
# that asked the old resolver can go on asking it for a while.
inside sh -c 'echo "nameserver 127.0.0.1" >/etc/resolv.conf'
# start.sh has just started it several times, which systemd counts against the unit.
inside systemctl reset-failed panel-web
inside systemctl restart panel-web
panel_answers() { curl --silent --insecure --resolve "$hostname:2222:127.0.0.1" --output /dev/null "$panel/sign-in"; }
within 60 panel_answers
add_hostname_zone() {
    inside sh -s "$hostname" "$server_address" <<'EOF'
set -eu
cat >/etc/bind/try-hostname.conf <<ZONES
zone "$1" { type primary; file "/etc/bind/try-hostname.zone"; };
ZONES
cat >/etc/bind/try-hostname.zone <<ZONE
\$TTL 60
@ IN SOA ns.$1. root.$1. 1 60 60 60 60
@ IN NS ns.$1.
@ IN A $2
ns IN A $2
ZONE
grep -q try-hostname /etc/bind/named.conf.local || echo 'include "/etc/bind/try-hostname.conf";' >>/etc/bind/named.conf.local
systemctl reload named.service
EOF
}
CGO_ENABLED=0 "$project/tools/go" build -o "$project/deploy/build/try-sql" "$project/deploy/try-out/sql"
podman cp "$project/deploy/build/try-sql" "$container:/usr/local/bin/try-sql"
put_challenge_file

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
    -d domain_pointers=10 -d ips=1 -d ftp_accounts=8 -d mysql_databases=3 -d email_accounts=20 -d forwarders=20 \
    -d autoresponders=20 -d share_server_ip=on -d dns_control=on -d ssl=on
seed redirected_to /admin/reseller-packages?notice=package-added
post admin1 /admin/resellers/create -d username=hostco -d email=hostco@remote.test -d "password=hostco$password_end" -d package=res \
    -d domain=hostco.test -d domain_ip=server
seed status_is 200
seed sign_in hostco "hostco$password_end"
seed post hostco /reseller/user-packages/add -d package_name=secure -d domains=5 -d subdomains=5 -d domain_pointers=5 \
    -d ftp_accounts=3 -d mysql_databases=1 -d email_accounts=3 -d forwarders=2 -d autoresponders=1 -d ssl=on
seed post hostco /reseller/user-packages/add -d package_name=plain -d domains=3 -d subdomains=5 -d domain_pointers=5 \
    -d ftp_accounts=3 -d mysql_databases=1 -d email_accounts=3 -d forwarders=2 -d autoresponders=1
post hostco /reseller/users/create -d username=alice -d email=alice@remote.test -d "password=alice$password_end" -d package=secure \
    -d domain=alice.test -d ip="$server_address"
seed status_is 200
post hostco /reseller/users/create -d username=bobby -d email=bobby@remote.test -d "password=bobby$password_end" -d package=plain \
    -d domain=bobby.test -d ip="$server_address"
seed status_is 200
seed sign_in alice "alice$password_end"
seed sign_in bobby "bobby$password_end"
alice_ssl=/user/domains/alice.test/ssl

# Port 443 before any certificate of a domain -----------------------------------------------------

echo "Port 443 with the server's certificate."
check "a name nobody has gets the server's certificate on 443" serves_pair 443 nobody.test $server_pair
check "and 404" answers_status https://nobody.test/ 404
check "a domain of an account without SSL gets the server's certificate on 443" serves_pair 443 bobby.test $server_pair
check "and 404, not another account's site" answers_status https://bobby.test/ 404
check "a domain of an account with SSL serves the server's certificate until it has its own" serves_pair 443 alice.test $server_pair
get bobby /user/domains/bobby.test/ssl
check "an account without SSL is refused the certificate pages" status_is 403
get alice "/user?domain=alice.test"
check "the user home links SSL certificates for an account with SSL" page_says "href=\"$alice_ssl\""
check "the challenge path answers under a name without a site" challenge_answers nobody.test

# Let's Encrypt through 130, with a site in its way ------------------------------------------------

echo "Let's Encrypt through SSL certificates."
seed post alice /user/domains/alice.test/redirects/add -d path=/ -d destination=https://elsewhere.example/ -d code=302
seed post alice /user/domains/alice.test/protected-directories/protect -d path= -d protect=on -d prompt=Members -d user=anna -d password=a-long-password
inside sh -c 'printf "RedirectMatch 301 ^/ https://elsewhere.example/\n" >/home/alice/domains/alice.test/public_html/.htaccess && chown alice:alice /home/alice/domains/alice.test/public_html/.htaccess'
check "the challenge path answers under a site whose / is redirected and protected" challenge_answers alice.test
check "and under its www. name" challenge_answers www.alice.test
check "every other path is still redirected" answers http://alice.test/page "302 https://elsewhere.example/"
post alice $alice_ssl -d choice=lets_encrypt
check "Save with Let's Encrypt issues the certificate" redirected_to "$alice_ssl?notice=certificate-issued"
check "the domain serves it on 443" serves_pair 443 alice.test "$(store alice.test)"
check "the certificate is pebble's" eval "issuer_served 443 alice.test | grep -q Pebble"
check "for the domain and its www. name" eval '[ "$(names_served 443 alice.test)" = "DNS:alice.test,DNS:www.alice.test" ]'
check "with its CA certificate" eval '[ "$(certificates_sent 443 alice.test)" -ge 2 ]'
get alice $alice_ssl
check "130 says Valid, issued by pebble, and offers Renew now" eval "page_text_says Valid && page_text_says Pebble && page_says 'Renew now'"
check "the waiting key is not on any page" eval "! page_says 'PRIVATE KEY'"

# The redirect to HTTPS ---------------------------------------------------------------------------

echo "The redirect to HTTPS."
seed post alice /user/domains/alice.test/redirects/add -d path=http://* -d destination=https://* -d code=301
check "an address on http goes to the same one on https" answers 'http://alice.test/a/b?x=1&y=2' '301 https://alice.test/a/b?x=1&y=2'
check "the www. name stays the www. name" answers http://www.alice.test/a '301 https://www.alice.test/a'
check "the name the visitor typed is sent without its port" eval "[ \"\$(http http://$server_address/a -H 'Host: WWW.Alice.Test:80')\" = '301 https://www.alice.test/a' ]"
check "a protected site is redirected before the password" answers http://alice.test/ '301 https://alice.test/'
check "the challenge path still answers on http" challenge_answers alice.test
check "https serves the site, not a loop" answers https://alice.test/ "302 https://elsewhere.example/"
post alice $alice_ssl -d choice=server
check "the server's certificate is refused while the redirect is there" eval "status_is 422 && page_text_says 'Remove the redirect from http to https first.'"
seed post alice /user/domains/alice.test/subdomains/create -d subdomain=blog
check "a subdomain added after the certificate stays on http" answers_status http://blog.alice.test/ 401
check "the challenge path answers under it" challenge_answers blog.alice.test
get alice $alice_ssl
check "130 names it as not sent to https" page_text_says "Not covered: blog.alice.test. These names are not sent to https."
post alice $alice_ssl/renew
check "Renew now issues a new certificate" redirected_to "$alice_ssl?notice=certificate-issued"
check "which covers the subdomain" eval "names_served 443 blog.alice.test | grep -q DNS:blog.alice.test"
check "and the subdomain joins the redirect" answers http://blog.alice.test/x '301 https://blog.alice.test/x'
check "the subdomain serves the domain's pair on 443" serves_pair 443 blog.alice.test "$(store alice.test)"

# A failed request --------------------------------------------------------------------------------

echo "A failed request."
fingerprint_before="$(fingerprint_stored "$(store alice.test)")"
inside sh -c 'a2disconf -q server-panel-acme && systemctl reload apache2'
post alice $alice_ssl/renew
check "a request Let's Encrypt cannot check is answered on the page" eval "status_is 422 && page_text_says 'Let'\''s Encrypt did not issue the certificate.'"
check "with certbot's lines" page_text_says "acme-challenge"
check "the domain serves what it served" eval '[ "$(fingerprint_served 443 alice.test)" = "$fingerprint_before" ]'
get alice $alice_ssl
check "130 says Renewal failed" page_text_says "Renewal failed"
inside sh -c 'a2enconf -q server-panel-acme && systemctl reload apache2'

# The brakes --------------------------------------------------------------------------------------

echo "The brakes."
post alice $alice_ssl/renew
seed redirected_to "$alice_ssl?notice=certificate-issued"
post alice $alice_ssl/renew
seed redirected_to "$alice_ssl?notice=certificate-issued"
post alice $alice_ssl/renew
check "the 6th request for one domain in 7 days is refused" eval "status_is 422 && page_text_says 'Let'\''s Encrypt was asked 5 times for alice.test in the last 7 days. Try again on'"

# 081's tick --------------------------------------------------------------------------------------

echo "Let's Encrypt through Add another domain."
get alice /user/domains/add
check "Add another domain offers the tick with the account's address" eval "page_says 'Request a Let&#39;s Encrypt certificate' && page_says 'The domain must already point at $server_address.'"
post alice /user/domains/add -d domain=alice-new.test -d php_version=8.5 -d certificate=on
check "the new domain is online with its certificate" eval "page_text_says 'alice-new.test is online' && page_text_says 'The certificate was issued and the site answers on HTTPS.'"
check "with a link to the site" page_says 'href="https://alice-new.test/"'
check "it serves its certificate on 443" serves_pair 443 alice-new.test "$(store alice-new.test)"
for _ in 1 2 3; do
    post alice /user/domains/alice-new.test/ssl/renew
    seed redirected_to "/user/domains/alice-new.test/ssl?notice=certificate-issued"
done
post alice /user/domains/add -d domain=alice2.test -d php_version=8.5 -d certificate=on
check "the 10th request of an account in an hour is still taken" page_text_says "alice2.test is online"
post alice /user/domains/alice2.test/ssl/renew
check "the 11th is refused" eval "status_is 422 && page_text_says 'Let'\''s Encrypt was asked 10 times for this account in the last hour. Try again at'"
post bobby /user/domains/add -d domain=bobby2.test -d php_version=8.5 -d certificate=on
check "an account without SSL gets no certificate from the tick" eval "! inside test -e /etc/server-panel/certificates/sites/bobby2.test"

# The hourly look ---------------------------------------------------------------------------------

echo "The hourly look."
fingerprint_before="$(fingerprint_stored "$(store alice.test)")"
sql "UPDATE certificates SET valid_until = unixepoch() + 10 * 86400, tried = unixepoch() - 25 * 3600 WHERE domain = 'alice.test'" >/dev/null
inside systemctl reset-failed panel-web
inside systemctl restart panel-web
check "the look renews a certificate with 30 days or less left" within 120 eval '[ "$(fingerprint_stored "$(store alice.test)")" != "$fingerprint_before" ]'
check "and the site serves the new one" within 30 serves_pair 443 alice.test "$(store alice.test)"
seed within 60 sign_in admin1 "admin1$password_end"
get admin1 /admin/activity
check "Activity has the renewal, started by Panel" eval "page_text_says 'Renew certificate for alice.test' && page_text_says Panel"
seed sign_in alice "alice$password_end"
seed sign_in bobby "bobby$password_end"

# Pasted certificates, a request and CA certificates ----------------------------------------------

echo "Pasted certificates, a request and CA certificates."
alice2_ssl=/user/domains/alice2.test/ssl
inside sh -c 'cd /root && openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj /CN=alice2.test \
    -addext subjectAltName=DNS:alice2.test,DNS:www.alice2.test -keyout pasted-key.pem -out pasted-cert.pem 2>/dev/null'
inside sh -c 'cat /root/pasted-key.pem /root/pasted-cert.pem' >"$work/pasted.pem"
post alice $alice2_ssl/paste --data-urlencode "text@$work/pasted.pem"
# The CA certificates of the Let's Encrypt certificate did not sign this one, so they go.
check "a pasted certificate and key are stored" redirected_to "$alice2_ssl?notice=certificate-stored-without-ca"
check "and served" eval '[ "$(fingerprint_served 443 alice2.test)" = "$(inside openssl x509 -in /root/pasted-cert.pem -noout -fingerprint -sha256)" ]'
inside sh -c 'cat /root/pasted-key.pem; openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj /CN=other.test -keyout /dev/null 2>/dev/null' >"$work/mismatched.pem"
post alice $alice2_ssl/paste --data-urlencode "text@$work/mismatched.pem"
check "a key of another certificate is refused" eval "status_is 422 && page_text_says 'The key does not belong to the certificate.'"
check "and the answer holds nothing of what was sent" eval "! page_says 'PRIVATE KEY' && ! page_says 'BEGIN CERTIFICATE'"
post alice $alice2_ssl/create -d kind=request -d country=nl -d state=Noord-Holland -d city=Amsterdam -d company="Example BV" \
    -d division= -d common_name=www.alice2.test -d email=anna@example.net
check "a certificate request is made" redirected_to "$alice2_ssl/request?notice=certificate-request-created"
get alice $alice2_ssl/request
check "132 shows it" page_says "BEGIN CERTIFICATE REQUEST"
sed -E 's/<[^>]+>//g; s/&#43;/+/g; s/&#61;/=/g' "$work/page.html" \
    | sed -n '/-----BEGIN CERTIFICATE REQUEST-----/,/-----END CERTIFICATE REQUEST-----/p' | sed -E 's/^ +//' >"$work/request.pem"
check "the request opens again and keeps the subject" eval "inside openssl req -noout -subject <'$work/request.pem' | grep -q 'O=Example BV'"
inside sh -c 'cd /root && openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 365 -subj "/O=Walk Authority/CN=Walk CA" \
    -addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign -keyout ca-key.pem -out ca-cert.pem 2>/dev/null'
inside sh -c 'cd /root && cat >request.pem && printf "subjectAltName=DNS:www.alice2.test\n" >extensions && \
    openssl x509 -req -in request.pem -CA ca-cert.pem -CAkey ca-key.pem -days 30 -extfile extensions -out signed.pem 2>/dev/null' <"$work/request.pem"
inside cat /root/signed.pem >"$work/signed.pem"
post alice $alice2_ssl/paste --data-urlencode "text@$work/signed.pem"
check "the signed certificate is taken alone for the waiting request" redirected_to "$alice2_ssl?notice=certificate-stored"
check "and served" eval '[ "$(fingerprint_served 443 www.alice2.test)" = "$(inside openssl x509 -in /root/signed.pem -noout -fingerprint -sha256)" ]'
inside cat /root/ca-cert.pem >"$work/ca.pem"
post alice $alice2_ssl/ca -d use=on --data-urlencode "text@$work/ca.pem"
check "the CA certificate is stored" redirected_to "$alice2_ssl?notice=ca-certificates-stored"
check "and sent with the certificate" eval '[ "$(certificates_sent 443 www.alice2.test)" = 2 ]'
check "the chain checks against that CA" eval "inside sh -c 'openssl s_client -connect $server_address:443 -servername www.alice2.test -CAfile /root/ca-cert.pem -verify_return_error </dev/null 2>&1 | grep -q \"Verify return code: 0\"'"

# A self-signed certificate -----------------------------------------------------------------------

post alice /user/domains/alice-new.test/ssl/create -d kind=self-signed -d country=nl -d state=Noord-Holland -d city=Amsterdam \
    -d company="Example BV" -d division=Web -d common_name=www.alice-new.test -d email=anna@example.net
check "a self-signed certificate is made" redirected_to "/user/domains/alice-new.test/ssl?notice=certificate-created"
check "and served with the subject typed" eval "inside sh -c 'openssl s_client -connect $server_address:443 -servername alice-new.test </dev/null 2>/dev/null | openssl x509 -noout -subject' | grep -q 'O=Example BV, OU=Web, CN=www.alice-new.test'"
get alice /user/domains/alice-new.test/ssl
check "130 says Self-signed, issued by this server" eval "page_text_says Self-signed && page_text_says 'This server'"

# The server's certificate, the panel's, mail and FTP ---------------------------------------------

echo "The hostname's certificates."
post admin1 /admin/settings/certificate
check "the button is refused while the hostname does not point here" eval "status_is 422 && page_text_says '$hostname does not point at this server.'"
add_hostname_zone
# The panel keeps what DNS said about a name for a minute, the refusal's answer too.
press_for_certificate() {
    post admin1 /admin/settings/certificate
    redirected_to "/admin/settings?notice=server-certificate-issued"
}
check "with the name pointing here the button gets both certificates" within 90 press_for_certificate
get admin1 /admin/settings
check "Administrator settings says Let's Encrypt" page_text_says "Certificate: Let's Encrypt, ends"
check "the panel on 2222 serves the panel's pair" within 30 serves_pair 2222 $hostname $panel_pair
check "which is pebble's" eval "issuer_served 2222 $hostname | grep -q Pebble"
check "the default site on 443 serves the server's pair" serves_pair 443 nobody.test $server_pair
check "which is pebble's too" eval "issuer_served 443 nobody.test | grep -q Pebble"
check "the panel's key is not the server's" eval '[ "$(key_served 2222 $hostname)" != "$(key_stored $server_pair)" ]'
check "SMTP on 587 serves the server's pair after STARTTLS" serves_pair 587 $hostname $server_pair smtp
check "IMAP on 993 serves it" serves_pair 993 $hostname $server_pair
check "POP3 on 995 serves it" serves_pair 995 $hostname $server_pair
check "FTP serves it after AUTH TLS" serves_pair 21 $hostname $server_pair ftp
post admin1 /admin/settings/certificate
check "a second press is refused while neither pair is due" eval "status_is 422 && page_text_says 'The certificate is from Let'\''s Encrypt and not due for renewal yet.'"

echo "FTP over TLS."
seed post alice /user/ftp/main -d password=$ftp_password
check "an FTP account signs in and lists over TLS" eval "on_server curl --silent --insecure --ssl-reqd --max-time 20 --user alice:$ftp_password ftp://$server_address/ | grep -q domains"
plain_ftp="$(on_server curl --silent --verbose --max-time 20 --user alice:$ftp_password ftp://$server_address/ 2>&1)"
check "a sign-in without TLS is refused" eval "grep -q '550 SSL/TLS required on the control channel' <<<\"\$plain_ftp\""
plain_anonymous="$(on_server curl --silent --verbose --max-time 20 --user anonymous:x ftp://$server_address/ 2>&1)"
check "so is an anonymous one" eval "grep -q '550 SSL/TLS required on the control channel' <<<\"\$plain_anonymous\""

# Suspension and deletion -------------------------------------------------------------------------

echo "Suspension and deletion."
seed post alice /user/domains/suspend -d ticked=alice.test
check "a suspended domain answers 503 on http" answers_status http://alice.test/ 503
check "and on https" answers_status https://alice.test/ 503
check "the challenge path still answers" challenge_answers alice.test
seed post alice /user/domains/suspend -d ticked=alice.test
check "after the unsuspend http goes to https again" answers http://alice.test/ '301 https://alice.test/'
post alice /user/domains/delete -d ticked=alice2.test -d confirmation=alice2.test
check "a deleted domain leaves nothing in the store" within 30 eval "! inside test -e /etc/server-panel/certificates/sites/alice2.test"

# Keys --------------------------------------------------------------------------------------------

echo "Keys."
check "certbot's user cannot list the store" eval "! inside runuser -u panel-acme -- ls /etc/server-panel/certificates >/dev/null 2>&1"
check "nor panel-tls" eval "! inside runuser -u panel-acme -- ls /etc/server-panel/panel-tls >/dev/null 2>&1"
check "panel-web's group reads the panel's copy and not the store" eval \
    "inside runuser -u panel -- test -r /etc/server-panel/panel-tls/pair.pem && ! inside runuser -u panel -- ls /etc/server-panel/certificates >/dev/null 2>&1"
check "the panel's copy is the panel's pair" eval '[ "$(key_stored /etc/server-panel/panel-tls/pair.pem)" = "$(key_stored $panel_pair)" ]'
# The files that may hold a key: the store and the four copies, and, of the try-out and of Ubuntu,
# pebble's key and the snakeoil key of ssl-cert. panel-web keeps its self-signed pair in memory.
allowed='^(/etc/server-panel/certificates/.*|/etc/server-panel/panel-tls/pair.pem|/etc/exim4/server-panel/tls/key.pem|/etc/proftpd/server-panel/tls/pair.pem|/etc/pebble/key.pem|/etc/ssl/private/ssl-cert-snakeoil.key|/root/(pasted-key|ca-key).pem)$'
keys_elsewhere="$(inside sh -c "grep -rlIE -- '^-----BEGIN ([A-Z]+ )?PRIVATE KEY-----' /etc /var /home /root /tmp /srv /opt 2>/dev/null" | grep -vE "$allowed")"
check "no other file holds a key" eval "[ -z \"\$keys_elsewhere\" ] || { echo \"\$keys_elsewhere\"; false; }"
check "the database holds no key" eval "! inside grep -qa 'PRIVATE KEY' /var/lib/server-panel/panel.db"

echo "$held held, $broken broken."
[ "$broken" -eq 0 ]
