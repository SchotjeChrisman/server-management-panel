#!/bin/sh
# Sets the server up for its care: nftables for the panel's firewall, Ubuntu's automatic updates,
# the places the panel keeps the firewall, the SSH keys, the operating system updates and its own
# updates in, and the four units that do that work. Run it once as root on Ubuntu 26.04, after
# install-backups-cron-git.sh (README.md), from this folder: it installs the files beside it.
set -eu

deploy_folder="$(dirname "$0")"

# A server has unattended-upgrades already, and an SSH server; neither is installed here.
apt-get install --yes nftables unattended-upgrades

# panel-root writes the firewall's rules, root's key file and one key file per account with shell
# access here. The SSH server reads an account's key file as that account, so the folders stay
# open for listing.
install --directory --owner root --group root --mode 0755 \
    /etc/server-panel/firewall /etc/server-panel/ssh /etc/server-panel/ssh/accounts
# The output of the two apt units, and the releases of the panel on their way to /usr/local/bin.
install --directory --owner root --group root --mode 0700 \
    /var/lib/server-panel-updates /var/lib/server-panel-update

install --mode 0644 \
    "$deploy_folder/server-panel-firewall.service" \
    "$deploy_folder/server-panel-apt-update.service" \
    "$deploy_folder/server-panel-apt-upgrade.service" \
    "$deploy_folder/server-panel-update.service" \
    /etc/systemd/system/
systemctl daemon-reload
# Nothing is loaded now: there is no rules file until an admin turns the firewall on. From then on
# the unit loads the rules at every boot, before the network comes up.
systemctl enable server-panel-firewall.service

# systemd makes /var/lib/server-panel-update writable for panel-root only when it starts the unit.
# The start-up runs write the SSH file and, for a firewall that is on, the rules.
systemctl restart panel-root.service panel-web.service
