#!/bin/sh
# Checks that the machine it runs on is what the install steps of README.md leave behind, as
# Apache and systemd themselves see it. Run as root; start.sh runs it in the try-out container.
set -eu

failures=0

# The words after the description are a command that must succeed.
check() {
    description="$1"
    shift
    if ! "$@" >/dev/null 2>&1; then
        echo "Not as installed: $description" >&2
        failures=$((failures + 1))
    fi
}

not() {
    ! "$@"
}

# owner:group, mode, path
is_folder_of() {
    [ -d "$3" ] && [ "$(stat --format '%U:%G %a' "$3")" = "$1 $2" ]
}

# unit, property, one word of its value
unit_has() {
    systemctl show "$1" --property "$2" --value | tr ' ' '\n' | grep --quiet --line-regexp --fixed-strings -- "$3"
}

# The mount of /home in Apache's own namespace, as its main process sees it.
apache_home_follows_no_link() {
    awk '$5 == "/home" && $6 ~ /(^|,)nosymfollow(,|$)/ { found = 1 } END { exit !found }' \
        "/proc/$(systemctl show apache2.service --property MainPID --value)/mountinfo"
}

check "Apache runs" systemctl is-active --quiet apache2.service
check "PHP-FPM 8.5 runs" systemctl is-active --quiet php8.5-fpm.service
check "logrotate is installed" test -x /usr/sbin/logrotate

for module in proxy_fcgi include suexec cgid; do
    check "Apache's module $module is on" a2query -m "$module"
done
check "Apache's module status is off" not a2query -m status
check "Ubuntu's default site is off" not a2query -s 000-default
check "Ubuntu's /cgi-bin/ for every site is off" not a2query -c serve-cgi-bin
check "Apache follows no link under /home (server-panel.conf is on)" a2query -c server-panel
check "Apache opens no link under /home, a .htaccess included (nosymfollow)" apache_home_follows_no_link

suexec_settings="$(printf '%s\n' /home public_html/cgi-bin)"
check "suexec runs scripts under /home" test "$(cat /etc/apache2/suexec/www-data)" = "$suexec_settings"

check "/var/log/server-panel is for root and panel" is_folder_of root:panel 750 /var/log/server-panel
check "/var/log/server-panel/sites is for root and panel" is_folder_of root:panel 750 /var/log/server-panel/sites
check "/etc/server-panel/sites is root's" is_folder_of root:root 755 /etc/server-panel/sites
check "/etc/server-panel/htpasswd is for root and www-data" is_folder_of root:www-data 750 /etc/server-panel/htpasswd

check "The name server runs" systemctl is-active --quiet named.service
check "The name server's configuration passes its test with every zone" named-checkconf -z /etc/bind/named.conf
# The configuration as the name server reads it, on one line with single spaces.
options_as_read="$(named-checkconf -p /etc/bind/named.conf | tr --squeeze-repeats ' \t\n' ' ')"
for option in 'recursion no;' 'allow-transfer { "none"; };' 'notify no;' 'minimal-responses yes;' \
    'rate-limit { responses-per-second 10; };'; do
    check "The name server's options hold $option" grep --quiet --fixed-strings -- "$option" <<EOF
$options_as_read
EOF
done
check "The name server reads the panel's list of zones" grep --quiet --line-regexp --fixed-strings -- \
    'include "/etc/bind/server-panel/zones.conf";' /etc/bind/named.conf.local
check "/etc/bind/server-panel is root's" is_folder_of root:root 755 /etc/bind/server-panel
check "/etc/bind/server-panel/zones is root's" is_folder_of root:root 755 /etc/bind/server-panel/zones
check "panel-root may write the zones (ReadWritePaths /etc)" unit_has panel-root.service ReadWritePaths /etc

