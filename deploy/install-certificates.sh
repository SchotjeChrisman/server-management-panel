#!/bin/sh
# Sets the server up for certificates: Apache's mod_ssl for the sites on port 443, ProFTPD's
# mod_tls, and certbot, which asks Let's Encrypt for the panel's certificates in a unit of its own
# as the user panel-acme. Run it once as root on Ubuntu 26.04, after install-mail-server.sh
# (README.md), with the e-mail address Let's Encrypt is to know the server's account by:
#
#     ./install-certificates.sh admin@example.com
#
# Running it agrees to Let's Encrypt's Subscriber Agreement in the name of whoever runs it.
set -eu

deploy_folder="$(dirname "$0")"
contact="${1:-}"

store=/etc/server-panel/certificates
panel_copy=/etc/server-panel/panel-tls
ftp_copy=/etc/proftpd/server-panel/tls
acme_settings_folder=/etc/server-panel/acme
acme_folder=/var/lib/server-panel-acme
acme_log_folder=/var/log/server-panel-acme
challenge_folder="$acme_folder/webroot/.well-known/acme-challenge"
apache_settings=/etc/apache2/conf-available/server-panel.conf
ftp_settings_folder=/etc/proftpd/server-panel

fail() {
    echo "$1" >&2
    exit 1
}

# The address goes into cli.ini as one line, so a character outside the pattern, a line end
# above all, must not get there.
case "$contact" in
'' | *[!A-Za-z0-9._%+@-]*) is_address=no ;;
*) is_address=yes ;;
esac
if [ "$is_address" = no ] || ! printf '%s\n' "$contact" | grep --quiet --extended-regexp --line-regexp \
    '[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+'; then
    fail "Usage: $0 <e-mail address>. Let's Encrypt knows the server's account by that address."
fi
if [ ! -e "$apache_settings" ]; then
    fail "Run install-web-server.sh first: $apache_settings is not there."
fi
if [ ! -e "$ftp_settings_folder" ]; then
    fail "Run install-ftp-server.sh first: $ftp_settings_folder is not there."
fi

# proftpd-mod-crypto holds mod_tls.so.
apt-get install --yes certbot proftpd-mod-crypto

# It brings socache_shmcb, and Ubuntu's ports.conf has "Listen 443" for it already.
a2enmod ssl

install --mode 0644 -D --target-directory /etc/sysusers.d/ "$deploy_folder/server-panel.conf"
systemd-sysusers /etc/sysusers.d/server-panel.conf

# The store: root's alone. panel-root writes every key here and copies the pairs out to the
# services; Apache reads its pairs here as root.
install --directory --owner root --group root --mode 0700 \
    "$store" "$store/sites" "$store/server" "$store/panel"
# The copy of the panel's own pair, which panel-web reads through its group.
install --directory --owner root --group panel --mode 0750 "$panel_copy"
# ProFTPD reads its pair as root; the folder lies under /etc/proftpd because its AppArmor profile
# lets it read there.
install --directory --owner root --group root --mode 0700 "$ftp_copy"

# certbot's own places. It writes its account and work files, the challenge files Apache serves,
# its log, and the certificate into out. request is root's: certbot reads the request there and
# cannot put anything beside it.
install --directory --owner root --group root --mode 0755 "$acme_settings_folder" "$acme_folder"
install --directory --owner panel-acme --group panel-acme --mode 0700 \
    "$acme_folder/config" "$acme_folder/work" "$acme_log_folder"
install --directory --owner panel-acme --group panel-acme --mode 0755 \
    "$acme_folder/webroot" "$acme_folder/webroot/.well-known" "$challenge_folder"
install --directory --owner root --group panel-acme --mode 0750 "$acme_folder/request"
install --directory --owner root --group panel-acme --mode 0770 "$acme_folder/request/out"

cat >"$acme_settings_folder/cli.ini" <<EOF
# Written by the server panel's install step: certbot's settings for server-panel-acme.service.
non-interactive = true
agree-tos = true
email = $contact
no-eff-email = true
config-dir = $acme_folder/config
work-dir = $acme_folder/work
logs-dir = $acme_log_folder
max-log-backups = 30
authenticator = webroot
webroot-path = $acme_folder/webroot
EOF
chmod 0644 "$acme_settings_folder/cli.ini"

install --mode 0644 "$deploy_folder/server-panel-acme.service" /etc/systemd/system/

# Let's Encrypt fetches the challenge under every name of the server, the hostname included, so
# the folder is served under every site's name and in no site's own folder.
cat >/etc/apache2/conf-available/server-panel-acme.conf <<EOF
# Written by the server panel's install step: the challenge files of Let's Encrypt.
Alias /.well-known/acme-challenge/ $challenge_folder/
<Directory $challenge_folder>
    Options None
    AllowOverride None
    ForceType text/plain
    Require all granted
</Directory>
EOF
a2enconf server-panel-acme
systemctl daemon-reload

# The start-up runs of the panel write every site and the files of FTP and mail anew.
systemctl restart apache2.service
systemctl restart panel-root.service panel-web.service
