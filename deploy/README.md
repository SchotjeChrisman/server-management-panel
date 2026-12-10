# Installing the panel

What is here:

- `server-panel.conf`: a sysusers.d file. It makes the system user `panel` and the group `panel-accounts`.
- `panel-root.service`: the root service. It runs as root, as far restricted as useradd and userdel allow.
- `panel-web.service`: the web program. It runs as `panel` and listens on 127.0.0.1:2222.
- `try-out/`: an Ubuntu 26.04 container with systemd to try the panel in.

## On a real server (Ubuntu 26.04)

Build the two programs in the project folder:

    CGO_ENABLED=0 tools/go build -o deploy/build/ ./cmd/panel-web ./cmd/panel-root

Copy the `deploy` folder to the server. There, as root, inside that folder:

    install -m 0755 build/panel-root build/panel-web /usr/local/bin/
    install -m 0644 -D -t /etc/sysusers.d/ server-panel.conf
    install -m 0644 panel-root.service panel-web.service /etc/systemd/system/
    systemd-sysusers /etc/sysusers.d/server-panel.conf
    systemctl enable --now panel-root.service panel-web.service

The panel now answers on the server itself only, as plain HTTP. To reach it from your own machine:

    ssh -L 2222:127.0.0.1:2222 root@the-server

Then open http://127.0.0.1:2222/ and create the first admin. The form asks for the setup code:

    cat /var/lib/server-panel/setup-code

Good to know:

- Logs: `journalctl -u panel-root -u panel-web`.
- A lost admin password, as root: `panel-web set-password <username>`, then type the new password and Enter.
- What is left open in the two units: `systemd-analyze security panel-root.service panel-web.service`.

## Trying it in a container

    deploy/try-out/start.sh

builds the programs and the image `localhost/server-panel-try`, and starts the container `server-panel-try`
with a fresh panel on port 2222 of this machine, on all its addresses. It ends by printing the command that
shows the setup code. Running it again replaces the container, so the accounts made in it are gone.

The image is installed with the same five steps as a real server (see `try-out/Containerfile`). One thing
differs: a drop-in makes panel-web listen on 0.0.0.0:2222 instead of 127.0.0.1:2222, so that the published
port reaches it.

A shell in the container: `podman exec -it server-panel-try bash`.

To remove the try-out:

    podman rm --force server-panel-try
    podman rmi localhost/server-panel-try