check "panel-root may become an account (CAP_SETUID)" unit_has panel-root.service CapabilityBoundingSet cap_setuid
check "panel-root may become an account (CAP_SETGID)" unit_has panel-root.service CapabilityBoundingSet cap_setgid
check "panel-root may become an account (@setuid)" unit_has panel-root.service SystemCallFilter setuid
check "panel-root may open the sockets of apache2ctl configtest" unit_has panel-root.service RestrictAddressFamilies AF_INET
check "panel-root may write under /var/log" unit_has panel-root.service ReadWritePaths /var/log
check "panel-root has no network" unit_has panel-root.service PrivateNetwork yes
check "panel-root runs programs from /usr only" unit_has panel-root.service ExecPaths /usr
check "panel-root runs nothing outside /usr" unit_has panel-root.service NoExecPaths /
check "panel-root gets no memory that is writable and executable" unit_has panel-root.service MemoryDenyWriteExecute yes
check "panel-web may ask for the server's addresses" unit_has panel-web.service RestrictAddressFamilies AF_NETLINK

check "The FTP server runs" systemctl is-active --quiet proftpd.service
check "The FTP server starts at boot" systemctl is-enabled --quiet proftpd.service
check "The FTP server runs on the panel's file" unit_has proftpd.service ExecStart /etc/proftpd/server-panel/proftpd.conf
check "/etc/proftpd/server-panel is root's" is_folder_of root:root 755 /etc/proftpd/server-panel
check "The FTP account file is root's alone" test "$(stat --format '%U %a' /etc/proftpd/server-panel/ftpd.passwd)" = "root 600"
check "The panel wrote the FTP server's configuration" grep --quiet --line-regexp --fixed-strings -- \
    '# Written by the server panel. A change made by hand is overwritten.' /etc/proftpd/server-panel/proftpd.conf

database_settings="$(printf '%s\n' '[mariadbd]' 'symbolic-links = 0')"

# What the database server answers to one statement, asked as panel-root asks it.
database_server_answers() {
    echo "$1" | /usr/bin/mariadb --no-defaults --protocol=socket --socket=/run/mysqld/mysqld.sock \
        --user=root --batch --skip-column-names --binary-mode --connect-timeout=10
}

check "The database server runs" systemctl is-active --quiet mariadb.service
check "The database server starts at boot" systemctl is-enabled --quiet mariadb.service
check "The panel's database server file turns symbolic links off" \
    test "$(cat /etc/mysql/mariadb.conf.d/90-server-panel.cnf)" = "$database_settings"
check "The panel's database server file is root's, readable for all" \
    test "$(stat --format '%U:%G %a' /etc/mysql/mariadb.conf.d/90-server-panel.cnf)" = "root:root 644"
check "Nobody but the database server lists its data folder" is_folder_of mysql:mysql 750 /var/lib/mariadb
check "The database server keeps no table outside its data folder" \
    test "$(database_server_answers 'SELECT @@have_symlink;')" = DISABLED
check "PHP-FPM has mysqli" sh -c 'php-fpm8.5 -m | grep --quiet --line-regexp mysqli'
check "PHP-FPM has pdo_mysql" sh -c 'php-fpm8.5 -m | grep --quiet --line-regexp pdo_mysql'

# owner:group, mode, path
is_file_of() {
    [ -f "$3" ] && [ "$(stat --format '%U:%G %a' "$3")" = "$1 $2" ]
}

for unit in exim4.service dovecot.service spamd.service spamassassin-maintenance.timer; do
    check "$unit starts at boot" systemctl is-enabled --quiet "$unit"
done
check "spamd runs" systemctl is-active --quiet spamd.service
check "The SpamAssassin rules are updated daily" systemctl is-active --quiet spamassassin-maintenance.timer
check "Exim runs without Debian's generator" not unit_has exim4.service ExecStartPre update-exim4.conf
check "Exim runs as a daemon that runs its queue every minute" unit_has exim4.service ExecStart -q1m
check "Debian's own Exim configuration is gone" not test -e /var/lib/exim4/config.autogenerated
check "Dovecot runs on the panel's file" unit_has dovecot.service ExecStart /etc/dovecot/server-panel/dovecot.conf
check "Dovecot reloads on the panel's file" unit_has dovecot.service ExecReload /etc/dovecot/server-panel/dovecot.conf
check "Dovecot stops on the panel's file" unit_has dovecot.service ExecStop /etc/dovecot/server-panel/dovecot.conf
check "spamd listens on the panel's socket" unit_has spamd.service ExecStart \
    --socketpath=/run/server-panel-spamd/spamd.sock
