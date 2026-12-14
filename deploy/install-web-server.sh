#!/bin/sh
# Installs what the sites of the accounts run on: Apache, PHP-FPM 8.5, suexec and logrotate.
# Run it once as root on Ubuntu 26.04, after the panel's own install (README.md): it needs the
# group panel.
set -eu

apt-get install --yes apache2 php8.5-fpm apache2-suexec-custom logrotate

a2enmod proxy_fcgi include suexec cgid
a2dissite 000-default

# As shipped it maps /cgi-bin/ of every site to /usr/lib/cgi-bin.
a2disconf serve-cgi-bin

# As shipped every site answers /server-status to requests the server sends to itself, so the
# PHP of one account could read the names, request lines and visitor addresses of all others.
a2dismod status

# Ubuntu's apache2.conf lets Apache follow links everywhere, and a site's own block begins at its
# public_html. Without this block an account that made its domains/<domain> or public_html a link
# to another account's site would serve that account's files.
cat >/etc/apache2/conf-available/server-panel.conf <<'END'
<Directory "/home">
    Options None
    AllowOverride None
</Directory>
END
a2enconf server-panel

# Apache opens a .htaccess following a link, whatever Options say, and it reads every home through
# the group www-data. A .htaccess that is a link to another account's file would show by 500 or 200
# whether that file exists, and its first word in the site's error log. Apache's own view of /home
# follows no link at all: it is a mount of its own there because of ProtectHome.
install --directory --mode 0755 /etc/systemd/system/apache2.service.d
cat >/etc/systemd/system/apache2.service.d/server-panel.conf <<'END'
[Service]
ProtectHome=read-only
ExecStart=
ExecStart=/bin/sh -c '/usr/bin/mount -o remount,bind,ro,nosymfollow /home && exec /usr/sbin/apachectl start'
END

# suexec runs a script only under the folder of the first line; as shipped that is /var/www.
printf '%s\n' /home public_html/cgi-bin >/etc/apache2/suexec/www-data

# Apache writes the logs of the sites here and panel-web reads them through its group; no
# account gets in, so none can put a link there.
install --directory --owner root --group panel --mode 0750 /var/log/server-panel /var/log/server-panel/sites

# panel-root keeps its record of whose domain is whose in sites, and the password files of
# protected folders in htpasswd, which Apache reads through its group.
install --directory --mode 0755 /etc/server-panel /etc/server-panel/sites
install --directory --group www-data --mode 0750 /etc/server-panel/htpasswd

# While an image is built no systemd runs; there Apache starts with all of the above at boot.
if [ -d /run/systemd/system ]; then
    systemctl daemon-reload
    systemctl restart apache2
fi
