#!/bin/sh
# Installs the database server of the accounts: MariaDB 11.8, and PHP's MariaDB extensions for
# the sites. Run it once as root on Ubuntu 26.04, after install-ftp-server.sh (README.md).
set -eu

panel_file=/etc/mysql/mariadb.conf.d/90-server-panel.cnf
data_folder=/var/lib/mariadb

# php8.5-mysql brings mysqli and pdo_mysql to PHP-FPM.
apt-get install --yes mariadb-server php8.5-mysql

# As installed, any database user can put a table's files in any folder the server may write
# (CREATE TABLE ... DATA DIRECTORY), also one an account's own programs write: where the known
# link attacks on database servers begin. With symbolic links off the server ignores that option.
cat >"$panel_file" <<EOF
[mariadbd]
symbolic-links = 0
EOF
chmod 0644 "$panel_file"

# As installed every system user may list the data folder, and with it the names of all
# databases. The server reaches it as its owner and PHP through the socket, so nobody else needs it.
if [ ! -d "$data_folder" ]; then
    echo "$data_folder is not there. A server that keeps its databases in /var/lib/mysql came from an older release of Ubuntu; the panel expects 26.04's place." >&2
    exit 1
fi
chmod 0750 "$data_folder"

systemctl enable mariadb.service
systemctl restart mariadb.service
systemctl restart php8.5-fpm.service

# Asked the way panel-root asks: as MariaDB's root through the socket, which lets in only the
# system's root, and with no option file in the way.
have_symlink="$(echo 'SELECT @@have_symlink;' | /usr/bin/mariadb --no-defaults --protocol=socket \
    --socket=/run/mysqld/mysqld.sock --user=root --batch --skip-column-names --binary-mode \
    --connect-timeout=10)"
if [ "$have_symlink" != DISABLED ]; then
    echo "The database server still allows tables outside its data folder (have_symlink is $have_symlink, not DISABLED)." >&2
    echo "Look for a later option file that sets symbolic-links again: grep -r symbolic /etc/mysql" >&2
    exit 1
fi
