#!/bin/sh
# Installs the name server that answers for the domains of the accounts: BIND 9.20.
# Run it once as root on Ubuntu 26.04, after install-web-server.sh (README.md).
set -eu

options=/etc/bind/named.conf.options
options_as_found="$options.before-server-panel"
first_line_of_options="// Written by the server panel's install step. A second run leaves this file as it is."
panel_folder=/etc/bind/server-panel
zone_list="$panel_folder/zones.conf"
include_line="include \"$zone_list\";"

apt-get install --yes bind9

# A file that begins with our own first line is left alone, so a second run keeps what an admin
# changed in it. Any other file is kept beside it once, the first such file only.
if [ "$(head --lines 1 "$options" 2>/dev/null)" != "$first_line_of_options" ]; then
    if [ -e "$options" ] && [ ! -e "$options_as_found" ]; then
        cp --preserve "$options" "$options_as_found"
    fi
    # recursion no: BIND's built-in default answers recursive questions from the server's own
    # networks. allow-transfer is 9.20's built-in default, written down so that it stays.
    # notify no: there is no second server to tell. The server answers anybody over UDP, where the
    # asker's address can be forged, and a TXT record can hold 1000 bytes: rate-limit and
    # minimal-responses keep it from sending large answers to a forged address many times over.
    cat >"$options" <<EOF
$first_line_of_options
options {
	directory "/var/cache/bind";
	recursion no;
	allow-transfer { none; };
	notify no;
	minimal-responses yes;
	rate-limit { responses-per-second 10; };
};
EOF
fi

# panel-root writes the zone files and the list of zones here.
install --directory --owner root --group root --mode 0755 "$panel_folder" "$panel_folder/zones"
# Made only when it is missing: a second run must not empty the list of zones the panel wrote.
if [ ! -e "$zone_list" ]; then
    install --owner root --group root --mode 0644 /dev/null "$zone_list"
fi
if ! grep --quiet --line-regexp --fixed-strings -- "$include_line" /etc/bind/named.conf.local; then
    printf '%s\n' "$include_line" >>/etc/bind/named.conf.local
fi

# While an image is built no systemd runs; there the name server starts with all of the above at boot.
if [ -d /run/systemd/system ]; then
    systemctl restart named
fi
