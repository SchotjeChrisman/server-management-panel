# Installing the panel

What is here:

- `server-panel.conf`: a sysusers.d file. It makes the system users `panel`, `panel-acme` and `panel-backup` and
  the group `panel-accounts`.
- `panel-root.service`: the root service. It runs as root, as far restricted as useradd and userdel allow.
- `panel-web.service`: the web program. It runs as `panel` and listens on 127.0.0.1:2222, over HTTPS.
- `listen-on-all-addresses.conf`: a drop-in for `panel-web.service` that opens the panel to the network.
- `install-web-server.sh`: installs and sets up Apache, PHP-FPM 8.5, suexec and logrotate for the sites of the
  accounts.
- `install-name-server.sh`: installs and sets up BIND 9.20, the name server for the domains of the accounts.
- `install-ftp-server.sh`: installs ProFTPD 1.3.9 with `mod_vroot`, the FTP server of the accounts, and starts it
  on the panel's own configuration.
- `install-database-server.sh`: installs MariaDB 11.8, the database server of the accounts, and PHP's MariaDB
  extensions for the sites.
- `install-mail-server.sh`: installs Exim 4.99, Dovecot 2.4 and SpamAssassin 4.0, the mail servers of the accounts,
  and makes them run on the panel's own configuration.
- `install-certificates.sh`: switches on Apache's `mod_ssl`, installs ProFTPD's `mod_tls` and certbot, the client
  of Let's Encrypt, and sets up the places the panel keeps its certificates and keys in.
- `server-panel-acme.service`: certbot's unit, which panel-root starts for one certificate request at a time. It
  runs as `panel-acme` and reads no key.
- `install-backups-cron-git.sh`: installs cron, git and OpenSSH's client and sets up the places the panel keeps
  deployments and the server's backups in.
- `server-panel-deploy@.service`: the unit of one deployment, which panel-root starts as the account of its
  instance.
- `server-panel-transfer.service`: the unit of one transfer to a backup storage, which panel-root starts. It runs
  `sftp` as `panel-backup`.
- `install-server-care.sh`: installs nftables and Ubuntu's automatic updates and sets up the places and units of
  the firewall, the SSH keys, the operating system updates and the panel's own updates.
- `server-panel-firewall.service`: loads the firewall the panel writes, at boot and whenever panel-root starts it.
- `server-panel-apt-update.service` and `server-panel-apt-upgrade.service`: `apt-get update` and the upgrade of
  Operating system updates, which panel-root starts.
- `server-panel-update.service`: replaces the panel's two programs with a release panel-root has checked, and puts
  the previous ones back when the new ones do not keep running.
- `install-monitoring.sh`: installs smartmontools, whose `smartctl` reads the disks' own reports, and sets up
  Apache's worker count on a listener of its own, the sites' log format and MariaDB's limit of a slow query.
- `server-panel-smart@.service`: `smartctl` on one disk, which panel-root starts once an hour.
- `server-panel-mail-send@.service`: one delivery try of one queued message, which panel-root starts for "Send now".
- `try-out/`: an Ubuntu 26.04 container with systemd to try the panel in.
- `release/`: the scripts GitHub Actions runs to build a release (`.github/workflows/release.yml`).

## Releases

Every release on GitHub Releases is a `server-panel-<version>-linux-amd64.tar.gz` holding this folder with
`build/` filled in, a `SHA256SUMS` file and its ed25519 signature `SHA256SUMS.sig`. There are three kinds:

- Stable, tagged `vX.Y.0`. A stable version is never patched: a fix comes as the next minor version.
- Testing, tagged `vX.Y.0-alpha.N` or `vX.Y.0-beta.N`, marked as pre-releases. A fix raises N.
- Rolling, the pre-release named `rolling`, built again from every push to main. For development only.

A release is made only when the tests pass on its commit, and a tag only from a commit on main. The signing key
is the repository secret `RELEASE_SIGNING_KEY`. `SHA256SUMS` holds three lines: the tarball's sum and name, `built`
with the Unix seconds of the release's commit, and `deploy` with its deploy number. Each program prints the same
with `panel-web version` and `panel-root version`.

### How the panel updates itself

Panel updates (Admin level, Server) checks GitHub Releases for the newest release of the channel chosen in
Administrator settings: Stable, Testing (alphas and betas too) or Rolling. It asks only when an admin presses
Check now or Update panel, or once a day while "Update the panel automatically" is ticked. It checks the
signature of `SHA256SUMS` with the release key built into it, and does nothing while it holds none.

