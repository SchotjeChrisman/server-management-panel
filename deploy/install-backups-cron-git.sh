#!/bin/sh
# Sets the server up for backups, cron jobs and deployments: cron, git and OpenSSH's client, the
# user panel-backup, the folders panel-root keeps deployments and the server's backups in, and
# the two units that do the work needing the network. Run it once as root on Ubuntu 26.04, after
# install-certificates.sh (README.md), from this folder: it installs the files beside it.
set -eu

deploy_folder="$(dirname "$0")"
backups_folder=/var/lib/server-panel-backups

# mariadb-dump came with install-database-server.sh's mariadb-client.
apt-get install --yes cron git openssh-client

install --mode 0644 -D --target-directory /etc/sysusers.d/ "$deploy_folder/server-panel.conf"
systemd-sysusers /etc/sysusers.d/server-panel.conf

# panel-root writes ssh_config and known_hosts here, which every account's git reads.
install --directory --owner root --group root --mode 0755 /etc/server-panel/git
# One folder per account goes in here, for the account's group; nobody lists the others.
install --directory --owner root --group root --mode 0711 /var/lib/server-panel-deploy
install --directory --owner root --group panel-backup --mode 0750 \
    "$backups_folder" "$backups_folder/runs" "$backups_folder/keys" "$backups_folder/request"

install --mode 0644 "$deploy_folder/server-panel-deploy@.service" "$deploy_folder/server-panel-transfer.service" \
    /etc/systemd/system/
systemctl daemon-reload

# systemd makes the folders above writable for panel-root only when it starts the unit; a
# panel-root that ran before they were there sees them read-only.
systemctl restart panel-root.service panel-web.service
