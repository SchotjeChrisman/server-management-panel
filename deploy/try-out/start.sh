#!/bin/sh
# Builds the two programs and the try-out image, and starts a fresh try-out container.
# Run it again for a fresh panel: the container of the last run goes, with its accounts.
set -eu

project="$(cd "$(dirname "$0")/../.." && pwd)"
image=localhost/server-panel-try
container=server-panel-try
port=2222
setup_code=/var/lib/server-panel/setup-code
seconds_to_wait=60

image_id() {
    podman images --quiet --no-trunc "$image"
}

cd "$project"
CGO_ENABLED=0 tools/go build -o deploy/build/ ./cmd/panel-web ./cmd/panel-root

image_of_last_run="$(image_id)"
podman build --tag "$image" --file deploy/try-out/Containerfile deploy

# The three capabilities let systemd inside the container apply the sandboxing of the two units
# the way it does on a real server; without them it skips most of it. Podman runs without root
# here, so they reach no further than the container.
podman run --detach --replace --name "$container" \
    --cap-add=SYS_ADMIN,NET_ADMIN,SYS_PTRACE \
    --publish "$port:$port" \
    "$image" >/dev/null

# A rebuilt image leaves the one before it behind without a name.
if [ -n "$image_of_last_run" ] && [ "$image_of_last_run" != "$(image_id)" ]; then
    podman rmi "$image_of_last_run" >/dev/null
fi

# panel-web writes the setup code when it is ready to serve.
if ! timeout "$seconds_to_wait" sh -c "until podman exec $container test -e $setup_code 2>/dev/null; do sleep 1; done"; then
    echo "The panel did not come up within $seconds_to_wait seconds. Look at:" >&2
    echo "  podman exec $container journalctl -u panel-root -u panel-web" >&2
    exit 1
fi

echo "The panel answers on port $port of this machine, on all its addresses: http://localhost:$port/"
echo "First run asks for the setup code. It is read from the file $setup_code in the container:"
echo "  podman exec $container cat $setup_code"