Update panel fetches the tarball into `/var/lib/server-panel/update`, checks its sum and hands it to panel-root,
which unpacks it into `/var/lib/server-panel-update/staged` and starts `server-panel-update.service`. That unit
keeps the two programs and a copy of the database in `/var/lib/server-panel-update/previous`, stops both
services, puts the new `panel-web` and `panel-root` in `/usr/local/bin` and starts them. When the new panel-web
does not answer panel-root within 120 seconds, the unit puts the previous programs and the database copy back
and starts them again. The release's deploy folder stays in `/var/lib/server-panel-update/current`. An update
replaces the two programs and nothing else: it runs no install script and installs no unit file.

### The deploy number

The deploy number (`DeployNumber` in `internal/version/version.go`) is raised by hand in the commit that changes a
unit file, the sysusers file or an install script, anything this folder installs besides the two programs. The
panel refuses a release only when its deploy number is higher than the one it runs. A release with a higher one
needs its install steps run by hand, as "On a real server" below says, from that release's tarball; Panel
updates says so and links to the release.

### Putting the previous version back by hand

When the unit could not put the previous version back, Panel updates says so and refuses another update until
it is done by hand. As root, with the files the unit kept:

    systemctl stop panel-web.service panel-root.service
    install -m 0755 /var/lib/server-panel-update/previous/panel-web /var/lib/server-panel-update/previous/panel-root /usr/local/bin/
    cp -p /var/lib/server-panel-update/previous/panel.db /var/lib/server-panel/panel.db
    rm -f /var/lib/server-panel/panel.db-journal
    test -e /var/lib/server-panel-update/previous/panel.db-journal && cp -p /var/lib/server-panel-update/previous/panel.db-journal /var/lib/server-panel/
    systemctl start panel-root.service panel-web.service
    rm /var/lib/server-panel-update/result

The last line lifts the refusal: the result file is how the unit tells the panel how the last update went.

## On a real server (Ubuntu 26.04)

Unpack a release, or build the two programs in the project folder and copy the `deploy` folder to the server:

    CGO_ENABLED=0 tools/go build -o deploy/build/ ./cmd/panel-web ./cmd/panel-root

Then, on the server, as root, inside that folder:

    install -m 0755 build/panel-root build/panel-web /usr/local/bin/
    install -m 0644 -D -t /etc/sysusers.d/ server-panel.conf
    install -m 0644 panel-root.service panel-web.service /etc/systemd/system/
    systemd-sysusers /etc/sysusers.d/server-panel.conf
    apt-get update
    ./install-web-server.sh
    ./install-name-server.sh
    systemctl enable --now panel-root.service panel-web.service
    ./install-ftp-server.sh
    ./install-database-server.sh
    ./install-mail-server.sh
    ./install-certificates.sh admin@example.com
    ./install-backups-cron-git.sh
    ./install-server-care.sh
    ./install-monitoring.sh

`install-web-server.sh` takes Apache, PHP-FPM 8.5, suexec and logrotate from Ubuntu's archive, switches on the
Apache modules the sites need, switches off Ubuntu's default site, its `/cgi-bin/` for every site and the
`status` module, keeps Apache from following links anywhere under `/home` (`server-panel.conf` in
`conf-available`), lets suexec run scripts under `/home`, and makes the folders for the sites' logs, records and
password files. The comments in the script say why. Run it once.

`install-name-server.sh` takes BIND 9.20 from Ubuntu's archive and makes it answer for the panel's zones and
nothing else: it replaces `/etc/bind/named.conf.options` with one that turns off recursion, zone transfers and
notifies and limits how often the same answer goes out, and keeps the file it found as
`named.conf.options.before-server-panel`. It makes `/etc/bind/server-panel`, where panel-root writes the zones and
their list, adds that list to `/etc/bind/named.conf.local` and restarts the name server. A second run leaves
an options file of its own as it is, also when a later version of the script would write other options:
remove `/etc/bind/named.conf.options` first to get the new one.

`install-ftp-server.sh` masks `proftpd.service` before it takes ProFTPD and `mod_vroot` from Ubuntu's archive,
because Ubuntu's own configuration lets every system user with a password sign in and the package starts the
server as it is installed. It makes `/etc/proftpd/server-panel`, where panel-root writes the configuration and the
FTP accounts, and a drop-in that starts the server on that configuration only; Ubuntu's
`/etc/proftpd/proftpd.conf` stays as the package wrote it and is never read. It then restarts panel-web, waits
until panel-web's start has written the configuration, and unmasks, enables and starts the server. Run it once,
after the two units are started.