check "spamd's socket is for Exim's group" sh -c \
    '[ "$(stat --format "%U:%G %a" /run/server-panel-spamd/spamd.sock)" = "debian-spamd:Debian-exim 660" ]'
check "spamd listens not on its TCP port 783" not sh -c 'ss --listening --tcp --numeric | grep --quiet ":783 "'
check "/etc/exim4/server-panel is for root and Exim" is_folder_of root:Debian-exim 750 /etc/exim4/server-panel
check "/etc/exim4/server-panel/domains is for root and Exim" is_folder_of root:Debian-exim 750 \
    /etc/exim4/server-panel/domains
check "/etc/exim4/server-panel/tls is for root and Exim" is_folder_of root:Debian-exim 750 /etc/exim4/server-panel/tls
check "Exim's file names is for root and Exim" is_file_of root:Debian-exim 640 /etc/exim4/server-panel/names
check "Exim's file local is for root and Exim" is_file_of root:Debian-exim 640 /etc/exim4/server-panel/local
check "Exim's file kept_out is for root and Exim" is_file_of root:Debian-exim 640 /etc/exim4/server-panel/kept_out
check "/etc/dovecot/server-panel is for root and Dovecot" is_folder_of root:dovecot 750 /etc/dovecot/server-panel
check "Dovecot's file passwd is for root and Dovecot" is_file_of root:dovecot 640 /etc/dovecot/server-panel/passwd
check "Dovecot's file locked is for root and Dovecot" is_file_of root:dovecot 640 /etc/dovecot/server-panel/locked
check "/var/spool/exim4/server-panel is Exim's" is_folder_of Debian-exim:Debian-exim 750 /var/spool/exim4/server-panel
check "sendmail is Exim" test "$(readlink --canonicalize /usr/sbin/sendmail)" = /usr/sbin/exim4
check "panel-root may queue mail (ReadWritePaths /var/spool/exim4)" unit_has panel-root.service ReadWritePaths \
    -/var/spool/exim4

acme=/var/lib/server-panel-acme

check "certbot is installed" test -x /usr/bin/certbot
check "ProFTPD's mod_tls is installed" test -e /usr/lib/proftpd/mod_tls.so
check "Apache's module ssl is on" a2query -m ssl
check "Apache listens on port 443" sh -c 'ss --listening --tcp --numeric | grep --quiet ":443 "'
check "Apache serves the challenge folder (server-panel-acme.conf is on)" a2query -c server-panel-acme
check "panel-acme can log in nowhere" test "$(getent passwd panel-acme | cut --delimiter : --fields 7)" = \
    /usr/sbin/nologin
check "The store of certificates is root's alone" is_folder_of root:root 700 /etc/server-panel/certificates
for folder in sites server panel; do
    check "The store's folder $folder is root's alone" is_folder_of root:root 700 \
        "/etc/server-panel/certificates/$folder"
done
check "The panel's copy of its pair is for root and panel" is_folder_of root:panel 750 /etc/server-panel/panel-tls
check "The FTP server's pair is root's alone" is_folder_of root:root 700 /etc/proftpd/server-panel/tls
check "certbot's settings are root's, readable for all" is_file_of root:root 644 /etc/server-panel/acme/cli.ini
check "certbot's settings name the webroot" grep --quiet --line-regexp --fixed-strings -- \
    "webroot-path = $acme/webroot" /etc/server-panel/acme/cli.ini
check "$acme is root's" is_folder_of root:root 755 "$acme"
check "certbot's account is panel-acme's alone" is_folder_of panel-acme:panel-acme 700 "$acme/config"
check "certbot's work files are panel-acme's alone" is_folder_of panel-acme:panel-acme 700 "$acme/work"
check "certbot's log is panel-acme's alone" is_folder_of panel-acme:panel-acme 700 /var/log/server-panel-acme
for folder in webroot webroot/.well-known webroot/.well-known/acme-challenge; do
    check "$folder is panel-acme's and readable for Apache" is_folder_of panel-acme:panel-acme 755 "$acme/$folder"
