#!/bin/sh
# Installs the FTP server of the accounts: ProFTPD 1.3.9 with mod_vroot, started on the panel's
# own configuration file and on no other. Run it once as root on Ubuntu 26.04, after
# install-web-server.sh and with panel-web installed (README.md): the start of panel-web writes
# the configuration this script waits for.
set -eu

panel_folder=/etc/proftpd/server-panel
configuration="$panel_folder/proftpd.conf"
account_file="$panel_folder/ftpd.passwd"
drop_in_folder=/etc/systemd/system/proftpd.service.d
seconds_to_wait=60

# Ubuntu's own configuration lets every system user with a password sign in, outside any jail,
# and the package starts the server as soon as it is installed. Masked first, it starts nothing.
systemctl mask proftpd.service
apt-get install --yes proftpd-core proftpd-mod-vroot

# panel-root writes the configuration and the account file here, where nothing of the package
# reaches. The account file holds the password hashes; ProFTPD refuses one everybody may read.
install --directory --owner root --group root --mode 0755 "$panel_folder"
# Made only when it is missing: a second run must not empty the FTP accounts the panel wrote.
if [ ! -e "$account_file" ]; then
    install --owner root --group root --mode 0600 /dev/null "$account_file"
fi

# The unit reads its configuration file from CONFIG_FILE, which /etc/default/proftpd sets after
# the unit's own Environment line, so a drop-in that set the variable would lose to that file.
# The panel's file is written out in both start lines instead. ExecReload (a HUP) stays.
install --directory --mode 0755 "$drop_in_folder"
cat >"$drop_in_folder/server-panel.conf" <<EOF
# Written by the server panel's install step: the FTP server runs on the panel's file only.
[Service]
ExecStartPre=
ExecStartPre=/usr/sbin/proftpd --configtest -c $configuration
ExecStart=
ExecStart=/usr/sbin/proftpd -c $configuration
EOF
systemctl daemon-reload

# panel-web's start-up run writes the configuration through panel-root and then asks for a
# reload, which fails while the server is masked and is logged; the file is what counts here.
systemctl restart panel-web.service
if ! timeout "$seconds_to_wait" sh -c "until [ -e $configuration ]; do sleep 1; done"; then
    echo "panel-web did not write $configuration within $seconds_to_wait seconds; the FTP server stays masked." >&2
    echo "Look at: journalctl -u panel-root -u panel-web" >&2
    exit 1
fi

# The install leaves the unit disabled. From here on it starts on the panel's file, now and at boot.
systemctl unmask proftpd.service
systemctl enable proftpd.service
systemctl start proftpd.service