`install-database-server.sh` takes MariaDB 11.8 and `php8.5-mysql` (`mysqli` and `pdo_mysql` for PHP-FPM) from
Ubuntu's archive. It writes `/etc/mysql/mariadb.conf.d/90-server-panel.cnf`, which turns off symbolic links, so
that no database user can put a table outside the data folder; closes the listing of the data folder
`/var/lib/mariadb` to everybody but the database server (mode 0750), and stops when that folder is not there;
enables and restarts the database server, restarts PHP-FPM, and stops unless the server reports symbolic links
as `DISABLED`. panel-root reaches the server as MariaDB's `root` through its socket, which lets in the system's
root alone, so no password is made or kept. Run it once, after `install-ftp-server.sh`. Until it has run, the
database pages list nothing and refuse a create, and accounts are created, suspended and deleted as before.

`install-mail-server.sh` takes Exim (the heavy daemon, which has content scanning and the Dovecot authenticator),
Dovecot with IMAP and POP3, SpamAssassin and spamd from Ubuntu's archive and stops the three servers the packages
start on Ubuntu's own configuration. It removes Debian's generated Exim configuration
`/var/lib/exim4/config.autogenerated`, so that neither Exim nor a site's `sendmail` runs on it. It makes
`/etc/exim4/server-panel` and `/etc/dovecot/server-panel`, where panel-root writes the configuration, the mail
accounts and the TLS pair, and `/var/spool/exim4/server-panel`; writes a drop-in named `server-panel.conf` for
`exim4.service`, `dovecot.service` and `spamd.service` that starts each on the panel's files only (spamd on a
socket for Exim alone, on no TCP port); enables the three and Ubuntu's daily update of SpamAssassin's rules; and
restarts panel-web, whose start writes the configuration and starts Exim and Dovecot. Run it once, after
`install-database-server.sh`. The mail servers need the panel's hostname (see "Give the panel its name"): until it
is set, and until the script has run, the mail pages list their rows and refuse every change, the panel sends no
e-mail, and accounts and domains are created, suspended and deleted as before. The mail servers listen on port 25
(mail from other servers), 587 (mail programs), 143 and 993 (IMAP) and 110 and 995 (POP3).