done
check "certbot reads the request and writes nothing beside it" is_folder_of root:panel-acme 750 "$acme/request"
check "certbot writes the certificate into out" is_folder_of root:panel-acme 770 "$acme/request/out"
check "certbot runs as panel-acme" unit_has server-panel-acme.service User panel-acme
check "certbot runs on the request file" unit_has server-panel-acme.service ExecStart "$acme/request/request.pem"
check "panel-root may write certbot's request folder" unit_has panel-root.service ReadWritePaths "-$acme/request"

backups=/var/lib/server-panel-backups

for program in /usr/bin/crontab /usr/bin/git /usr/bin/ssh-keygen /usr/bin/sftp /usr/bin/mariadb-dump; do
    check "$program is installed" test -x "$program"
done
check "cron runs" systemctl is-active --quiet cron.service
check "cron starts at boot" systemctl is-enabled --quiet cron.service
check "cron's spool is there" test -d /var/spool/cron/crontabs
check "panel-backup can log in nowhere" test "$(getent passwd panel-backup | cut --delimiter : --fields 7)" = \
    /usr/sbin/nologin
check "panel-backup is in no group but its own" test "$(id --groups --name panel-backup)" = panel-backup
check "/etc/server-panel/git is root's, readable for all" is_folder_of root:root 755 /etc/server-panel/git
check "/var/lib/server-panel-deploy lists for root alone" is_folder_of root:root 711 /var/lib/server-panel-deploy
for folder in "$backups" "$backups/runs" "$backups/keys" "$backups/request"; do
    check "$folder is for root and panel-backup" is_folder_of root:panel-backup 750 "$folder"
done
check "A deployment runs as the account of its instance" unit_has server-panel-deploy@alice.service User alice
check "A deployment sees the one home of its account" unit_has server-panel-deploy@alice.service BindPaths \
    /home/alice:/home/alice:rbind
check "A transfer runs as panel-backup" unit_has server-panel-transfer.service User panel-backup
check "A transfer runs sftp on the request folder" unit_has server-panel-transfer.service ExecStart \
    "$backups/request/batch"
for folder in /var/spool/cron/crontabs /var/lib/server-panel-deploy "$backups"; do
    check "panel-root may write $folder" unit_has panel-root.service ReadWritePaths "-$folder"
done

for program in /usr/sbin/nft /usr/bin/unattended-upgrade /usr/sbin/sshd /usr/bin/apt-get; do
    check "$program is installed" test -x "$program"
done
check "/etc/server-panel/firewall is root's" is_folder_of root:root 755 /etc/server-panel/firewall
check "/etc/server-panel/ssh is root's, listable by the accounts" is_folder_of root:root 755 /etc/server-panel/ssh
check "/etc/server-panel/ssh/accounts is root's, listable by the accounts" is_folder_of root:root 755 \
    /etc/server-panel/ssh/accounts
check "/var/lib/server-panel-updates is root's alone" is_folder_of root:root 700 /var/lib/server-panel-updates
check "/var/lib/server-panel-update is root's alone" is_folder_of root:root 700 /var/lib/server-panel-update
check "The firewall's unit starts at boot" systemctl is-enabled --quiet server-panel-firewall.service
check "The firewall's unit loads the panel's file" unit_has server-panel-firewall.service ExecStart \
    /etc/server-panel/firewall/ruleset.nft
check "The firewall's unit loads again at every start" unit_has server-panel-firewall.service RemainAfterExit no
check "The firewall's unit comes before the network" unit_has server-panel-firewall.service Before network-pre.target
for unit in server-panel-apt-update.service server-panel-apt-upgrade.service server-panel-update.service; do
    check "$unit is started by panel-root alone" test "$(systemctl is-enabled "$unit")" = static
done
check "The upgrade keeps configuration files" unit_has server-panel-apt-upgrade.service ExecStart \
    Dpkg::Options::=--force-confold
