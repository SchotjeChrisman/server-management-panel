#!/bin/sh
# Sets the server up for monitoring: smartctl as a reader of the disks, the two units that run it
# and a delivery of one queued message, Apache's worker count on a listener of its own, the sites'
# log format with the time an answer took, and MariaDB's limit of a slow query. Run it once as root
# on Ubuntu 26.04, after install-server-care.sh (README.md), from this folder: it installs the files
# beside it.
set -eu

deploy_folder="$(dirname "$0")"
status_path_file=/etc/server-panel/web-status-path
status_conf=/etc/apache2/conf-available/server-panel-status.conf
log_format_conf=/etc/apache2/conf-available/server-panel-log-format.conf
database_conf=/etc/mysql/mariadb.conf.d/91-server-panel-monitoring.cnf

apt-get install --yes --no-install-recommends smartmontools
# The package enables smartd, its daemon. The panel runs smartctl once an hour as a reader, and no
# monitoring program of its own is to run beside it.
systemctl disable --now smartmontools.service

# server-panel-smart@.service writes what smartctl says about one disk here, for panel-root alone.
install --directory --owner root --group root --mode 0700 /var/lib/server-panel-smart
install --mode 0644 "$deploy_folder/server-panel-smart@.service" "$deploy_folder/server-panel-mail-send@.service" \
    /etc/systemd/system/
systemctl daemon-reload

# Apache's status page holds the number of busy workers. Ubuntu's own status.conf, which
# install-web-server.sh keeps off, opens it to every request the server sends itself. Here it
# answers on a listener of its own at 127.0.0.1, under a path that only root and panel-web read,
# and without ExtendedStatus it holds no request line, site name or visitor's address. Port 81 is
# below 1024, so no account's program can take it first and keep Apache from starting.
if [ ! -e "$status_path_file" ]; then
    printf '/%s\n' "$(od --address-radix=n --format=x1 --read-bytes=16 /dev/urandom | tr -d ' \n')" \
        >"$status_path_file"
fi
chown root:panel "$status_path_file"
chmod 0640 "$status_path_file"
status_path="$(cat "$status_path_file")"
cat >"$status_conf" <<END
LoadModule status_module /usr/lib/apache2/modules/mod_status.so
ExtendedStatus Off
Listen 127.0.0.1:81
<VirtualHost 127.0.0.1:81>
    ServerName status.invalid
    CustomLog /dev/null common
    <Location "/">
        Require all denied
    </Location>
    <Location "$status_path">
        SetHandler server-status
        Require local
    </Location>
</VirtualHost>
END
chmod 0600 "$status_conf"
a2enconf server-panel-status

# The sites' format: Apache's combined, and the microseconds the answer took as the last field.
# Here and not in a file panel-root writes, so that the format is there before any site names it:
# Apache would write an unknown name into every line as the word itself, without an error.
cat >"$log_format_conf" <<'END'
LogFormat "%h %l %u %t \"%r\" %>s %O \"%{Referer}i\" \"%{User-Agent}i\" %D" panel
END
chmod 0644 "$log_format_conf"
a2enconf server-panel-log-format

# MariaDB counts a slow query in Slow_queries, with its slow log off; as shipped a query is slow
# after 10 seconds. Beside install-database-server.sh's 90-server-panel.cnf, which it checks as
# it wrote it.
cat >"$database_conf" <<'END'
[mariadbd]
long_query_time = 2
END
chmod 0644 "$database_conf"
if systemctl is-enabled --quiet mariadb.service 2>/dev/null; then
    systemctl restart mariadb.service
fi

apache2ctl configtest
systemctl reload-or-restart apache2.service
# The start-up runs write the sites and the mail file anew.
systemctl restart panel-root.service panel-web.service
