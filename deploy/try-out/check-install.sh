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

if [ "$failures" -gt 0 ]; then
    exit 1
fi
echo "The web server, the name server, the FTP server and the database server are installed as the panel expects."