`install-certificates.sh <e-mail address>` takes certbot and `proftpd-mod-crypto` (ProFTPD's `mod_tls`) from
Ubuntu's archive, switches on Apache's `ssl` module, adds the user `panel-acme` from `server-panel.conf`, and makes
the store of certificates `/etc/server-panel/certificates` (root's alone), the folder of the panel's own pair
`/etc/server-panel/panel-tls`, the folder of the FTP server's pair `/etc/proftpd/server-panel/tls` and certbot's
folders under `/var/lib/server-panel-acme` and `/var/log/server-panel-acme`. It writes certbot's settings
`/etc/server-panel/acme/cli.ini`, installs `server-panel-acme.service`, lets Apache serve Let's Encrypt's
challenge files from one folder under every site's name (`server-panel-acme.conf` in `conf-available`), and
restarts Apache and the panel, whose start writes every site and the FTP and mail files anew. Run it once, after
`install-mail-server.sh`, from this folder: it installs the two files beside it. Until it has run the sites answer
on port 80 only, the SSL pages refuse Let's Encrypt, and FTP is not encrypted. Ports 80 and 443 must be reachable
from outside: Let's Encrypt checks every name on port 80. Running the script agrees to Let's Encrypt's Subscriber
Agreement in the name of whoever runs it, and the address becomes the contact of the server's account at Let's
Encrypt, which certbot registers at its first request.

`install-backups-cron-git.sh` takes cron, git and `openssh-client` from Ubuntu's archive, adds the user
`panel-backup` from `server-panel.conf`, makes `/etc/server-panel/git` (where panel-root writes the git servers'
host keys), `/var/lib/server-panel-deploy` (one folder per account for its deployment) and
`/var/lib/server-panel-backups` with `runs`, `keys` and `request` (the server's backups, the storages' keys and
what one transfer needs), installs `server-panel-deploy@.service` and `server-panel-transfer.service`, and
restarts the panel, which can write those folders only from a start after they were made. Run it once, after
`install-certificates.sh`, from this folder: it installs the files beside it.

`install-server-care.sh` takes `nftables` and `unattended-upgrades` from Ubuntu's archive, makes
`/etc/server-panel/firewall`, `/etc/server-panel/ssh` with `accounts` (where panel-root writes the firewall's rules
and the SSH key files), `/var/lib/server-panel-updates` (the output of the two apt units) and
`/var/lib/server-panel-update` (releases of the panel on their way in), installs the four units above, enables
`server-panel-firewall.service` and restarts the panel. Nothing is filtered until an admin turns the firewall on.
Ubuntu's `ufw`, when it is switched on, filters beside the panel's table and a packet must pass both, so switch it
off (`ufw disable`) before turning the panel's firewall on. Ubuntu's own `nftables.service` is disabled as shipped;
if someone enables it, it clears every table at its start, which is why the panel's unit runs after it. The
script installs no SSH server: a server has one. Run it once, after `install-backups-cron-git.sh`, from this
folder: it installs the files beside it.

`install-monitoring.sh` takes smartmontools from Ubuntu's archive and disables its daemon `smartd`: the panel
runs `smartctl` once an hour as a reader, through `server-panel-smart@.service`, which writes into
`/var/lib/server-panel-smart` (root's alone). It installs that unit and `server-panel-mail-send@.service`. It
loads Apache's status module for one listener of its own, at 127.0.0.1 port 81 (`server-panel-status.conf` in
`conf-available`), under a path of 32 random hexadecimal digits kept in `/etc/server-panel/web-status-path`
(readable for root and panel-web only). That listener answers on 127.0.0.1 only and holds numbers of workers, no
request line, site name or visitor's address; Ubuntu's own `status.conf` stays off. It writes the sites' log format
`panel` (`server-panel-log-format.conf` in `conf-available`): Apache's combined format with the microseconds an
answer took as the last field. It writes `/etc/mysql/mariadb.conf.d/91-server-panel-monitoring.cnf`, which makes a
query of more than 2 seconds a slow one, and restarts MariaDB, Apache and the panel. Run it once, after
`install-server-care.sh`, from this folder: it installs the files beside it.

The panel pings with an unprivileged ICMP socket, which the kernel allows to the groups in
`net.ipv4.ping_group_range`; Ubuntu's `linux-sysctl-defaults` opens it to every group. `sysctl
net.ipv4.ping_group_range` shows it: `0 2147483647` lets the panel ping, `1 0` lets nobody, and then the panel
refuses to save a Ping check. The heartbeat on Alert rules calls an address once a minute or less often; the
service that notices when the calls stop has to run on another machine, and is the admin's to choose.

The panel now answers on the server itself only, over HTTPS. To reach it from your own machine:

    ssh -L 2222:127.0.0.1:2222 root@the-server

Then open https://127.0.0.1:2222/ and create the first admin. The browser warns about the certificate:
the panel made it itself (see "The certificate" below). The form asks for the setup code:

    cat /var/lib/server-panel/setup-code

### Give the panel its name

The panel answers under one hostname and under no other name, so that its cookie never reaches a
website on the same server. Until it has one it answers as `localhost`, `127.0.0.1` and `[::1]` on the
server itself only. Pick a name that points at the server and is not a domain of an account:

    panel-web set-hostname panel.example.com
    systemctl restart panel-web

The system's own hostname is not touched. Later the name can be changed on Administrator settings.

### Open the panel to the network

Only after the panel has its name:

    install -m 0644 -D -t /etc/systemd/system/panel-web.service.d/ listen-on-all-addresses.conf
    systemctl daemon-reload
    systemctl restart panel-web

The panel is now at https://panel.example.com:2222/ on every address of the server.

### The certificate

The panel makes a self-signed certificate at every start, keeps it in memory only and renews it itself;
browsers warn about it. To use a certificate of your own, put it in `/var/lib/server-panel/tls/` as
`cert.pem` with its key as `key.pem`, both owned by `panel` with mode 0600, and restart panel-web. It
answers for the names it covers while it is in date; for anything else the self-signed one answers.

Good to know:

- Logs: `journalctl -u panel-root -u panel-web`.
- A lost admin password, as root: `panel-web set-password <username>`, then type the new password and Enter.
- A hostname that does not reach the panel, as root: `panel-web set-hostname <name>` and restart panel-web.
- Lost phone and recovery codes, as root: `panel-web two-step-off <username>`.
- A webhook is sent to public addresses only, and the receiver's certificate is checked against the
  system's (`ca-certificates`, which Ubuntu Server has).
- What is left open in the two units: `systemd-analyze security panel-root.service panel-web.service`.

## Trying it in a container

    deploy/try-out/start.sh

builds the programs and the image `localhost/server-panel-try`, and starts the container `server-panel-try`
with a fresh panel on port 2222 of this machine, on all its addresses, under the hostname
`server-panel.dev.internal`. It ends by printing the panel's address and the command that shows the setup
code. Running it again replaces the container, so the accounts made in it are gone.

The image is installed with the same steps as a real server (see `try-out/Containerfile`), the drop-in that
opens the panel to the network included, so that the published port reaches it. The script's last steps run
`install-ftp-server.sh`, `install-database-server.sh`, `install-mail-server.sh`, `install-certificates.sh`,
`install-backups-cron-git.sh`, `install-server-care.sh`, `install-monitoring.sh` and then `try-out/check-install.sh`
in the container, which fails when the web server, the name server, the FTP server, the database server, the mail
servers, certbot, cron, git, the backup transfers, the server's care or monitoring are not set up as the panel
expects. In the container certbot asks
`pebble` (`try-out/pebble.service`), a small test server that speaks Let's Encrypt's protocol and checks the names
on port 80 of the container, so certificates come without the internet; a real install has no pebble. The image also has `dig`, to ask the name
server from inside the container, and starts ProFTPD from a copy of its program; `try-out/try-out-proftpd.conf`
says why.

`try-out/walk-mail.sh`, run on a fresh container, walks the e-mail milestone through it: the pages as admin,
reseller and user, the mail servers over IMAP, POP3 and SMTP from a second machine it adds inside the container,
and the panel's own mail. It prints "held" or "BROKEN" for each check and needs `curl`, `perl` and `nsenter` on
this machine. It changes the container as a test does, so run `start.sh` again afterwards for a clean panel.

`try-out/walk-certificates.sh` does the same for the certificates milestone: certificates from `pebble` through
SSL certificates and Add another domain, their renewal by the hourly look, pasted certificates, a certificate
request and CA certificates, the redirect to HTTPS, the brakes, the hostname's certificates on the panel, the mail
servers and FTP over TLS, suspension, deletion, and where keys lie. It needs `curl` and `nsenter` on this machine,
and copies `try-out/sql`, a small program that puts the clock of a row forward, into the container.

`try-out/walk-backups.sh` does the same for backups, cron jobs and deployments: cron jobs that run, deployments
from a git server and the API with its tokens, an account's backup made, emptied and restored, a hostile archive,
export and import with hostile statements, a door left open by a killed root service, the reseller setting,
storages and runs to an SFTP storage, the schedule and what is kept, suspension and deletion. The container's own
SSH server, which the image brings for this walk only, stands in for the git server and the storage. It needs
`curl` and `nsenter` on this machine and takes about ten minutes.

`try-out/walk-server-care.sh` does the same for the server's care and usage: the services stopped and started,
the firewall against machines outside that it adds inside the container (rules, blocks by hand, after failed
panel and FTP sign-ins, and an open connection cut by a block), SSH keys for root and the accounts with the
package's tick, password logins, operating system updates checked and installed, the logs, and the count with its
limits. The container shares this machine's clock, so the walk moves the log lines of today to yesterday and has
the count of yesterday done again. The firewall is off again at its end and never closes port 2222. It needs
`curl` and `nsenter` on this machine and takes about fifteen minutes.

`try-out/walk-updates.sh` walks Panel updates against `try-out/releases`, a stand-in for GitHub Releases it
starts on `localhost:8443` in the container, with try-out builds (`GOFLAGS=-tags=tryout`) made by
`release/build.sh` in a throw-away clone of this folder and signed with a key made for the run; two releases
carry `try-out/stub-panel-web` in place of `panel-web`. It needs `curl`, `git`, `python3` and `nsenter` on this
machine, replaces the container's programs and takes about forty minutes.

`try-out/walk-monitoring.sh` does the same for monitoring: the look every minute under loops of shell and a slow
PHP page, processes stopped from the pages, site checks of every kind going down and up, their alerts by mail and
webhook, the heartbeat, a service stopped four times, the mail queue, the daily mail limit, failed sign-ins on
SSH, IMAP and SMTP ending in blocks, and a renewal from Certificates. Its machines outside sit in the container,
with addresses the panel takes for public ones that the container never routes out, a CA the container is made
to trust, and the container's own name server as its resolver. The firewall is off again at its end and never
closes port 2222. It needs `curl` and `nsenter` on this machine and takes about twenty minutes.

A shell in the container: `podman exec -it server-panel-try bash`.

To remove the try-out:

    podman rm --force server-panel-try
    podman rmi localhost/server-panel-try