check "The update unit runs panel-root's mode" unit_has server-panel-update.service ExecStart apply-update
check "The update unit has no network" unit_has server-panel-update.service PrivateNetwork yes
check "The update unit writes the programs" unit_has server-panel-update.service ReadWritePaths /usr/local/bin
check "panel-root may write /var/lib/server-panel-update" unit_has panel-root.service ReadWritePaths \
    -/var/lib/server-panel-update
check "panel-web reads /proc/uptime, loadavg, meminfo and net/dev (no ProcSubset=pid)" unit_has panel-web.service \
    ProcSubset all
check "panel-web still sees no other user's process" unit_has panel-web.service ProtectProc invisible

status_path="$(cat /etc/server-panel/web-status-path 2>/dev/null || true)"

# The HTTP status of one GET, from the container itself.
status_of() {
    php -r '$c = stream_context_create(["http" => ["ignore_errors" => true]]); @file_get_contents($argv[1], false, $c); echo explode(" ", $http_response_header[0] ?? "- 000")[1];' "$1"
}

check "smartctl is installed" test -x /usr/sbin/smartctl
check "smartd does not run" not systemctl is-enabled --quiet smartmontools.service
check "/var/lib/server-panel-smart is root's alone" is_folder_of root:root 700 /var/lib/server-panel-smart
check "A SMART report has no network" unit_has server-panel-smart@sda.service PrivateNetwork yes
# systemctl show names the kind of output and not its file.
check "A SMART report is written for panel-root" grep --quiet --line-regexp --fixed-strings -- \
    'StandardOutput=truncate:/var/lib/server-panel-smart/%i.json' /etc/systemd/system/server-panel-smart@.service
check "A delivery runs exim4 -M on its message" unit_has server-panel-mail-send@1xbrX5-0000000010w-0Xh5.service \
    ExecStart 1xbrX5-0000000010w-0Xh5
for unit in server-panel-smart@sda.service server-panel-mail-send@x.service; do
    check "$unit is started by panel-root alone" test "$(systemctl is-enabled "$unit")" = static
done
check "The status path is for root and panel" is_file_of root:panel 640 /etc/server-panel/web-status-path
check "The status path is a slash and 32 hexadecimal digits" grep --quiet --line-regexp -E '/[0-9a-f]{32}' \
    /etc/server-panel/web-status-path
check "The status listener's file is root's alone" is_file_of root:root 600 \
    /etc/apache2/conf-available/server-panel-status.conf
check "The status listener is on" a2query -c server-panel-status
check "Ubuntu's status.conf stays off" not a2query -m status
check "The status listener answers its path with the worker count" sh -c \
    "php -r 'echo file_get_contents(\"http://127.0.0.1:81$status_path?auto\");' | grep --quiet '^BusyWorkers: '"
check "The status listener refuses every other path" test "$(status_of http://127.0.0.1:81/server-status)" = 403
check "No site answers the status path" test "$(status_of "http://127.0.0.1$status_path")" = 404
check "The sites' log format is on" a2query -c server-panel-log-format
check "The sites' log format ends in the microseconds" grep --quiet --fixed-strings -- '\"%{User-Agent}i\" %D" panel' \
    /etc/apache2/conf-available/server-panel-log-format.conf
# The kernel lets a group open an unprivileged ICMP socket when it lies within this range.
panel_may_ping() {
    awk -v group="$(getent group panel | cut --delimiter : --fields 3)" \
        '{ exit !($1 <= group && group <= $2) }' /proc/sys/net/ipv4/ping_group_range
}

check "panel-web may ping (net.ipv4.ping_group_range holds the group panel)" panel_may_ping
check "MariaDB counts a query of more than 2 seconds as slow" \
    test "$(database_server_answers 'SELECT @@long_query_time;')" = 2.000000

if [ "$failures" -gt 0 ]; then
    exit 1
fi
echo "The web server, the name server, the FTP server, the database server, the mail servers, certbot, cron, git, the backup transfers, the server's care and monitoring are installed as the panel expects."
