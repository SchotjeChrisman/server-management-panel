#!/bin/sh
# Builds the two programs and the try-out image, and starts a fresh try-out container.
# Run it again for a fresh panel: the container of the last run goes, with its accounts.
set -eu

project="$(cd "$(dirname "$0")/../.." && pwd)"
image=localhost/server-panel-try
container=server-panel-try
port=2222
hostname=server-panel.dev.internal
acme_contact="admin@$hostname"
setup_code=/var/lib/server-panel/setup-code
seconds_to_wait=60

# panel-web writes the setup code when it is ready to serve.
wait_for_panel() {
    if ! timeout "$seconds_to_wait" sh -c "until podman exec $container test -e $setup_code 2>/dev/null; do sleep 1; done"; then
        echo "The panel did not come up within $seconds_to_wait seconds. Look at:" >&2
        echo "  podman exec $container journalctl -u panel-root -u panel-web" >&2
        exit 1
    fi
}

# Apache, PHP-FPM and the name server start with the machine, beside the panel and not before it.
wait_for_servers() {
    if ! timeout "$seconds_to_wait" sh -c "until podman exec $container systemctl is-active --quiet apache2.service php8.5-fpm.service named.service; do sleep 1; done"; then
        echo "Apache, PHP-FPM and the name server did not come up within $seconds_to_wait seconds. Look at:" >&2
        echo "  podman exec $container journalctl -u apache2 -u php8.5-fpm -u named" >&2
        exit 1
    fi
}

image_id() {
    podman images --quiet --no-trunc "$image"
}

cd "$project"
CGO_ENABLED=0 tools/go build -o deploy/build/ ./cmd/panel-web ./cmd/panel-root

image_of_last_run="$(image_id)"
podman build --tag "$image" --file deploy/try-out/Containerfile deploy

# The three capabilities let systemd inside the container apply the sandboxing of the two units
# the way it does on a real server; without them it skips most of it. Podman runs without root
# here, so they reach no further than the container. The image has no linux-sysctl-defaults,
# which lets every group ping on a real server; the range ends at the last group the container maps.
podman run --detach --replace --name "$container" \
    --cap-add=SYS_ADMIN,NET_ADMIN,SYS_PTRACE \
    --sysctl "net.ipv4.ping_group_range=0 65536" \
    --publish "$port:$port" \
    "$image" >/dev/null

# A rebuilt image leaves the one before it behind without a name.
if [ -n "$image_of_last_run" ] && [ "$image_of_last_run" != "$(image_id)" ]; then
    podman rmi "$image_of_last_run" >/dev/null
fi

wait_for_panel

# The panel answers under its hostname only, and reads it when it starts. The first start made
# the database the name is kept in. The setup code goes with the stop, so that the wait after
# it sees the code of the second start.
podman exec "$container" systemctl stop panel-web
podman exec "$container" rm --force "$setup_code"
podman exec "$container" panel-web set-hostname "$hostname"
podman exec "$container" systemctl start panel-web
wait_for_panel

wait_for_servers
# The FTP server is installed as on a real server, last: it waits for the start-up run of a
# panel-web that answers under its hostname.
podman exec --interactive "$container" sh -s <deploy/install-ftp-server.sh
podman exec --interactive "$container" sh -s <deploy/install-database-server.sh
podman exec --interactive "$container" sh -s <deploy/install-mail-server.sh
podman exec "$container" /root/server-panel/install-certificates.sh "$acme_contact"
# certbot asks pebble in place of Let's Encrypt (Containerfile), whose certificate it cannot check.
podman exec "$container" sh -c \
    "printf '%s\n' 'server = https://localhost:14000/dir' 'no-verify-ssl = true' >>/etc/server-panel/acme/cli.ini"
# The steps before restarted panel-web five times within seconds, which systemd's start limit
# counts; on a real server they are minutes apart.
podman exec "$container" systemctl reset-failed panel-web.service
podman exec "$container" /root/server-panel/install-backups-cron-git.sh
podman exec "$container" /root/server-panel/install-server-care.sh
podman exec "$container" /root/server-panel/install-monitoring.sh
podman exec --interactive "$container" sh -s <deploy/try-out/check-install.sh

echo "The panel answers on port $port of this machine, on all its addresses, under one name:"
echo "  https://$hostname:$port/"
echo "Its certificate is self-signed, so the browser warns about it."
echo "First run asks for the setup code. It is read from the file $setup_code in the container:"
echo "  podman exec $container cat $setup_code"
