# Server management panel: design notes

Raw notes of the design session. Building started on 2026-12-10, on Chris's word.

## Decided

- 2026-12-10: Chris wants to build his own server panel, in the spirit of DirectAdmin and Ploi.
- 2026-12-10: Design comes first, drawn in figcraft, before any code.
- 2026-12-10: The UI uses an existing UI library with its stock theme, no custom kit.

- 2026-12-10: The UI library is PatternFly (v6, MIT), stock theme. It ships React components and a plain CSS
  package, so the frontend framework is still open. Its typeface Red Hat Text gets downloaded for figcraft.

- 2026-12-10: The panel manages several servers, like Ploi: it opens on a server list, and sites, databases and
  the rest live inside a chosen server. Consequence accepted with it: the panel runs in one place, reaches the
  servers over SSH or an agent, and holds the credentials for all of them.

- 2026-12-10: The panel manages the host and the websites on it ("Host + Websites"): screens for the server
  itself (firewall, services, updates, SSH keys) plus site screens. Web server, PHP and databases are installed
  as packages on the server, no containers. Consequence accepted with it: Debian/Ubuntu and AlmaLinux need
  separate handling, so the supported systems are a later question.

- 2026-12-10: The first figcraft round covers four things: server list (with the page frame every screen
  reuses), server detail, site detail, and the add-server and add-site forms (with placeholder fields where
  decisions are still open).

- 2026-12-10: The design moves closer to DirectAdmin's legacy theme (Enhanced, not Evolution) in structure only:
  a home page that lists every feature as links in groups, a side panel with figures, a short top bar, and each
  feature on its own plain page instead of behind tabs. Buttons, tables and colours stay PatternFly's stock ones.
  Chris turned down copying the old look as well, and turned down only making the screens denser.

- 2026-12-10: The panel manages one server, not several ("Lets make the panel for 1 server, not multiple").
  This replaces the several-servers decision above. The panel runs on the server it manages, like DirectAdmin.
  Consequences accepted with it: when the server is down the panel is down too, and the panel needs a part with
  root rights on the machine that serves the websites, so a hole in the panel is a hole in the server. The
  server list, add-server, connect-server and connection-key screens go away.

- 2026-12-10: "Make it functionally as close as possible to the Enhanced skin from direct admin." The panel's
  functions follow DirectAdmin's legacy Enhanced skin. Claude reads this as: the feature set, the levels and how
  each page works follow DirectAdmin's legacy guides (old.site-helper.com and its reseller and admin
  counterparts); the look stays PatternFly's stock theme, as decided above. Chris has not confirmed that reading.

- 2026-12-10: Next to DirectAdmin's own functions, all four groups of extras already drawn stay: server care
  (firewall, operating-system updates, SSH keys, starting and stopping services), modern site tools (PHP version
  per site, Let's Encrypt with renewal, git deployments, WordPress tools), sign-in and automation (two-step
  sign-in, signed-in devices, API tokens, notifications) and monitoring and activity log.

- 2026-12-10: "Add more monitoring, direct admin lacks here". Monitoring goes beyond DirectAdmin's functions.
  Which monitoring is drawn is Claude's proposal (round 6 below); Chris has not picked from it.

- 2026-12-10: "start buildign". Chris ends the design-only stage; application code may be written.
- 2026-12-10: First milestone is accounts, end to end: sign-in, the three levels with their home pages,
  packages, and creating resellers and users, where creating a user makes the real system user and home folder
  through the root part. Chris turned down all screens on example data first, and monitoring first.
- 2026-12-10: The first supported system is Ubuntu 26.04 LTS only. Other systems can follow later.
- 2026-12-10: The first version has all three levels (Admin, Reseller, User).

- 2026-12-10: The panel is written in Go: one compiled program, no runtime shared with the hosted sites.
  Approved with it: the Go 1.27.5 toolchain unpacked inside the project folder, and modernc.org/sqlite (pure
  Go, BSD-3). Chris turned down PHP with Laravel 13 and TypeScript on Node 24.
- 2026-12-10: Pages are rendered on the server with PatternFly's stylesheet (patternfly.css and fonts from
  @patternfly/patternfly 6.7.0, copied into the project). No React, no build step. Menus, dialogs and messages
  use native HTML elements and a small script of the panel's own; charts are drawn by the panel as SVG.
- 2026-12-10: The root part is a small root service on a local Unix socket. The web part runs without rights
  and sends named operations with fixed fields; the root service knows only that list, checks every field again
  and runs programs without a shell; systemd limits what it can touch. Chris turned down sudo to fixed scripts
  and running the whole panel as root.

- 2026-12-10: "keep building until all screens are made". Every drawn screen becomes a working page that really
  changes the server (Chris turned down example data before). Claude builds milestone after milestone without
  waiting for a review in between.
- 2026-12-10: The panel manages the drawn stack, all from Ubuntu 26.04's own archive: Apache 2.4.66 with PHP-FPM
  8.5, MariaDB 11.8, Exim 4.99 with Dovecot 2.4, ProFTPD 1.3.9, BIND 9.20, nftables, certbot 4.0 for Let's
  Encrypt, SpamAssassin 4.0. Chris turned down nginx with Postfix.
- 2026-12-10: Webalizer, Majordomo and wp-cli are not in Ubuntu 26.04's archive. Their pages are left out:
  Webalizer statistics (083), mailing lists (124 to 127, with the mailing-list limit shown but unused) and
  WordPress (143). Chris turned down AWStats and mlmmj as replacements and a downloaded wp-cli.
- 2026-12-10: For this run Claude approves the rule-writer's rules itself. They are saved marked "not approved
  by Chris", the breakers run on them, and Chris reviews them afterwards.

- 2026-12-11: Three kinds of release ("1 version release that are tested and recieve no patches without a minor
  version bump. 1 for alpha's and beta's, they do get patches but are for testing. 1 rolling release for
  development, this builds on every push to main"). Claude reads it as:
  - Stable: a tag vX.Y.0, released only when the tests pass on it. A stable version never changes; a fix comes
    as the next minor version, so a stable patch number is always 0.
  - Testing: tags vX.Y.0-alpha.N and vX.Y.0-beta.N, published as pre-releases; their fixes raise N.
  - Rolling: every push to main builds and replaces one pre-release named "rolling".
- 2026-12-11: Releases go to GitHub Releases on the public repository, built by GitHub Actions. One release is a
  .tar.gz for amd64 holding panel-web, panel-root and the deploy folder, with a SHA-256 sums file signed with
  an ed25519 key kept in GitHub's secret store. Chris turned down an apt repository, his own Forgejo, arm64 and
  .deb packages.
- 2026-12-11: A running panel follows a channel an admin picks in Administrator settings (Stable, Testing or
  Rolling). Panel updates (024) asks GitHub only when an admin presses Check, or daily when "Update the panel
  automatically" is on, and installs a release only when its signature checks out against the public key built
  into the panel. This replaces milestone 10's "no update server". Chris turned down manual installs only.
- 2026-12-11: The release pipeline is built now, beside the milestone run; it takes effect once Chris has it
  committed and pushed. The panel's own updating is built in milestone 10.

## Figcraft design, round 1 (2026-12-10, awaiting Chris's review)

- File: `/home/claude/figcraft/server-panel/server-panel.figcraft`; PNG exports in `export/` beside it.
- Fonts: Red Hat Text, Display and Mono variable TTFs in `fonts/` beside it (OFL, from RedHatOfficial/RedHatFont).
  Figcraft loads them per session with `text.loadFont`, one call per response.
- Values come from `@patternfly/patternfly` 6.7.0, light theme: page #f2f2f2, content #ffffff with radius 16,
  brand #0066cc, text #151515 / subtle #4d4d4d, border #e0e0e0, control border #8c8c8c, control radius 6,
  buttons and labels pill-shaped, body 14px Red Hat Text, headings Red Hat Display 600.
- Frames, 1440x900 each: Servers / List, Server / Overview, Site / Overview, Servers / Add server, Server / Add site.
- Proposed in the drawing, not decided by Chris: side navigation Servers, Sites, Activity, Settings; server tabs
  Overview, Sites, Databases, Services, Firewall, Updates, SSH keys, Scheduled jobs, Logs; site tabs Overview,
  Domains, Certificate, PHP, Database, Scheduled jobs, Logs; the working name "Server Panel".
- Placeholder fields: first connection and what to install (add server), kind of site (add site).
- Buttons, labels, tabs and rows are plain frames named after their PatternFly part, not figcraft components yet.
- Icons are hand-drawn vectors, not PatternFly's icon set.

## Figcraft design, round 2 (2026-12-10, awaiting Chris's review)

Chris asked: "Start just building out the UI based on all the features we can add." Claude read that as: draw
every feature in figcraft, no application code. Which features exist is Claude's proposal, not Chris's decision.

- The design is now generated: `cd /home/claude/figcraft/server-panel && python3 -m generator` runs
  `figcraft-cli run` and rewrites `server-panel.figcraft` and `export/*.png`. Round 1's hand-drawn frames are
  replaced by generated ones. Edit the Python under `generator/`, not the figcraft file.
- `generator/tokens.py` holds the PatternFly values, `parts.py` the PatternFly parts, `page.py` the page frame,
  `screens/*.py` one module per area, `build.py` the canvas layout.
- Contact sheets of six screens: `export/sheets/sheet-0N.png` (made with ffmpeg, not by the generator).
- 54 screens in seven canvas sections:
  - Signing in: sign in, two-step code, first-run account.
  - Servers: list, empty list, add server, connect server (command plus live setup steps).
  - One server, 12 tabs: Overview, Sites, Databases, PHP, Services, Firewall, Updates, SSH keys, Scheduled jobs
    (with background processes), Backups, Logs, Settings.
  - One site: add site, then 12 tabs: Overview, Domains (subtabs Domains, DNS records, Certificate, Redirects),
    PHP, Database, Files, Deployments, WordPress, Mail, Scheduled jobs, Backups, Logs, Settings.
  - Across all servers: Sites, Backups, Monitoring, Activity, Activity detail.
  - Settings, 8 tabs: Account, Users, API tokens, Notifications, Backup storage, Source control, DNS providers,
    About.
  - Menus, dialogs and messages: row menu, user menu, confirm removal, add firewall rule, success and failure
    messages.
- Side navigation is now Servers, Sites, Backups, Monitoring, Activity, Settings.
- Not drawn: dark theme, narrow (phone) layouts, a browser terminal, the notification list behind the bell,
  restore and staging-copy flows, add/edit dialogs other than the firewall rule, global search, site kinds other
  than WordPress/PHP/static.
- Still plain frames, not figcraft components; icons are hand-drawn stand-ins.

## Figcraft design, round 3 (2026-12-10, awaiting Chris's review)

Follows the DirectAdmin-structure decision above. Round 2's description of side navigation and tabs no longer
holds; its feature list and its "not drawn" list still do.

- 55 screens. New: Home (the panel's home page). A server's Overview and a site's Overview became their home
  pages; every former tab and subtab is a page of its own with a breadcrumb back (Home > web-01 > Firewall).
- Three home pages, each with link groups on the left and a figures panel on the right:
  - Home: Your servers (list to open one), Servers and sites, Keeping watch, Panel settings.
  - A server: Websites, Server, Security and backups; figures are load, memory, disk, sites, updates, backup.
  - A site: Your site, Code and data, Care; figures are files, database, mailboxes, PHP, certificate.
- Top bar: Home, Servers, Sites, Activity, the bell and the user menu. No side menu. Backups, Monitoring and
  the eight settings pages are reached from Home only.
- The page is a fixed 1126 wide and centred, as the old theme's page was a fixed-width column.
- The group names, which link sits in which group and the figures shown are Claude's proposal.
- DirectAdmin's legacy home page layout could not be confirmed from a source: the old user guide
  (old.site-helper.com) only describes "main menu", icons per feature and links at the top, and its screenshots
  show a login box and one form. The three-column link groups and the side panel come from Claude's memory.
- Code: `generator/page.py` (top bar, page width), `parts.py` (`link_group`, `figures_panel`, `home_columns`),
  `screens/home.py`, and `home()` in `screens/server.py` and `screens/site.py`.

## Figcraft design, round 4 (2026-12-10, replaced by round 5)

Kept as a record. Its screen count, its source statement and its "not drawn" list no longer hold; see round 5.

Follows the one-server, DirectAdmin-functions and extras decisions above. Rounds 2 and 3 no longer describe the
drawings: there is no server list, no "one server / one site" split and no panel-wide Home.

- 88 screens in eight canvas sections: Signing in (3), Admin level (15), Admin level server care, monitoring and
  automation (13), Reseller level (14), User level (17), User level e-mail (8), User level advanced tools (12),
  menus, dialogs and messages (6).
- Structure: the top bar switches between Admin level, Reseller level and User level and counts waiting
  messages. Each level opens on a home page of link groups with a figures panel; every function is its own page
  with a breadcrumb. User-level pages for one domain carry the domain in the breadcrumb, and the User home page
  has the domain choice.
- Source of the functions: DirectAdmin's legacy guides, old.site-helper.com (user), reseller.site-helper.com and
  admin.site-helper.com, read 2026-12-10. They are third-party-hosted 2003-era guides for DirectAdmin and give
  link and button names, form fields and limits, but no home-page layout, almost no table columns and no
  screenshots of whole pages. Table columns, group names and the figures panels are Claude's proposal. The
  backup guide page (backup.html) returned 404, so the backup page follows only that guide's index line.
- Admin level, from the guide: Create / modify admins, Create reseller, List / modify resellers, Reseller
  packages (with Add package), Show all users, Edit passwords, IP manager, DNS administration, System / services
  info, Complete usage statistics, Administrator settings, Panel updates (DirectAdmin: Licensing / updates),
  Message system. Extras kept at Admin level: Firewall, Operating system updates, SSH keys, PHP versions,
  Backups, Logs, Monitoring, Activity (with detail), API tokens, Notifications, Backup storage, Source control.
- Reseller level, from the guide: Create account, List / modify accounts (with one account), User packages
  (with Add package), Change user passwords, Reseller statistics, IP assignment, Name servers, Message all
  users, Contact server admin, Message system.
- User level, from the guide: Domain setup (with Add another domain), Statistics / logs, File manager, FTP
  accounts (with Create FTP account), Subdomains, MySQL databases (with one database), DNS records, Create /
  restore backups, Error pages, Directory password protection, Message system (with Create a ticket); e-mail:
  E-mail accounts, Catch-all e-mail, Forwarders, Autoresponders, Vacation messages, Mailing lists, Spam filters,
  MX records; advanced: SSL certificates, Cron jobs, Mime types, Apache handlers, Site redirection, Domain
  pointers, Installed Perl modules. Extras kept at User level: Password and sign-in (two-step, devices), PHP
  settings, Deployments, WordPress, Let's Encrypt as one of the SSL choices, the live log page.
- Left out of DirectAdmin's functions, each for a reason: FrontPage extensions (the product is dead), Import /
  manage skins (clashes with the stock-theme decision), the demo logins in Administrator settings (a standing
  security hole), Licensing (the panel has no licence; the page shows the panel's own updates instead).
- Not drawn although the guide has them: Anonymous FTP settings, the create and modify forms for e-mail
  accounts, forwarders, autoresponders, vacation messages, mailing lists and databases, the file editor and
  upload page, the certificate request form, the restore choice, closed tickets, a ticket's thread, the reseller
  and user message editors ("Edit user message"), Webmail (a link on E-mail accounts).
- Dropped from earlier rounds: the server list and add/connect server, the panel-wide Sites, Backups and Users
  pages, DNS providers, the per-site Settings page, the server's Scheduled jobs and Databases pages.
- Drawn with Apache as web server (mock data, the Apache handlers page, the log names), because several
  DirectAdmin functions are Apache features. Which web server the panel installs is not decided.
- The generator checks itself: `python3 -m generator` stops with "home page links without a page" when a home
  page links to a title no screen of the same level has. System / services info is drawn at all three levels;
  only the Admin one can start and stop services.

## Figcraft design, round 5 (2026-12-10, awaiting Chris's review)

Chris asked: "Review the full functionality so you can work out the other screens". Claude read that as: read all
of DirectAdmin legacy's functions again from the guides, draw the screens round 4 listed as not drawn, and correct
drawn screens where the guides show something else. Round 4's screen list and its source statement are replaced by
this section; its left-out list and the Apache assumption still hold.

- Source, corrected: the three guides (15 pages each) were downloaded in full, with 221 images of which about 145
  are screenshots of Enhanced pages showing tables, columns and forms. Round 4's "almost no table columns and no
  screenshots of whole pages" was wrong: it came from reading the text only. The user guide's backup page, 404
  live, was read from the Wayback Machine copy of 2011-01-06. No guide shows the three home pages, only their icon
  lists, so the home layout (link groups plus figures panel) stays Claude's proposal.
- 130 screens in nine canvas sections: Signing in (4), Admin level (23), Admin level server care, monitoring and
  automation (13), Reseller level (20), User level account, domains and messages (13), User level files, FTP,
  databases and backups (19), User level e-mail (17), User level advanced tools (15), menus, dialogs and
  messages (6). Export files are numbered 001 to 130.
- Corrected to match the screenshots:
  - Admin and reseller tables: Name, Bandwidth, Disk usage, # of users, # of domains, Suspended, with Send a
    message, Suspend / unsuspend and Delete. Show all users has a Creator column.
  - The message system is two pages per level: Message system (messages from the level above, own tickets,
    Create a ticket, View closed tickets, e-mail a copy) and Support requests (tickets from the level below, with
    priority, plus Ticket options: system on or off, the HTML shown when off). Admin has nobody above, so no
    tickets of its own.
  - Administrator settings follows the screenshot: service-down notice, overselling, suspend over bandwidth,
    reseller backups, automatic updates, backup threshold; server settings for hostname, name servers, timeouts,
    upload size, log backups, lost-password recovery, blacklisting after failed sign-ins, partition warning.
  - Complete usage statistics: server totals, received and transmitted on eth0, the file system table.
  - Reseller statistics and User statistics are Setting / Current / Maximum tables including the feature rows.
  - Name servers (Reseller) is the IP table with "Create nameservers for" a domain and "Delete nameservers".
  - Personal DNS's in a reseller package is a choice of None, Uses 2 IP's, Uses 3 IP's.
  - Site backups list the parts the guide names (domains directory, subdomain lists, POP accounts, forwarders,
    autoresponders, vacation messages, e-mail settings, FTP accounts and settings, databases).
  - Site redirection has Local URL path and Destination URL. Subdomains have Stats, Usage log, Error log and
    "Remove directory contents". The file manager has Perm., Protect on folders, Set permission, Move to / Copy to
    and the HTML template tick.
- New screens: signed out; create admin, edit reseller message, reseller created, one reseller, modify reseller,
  the zone page under DNS administration, support requests, a ticket (Admin); edit user message, user created,
  modify user, send a message, system info, support requests, a ticket (Reseller); Webalizer statistics, ticket,
  message (User); edit a file, upload files, rename, find a directory, protect a directory, edit an error page,
  modify FTP account, anonymous FTP settings, create database, create database user, select restore options;
  create / created / modify mail account, create forwarder, create autoresponder, set vacation message, create
  mailing list, one mailing list, list and digest settings; create a certificate, certificate request, paste a
  certificate and key, CA root certificate.
- Still not drawn: Import / manage skins (waits on Chris), the closed-tickets list, modify forms that equal their
  create form (forwarder, autoresponder, vacation message, database-user password), Customize before submit (the
  Modify form), the system's own mime type list, Backed up Apache logs (the file manager in /logs), a user's
  account page at Admin level (same as the Reseller one), Send a message at Admin level (same form), the create
  forms of the extras (SSH key, API token, notification channel, backup storage, source control; the
  monitoring check form came in round 6). Webmail stays a link. Renaming a domain (the guide only links to another guide for it), the SSL
  page's refusal when the account has no IP address of its own, and the state of Domain setup after a domain
  was added (the success message is drawn over the old list) are not drawn either.
- Differs from the guide on purpose: Select restore options leaves out the parts a backup does not hold, where
  DirectAdmin shows them greyed.
- Known mismatch in the mock data: Modify reseller hostco is prefilled with the user-package numbers (50000 MB,
  3 domains), not with the reseller's 500 GB and 50 domains.
- Claude's proposal, not from the guide: the fields of List and digest settings (the guide links to Majordomo's
  own page), Mailbox size, the table extras Used, Last sign-in, Size, Last backup, the Kind of a redirect, and the
  drop area on Upload files (the guide has eight file fields).
- Code: shared pages in `screens/accounts.py`, `messages.py`, `dns.py`, `system.py`; User level split by feature
  into `files.py`, `protected_directories.py`, `error_pages.py`, `ftp.py`, `databases.py`, `site_backups.py`,
  `certificates.py`, `email.py`, `site.py`, `user.py`.

## Figcraft design, round 6: monitoring (2026-12-10, awaiting Chris's review)

Chris asked: "Add more monitoring, direct admin lacks here". Everything in this round is Claude's proposal, none
of it comes from DirectAdmin's guides. Round 5 still describes the rest of the drawing.

- 151 screens in ten canvas sections (round 5 had 130 in nine). New section "Admin level: monitoring" (18); one
  page more at Reseller level (21), two more at User level account, domains and messages (15), one more overlay
  (7). The old section is now "Admin level: server care, activity and automation" (12). Export files are
  renumbered 001 to 151.
- Admin level, all under Monitoring in the breadcrumb and listed in a Monitoring group on the Admin home page:
  - Monitoring: open alerts, three charts, and one line per watched area with its state (Fine, Look at it,
    Trouble). Replaces the old page of three charts and a checks table.
  - Resource history: nine charts (processor, load, memory, swap, waiting for the disk, disk reads and writes,
    network received and sent), a period choice, CSV download.
  - Processes: what runs now, per user, with stop in the row menu.
  - Disk usage: file systems with growth per day and days until full, inodes, disk health (SMART), largest
    accounts.
  - Usage by account: processor time, memory, processes, disk writes and bandwidth per account.
  - Site checks, one check (uptime, answer time, 30 days as blocks, outages) and Add check (web page, port,
    ping, DNS record; expected status and text; certificate warning).
  - Alerts (open, acknowledged, resolved), one alert (what happened, what else was seen around that time, its
    rule), Alert rules (13 rules) and Add rule.
  - Service uptime: 30 days per service, restarts, and the panel starting a stopped service at most 3 times an
    hour.
  - Web server status (requests, busy workers, errors, busiest sites, PHP pools) and Database server status
    (connections, queries, slow queries, running queries, largest databases).
  - Mail queue: waiting, frozen, sent and bounced, the queued messages, and who sent most today.
  - Sign-in attempts: failures per service (panel, SSH, FTP, mail), the addresses behind them and their blocks.
  - Certificates: every certificate on the server by expiry.
- Reseller level: Usage by user (each user against its package).
- User level: Resource usage (processor time, memory, PHP workers, own processes) and Site monitoring (the
  domain's checks, answer time, 30 days, certificate, mail when a check fails).
- Overlay: the bell opens the list of open alerts.
- Changed with it: Notifications now sends by severity (critical, warning, alert over) and leaves the events to
  Alert rules; the Admin home page shows the number of open alerts and the waiting updates.
- Older mock data changed so the screens agree: the Firewall page also allows FTP, mail and DNS and lists the
  three addresses Sign-in attempts blocks; shopco's sites are shop.example.org and api.shop.example.org, with
  38.0 of 40 GB bandwidth and 18.2 of 20 GB disk everywhere.
- A consequence of the one-server decision, drawn into Alert rules: the panel cannot warn that its own server is
  unreachable. The "heartbeat" card has the panel call an outside address every minute, so a service elsewhere
  warns when the calls stop. That outside service is not part of the panel.
- Numbers in the drawing that are proposals, not decisions: measured every minute, kept per minute for a week
  and per hour for 13 months; checks every minute, down after 2 failures; reminders every hour; blocking for an hour
  after 10 failed sign-ins (the number Administrator settings already had); 1000 mails a day per account; slow query above 2 seconds.
- Not drawn: edit forms of a check and a rule (same as their add forms), alerts and checks at Reseller level, a
  status page for visitors, per-site visitor analytics beyond Webalizer, log search across all logs, the mail
  server's standing with blocklists and its reverse DNS, the server clock, domain registration expiry, a trend of
  backup size.
- Checked three times by a fresh verifier; layout, scope and the standing decisions held each time, each check
  found other contradictions in the example data between screens. Still open after the third: Monitoring says
  "3 of 4" checks answer while Site checks counts 6; Backups (from round 2) says 12 sites, 3 databases, 6.1 GB
  on a server with 27 domains, 23 databases and 64 GB; Notifications keeps two event ticks (security updates,
  new device) although the line above says events moved to Alert rules; the charts have no axes and no zero
  baseline; several example figures (network totals, times after 13:02, "3 messages waiting") do not add up.
- Code: `screens/monitoring.py`, `server_resources.py`, `site_checks.py`, `alerts.py`, `service_monitoring.py`,
  `security_monitoring.py`, `account_monitoring.py`; the activity log moved to `screens/activity.py`; new parts
  `chart_row`, `stat_card`, `history_bar`.

## Milestone 1: accounts, end to end (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

Second version, after two critics went over the first. What changed is listed at the end of this section.

What works at the end: on a fresh Ubuntu 26.04 machine the person who installed the panel creates the first admin
with the setup code, signs in, and admins, resellers and users create the accounts below them with packages.
Every account is a real system user with a home folder, made and removed by the root service.

### Pages (the drawing each follows is its `export/NNN-*.png` under /home/claude/figcraft/server-panel/)

- No level: first run (003, only while no account exists), sign in (001), signed out (004).
- Admin level: home (005), Create / modify admins (006, 007), Create reseller (008), reseller created (010),
  List / modify resellers (011), one reseller (012), Modify reseller (013), Reseller packages (014), Add package
  (015), Show all users (016), Edit passwords (017).
- Reseller level: home (058), Create account (059), user created (061), List / modify accounts (062), one
  account (063), Modify user (064), User packages (066), Add package (067), Change user passwords (068).
- User level: home (079), and the password part of Password and sign-in (086).
- Left out of these pages until their milestone: the Domain and IP fields of the create forms, the e-mail
  notification tick and the welcome messages (008, 009, 060), Send a message, Sign in as, comments on an account,
  the bell and the message count, two-step sign-in, "Keep me signed in", "Forgot your password?", editing a
  package, and the search box, sortable column titles and paging of the lists (a list shows every account). A home page lists only links that work. Table columns for things that do not exist yet (bandwidth, disk,
  domains) are left out.
- Differs from the drawing on purpose: sign-in asks for the username, not an e-mail address, because accounts are
  known by username everywhere else; the first-run form asks for a username and for the setup code. One password
  rule everywhere (the drawings name three).

### Routes

- GET and POST `/first-run`, `/sign-in`; POST `/sign-out`; GET `/signed-out`; GET `/static/...`; GET `/` sends
  the visitor to first run, sign-in or the highest level's home page.
- `/admin`, `/admin/admins`, `/admin/admins/create`, `/admin/resellers`, `/admin/resellers/create`,
  `/admin/resellers/{username}`, `/admin/resellers/{username}/modify`, POST `/admin/resellers/suspend`, POST
  `/admin/resellers/delete`, `/admin/reseller-packages`, `/admin/reseller-packages/add`, POST
  `/admin/reseller-packages/delete`, `/admin/users`, POST `/admin/users/suspend`, POST `/admin/users/delete`,
  POST `/admin/admins/suspend`, POST `/admin/admins/delete`, `/admin/passwords`.
- `/reseller`, `/reseller/users`, `/reseller/users/create`, `/reseller/users/{username}`,
  `/reseller/users/{username}/modify`, POST `/reseller/users/suspend`, POST `/reseller/users/delete`,
  `/reseller/user-packages`, `/reseller/user-packages/add`, POST `/reseller/user-packages/delete`,
  `/reseller/passwords`.
- `/user`, `/user/password`.
- The suspend and delete routes take the ticked usernames of the list; "suspend" turns the mark around for each
  (DirectAdmin's "Suspend / unsuspend").

### Accounts and packages

- An account has a username, a role (admin, reseller, user), a creator (the account that made it; the first
  admin is its own creator), an e-mail address, a password hash, limits with the name of the package they came
  from (empty when set by hand), a suspended mark and a "not finished" mark (see the root service).
- Levels: an admin has Admin, Reseller and User level; a reseller has Reseller and User level; a user has User
  level. The top bar shows only the levels the account has.
- Username: 4 to 8 characters, a lower-case ASCII letter first, then lower-case ASCII letters or digits. It is
  also the name of the system user. Refused as well: a name on the list of reserved names (system and service
  accounts such as root, panel, mysql, postfix, dovecot, named), and a name the system already has as a user or
  a group. A name is never changed before it is checked (no trimming, no lower-casing).
- A package belongs to the account that made it and has a kind (reseller or user). Admins make reseller packages,
  resellers (and admins at Reseller level) make user packages. Its name is 1 to 32 ASCII letters, digits, `_` or `-`,
  unique per owner and kind. Limits: bandwidth, disk space, domains, subdomains, e-mail accounts, forwarders,
  mailing lists, autoresponders, MySQL databases, domain pointers, FTP accounts; each a whole number from 0 to
  2147483647, or empty for unlimited. Ticks for anonymous FTP, CGI, SSL, SSH, DNS control; reseller packages add
  IPs, SSH for users, share server IP, personal name servers (none, 2 IPs, 3 IPs). Milestone 1 stores and shows
  the limits; each is enforced when its feature is built.
- An account gets a copy of its package's limits when the package is given. Modify gives another package or sets
  the limits by hand. An account can only be given a package of the right kind that belongs to the account giving
  it. A package that an account still names cannot be deleted.
- Who may do what:
  - An admin creates admins and resellers, sees every account, and may suspend, unsuspend, delete or set the
    password of any account but its own (own password: User level). At least one admin that is not suspended
    always remains. An admin that still has accounts under it cannot be deleted.
  - A reseller (or an admin at Reseller level) creates users and may see, suspend, unsuspend, delete, modify or
    set the password of the users it created, and of no other account.
  - A user changes its own password, giving the current one, and nothing else.
  - While the account that created a user is suspended, that user is kept out too; when the creator is
    unsuspended, users that were suspended on their own stay out. This reaches users only: a reseller or an admin
    is kept out by its own suspension alone, so suspending an admin does not shut out the resellers and admins it
    made. Deleting a reseller deletes its users first, one by one.
  - The role, the creator and the owner of anything new come from the session, never from a submitted field. A
    request that names one account the session may not touch is refused as a whole and changes nothing.
- A suspended account, and every user whose creator is suspended, cannot sign in and its open sessions stop
  working at the next request. Suspension lives in the panel's database only; locking the system user comes with the
  first feature that could be used without the panel (SSH, FTP).
- Every account change runs under one lock in `panel-web`, so two requests cannot race each other.

### Signing in

- Passwords: 12 or more characters (counted as Unicode characters, any characters allowed) and at most 1024
  bytes. Stored as PBKDF2-HMAC-SHA256 from Go's standard library (crypto/pbkdf2), 600,000 rounds, 16 random salt
  bytes, in the form `pbkdf2-sha256$<rounds>$<salt>$<hash>`, compared in constant time. A sign-in for a name that
  does not exist hashes all the same, so the answer takes as long. The system user gets no password at all.
- Sessions: a fresh random 32-byte token at every sign-in, in a cookie (HttpOnly, SameSite=Lax, path /); the
  database keeps only its SHA-256. A session ends after 60 minutes without a request, on sign-out, and when the
  account's password is set, the account is suspended or the account is deleted. Every request looks the session's
  account up again, with its creator.
- After 10 failed sign-ins from one address within 10 minutes, that address is refused for an hour, also with the
  right password. The address is the one the connection comes from; forwarding headers are ignored.
- First run: while no account exists, `panel-web` writes a random setup code to the file
  `/var/lib/server-panel/setup-code` (readable by root and `panel` only) and names the file in its log. The
  first-run form asks for it. The check that no account exists and the creation of the first admin are one step;
  once an account exists, `/first-run` answers 404 and the file is removed.
- Lost admin password: `panel-web set-password <username>` on the server itself reads a new password from
  standard input. It works for whoever can write the database (root and `panel`); anyone else gets an error.
- Every change is a POST; net/http's CrossOriginProtection refuses cross-site POSTs. Request bodies are capped
  (http.MaxBytesReader, 64 KiB).
- `panel-web` listens on 127.0.0.1:2222 unless told otherwise with `-listen`, and serves plain HTTP in this
  milestone; it logs a warning when it serves plain HTTP on another address. TLS and a hostname of its own for
  the panel must exist before the first site is hosted (a hosted site on the same hostname would receive the
  panel's cookie).

### The root service

- Two programs: `panel-web` runs as the system user `panel` and holds everything above; `panel-root` runs as root
  and holds only the operations below. `panel-web` cannot change the system in any other way.
- `panel-root` listens on the Unix socket `/run/server-panel/root.sock`. The folder belongs to root and group
  `panel` with mode 0750, the socket is created with mode 0660. At start `panel-root` looks up the uid of `panel`
  and stops if there is none. For every connection it reads the caller's uid from the kernel (SO_PEERCRED,
  syscall.GetsockoptUcred) and refuses any uid but that of `panel`, root included.
- One request per connection: one line of JSON, at most 4 KiB, unknown fields refused, 5 seconds to send it,
  answered with one line of JSON (`{"ok":true}` or `{"ok":false,"error":"..."}`). `{"ok":true}` only when the
  system is in the state asked for.
- Operations: `create_user` and `delete_user`, each with the one field `username`. One at a time (one lock), each
  written to the log with its outcome.
- The root service checks again, whatever the web part checked: the username rule with the reserved names;
  `create_user` only when the system has no user and no group of that name and `/home/<name>` does not exist;
  `delete_user` only for a system user that is a member of the group `panel-accounts`, which only `create_user`
  puts users into, so it never touches a user the panel did not make. `delete_user` for a name the system does
  not have answers ok (nothing left to do), so a half-done delete can be repeated.
- It runs exactly `/usr/sbin/useradd --create-home --home-dir /home/<name> --shell /usr/sbin/nologin --user-group
  --groups panel-accounts -- <name>` and `/usr/sbin/userdel --remove -- <name>`, with an argument list, never
  through a shell, with an empty environment but `LANG=C` and a fixed `PATH`.
- Keeping database and system in step: creating writes the account row marked "not finished", asks for
  `create_user`, then clears the mark; if `create_user` fails the row is removed again. A "not finished" account
  cannot sign in and is shown as such in the lists, where it can be deleted. Deleting marks the row "not
  finished", asks for `delete_user` and removes the row after it; each step can be repeated. When `panel-web` starts it clears away every
  account still marked "not finished" the same way (a refusal by the root service means the system user is not
  the panel's, and only the row goes), so a crash during first run opens first run again.
- The client tells a refusal by the root service apart from a root service it cannot reach, so a name the system
  already has is shown as an error next to the username field.
- Installed by files, not by hand: a sysusers.d file makes the user `panel` and the group `panel-accounts`; the
  units use RuntimeDirectory (the socket folder) and StateDirectory (`/var/lib/server-panel`, the database
  `panel.db`). The root unit is restricted with systemd's sandboxing directives as far as useradd and userdel
  work under them; the list that holds is found by running them in the try-out container.

### Code

- Go module `serverpanel`; `tools/go` runs the toolchain from `.toolchain/` with its caches inside the project.
- `cmd/panel-web`, `cmd/panel-root`: flags and wiring only.
- `internal/rootapi`: the operations both sides share (names, request and answer, the username rule with the
  reserved names) and the client (`Client.CreateUser(ctx, username) error`, `Client.DeleteUser(ctx, username)
  error`). `internal/rootservice`: the socket server, the caller check and the operations.
- `internal/accounts`: accounts, packages, the rules above as pure functions, the SQLite store, and the service
  that ties them to the root service through a two-method interface of its own.
- `internal/signin`: password hashing, sessions, the failed-attempt block, the setup code.
- `internal/web`: the page frame, the pages per feature, templates, `static/patternfly` (the stylesheet and
  fonts), embedded in the program.
- `deploy/`: the sysusers.d file, the systemd units and a Containerfile that builds an Ubuntu 26.04 machine with
  systemd to try the panel in.
- SQLite: one database file, foreign keys on, a busy timeout, opened by `panel-web` only.
- Tests: the rules and the username rule as table tests; the store against a temporary database; the account
  service with a stand-in root service that fails at each step; the root service's checks with a stand-in for the
  commands and hostile requests (too long, unknown field, wrong caller); pages through net/http/httptest with a
  table of role, route and target account; one end-to-end run in the container that creates and deletes a real
  system user through the web pages and talks to the socket as another user.

### Changed after the critics (2026-12-10)

- `lock_user` and `unlock_user` are gone: `usermod --unlock` refuses an account without a password, and a lock
  protects nothing while no SSH or FTP exists. Suspension is in the database only for now.
- A setup code guards first run; first run is one step in the database; `panel-web set-password` exists.
- `panel-web` listens on the loopback address unless told otherwise.
- Reserved names, names of existing groups and an existing home folder are refused.
- "Not finished" accounts and a repeatable delete keep database and system users in step.
- Sessions end on password change, suspension and deletion; sign-in takes equally long for unknown names.
- The root service takes one request at a time, with a deadline, an empty environment and a log line each.
- Noted for later, not built: useradd gives a deleted user's uid to the next user, which matters once accounts
  own files outside their home folder. (An earlier note here said `userdel --remove` removes a user whose
  processes still run. That was the container lacking CAP_SYS_PTRACE: with it, as on a real server, userdel
  refuses, and the root unit keeps that capability for this reason.) Also for later: a time limit on useradd and userdel; a cap on the number of accounts the root service will make; a brake per
  username next to the one per address.

### As built (2026-12-10, awaiting Chris's review)

Built by agents in two stages, about 11,400 lines of Go with tests. The try-out runs in the container
`server-panel-try` (`deploy/try-out/start.sh`), at http://server-panel.dev.internal:2222; `deploy/README.md` has
the five install commands for a real Ubuntu 26.04 server.

Choices the agents made where the plan was silent:

- Packages belong to the admin or reseller that made them, so a second admin does not see the first admin's
  reseller packages and has to add its own before it can create a reseller.
- A reseller or user cannot be created without a package. An account whose limits were then set by hand shows
  "Custom". An admin has no limits.
- Lists show name, one middle column and a status label (Active, Suspended, Not finished). A user whose creator
  is suspended still shows Active there, although it is kept out.
- Creating a reseller or user answers with the "created" page directly (no address of its own); creating an admin
  goes back to the list.
- Status codes: a form shown again 422, not allowed 403, blocked address 429, a failure of the panel 500 with the
  cause in the log only.
- The session cookie is `panel_session`, without Secure (plain HTTP in this milestone) and without an expiry (the
  60 idle minutes are kept on the server). After changing the own password the person signs in again.
- The failed-sign-in block is kept in memory (a restart forgets it) and a successful sign-in does not reset the
  count. Sign-ins are checked one at a time (about four a second).
- The root service reads its request with encoding/json/v2, because v1 accepts repeated and case-variant keys.
- The root unit keeps CAP_CHOWN, CAP_DAC_OVERRIDE, CAP_FOWNER and CAP_SYS_PTRACE and may write /etc, /home and
  /var/mail; `systemd-analyze security` gives it 2.0 and the web unit 1.1. It allows only AF_UNIX, which also
  shuts out the netlink socket useradd uses for audit records. Open for Chris: keep that, or allow AF_NETLINK and
  CAP_AUDIT_WRITE so account creation reaches the audit log.
- `panel-web.service` requires `panel-root.service`: stopping the root service stops the web program, and it stays
  stopped until started again.
- The try-out container needs `--cap-add=SYS_ADMIN,NET_ADMIN,SYS_PTRACE`, or systemd inside skips the sandboxing.

Changed after the breakers (28 breaker runs on the 14 rules, then re-runs of the broken ones):

- A POST that gives a field twice (other than the ticked rows) or carries fields in its address is refused whole
  (400). Before, a second username in the same form went by unchecked.
- A password that is not valid UTF-8 is refused. Before, every invalid byte counted as one character.
- A POST whose Origin or Referer names another host is refused whatever Sec-Fetch-Site says, next to net/http's
  own check, which lets a request without Sec-Fetch-Site and Origin pass.
- Deleting marks the account "not finished" before the system user is removed, so a panel that stops halfway
  clears the account at its next start. A refusal by the root service takes the mark off again.

Changed after the first verifier round:

- A create or delete asked of the root service no longer ends with the browser's request (it waits up to 30
  seconds on its own). Before, a browser that hung up during a create left a system user without an account.
- A create that gets no answer from the root service is undone with `delete_user`; if that fails too, the row
  stays "not finished" for the next start.
- Suspending an account ends the sessions of the users it created at once. Before, such a session came back when
  the account was unsuspended before the user asked for the next page.
- The username `create` is reserved (it is the address of the create forms).

Checked: 28 breaker runs on the 14 rules plus 9 re-runs (about 2,575 attempts; results in the session). Rules 6, 9,
12, 13 and 14 were reported broken at first. Rule 6's was a breaker reading "user" as any account. The others were
fixed and held in their re-runs, except rule 13 from the hostile angle: its last report is an Origin with the
panel's own host and port under https, accepted because only host and port are compared. Left as it is: nothing
else can serve on the panel's port, and a scheme check would refuse every POST once TLS ends in front of the
panel. A first verify round (three verifiers) failed on two findings, fixed above; the second round passed.

Known limits, not built:

- When the panel starts and the root service refuses to remove a half-deleted account's system user (it still
  runs a process), the row goes and the system user stays. Nothing in this milestone runs processes as an account.
- A system user removed outside the panel leaves its account able to sign in; a home folder left without a user
  blocks that name; a useradd killed halfway leaves a user the panel cannot create again or remove.
- Deleting an account whose system user still runs a process shows the failure page (userdel refuses).
- When the root service hangs, a create holds every other account change for up to 60 seconds (30 for
  `create_user`, 30 for the `delete_user` that undoes it) and can leave a "not finished" row whose system user
  exists; deleting that row from the list, or the next start, removes both.
- `delete_user` checks the username rule first, so it refuses a reserved or malformed name even when the system
  has no such user (rule 3 says ok for a name the system does not have).
- No brake on wrong current passwords at /user/password; no cap on accounts; no time limit on useradd and userdel.
- Behind a reverse proxy on the same machine every visitor would share one address for the sign-in block.
- No small-screen layout; the confirm dialog was only seen through its script fallback (Chromium 124).

## Milestones 2 to 11 (roadmap, 2026-12-10, Claude's proposal within Chris's decisions)

Each milestone gets its own plan section below this one before it is built, then rules, breakers and a verifier.

2. Panel-only pages: HTTPS for the panel, two-step sign-in, signed-in devices, "Keep me signed in", Sign in as,
   comments, editing a package, search, sorting and paging of lists, messages and tickets at all levels, welcome
   messages, Administrator settings, the activity log, API tokens, notification channels.
3. Domains and the web server: Apache and PHP-FPM, domains, subdomains, domain pointers, redirects, error pages,
   directory password protection, mime types, handlers, PHP settings and versions, site logs, the IP pages, and
   the Domain and IP fields of the create forms.
4. DNS: BIND zones, DNS administration, DNS and MX records, name servers.
5. Files and FTP: the file manager and ProFTPD accounts.
6. Databases: MariaDB databases and their users.
7. E-mail: Exim and Dovecot, mail accounts, forwarders, autoresponders, vacation messages, catch-all, spam
   filters, and the mail the panel itself sends (lost password, notifications, copies of messages).
8. Certificates: own certificates, requests, Let's Encrypt with renewal.
9. Backups, cron jobs and deployments: site and admin backups with their storage, cron, git deployments, source
   control.
10. Server care and usage: firewall, operating-system updates, SSH keys, services, panel updates, logs, usage
    accounting against the package limits, the statistics pages.
11. Monitoring: every page of round 6.

What holds for all of them (Claude's proposal):

- The panel's database holds what is wanted; the root service makes the system match it. A root operation has a
  name and fixed fields, checks every field again, writes configuration from its own templates (never text or a
  path handed over by the web part), has the software check the result (`apachectl configtest`, `named-checkconf`
  and the like) before it reloads, and puts the old file back when the check fails.
- Work inside an account's home folder is done as that account's system user, never as root.
- The software is installed by the install step in `deploy/` (a fixed package list), not by the running panel. The
  root service only configures it. Operating-system updates in milestone 10 are the one exception.
- A package limit is enforced by the milestone that builds its feature.
- Monitoring figures are collected by the panel itself (reading /proc and asking the services), kept in SQLite;
  no monitoring software is added.
- Sites are PHP or static sites under Apache; git deployments bring the files. No other runtimes.
- One Go package per feature under `internal/`; pages follow the drawings, with their text taken from the
  generator sources under /home/claude/figcraft/server-panel/generator/screens/.

## Milestone 2: panel-only pages (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: the panel answers over HTTPS on a hostname of its own and on no other name. Accounts sign
in with a second step from an authenticator app, stay signed in on a device when they ask to, and see and end
their sessions. Admins and resellers sign in as the accounts below them, keep comments on them, edit packages and
welcome messages, and find, sort and page through every list. Messages go down the levels and tickets go up, with
a count of what waits in the top bar. Administrator settings are stored, and the ones about signing in work at
once. Admins have an activity log, API tokens for a small JSON API, and a webhook for notifications. No server
software is installed, no mail is sent, and the root service gets no new operation.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- No level: sign in (001, now with "Keep me signed in on this device"), the code step (002), and a recovery-code
  step in the same card (not drawn).
- Admin level: Administrator settings (023), Message system (025), Support requests (026), one ticket (027),
  Activity (034), API tokens (036) with a Create token form (not drawn), Notifications (037), Edit reseller
  message (009) and the same page for the admin message that 007 links to, Send a message (the form of 065) from
  the three account lists, and one message (the page of 091).
- Reseller level: Edit user message (060), Send a message (065), Message all users (073), Contact server admin
  (074), Message system (075), Support requests (076), one ticket (077).
- User level: all of Password and sign-in (086), a two-step page behind its Change button (not drawn), Message
  system (088), Create a ticket (089), one ticket (090), one message (091).
- Added to milestone 1's pages: the search box, sortable column titles, the count with paging and the row menu
  (145) on the lists; "Send a message" above the account lists; "Sign in as" and the Comments card on the account
  pages (012, 063) and the Comments card on the created pages (010, 061); package names as links to an edit form
  (the form of 015 and 067 with the name fixed); the user menu (146) with Password and sign-in, Appearance and
  Sign out; the count of waiting messages in the top bar; the message in the corner (150, 151) after every action.
- Left out of these pages until their milestone: "Forgot your password?" on 001, the e-mail switch and "E-mail a
  copy of all messages to" doing anything (both are stored; mail is milestone 7); the bell (alerts, milestone 11);
  the alert and update ticks of 037 doing anything (milestones 10 and 11); the "What" links of 034 and its detail
  page 035 with steps, output and Stop (milestone 3, the first work with steps); "Keyboard shortcuts" in the user
  menu (the panel has none); "Customize" and "Send e-mail notification" on the create forms; the Domain, IP,
  bandwidth and disk figures everywhere, as in milestone 1.
- Differs from the drawing on purpose:
  - 086 and the device list show the address a session was last used from where the drawing has a town; a town
    needs an address database the panel does not have.
  - 023's second card loses "(saving restarts the panel)": nothing in it needs a restart.
  - 026 and 076: the text shown while tickets are off is not HTML. It is text in which
    `<a href="https://...">words</a>` becomes a link (see Messages and tickets); the helper line says so.
  - 036: a token belongs to an admin and can "Read everything" or do "Everything"; "Deploy example.com only" comes
    with deployments.
  - 037: under the e-mail switch stands "The server cannot send e-mail yet."
  - 009 and 060: the default texts lose the lines the panel cannot fill in yet (see Welcome messages), and the
    line "https://www.|domain|:2222" for good: the panel answers on its own hostname only.
  - Signing in as someone ends the own session; there is no way back but signing in again (see Sign in as).

### Routes

Every route below needs a session of its level unless it says otherwise. POST changes, GET shows.

- No level: `/sign-in` (as before), GET and POST `/sign-in/code`, GET and POST `/sign-in/recovery-code`; with any
  session POST `/appearance`.
- `/api/v1/accounts`, `/api/v1/accounts/{username}`, POST `/api/v1/accounts/{username}/suspend`, POST
  `/api/v1/accounts/{username}/unsuspend`: by API token only.
- Admin level: `/admin/settings`, POST `/admin/settings/administrator`, POST `/admin/settings/server`;
  `/admin/messages`, `/admin/messages/{number}`, POST `/admin/messages/delete`, POST `/admin/messages/copy-address`;
  `/admin/support`, `/admin/support/{number}`, POST `/admin/support/{number}/reply`, POST
  `/admin/support/{number}/status`, POST `/admin/support/options`; `/admin/activity`; `/admin/api-tokens`, GET and
  POST `/admin/api-tokens/create`, POST `/admin/api-tokens/revoke`; `/admin/notifications`, POST
  `/admin/notifications`, POST `/admin/notifications/test`; GET and POST `/admin/admins/welcome-message` and
  `/admin/resellers/welcome-message`, each with POST `.../welcome-message/reset`; POST `/admin/admins/message`,
  `/admin/resellers/message`, `/admin/users/message` (shows the form for the ticked rows) and POST
  `.../message/send`; POST `/admin/resellers/{username}/comments`; POST `/admin/resellers/{username}/sign-in-as`,
  POST `/admin/users/{username}/sign-in-as`; GET and POST `/admin/reseller-packages/edit/{name}`.
- Reseller level: GET and POST `/reseller/users/welcome-message`, POST `.../reset`; POST `/reseller/users/message`,
  POST `/reseller/users/message/send`; GET and POST `/reseller/message-all-users`; GET and POST
  `/reseller/contact-admin`; `/reseller/messages` with the same four routes as `/admin/messages` plus POST
  `/reseller/messages/{number}/reply`; `/reseller/support` with the same five routes as `/admin/support`; POST
  `/reseller/users/{username}/comments`, POST `/reseller/users/{username}/sign-in-as`; GET and POST
  `/reseller/user-packages/edit/{name}`.
- User level: `/user/password` (as before, now the whole page), GET and POST `/user/two-step`, POST
  `/user/two-step/start`, POST `/user/two-step/off`, POST `/user/two-step/recovery-codes`, POST
  `/user/devices/sign-out`, POST `/user/devices/sign-out-others`; `/user/messages` with the same routes as
  `/reseller/messages`, GET and POST `/user/messages/create`.
- `{number}` is 1 to 9 ASCII digits without a leading zero; anything else is 404. `{name}` is a package name by
  milestone 1's rule. A number, name or username the session may not touch gets the same 403 as one that does not
  exist.
- The Message system is at an account's highest level only: `/admin/messages` for an admin, `/reseller/messages`
  for a reseller, `/user/messages` for a user; the other two answer 403. `/reseller/contact-admin` is for
  resellers only (an admin has nobody above). The home pages link only what works for the account. Support
  requests is not under this rule; it goes by level like every other page: an admin answers the resellers'
  tickets on `/admin/support` and the tickets of users it created on `/reseller/support`.
- A refused form is shown again as in milestone 1: 422, the reason under its field, nothing stored. Milestone 1's
  status codes stay; new are 421 from the host rule and 401 from the API.

### Texts that people type (one rule for every free text of this milestone)

- A one-line text is valid UTF-8 without control characters (U+0000 to U+001F, U+007F to U+009F) and not made of
  spaces only. A text of several lines is the same with line feeds allowed; CR LF, which browsers send, is stored
  as a line feed, and a lone CR is refused. Length is counted in Unicode characters. Nothing is trimmed.
- Lengths: an API token's name 1 to 64; a subject 1 to 200; a message, a reply and a welcome message 1 to 5000; a
  comment 0 to 2000; the text shown while tickets are off 0 to 500, on one line. Milestone 1's cap on the request
  body still holds, so a text of mostly non-ASCII characters can reach that cap first (413).
- Every such text is stored as typed and shown through html/template's escaping, with line breaks kept by CSS.
  None is ever written out as HTML, put into a file name, a command or a header.
- An e-mail address follows milestone 1's rule. A hostname is 1 to 253 bytes in two or more labels joined by
  dots; a label is 1 to 63 of a-z, 0-9 and `-`, not beginning or ending with `-`; the last label holds a letter
  (so it is no IP address); lower-case only, not lower-cased for the person; no dot at the end.

### HTTPS and the panel's hostname

- `panel-web` serves HTTPS and nothing else; the plain-HTTP mode and its warning go. It still listens on
  127.0.0.1:2222 unless told otherwise. `deploy/` gets the drop-in `listen-on-all-addresses.conf` (`-listen :2222`)
  as a step of its own in the README, so opening the panel to the network is something the installer does.
- The hostname is the setting "Server's hostname". It is set on Administrator settings or with `panel-web
  set-hostname <name>` on the server (for whoever can write the database; `panel-web` must be restarted after it).
  The system's own hostname is not touched.
- The host rule, first of all guards, static files included: the Host header without its port, ASCII letters
  lower-cased, must equal the hostname, or the previous hostname while one is kept (next point). `localhost`,
  `127.0.0.1` and `[::1]` are taken as well, but only on a connection that arrived at a loopback address of the
  server (http.LocalAddrContextKey). Any other request gets 421 with one plain line, and no cookie is read or set.
  While no hostname is set the panel answers under the loopback names only, so first run goes through the SSH tunnel
  of milestone 1 or after `set-hostname`.
- A hostname saved on the page cannot shut the admin out. The name the panel answered on until then is kept as
  the previous hostname (a setting that is not shown), and the host rule takes both. The first sign-in of an
  admin under the new name proves that the name reaches the panel and removes the previous one. Until then
  Administrator settings shows a warning with both names and a link to the new one. Another change before that
  keeps the same previous name. Once a hostname is set the page takes no empty one. `set-hostname` on the server
  sets the name outright and removes the previous one.
- Why: a cookie is not kept apart by port (RFC 6265 section 8.5), so a panel opened as
  `https://customer-domain:2222` would hand its cookie to that customer's site. For milestone 3, recorded here: the
  panel's hostname, and its previous one while kept, can never be a domain, subdomain, pointer or alias of an
  account.
- Cookies: `__Host-panel_session`, `__Host-panel_signin` and `__Host-panel_device`, each Secure, HttpOnly,
  SameSite=Lax, Path=/, without Domain. The prefix keeps a site on a neighbouring name from planting a cookie of
  that name for the panel.
- Certificate files live in `/var/lib/server-panel/tls/` (mode 0700, files 0600, owner `panel`). `panel-web`
  always holds a pair it makes itself, `self-signed.pem` and `self-signed.key`: ECDSA P-256, valid from one hour
  ago for 365 days, a random 128-bit serial, for the names hostname (when set), previous hostname (while kept),
  `localhost`, 127.0.0.1 and ::1, for server authentication only. It is made again when missing, unreadable, for
  other names than wanted, or within 30 days of its end; that is looked at when the panel starts, once a day and
  when the hostname is saved. The one in use sits in an `atomic.Pointer`, so a connection gets the old or the new
  one whole. Browsers warn about it until milestone 8 brings Let's Encrypt.
- A pair put there by the server's owner, `cert.pem` and `key.pem`, is read at start only. Which of the two a
  connection gets is decided for every connection in `tls.Config.GetCertificate` (`Certificates` left empty): the
  owner's when it loaded, is valid at that moment and is valid for the name the client asks for
  (`ClientHelloInfo.ServerName`, `VerifyHostname`); the self-signed one in every other case. So when the owner's
  certificate runs out, or the hostname changes to a name it does not cover, or the client asks for `localhost`
  or for no name, the self-signed one answers, without a restart. An owner's pair that does not load is named in
  the log at start with the reason; one that has run out, at start and once a day.
- TLS settings are Go's defaults (TLS 1.2 and up).
- A POST that carries Origin must carry exactly `https://` plus its own Host; one that carries Referer must begin
  with that and `/`. This closes what milestone 1 left open under rule 13.
- Every answer carries `Content-Security-Policy: default-src 'self'; frame-ancestors 'none'; base-uri 'none';
  form-action 'self'`, `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`; every answer but a
  static file also `Cache-Control: no-store`. The templates have no inline script or style to break under it.
- No Strict-Transport-Security header: it would bind every port of the hostname, and what Apache answers on that
  name is milestone 3's to decide.

### Signing in

- The brake: milestone 1's block per address stays, with its count taken from Administrator settings; the window
  and the length of the block keep milestone 1's values. With "Prevent 127.0.0.1 from being blacklisted" ticked,
  failures from loopback addresses are not counted. New beside it is the same brake per account, with the same
  three numbers, for wrong second-step codes, wrong recovery codes and wrong current passwords (on
  `/user/password`, the two-step forms and Create token): while it holds, those forms and the code step answer 429
  for that account. Both brakes are kept in memory.
- Sessions: the cookie holds a fresh random token as before; the row also holds a public id (16 random hex
  characters) for the device list, a device label, the address of the last request, whether it is kept, and for
  whom it acts. Without "Keep me signed in" the cookie has no end date and the session ends after the setting
  "Session timeout" without a request. With it the cookie has Max-Age of 30 days and the session ends 30 days
  after the sign-in, however much it is used. Everything that ended a session in milestone 1 still does.
- The device label is "Firefox on Linux": one of Edge, Opera, Firefox, Chrome, Safari, curl or "Browser", and one
  of iPhone, iPad, Android, Windows, macOS, Linux or nothing, picked from the User-Agent header by fixed words.
  Nothing of the header itself is stored or shown.
- Signed-in devices (086) lists the account's sessions: the label (with "(this device)"), the address, and "Now"
  or the moment of the last request. The row menu signs that session out; "Sign out everywhere else" ends every
  other session of the account and takes the trust from every other device. A session is named by its public id
  and can only be ended by its own account; an id of someone else's session changes nothing.
- Two-step sign-in is TOTP by RFC 6238 with HMAC-SHA-1, 6 digits and steps of 30 seconds, from crypto/hmac. The
  key is 20 random bytes, shown as 32 base32 characters without padding and as a link
  `otpauth://totp/Server%20Panel:<username>?secret=<key>&issuer=Server%20Panel`. html/template writes
  `#ZgotmplZ` for an address of that scheme, so this link is the one value a template gets as `template.URL`; it
  is put together from the key the panel made and the session's username, which hold ASCII letters and digits
  only. A code is accepted for the step of now, the one before and the one after, compared in constant time, and
  no step at or before the last accepted one of that account is accepted again. A typed code is 6 ASCII digits
  once its ASCII spaces are taken out.
- Used once, also by two requests at the same moment: accepting a step is the one statement `UPDATE two_step SET
  last_step = ? WHERE username = ? AND last_step < ?`, and the code counts only when that changed a row. A
  recovery code is marked used, and a pending sign-in removed, the same way: one statement, and the sign-in goes
  on only when it changed a row.
- Recovery codes: 10 per account, each 10 characters of a-z and 2-7 from crypto/rand, shown once as two groups of
  five with a hyphen, stored as SHA-256, each good for one sign-in. Typed, the hyphen and spaces are taken out and
  the rest must match as shown.
- Turning it on (`/user/two-step`): "Set up" (POST `.../start`) makes a key that does nothing yet and shows it;
  the form then takes the current password and a code of that key. Right: two-step is on, every other session of
  the account ends, every device loses its trust, and the answer shows the recovery codes. Turning it off and
  making new recovery codes each take the current password and a code (or, for off, a recovery code). The card on
  086 shows On or Off, "Authenticator app" and "8 of 10 left".
- The forms where an admin or reseller sets another account's password (017, 068) get the tick "Turn off two-step
  sign-in as well"; `panel-web two-step-off <username>` does it on the server. That is the way back for someone who
  lost phone and recovery codes. The tick works for resellers and users only: with an admin's username the whole
  request is refused (422, nothing set), so an admin's two-step is turned off by that admin or on the server.
  Another admin may still set its password (milestone 1's rule 10, and 017's "For a user, reseller or admin"),
  but that does not get it past the second step of an admin who has two-step on.
- Signing in with two-step on: the right password makes no session. It makes a pending sign-in (cookie
  `__Host-panel_signin`, a random token whose SHA-256 is stored with the username and the "keep" choice) that
  lasts 5 minutes and 5 wrong codes, and sends the browser to `/sign-in/code`. There a right code, or a recovery
  code on `/sign-in/recovery-code`, begins the session, after the account is looked up again as milestone 1's
  rule 4 has it. A wrong one answers 422 and counts for both brakes. Without a pending sign-in both pages send
  back to `/sign-in`.
- Devices: at a sign-in that succeeds the browser gets `__Host-panel_device` when it has none (a random token,
  Max-Age 365 days; the database keeps its SHA-256 per account with first and last sign-in). "Trust this device
  for 30 days" on 002 marks that device for that account, and for those 30 days the right password alone signs in
  from it. Trust ends as said above and when the account's password is set. A sign-in with no known device of
  that account is a sign-in "from a new device" (see Notifications). Devices unused for 365 days are forgotten.
- The key of two-step is stored readable in the database: whoever reads the file `panel.db` reads the keys, as
  with any server that checks TOTP. The file stays readable for `panel` and root only.

### Sign in as

- Who: at Admin level an admin signs in as any reseller or user, never as an admin (it would end no session and
  ask no second step, so the other admin would not notice); at Reseller level an admin or
  reseller signs in as a user it created. The account must be one that could sign in itself (finished, not kept
  out). An acting session cannot sign in as anyone.
- What happens: the person's own session ends, a session of the other account begins that records for whom it
  acts and at which level, and the cookie is replaced. It is never "kept". The top bar shows
  "hostco (by chris)". Sign out leads to the signed-out page; to work as oneself again one signs in again. A way
  back inside the browser would let any script that ever ran in the lower account's pages climb to the admin.
- An acting session does what the account itself can, except everything under `/user/password`, `/user/two-step` and
  `/user/devices` (403). Every POST of it that changed something is written to Activity (see there), and opening a
  message or a ticket does not mark it read or seen. It asks for no second step. It shows in the account's device
  list as "chris, signed in as you" and can be ended there.
- It stops at the next request when either account's sessions end (password set, suspension, deletion), when
  the person uses "Sign out everywhere else" in a session of its own, or when the person may no longer sign in as
  that account. Signing out one single other session of the person does not end it: an acting session is a
  session of its own.

### Lists

- Every table of this milestone and of milestone 1 takes from its address: `q` (up to 64 characters), `sort` (one
  of that table's column keys), `desc=1`, `page` (from 1) and `per` (10, 20, 50 or 100; 20 when not given). The
  device list and the two tables of the Message system are left out of this; they show everything, newest first.
  A value outside this counts as not given; a page past the end shows the last one. These are read on GET only
  and never become part of an SQL text: the rows the session may see are fetched as in milestone 1 and searched,
  sorted and cut in Go.
- Search looks at one column per table (the username, the package's name, the subject, the token's name, "What")
  and finds the rows that contain the typed text there, ASCII letters compared without case. A column title sorts
  by that column, a second click turns it around; without one the order is milestone 1's, or newest first where
  rows have a moment. The toolbar shows "1 - 20 of 318" with previous, next and the per-page choice.
- The row menu (145) holds what the list's buttons and the account page do, for that one row: Modify, Sign in as
  this reseller or user, Suspend or Unsuspend, Send a message, Delete (through the list's confirm dialog). A row
  shows only the entries its list has: no Modify for admins or at "Show all users", no Sign in as for admins.
- After a POST that worked the browser is sent on with `?notice=<key>`, and the page shows the message of that key
  in the corner (150). The keys and their texts are a fixed table in the program; an unknown key shows nothing. A
  refusal is shown as in milestone 1, on the page itself with 422 (151).
- The user menu (146): Password and sign-in, "Appearance: light" or "Appearance: dark" (POST `/appearance` turns
  it around; stored per account; dark is PatternFly's class `pf-v6-theme-dark` on the html element), Sign out.
- The top bar counts what waits (see Messages and tickets) and links to the account's Message system.

### Comments and editing a package

- A comment is one text per account. It is read and saved on the account's page by whoever may modify that account
  there (an admin for a reseller, the creator for a user). It is shown to nobody else, not to the account itself
  and not through the API.
- Editing a package: its owner changes the limits by milestone 1's rules; the name cannot be changed, because
  accounts name their package by it. Saving gives the new limits to every account that names the package, in the
  same database transaction. Accounts with limits set by hand are not touched.

### Welcome messages

- One text per creator and kind: admin and reseller (the admin's own, at Admin level), user (at Reseller level).
  Subject and message follow the text rule. "Reset to default" removes the stored text, and the default applies.
- Words between bars: `|username|`, `|email|`, `|package|`, `|bandwidth|`, `|quota|`, `|vdomains|`, `|nemails|`,
  `|ips|` (from the new account and its limits, an empty limit as "unlimited"), `|panel|` (`https://` hostname
  `:` port, or "the panel" while no hostname is set) and `|password|`, which always becomes "(not shown)": the
  panel keeps no readable password. Each is replaced once, and a replaced value is not looked through again. A
  word between bars the panel does not know stays as typed; `|domain|` and `|ip|` become known in milestone 3.
- Defaults: the drawn texts without their Password, Domain and "Once your domain resolves" lines, with the link
  line "To sign in, follow this link: |panel|" and the user subject "Your account is now ready for use."; the
  admin message is the reseller one without its limits.
- Until mail exists, creating an account puts its welcome message into the new account's Message system, from the
  creator. When that fails the account stays and the created page says the message was not stored.

### Messages and tickets

- Messages and tickets share one counter that never gives a number twice (SQLite AUTOINCREMENT), shown with 9
  digits. Priority is low, medium or high; a missing priority is refused like any other value. The forms always
  send one, with Medium chosen at first.
- A message goes down or sideways and cannot be answered. At Admin level an admin sends to any finished account
  but itself, picked on the three lists; at Reseller level an admin or reseller sends to users it created, picked
  on the list, or to all of them with "Message all users" (refused when it has none). One name the sender may not
  write to refuses the whole request. The ticked names travel in the form and are checked again when it is sent.
- A message is stored once, with one copy per recipient. A recipient sees number, subject, sender ("The server"
  for the panel's own, which starts in milestone 10) and moment, opens it and deletes its own copy; with the last
  copy the message goes. The sender's name is stored as text; the sender keeps no list of what it sent.
- A sender has at most 100 messages of the last 24 hours in the database, counted there by its name, whatever the
  number of recipients; the next one is refused with 429 and stores nothing. Welcome messages are not counted
  (each needs a new account).
- A ticket goes up: from a user to the account that created it (a reseller, or an admin, who finds it at Reseller
  level; nobody else reads it, other admins included), from a reseller to the admins together (any admin reads
  and answers). An admin has nobody above and no tickets of its own. A sender has at most 20 open tickets,
  and a ticket at most 200 entries.
- The sender sees its tickets on its Message system (open ones; "View closed tickets" is the same table with
  `?closed=1`), opens one and replies while it is open. The side above sees them on Support requests, replies
  with the status to leave it in (open or closed), or sets the status without a reply; a closed ticket takes
  replies from above only. Own entries are headed "You". Nobody deletes a ticket; it goes with its sender's
  account.
- Ticket options belong to the side that answers: one set for all admins, one per account at Reseller level.
  While "Ticket system enabled" is off, the people below see the text instead of the form on Create a ticket and
  Contact server admin, a new ticket is refused, and open tickets can still be answered. In that text
  `<a href="U">W</a>` becomes a link when U begins with `https://` or `http://` and holds no quote, space or angle
  bracket and W holds no angle bracket; the link is written by the template with U and W escaped. Everything else
  is shown as typed.
- "E-mail a copy of all messages to": per account, a tick and an address (required when ticked), stored only.
- What waits for an account: its unread message copies, its own tickets whose newest entry is not its own and not
  yet seen, and the open tickets it may answer whose newest entry it has not seen. For tickets to the admins, seen
  by one admin is seen by all.
- Opening a message or a ticket marks it read or seen, except from an acting session. That is the one thing a GET
  changes in this milestone, beside keeping the session alive.

### Administrator settings

Stored as rows of key and value, read at start and kept in memory; a save writes all fields of its card or none.
Any admin may save. Each field with its rule, its value on a fresh install, and when it starts to matter:

- First card: notify admins when a service goes down (on; 10), overselling (off; 10), suspend a reseller over its
  bandwidth (off; 10), resellers may back up their users (on; 9), update the panel automatically (off; 10),
  backups for users under N % disk usage, 0 to 100 (60; 9).
- Server's hostname: the hostname rule, or empty (empty; now, see HTTPS). NS1 and NS2: the same (empty; 4).
- Timeout in seconds, 1 to 3600 (20; 5, with the first long requests). Session timeout in minutes, 5 to 1440 (60;
  now). Max file upload size in bytes, 1 to 2147483647 (10485760; 5). Apache log backups to keep, 0 to 99 (3; 3).
- Automatic lost password recovery (on; 7). Blacklist IPs after N failed sign-in attempts, 3 to 100 (10; now).
  Prevent 127.0.0.1 from being blacklisted (off; now). Warn admins at N % partition usage, 1 to 100, checked
  every hour, day or week (90, day; 10).
- A number is ASCII digits only, without sign, space or leading zero. Saving a hostname makes the self-signed
  certificate anew. The old name keeps answering until an admin has signed in under the new one (see HTTPS), and
  the page says so before saving.

### Activity

- An entry has what was done, for whom, who started it, when, how long it took and how it ended (running, done,
  failed). "What" is a fixed phrase of the program with a checked name in it, never text someone typed, except an
  API token's name, which is shown escaped like every text.
- Written for: creating and deleting an account, suspending and unsuspending, setting another account's password,
  modifying an account, adding, changing and deleting a package, saving either card of Administrator settings,
  signing in as someone, creating and revoking an API token, turning two-step on or off. An action on several
  ticked accounts writes one entry each.
- From an acting session every other POST that changed something is written as well (a message sent, a ticket
  made, answered or given a status, ticket options, a comment, a welcome message, the copy address, a message
  deleted, the appearance), so "chris as hostco" stands in the log for whatever hostco's users see as coming from
  hostco. Every POST route has its phrase in one table of the program; the guard that lets the acting session in
  writes the entry when the handler wrote none.
- "For" is the account acted on or "Server". "Started by" is the username, "chris as hostco" from an acting
  session, "chris (token Deploy from CI)" through the API, or "Panel" for what the panel does by itself.
- Entries are written by the page or API handler around the call, so `accounts` does not know the log. An entry
  still running when the panel starts is set to failed. Entries older than 365 days are removed at start and once
  a day.
- The page is for admins: search on "What", choices for "For", "Started by" and "Result" from the values that
  occur, paging as every list. Why something failed stays in the server's log until 035 is built.
- The log lives in the web part's database, so it is a record for honest use, not proof against someone who took
  over `panel-web`; the root service's own journal lines remain the record of what was done as root.

### API tokens

- Only admins have tokens. Create token takes a name, what it can do (read everything, or everything), when it
  ends (30, 90 or 365 days, or never; 90 when not given) and the current password. An admin has at most 20.
- The token is `spt_` and 64 hex characters from 32 random bytes, shown once in the answer to the form; the
  database keeps its SHA-256. The row menu revokes it. An ended token stays listed, marked "Expired".
- A request under `/api/` is taken by its header `Authorization: Bearer <token>` alone; cookies are not looked at
  there. The token must be known and not ended, and its owner at that moment a finished admin that is not
  suspended. It acts as its owner at Admin level, through the same service methods and rules as the pages.
  Tokens are not ended by a password change (they are credentials of their own, listed on the page).
- Answers are JSON. `GET /api/v1/accounts` (optional `role=admin|reseller|user`) and
  `GET /api/v1/accounts/{username}` give username, role, creator, email, package, suspended and not_finished, and
  never a password hash or a comment. The two POSTs set the suspended mark to what their name says (no turning
  around) and need a token that can do everything; a read token gets 403.
- Statuses: 401 for a missing, unknown, revoked or ended token, all alike, each counted by the address brake; 403
  not allowed or no such account; 422 refused by a rule; 429 from a blocked address; errors as
  `{"error":"<sentence>"}`.
- "Last used" is stored when it is more than a minute newer than what is stored.

### Notifications

- Each admin has its own: the e-mail switch, the webhook switch with its address, and the five ticks. All are
  stored. In this milestone only the webhook sends, and only two things: "Send a test" (to the saved settings) and
  a sign-in to any admin account from a new device, to every admin with that tick and the webhook on.
- The webhook address is ASCII, at most 2048 bytes, `https://`, then a hostname by the hostname rule that is not
  the panel's own, an optional port from 1 to 65535, and an optional path and query without spaces or control
  characters. No user name or password in it, no fragment, no IP address.
- Sending is one POST with `Content-Type: text/plain; charset=utf-8`, a `Title` header and a body of one line,
  both put together by the panel from fixed phrases, usernames and addresses. It waits at most 10 seconds, follows
  no redirect, uses no proxy, and reads at most 4 KiB of the answer; 2xx counts as delivered. This is what ntfy
  takes as a message with a title.
- The connection is refused unless the address actually dialled (checked in `net.Dialer.ControlContext`, after
  `Unmap`) is a public one, by fixed lists of the program and not by `netip`'s `Is...` methods, which let
  100.64.0.0/10, 198.18.0.0/15, 240.0.0.0/4, 64:ff9b::/96 and 2002::/16 through. IPv4: refused inside 0.0.0.0/8,
  10.0.0.0/8, 100.64.0.0/10, 127.0.0.0/8, 169.254.0.0/16, 172.16.0.0/12, 192.0.0.0/24, 192.0.2.0/24, 192.88.99.0/24,
  192.168.0.0/16, 198.18.0.0/15, 198.51.100.0/24, 203.0.113.0/24 and 224.0.0.0/3. IPv6: refused outside 2000::/3
  (which shuts out ::/96, 64:ff9b::/96, 64:ff9b:1::/48, 100::/64, fc00::/7, fe80::/10, fec0::/10 and ff00::/8) and
  inside 2001::/23, 2001:db8::/32, 2002::/16 and 3fff::/20. So a name that points inward, at first or later, reaches
  nothing on the server, its network or its overlay network.
- A sign-in never waits for a webhook. The sign-in puts the notification into a queue of 32 and goes on; one
  goroutine sends them one after the other. A notification that finds the queue full is dropped and named in the
  log. "Send a test" is sent inside its own request, which holds no lock while it waits.
- A test answers with the message in the corner, delivered or not and the status; a failed notification of a
  sign-in is written to the server's log.

### The root service

- No new operation. Everything in this milestone lives in the panel's database or in files `panel-web` owns: the
  certificate is `panel-web`'s to hold because it ends TLS itself, port 2222 needs no rights, and the system's
  hostname is left alone. `rootapi`, `rootservice` and both units stay as they are; the web unit already allows
  the outgoing connection of the webhook. No program is run by this milestone.

### Code

- New packages, one per feature: `internal/settings` (the settings, their rules, the hostname rule),
  `internal/plaintext` (the text rule), `internal/tlscert` (making and choosing the certificate; pure but for the
  files), `internal/totp` (RFC 6238 as pure functions), `internal/messages`, `internal/welcome`,
  `internal/activity`, `internal/apitokens`, `internal/notify` (settings and the webhook sender), `internal/api`
  (the JSON routes).
- Grown: `internal/signin` (kept and acting sessions, devices, the pending sign-in, two-step, recovery codes,
  the brake per account, its numbers from `settings`); `internal/accounts` (comments, editing a package, the
  rights "sign in as" and "send a message" in `May`, setting the suspended mark outright); `internal/web` (the
  host rule and headers in `routes.go`, a list view shared by every table, the new pages); `cmd/panel-web` (TLS,
  `set-hostname`, `two-step-off`, the daily tick); `deploy/` (the drop-in and the hostname step in the README,
  and `try-out/start.sh` sets the hostname `server-panel.dev.internal`).
- Dependencies point one way: `web` and `api` use the feature packages; `signin`, `messages`, `apitokens`,
  `notify` and `welcome` read `accounts`; `signin` uses `settings`, `totp` and `passwords`; `settings`,
  `plaintext`, `totp`, `tlscert` and `activity` use nothing of the panel. The clock, randomness, files and the
  network come in from `cmd`.
- Database: the schema gets a number in SQLite's `PRAGMA user_version`, which is the number of the milestone that
  last changed the schema. Milestone 1 never set it, so its file reads 0 and there is no 1. At start, on a file
  below 2, `panel-web` drops the old `sessions` table (everybody signs in again; the cookie has a new name anyway),
  runs the table statements every package hands it and sets 2, all in one transaction: a panel that stops halfway
  finds the milestone 1 file untouched and does the step again. Tables: `settings`, `sessions`, `pending_sign_ins`,
  `two_step`, `recovery_codes`, `devices`, `account_comments`, `preferences`, `welcome_messages`, `messages`,
  `message_entries`, `message_copies`, `ticket_options`, `message_copy_addresses`, `activity`, `api_tokens`,
  `notification_settings`. Every column that names an owner, recipient or ticket sender refers to `accounts
  (username)` with ON DELETE CASCADE, so deleting an account takes its things with it; names kept for the record (a
  message's sender, an entry's author, the activity columns) are plain text.
- Build order, each stage ending with `tools/go vet ./...` and `tools/go test -race ./...` passing before the
  next begins: (1) `plaintext`, `settings`, the schema step, `tlscert`, the host rule, headers and HTTPS; (2)
  `totp` and `signin` with the pages of 001, 002 and 086, then Sign in as; (3) the list view, row and user menus,
  the corner message, comments, editing a package; (4) `messages` and `welcome` with their pages; (5)
  `activity`, `apitokens`, `api`, `notify` and Administrator settings' page; (6) the run in the container.

### Tests

- Table tests for the pure rules: the text rule, the hostname rule, each setting, the webhook address and the
  public-address check (refused: 127.0.0.1, 10.0.0.1, 169.254.169.254, 100.64.1.5, 100.100.100.100, 198.18.0.1,
  192.0.0.8, 240.0.0.1, 255.255.255.255, ::1, ::ffff:127.0.0.1, ::7f00:1, fe80::1, fec0::1, fd12::1,
  64:ff9b::7f00:1, 2002:7f00:1::1, 2001::1; let through: 1.1.1.1, 100.63.255.255, 2606:4700:4700::1111), the
  device label, the words of a welcome message, the link rule of the ticket text, the list view (search, sort,
  paging, values outside the lists), and TOTP against RFC 6238's SHA-1 vectors (59 gives 94287082, 1111111109
  gives 07081804 with 8 digits) plus the window and the no-second-use rule. Which certificate a connection gets,
  by a table of name asked for and moment (in date, run out, a name not covered, `localhost`, no name).
- Stores against a temporary database, including the step from a milestone 1 file, that step broken off before
  its end (the file still reads 0, still has its old `sessions` table, and the next start finishes it), and what
  deleting an account takes with it.
- Tests run with `-race`. Fifty requests at once with one right code, one recovery code or one pending sign-in:
  exactly one is accepted. The self-signed certificate is replaced while connections are being made.
- Sign-in through `httptest.NewTLSServer` with a set clock: with and without two-step, a trusted device, a
  recovery code used twice, both brakes, kept and not kept sessions at their ends, sign out everywhere else,
  turning two-step on ending other sessions. The two-step page as rendered holds the whole `otpauth://` link and
  no `ZgotmplZ`. A sign-in from a new device with a receiver that never answers is as fast as one without, and
  a notification that finds the queue full is dropped.
- Pages by a table of role, route and target as in milestone 1, grown by the new routes: who may sign in as,
  comment on, write to and answer whom; the Message system at the highest level only and Support requests by
  level; what an acting session is refused; every POST route done from an acting session leaves an Activity
  entry "chris as hostco", and a message it opens stays unread; the two-step tick with an admin's username; the
  101st message of a sender; a request for another account's session id, message, ticket or token.
- A hostname saved on the page: the save's redirect and every later request under the old name still answer,
  the new name answers too, a sign-in of an admin under the new name ends the old one (421), a sign-in of a
  reseller does not, and an empty hostname is refused.
- The host rule (a foreign Host, a loopback name from a connection that is not loopback), the cookie attributes,
  the Origin and Referer rule, the headers, and that no typed text comes out unescaped on any new page.
- The API: each status, the two kinds of token, an owner that is suspended, deleted or no admin, cookies ignored.
- The webhook sender against a local listener with the address check swapped for the test, and the real check on
  its own; redirects, a slow receiver and a long answer.
- In the container: `set-hostname`, the panel reached by that name over HTTPS and refused by another, a sign-in
  with a code the test computes, and the milestone 1 run again.

### Rules of milestone 1 that change

- Rule 5: the count is the setting, and loopback can be left out. Rule 6: the cookie's name and Secure, the idle
  time from the setting, kept sessions. Rule 8: the routes a user reaches. Rule 13: Origin and Referer by scheme
  as well, and one GET that marks a message read. The rule-writer gets this list with the plan.

### Left out

A number in brackets is the milestone that brings it.

- Mail: "Forgot your password?", copies of messages, the e-mail channel, "Send e-mail notification" (7).
- A QR code for the two-step key (the standard library has no QR encoder; the key is typed or opened as a link),
  and the town of a device (no address database). Either would be a new dependency and so Chris's to allow.
- The bell and its alerts (11); alert, update and service notifications (10, 11); messages from "The server" (10).
- The activity detail page 035, steps, output and Stop (3). Keyboard shortcuts.
- API calls that create, delete or modify accounts, tokens for resellers and users, and paging of the API's list.
- Strict-Transport-Security, a certificate from Let's Encrypt for the panel (8), re-reading the owner's
  certificate without a restart.
- Returning to one's own session after "Sign in as" without signing in again.
- Known limits: the brakes forget at a restart; the per-account brake lets someone who knows a password keep the
  owner out of the code step for its hour; a list forgets its search and page after a POST; lists are sorted in
  memory, which holds for thousands of accounts, not millions; a deleted account's name on old messages and
  activity lines could later be the name of a new account; an admin without two-step can be signed in to by
  another admin who sets its password (the Activity log names it, and admins can delete each other anyway); a
  NAT64 gateway under a prefix of the network's own choosing is not known to the webhook's address check.

Needs Chris: nothing. The milestone needs no new Go dependency and runs no program.

Checked for this plan, 2026-12-10: with `tools/go doc` on the installed Go 1.27.5, `tls.Config.MinVersion` and
`GetCertificate` ("only called if the client supplies SNI information or if Certificates is empty"),
`x509.CreateCertificate`, `Certificate.VerifyHostname`, `http.LocalAddrContextKey`, `Client.CheckRedirect` with
`ErrUseLastResponse`, `Transport.Proxy`, `net.Dialer.ControlContext`, `netip.Addr`'s `Is...` methods and `Unmap`,
`base32.NoPadding`, `rand.Text`. On the web: MDN's Set-Cookie page for the `__Host-` prefix (Secure, Path=/, no
Domain); RFC 6265 section 8.5 ("Cookies do not provide isolation by port"); RFC 6238 (30-second step, "at most one
time step is allowed as the network delay", no second use of a code, the Appendix B vectors); the Key Uri Format
page of google-authenticator's wiki (label, secret in base32 without padding, issuer; SHA1, 6 digits and 30
seconds as defaults); ntfy's publish page (POST to the topic address, the body is the message, `Title` header).
In the project: `patternfly.css` 6.7.0 has `pf-v6-theme-dark`, the pagination, sortable-table, switch, menu and
textarea classes and no `data:` address; the templates have no inline script or style. Tried with a throw-away
program against modernc.org/sqlite: `PRAGMA user_version` reads 0 and keeps 2, and AUTOINCREMENT does not give a
deleted number again. Nothing was installed and no container was needed, since no system program is involved.

### Changed after the critic (2026-12-10)

One critic went over this plan; each of its twelve findings was checked against the plan, the drawings and the
code, and two of them again with a throw-away test under `tools/go`.

Changed:

- 1, webhook address: the check is by fixed prefix lists (IPv4 refusals, IPv6 only inside 2000::/3 less four
  prefixes) in place of `netip`'s `Is...` methods. Tried: the old check let 100.64.1.5, 100.100.100.100,
  198.18.0.1, 192.0.0.8, 240.0.0.1, 255.255.255.255, 64:ff9b::7f00:1, 2002:7f00:1::1, 2001::1, fec0::1 and
  ::7f00:1 through; the lists refuse all of them and still take 1.1.1.1, 2606:4700:4700::1111 and 2a01:4f8::1.
- 2, the two-step link: handed to the template as `template.URL`, built from the key and the username only.
  Tried: html/template writes `href="#ZgotmplZ"` for the plain string and the whole link for the typed one.
- 3, hostname lock-out: the old name is kept as the previous hostname and keeps answering until an admin has
  signed in under the new one; no empty hostname once one is set. The critic's first fix (the old name until the
  next restart) still shuts the admin out at a restart nobody planned; its second (take a name only from a
  request that already carries it) cannot work, because the host rule refuses that request before the form.
- 4, webhook and sign-in: sign-in notifications go through a queue of 32 and one goroutine; a test is sent in
  its own request without a lock.
- 5, two-step of an admin: the tick "Turn off two-step sign-in as well" is refused for an admin's username, and
  the plan says why Sign in as leaves admins out.
- 6, one use of a code: one UPDATE with the changed-row count decides, for a step, a recovery code and a pending
  sign-in. Tried against modernc.org/sqlite: of 50 such updates at once exactly one changed the row.
- 7, acting sessions: every POST of one that changed something is written to Activity from one table of phrases,
  and an acting session does not mark messages or tickets read.
- 8, certificates: the self-signed pair always exists, in an atomic pointer; the owner's pair is chosen for each
  connection when it is in date and covers the name asked for, so running out or a new hostname falls back to
  the self-signed one without a restart.
- 9, messages: at most 100 stored messages per sender in 24 hours.
- 10, Support requests: said to go by level, so an admin reaches `/reseller/support`.
- 12, plan hygiene: the schema number is the milestone's and why there is no 1; the step from milestone 1's file
  is one transaction (tried: after a rollback `user_version` reads 0 and the old table is back); a build order in
  six stages, each ending with vet and `test -race` (which runs with this project's toolchain).
- Tests: a point each for the address ranges, the rendered link, fifty requests at once, the schema step broken
  off, the hostname change, the certificate choice and swap, and the Activity entries of an acting session.

Turned down:

- 5, in part: setting another admin's password stays. Milestone 1's rule 10 allows it, 017 is drawn "For a user,
  reseller or admin", it ends that admin's sessions and is logged, and admins can suspend and delete each other
  anyway. Listed under the known limits for an admin without two-step. Chris may rule otherwise.
- 11, read-only tokens only: 036 draws a token that can do "Everything" and says "A token lets a script do what
  you can do in the panel"; without one route that changes something that kind would be a label. The two routes
  go through the same service methods and rules as the pages. Chris may rule otherwise.

### As built (2026-12-10, awaiting Chris's review)

Built by agents in the six stages of the build order; the Go code grew from about 11,400 to about 31,700 lines
with tests. The try-out runs in the container `server-panel-try` (`deploy/try-out/start.sh`), at
https://server-panel.dev.internal:2222 with the self-signed certificate; `deploy/README.md` has the steps for the
hostname, for opening the panel to the network and for a certificate of the owner's.

Choices the agents made where the plan was silent:

- Schema step: `UpgradeSchema` and `SchemaVersion` live in `accounts`, beside `OpenDatabase`. `accounts.NewStore`
  still creates its two tables itself as in milestone 1, before the step runs. `settings.Open` refuses to start on
  a stored value outside its rule, so nothing that reads a setting has to doubt it.
- Hostname: a hostname changed back to the kept previous name clears the previous name, since both would be the
  same. `panel-web` logs one line at start while no hostname is set. `set-hostname` and `two-step-off` print their
  result on standard error.
- Text rule: a text of several lines made of spaces and line feeds only is refused like one of spaces only.
- Sign-in: the recovery-code step has no "Trust this device" tick. A device cookie counts only as 64 hex
  characters; any other value gets a new token. An IPv4-mapped address is stored and counted as its IPv4 address.
- Two-step page: while two-step is on it is one form (current password and code) with two buttons, "Make new
  recovery codes" first and "Turn off two-step sign-in"; for turning off the code field takes a recovery code too.
- Acting session: the user menu leaves out "Password and sign-in"; Appearance turns the appearance of the account
  worked in; its Sign out is written to Activity.
- Lists: a title sorts by the cell's text with ASCII letters compared without case, limits by number with
  unlimited highest; rows equal there keep milestone 1's order. The Activity filters are popovers of links.
- Notices: a fixed table of 25 keys. Suspend, Delete and "Delete selected" with nothing ticked go back to the list
  without a notice; "Send a message" with nothing ticked answers 422 with the list and a failure message. Creating
  a reseller or user still answers with the created page, set-password keeps its message on the form, Sign in as
  and changing the own password show none.
- Appearance comes back to the page it was used on through the hidden field `return_to`, taken only as a path of
  the panel (letters, digits, `_`, `-`, `/`, no `//`), otherwise `/`. Search and page are not kept.
- Edit package shows the name as a disabled field and reads no posted name; another's or an unknown name is 403.
- Menus (row, rows per page, filters, user) are native popovers holding links and buttons, without `role="menu"`,
  because the keyboard contract of a menu is not built. The search, kebab, sort and previous icons are glyphs of
  the icon font PatternFly's stylesheet brings, not inline SVG. The two switches of 037 are
  `<input type="checkbox" switch role="switch">` in PatternFly's switch markup.
- Messages: the top bar always shows the count, "0 messages waiting" included, taken when the page is put
  together, so a message the request opens no longer counts. A message's priority is stored and shown nowhere;
  only tickets show theirs. "Message all users" skips users that are not finished. A tick that is no number is
  ignored by "Delete selected". Tickets off with an empty text show "The ticket system is turned off." The status
  choice above a ticket offers the status the ticket does not have; the reply form's Status starts at Closed as
  drawn. "Send a message" stands before "Suspend / unsuspend" on every account list.
- Welcome messages: `|panel|` carries the port the request's connection arrived on, and no port when the
  connection is unknown. When the message cannot be stored the created page shows a warning (the admins list a
  warning notice) and the cause goes to the server's log.
- Activity: one phrase for each of the 72 POST routes behind a level guard; a route without one answers 500
  before its handler runs. A 4xx answer writes no entry. A 5xx writes a Failed entry without the name from the
  address, because the handler may have failed before it checked that name. The first admin's entry is started by
  that admin; accounts cleared at start are written as started by "Panel". The commands on the server
  (`set-password`, `set-hostname`, `two-step-off`) write no entry: the plan names no "Started by" for them.
- API: a `role=` that is no role answers 422; the scheme is matched exactly as "Bearer "; an unknown route under
  `/api/` answers 404 once the token counts.
- Tests: the stored password of a test account is swapped for a hash of 1000 rounds (`storeQuickPassword` in the
  test helpers of `signin` and `web`), because with 600,000 rounds `internal/web` ran into go test's 10-minute
  limit under `-race`. Passwords set through the panel in tests keep 600,000 rounds; production code is untouched.
- Try-out: the image installs `ca-certificates`, which a real server has; without it a webhook to a public
  receiver failed with "x509: certificate signed by unknown authority". The README names `two-step-off` and that
  a webhook goes to public addresses only.

Deviations from the plan or the drawings, each with its reason:

- The drop of milestone 1's `sessions` table is the first statement of `signin.Schema` and not a statement of the
  step, so `accounts` names no table of another package. It still runs inside the step's transaction.
- `settings` has its own `FieldError`, because it may use nothing of the panel.
- Trust in a device is compared with the moment the account's sessions count from. So everything that ends the
  account's sessions ends the trust: suspension as well, beyond the password change the plan lists.
- Moments are written "2 January 15:04" in the server's time zone on every page (devices, messages, tickets,
  Activity's "Started", a token's "Last used"), not "Today 13:01", "1 minute ago" or a date alone as drawn: it is
  the one format the project has. A session's own row says "Now".
- The default admin welcome message says "admin account" where the plan says "the reseller one without its
  limits": "reseller account" would be false for an admin.
- The Ticket options card has one Save that stores the options and the actor's own copy address together.
- Message, copy-address and reply forms use the shared stacked form part, not the drawn single row. The copy
  address has the help "Kept for later: the server cannot send e-mail yet."
- From an acting session every POST answered below 400 is written to Activity, also one that changed nothing
  ("Delete selected" with nothing ticked). The guard sees the status, not whether something changed.

Checked: every stage ended with build, vet, gofmt and `test -race` passing. The builders report that they broke
rules one at a time and a test failed for each (23 in stage 1, 14 in stage 2, 5 in stage 4). Stage 6 reports a
walk with curl over HTTPS in the container as admin, reseller and user (host rule and TLS, the three cookies,
two-step with a computed code, recovery codes, a trusted device, both brakes, kept and idle sessions, Sign in as,
messages and tickets, welcome messages, both settings cards and a hostname change, the API, the webhook's address
check, lists, comments, package edit, and milestone 1 again), and a crawl of every linked page per role (39, 44
and 11 pages plus 150 sort and filter links) that found no `ZgotmplZ`, no inline script or style and no outside
address. The Go code needed no fix there; the image did (CA certificates, above). The walk sent one test POST to
`https://example.com/` twice to prove the public path of the webhook.

Known limits, not built:

- No page was looked at in a browser or compared with the drawings by eye, in any stage. The menus, the dark
  appearance and the layout against 145, 146 and 150 are checked by markup tests and by class names found in
  PatternFly's stylesheet only.
- No breaker and no fresh verifier ran. The twelve rules of this milestone are in `.claude/breaker-rules.md`,
  approved by Claude for this run and awaiting Chris's review.
- "Delete" in a row menu needs script: `panel.js` ticks that row alone and opens the list's confirm dialog.
  Without script the entry does nothing; the tick and the list's Delete button still work.
- The row, rows-per-page and filter menus are placed by CSS anchor positioning inside `@supports`; a browser
  without it shows them in the middle of the window. The paging popover has one fixed id, so a page holds one list.
- Moments show no year.
- The User-level home page still links "Password and sign-in" for an acting session, which gets 403 there.
- After an admin's sign-in confirmed a new hostname, the self-signed certificate still lists the old name until
  the next start or the daily look.
- A lowered "failed sign-in attempts" count applies to failures already counted.
- The schema step runs once: a database file written by a build from the middle of this milestone reads 2
  already and gets no later table. Such a file is thrown away; the tests and the container start fresh.
- The one-statement guard on a code's step (`last_step < ?`) is tested by chance over 30 codes with 50 requests
  each, because the sign-in lock lets one request at a time reach it.
- The webhook reaches public addresses only, so a receiver inside the try-out container or on its network gets
  nothing and "Send a test" answers "Test not delivered" there.
- The loopback names were not tried from inside the container (it has no curl); the tests cover them.

Changed after the breakers (2026-12-11; 24 breaker runs on the 12 rules, two angles each, about 1,700 attempts;
results in the session). Seven runs came back broken, on rules 1, 4, 5, 7 and 9. Each fault was first shown by a
test that failed, then fixed:

- Rule 7, "Sign out everywhere else": used by a person in a session of its own, it now also ends every acting
  session that acts for that person (`signin.SignOutEverywhereElse`). Before, a session an admin had begun with
  "Sign in as" went on working after that admin signed out everywhere else. Claude decided how far it goes:
  signing out one single other session leaves the acting session, which is a session of its own; password set,
  suspension and deletion of either account end it as before. The plan's sentence under Sign in as says so now.
- Rule 9, priority: a form that sends no priority, or an empty one, is refused (422 under the field, nothing
  stored) like any other word outside low, medium and high (`messages.parsePriority`, which every form with a
  priority passes: Send a message, Message all users, Create a ticket, Contact server admin). Before it was stored
  as medium, as the plan's "medium when not given" under Messages and tickets had it; that half-sentence no longer
  holds. The forms themselves always send one, with Medium chosen at first.
- Pending sign-ins (an observation, no rule): the daily look of the running panel removes the ones past their 5
  minutes (`signin.RemoveOldPendingSignIns`). Before, only the next sign-in that waited for its code cleared them
  away, so the last ones stayed in the table until then.

Looked into and found to be as the plan has it; each is now pinned by a test, the code is unchanged:

- Rule 5, reported once and not reproduced: three wrong second-step codes, then the right current password on
  `/user/password` answered 303. One brake per account serves the code step and every form that asks for the
  current password (`/user/password`, the two-step forms, Create token), whatever kind of wrong input tripped it,
  with and without the loopback tick, which is about the brake of the address only. The report's two wrong codes
  in one pending sign-in and one in another fit that breaker's own test of the 10-minute window, which ran on the
  same panel: failures older than 10 minutes are not counted, so the account was not held, and a 429 on the code
  step from the address the wrong codes came from is the brake of that address.
- Tickets off: a user's tickets go by the ticket options of the account that created it, a reseller's by the one
  set of the admins. The breakers turned off the admins' set, so Contact server admin refused and the ticket of a
  reseller's user still went through, as the plan has it. With its creator's options off a user's ticket is
  refused (422, nothing stored).
- The webhook of a sign-in: a sign-in to an admin account from a new device queues one notification for every
  admin with that tick and the webhook on. A send that is refused or fails leaves one line in the server's log
  with the admin's name and the reason (the status, or why the receiver was not reached), and without the
  webhook's address. A send that is delivered leaves no line, and neither does a sign-in while no admin has both
  the webhook and the tick on, which is the likely reason the breakers saw none. Tried in the try-out container
  with a webhook name pointed at 127.0.0.1 in its `/etc/hosts`: the journal of `panel-web` got the line
  "did not reach the webhook of chris: ... which is not a public address".

Reported broken, judged by Claude not to be faults and left as built:

- Rule 1 (two runs): after the hostname saves A (proven by an admin's sign-in), then B, then C without an admin
  sign-in under B, the name B stops answering while A and C answer. The kept name is the one an admin was last
  proven to reach, and a name never confirmed is replaced by the next save. That is what keeps an admin from being
  locked out.
- Rule 4: "Sign in as" gives an acting session for an account with two-step on, without a code. The plan says an
  acting session asks for no second step, and rule 4 is about the sign-in forms.

Changed after the browser look (2026-12-11; Chromium 158 driven through the try-out with real mouse clicks, at 1440
and at 400 pixels wide; every fault was seen before its change and again after):

- Menu entries that post took no mouse click: Appearance, Sign in as, Suspend, Send a message, Revoke, Sign out of
  one device. `panel.css` gave the form around such an entry's button `display: contents`. PatternFly lifts the
  direct children of an entry above the entry's background, so the button, then a grandchild without a lifted
  parent, lay under it. The form now keeps a box and is laid out as PatternFly lays out the button. A test keeps
  `display: contents` out of the stylesheet.
- The corner message stands where 150 and 151 draw it, 84px from the top, at the right edge of the page column and
  at most 400px wide, through PatternFly's three variables for a toast.
- The level tabs stay in sight on a narrow window. The top bar no longer forces PatternFly's inline display, so
  below PatternFly's md width (768px) the panel's name stands above the rest. The top bar's toolbar wraps, the
  item of the tabs keeps its width (`pf-m-overflow-container` is gone), and the messages link and the user menu
  are one group that wraps together. At 400px that is three rows: name, tabs, messages and user.
- Stacking on a narrow window: the links of a home page stand two beside each other below md and three from md on;
  the two cards of Notifications and the rows of Administrator settings are PatternFly's grid with its `-on-md`
  classes, and the panel's own two grids for them are removed. The side panel of a home page keeps the panel's own
  grid, because its drawn 300px is no share of PatternFly's twelve columns; one media query puts it under the
  groups below PatternFly's lg width (992px).
- Links are underlined only under the mouse or with focus (PatternFly's token for a link's line). The focus outline
  of a text box and a select lies on the field's edge, where PatternFly has it for a text area, not 6px inside it.
  The submit button stands one gap (24px) under the last field (PatternFly's margin above it set to 0). A table
  without rows says "Nothing found." in PatternFly's empty state. The search box of a list is 300px where the
  toolbar has the room and narrows down to 192px before the toolbar would wrap, which keeps the toolbar of Create /
  modify admins and of the reseller's users on one row at 1440px.
- `TestSendATestNotification` no longer depends on timing: it saves the webhook without the tick for new devices,
  so the notification of the test admin's own sign-in goes to nobody whenever it is sent.
- The plan's sentence on priority under Messages and tickets now says that a missing priority is refused.

Seen in the browser and left as they are:

- Activity's "For" names are plain text; there is no favicon; the title row of a table has no rule under it and
  smaller text than drawn; a refused settings card marks the first wrong field only; the ticket, message and
  comment forms differ from 060, 061, 073, 076, 077 and 089 in the widths of their fields and the look of a
  button. None is a change of a line or two.
- The observations on milestone 1's pages (the confirm dialog without the typed name of 148, the red "Delete
  selected" and the missing "Users on it" column of 066, admin names that are no links on 006) wait for milestone
  3, whose plan brings the typed confirmation.
- Below 768px the corner message and the user menu keep their drawn distance from the top of the window and lie
  over the top bar, which is two or three rows high there. The message still closes and the menu's entries still
  take the click. No narrow layout is drawn.
- Forms with two fields beside each other keep them so at 400px (168px each, nothing cut off).
- The focus outline is the browser's own ring, as PatternFly has it; only its place changed.

## Milestone 3: domains and the web server (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: on a server set up with the install step, an admin lists the server's addresses and hands
them to resellers. Creating a reseller or a user also creates its first domain, and every account adds, suspends
and deletes domains at User level. A domain is a real site: Apache 2.4 answers for it over plain HTTP on the
account's address, PHP runs in a PHP-FPM 8.5 pool of that domain as the account's system user, and CGI runs as that
user through suexec. The account manages subdomains, domain pointers, redirects, error pages, password-protected
folders, mime types, handlers and PHP settings, reads the site's logs, and sees what the panel did step by step in
Activity. No account can read another account's files through its site, and nothing an account types reaches a
configuration file, a path or a command without a rule below.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- Admin level: IP manager (018), PHP versions (031), one Activity entry (035).
- Reseller level: IP assignment (070).
- User level: Domain setup (080), Add another domain (081), Statistics / logs (082), Logs (144), Backed up logs
  (not drawn: a table of file, size and date with a download link), Subdomains (084), Directory password protection
  (098), Find a directory to password protect (099), Protect a directory (100), Error pages (101), one error page
  (102), Mime types (136), Apache handlers (137), Site redirection (138), Domain pointers (139), Installed Perl
  modules (140), PHP settings (141).
- Added to earlier pages: the Domain and IP fields of the create forms (008, 059); the domain line on the created
  pages (010, 061); Domain and IP on the account pages (012, 063); the Domains column on the account lists (011,
  016, 062); the domain choice (a list with a button) and the links to the pages above on the user home (079),
  "Domains" and "IP addresses" with the IP assignment link on the reseller home (058), "Domains" with the IP
  manager and PHP versions links on the admin home (005); the "What" links of Activity (034); the typed
  confirmation of 148 on every account list and on Domain setup.
- Left out of these pages until their milestone (the number in brackets):
  - 018, 070: the "Name server" column (4).
  - 031: "Install a version", the row menu and the rows of versions Ubuntu's archive does not have. Software is
    installed by the install step, and the archive has PHP 8.5 only.
  - 035: "Copy" (the text can be selected), and the steps for the DNS zone (4) and the certificate (8).
  - 080: the Bandwidth and Disk columns (10). 081: the Bandwidth and Disk space fields with their ticks (10) and
    "Request a Let's Encrypt certificate" (8).
  - 082: the "Webalizer statistics" link (Chris's decision); the rows Disk space and Bandwidth (10), the e-mail
    rows (7), Mailing lists, MySQL databases (6) and FTP accounts (5); "Name servers" (4); the second sentence of
    the page's description, "Over the bandwidth limit the site stops until next month." (10). The rows Domains,
    Subdomains, Domain pointers and the five On or Off rows are shown.
  - 084: the "Statistics" column (Webalizer). 099: "Rename" (5). 138: a row such as `http://*` to `https://*` (8).
  - 008, 059: "Send e-mail notification" and "Customize", as before.
- Differs from the drawing on purpose:
  - 018: "Add IP" takes only an address the server already carries with that netmask; the panel never changes the
    network. A "Delete" button is added beside "Remove from reseller".
  - 031: one row, PHP 8.5, "Default for new sites", "December 2029".
  - 082: the "Warning address" card saves the account's own e-mail address, the one address an account has, and
    its helper line reads "This account's e-mail address." The drawn line, "Where warnings about this account's
    limits go.", comes back when warnings are sent (7 and 10).
  - 081, 141: the PHP version choice holds 8.5 alone; 141's helper line reads "Saving reloads PHP." (the unit's
    reload is one signal to the master process of all pools). "Longest run time" is "Longest run time (seconds)"
    and holds digits.
  - 141: "Extra php.ini lines" takes only the settings named under PHP; the helper line lists them.
  - 137: the handler is a choice of `cgi-script` and `server-parsed`, not a text box (see Mime types and Apache
    handlers for why).
  - 099: browsing stays inside the domain's `public_html`; the first three parts of the drawn path are text, not
    links.
  - 100: unticking "Use password protection" removes the protection with its users, and the page says so.
  - 102: "View" opens `http://<domain>/<code>.shtml` in a new tab.
  - 139: a third label "No address" beside the two drawn.
  - 144: the time choices are Last hour, Last 24 hours and Everything; "Follow new lines" reloads the page every 5
    seconds.
  - 035: "Stop" works between steps; a step that runs is finished first.
  - 148: with several rows ticked the word to type is `delete`.

### Routes

Every route needs a session of its level. POST changes, GET shows. `{domain}` must be a finished or unfinished
domain of the session's account, anything else is 403, the same as a domain that does not exist. A domain has at
least two labels, so `add`, `suspend` and `delete` under `/user/domains/` can never be one.

- Admin level: `/admin/ips`, POST `/admin/ips/add`, `/admin/ips/assign`, `/admin/ips/unassign`,
  `/admin/ips/delete`; `/admin/php`, POST `/admin/php/defaults`; `/admin/activity/{number}`, POST
  `/admin/activity/{number}/stop`.
- Reseller level: `/reseller/ips`, POST `/reseller/ips/share`, `/reseller/ips/free`.
- User level: `/user` takes `?domain=` (the chosen domain; without it the account's first domain by name; a
  domain's name on 080 and in a breadcrumb leads here); `/user/domains`, GET and POST `/user/domains/add`, POST
  `/user/domains/suspend`, POST `/user/domains/delete`; `/user/perl-modules`. Under `/user/domains/{domain}`:
  `/statistics`, POST `/statistics/email`; `/logs`, `/logs/backups`, `/logs/backups/{file}`; `/subdomains`, POST
  `/subdomains/create`, `/subdomains/delete`; `/pointers`, POST `/pointers/add`, `/pointers/delete`; `/redirects`,
  POST `/redirects/add`, `/redirects/delete`; `/mime-types`, POST `/mime-types/add`, `/mime-types/delete`;
  `/handlers`, POST `/handlers/add`, `/handlers/delete`; `/protected-directories`, `/protected-directories/find`
  (`?path=`), GET (`?path=`) and POST `/protected-directories/protect`, POST `/protected-directories/users/delete`;
  `/error-pages`, GET and POST `/error-pages/{code}`, POST `/error-pages/{code}/reset`; GET and POST `/php`, POST
  `/php/reset`.
- `{code}` is 401, 403, 404 or 500. `{number}` follows milestone 2's rule. `{file}` is one of the names the backups
  page itself lists for that domain.
- A delete route takes the ticked rows by their own name (the subdomain's label, the pointer, the redirect's path,
  the mime type, the handler, the user, the address, the domain). Each is checked by its rule and must exist where
  the request says; one that does not refuses the whole request and changes nothing.
- A reseller or admin works on a user's domains by "Sign in as" (milestone 2) and in no other way. Every POST route
  gets its phrase in milestone 2's table for acting sessions.
- Status codes as before: a refused form 422 with the reason at its field and nothing stored, not allowed 403, a
  failure of the panel or the root service 500 with the cause in the server's log and in Activity. New: 503 with
  `Retry-After: 10` when the server is busy with another change (see Domains).

### Names, numbers and where things live

Each is stated here once; the rest of the plan uses the words.

- A hostname follows milestone 2's rule. A domain and a pointer are hostnames of at most 80 bytes whose first label
  is not `www`. (With 80 the socket path below is 100 bytes; a Unix socket address holds 108,
  `syscall.RawSockaddrUnix`.)
- A subdomain label is 1 to 63 of a-z, 0-9 and `-`, not beginning or ending with `-`, and not `www`. Its site name
  is `<label>.<domain>`, at most 253 bytes.
- The names a domain's file answers on: the domain, `www.` plus the domain, each pointer and `www.` plus it, and
  each subdomain's site name.
- An address is an IPv4 address in dotted form exactly as `netip.Addr.String` writes it (no leading zeros), not
  unspecified, loopback, link-local, multicast or 255.255.255.255. IPv6 is left out.
- Folders of an account: `/home/<username>/domains/<domain>/public_html` (the site), `public_html/cgi-bin`,
  `public_html/<label>` (a subdomain's site), `/home/<username>/tmp` (PHP's uploads and temporary files) and
  `/home/<username>/tmp/<domain>` (that domain's PHP sessions).
- Files the root service writes, all owned by root: `/etc/apache2/sites-available/panel-<domain>.conf` with a link
  of the same name in `sites-enabled`; `/etc/apache2/sites-available/000-panel-default.conf` with its link;
  `/etc/php/8.5/fpm/pool.d/panel-<domain>.conf`; `/etc/server-panel/sites/<username>/<domain>` (an empty file: the
  root service's own record of whose domain it is); `/etc/server-panel/htpasswd/<domain>/<number>` (folder and
  files group `www-data`, modes 0750 and 0640); `/etc/logrotate.d/server-panel-sites`.
- Logs, written by Apache: `/var/log/server-panel/sites/<domain>/access.log` and `error.log`, and
  `<label>.access.log` and `<label>.error.log` for a subdomain. The folders belong to root and group `panel` with
  mode 0750, so `panel-web` reads them and no account can put a link there.
- A pool's socket is `/run/php/panel-<domain>.sock`, owner and group `www-data`, mode 0660.
- Caps per domain, beside the package limits: 100 subdomains, 50 pointers, 50 redirects, 30 mime types, 30
  protected folders, 50 users per protected folder, 10 extensions per mime type or handler, 20 extra php.ini lines.

### How accounts are kept apart

- `/home/<username>` gets group `www-data` and mode 0750: the account has everything, Apache may pass through and
  read what is readable for everyone, and no other account gets in at all. Tried: PHP of a second account got
  "Permission denied" for a file and for a listing under the first account's home.
- PHP of a domain runs in that domain's own pool as the account's system user. CGI runs through suexec as that
  user. Apache itself only reads files.
- `AllowOverride None`: `.htaccess` files are not read in this milestone. Tried with `AllowOverride FileInfo`: a
  `.htaccess` that set the handler of `.txt` files to another domain's socket was obeyed, and the request got as
  far as PHP-FPM, which refused the file only for its ending (`security.limit_extensions`); for `.php` files the
  site's own rule won. Everything a site needs from `.htaccess` in this milestone has a page. Milestone 5, where
  accounts first upload files, has to decide what `.htaccess` may hold.
- `Options IncludesNOEXEC`, with `ExecCGI` only as said under Mime types and Apache handlers; no `FollowSymLinks`,
  no `Indexes`. Tried: a link from one account's site to a file of another answered 403 ("Symbolic link not
  allowed"), and `<!--#exec cmd -->` in an `.shtml` page was refused ("exec used but not allowed").
- Every value the account types that ends up in a file has a rule that leaves out `"`, `\`, line breaks and `${`.
  Tried: Apache replaced `${APACHE_RUN_USER}` inside a quoted redirect target with `www-data`, so `$` is allowed in
  one place only, as `$1`.
- No two accounts can answer on one name (see Domains), and no site can answer on the panel's hostname or its
  previous one. The other way round, Administrator settings refuses a hostname that a site answers on.
- Apache's `status` module is switched off by the install step. Ubuntu enables it with `<Location /server-status>`
  and `Require local` for every site, and "local" is any request the server sends to itself, so an account's PHP
  could read the names, request lines and visitor addresses of every other site. Tried: `/server-status` answered
  200 on 127.0.0.1 and on the machine's own address under a site's name, and 404 after `a2dismod status`.

### Domains

- A domain belongs to one account of any role and has: its name, a suspended mark, a "not finished" mark, and its
  PHP settings. Its address is the account's (see IP addresses).
- Adding (081, and the Domain field of 008 and 059) is refused when: the name breaks the rule; a name it would
  answer on is the panel's hostname or previous hostname or is already answered by any site; the name equals, lies
  under or lies above a domain or pointer of another account (`shop.example.com` and `example.com` are each other's
  "under" and "above": the last labels are the same); the account has as many domains as its Domains limit, or its
  reseller has as many as the reseller's own limit; the account has no address.
- Limits: an account's domains (unfinished ones included) count against its own Domains limit. For a user created
  by a reseller they also count against the reseller's limit, together with the reseller's own domains and those of
  its other users. Subdomains and pointers are counted the same way against their limits, over all domains of the
  account. An empty limit is unlimited; an admin has none. Lowering a limit below what exists removes nothing and
  only refuses the next one.
- Adding writes the row marked "not finished" and runs the steps: create the folders, write the PHP configuration,
  reload PHP, write the web server configuration, reload the web server. After the last one the mark is cleared. A
  new `public_html` gets an `index.html` with one fixed line, so the site answers at once.
- When a step fails or the job is stopped, the domain stays "Not finished": it is listed with that label, may or
  may not answer, and the one thing its owner can do with it is delete it. Nothing is cleared away by itself,
  because the folder may hold files.
- Suspend / unsuspend (080) turns the mark around for each ticked domain. A domain is served as suspended when its
  mark is set or its account is kept out (milestone 1's rule: suspended, or a user whose creator is suspended). A
  suspended domain answers 503 on every name and path; its files, pool and settings stay.
- Deleting (080) asks for the typed confirmation, then per domain: remove the web server configuration and the
  pool, reload both, remove the folder `/home/<username>/domains/<domain>` with everything in it, remove the rows.
  Each step can be repeated, so a delete that failed is asked again from the list. A folder the account's own
  programs left without write permission does not stop it (see `remove_site_folders`).
- Every change to a finished domain on the pages below works the same way: the row is written, the domain's whole
  description is sent to the root service (`write_site`, or `write_php_pool` for PHP settings), the service is
  reloaded. When the root service refuses a field, the row change is undone and the form is shown again with the
  root service's reason. When the reload's test fails, the row change is undone and the form is shown again with
  one fixed sentence, "The web server did not accept the change. Nothing was changed." (or "PHP did not ..."); the
  test's output names files and lines, which can be another account's, so it goes to the Activity entry and the
  server's log and nowhere else; the same holds for a failed test while a domain is added or deleted and on the
  created pages. When no answer comes, the row change is undone too and the page says the change
  failed.
- When `panel-web` starts it sends the default sites, every finished domain's pool and site and the log rotation
  again and reloads both services once, as the Activity entry "Bring the web server in step" started by "Panel".
  The root service leaves a file alone whose content is already what is asked. A failure is logged and the panel
  serves all the same.
- All of this runs under one lock in `sites`, one job at a time for the whole server. A request waits at most 10
  seconds for the lock. After that it writes no row, starts no job and answers 503 with `Retry-After: 10` and "The
  server is busy with another change. Try again in a moment."; the job that holds the lock goes on. The same holds
  for the two functions `accounts` calls. A job that has the lock runs to its end
  whether or not the browser still waits (milestone 1's rule for a create): the handler waits for it and shows the
  result, and a browser that gave up finds the result in the list and in Activity.
- Statistics / logs (082): the table has a column for the chosen domain, one for the whole account and one for the
  limit, for Domains, Subdomains and Domain pointers, and the On or Off rows from the account's limits. The Account
  card shows username, package and address. The E-mail field is the account's own e-mail address by milestone 1's
  rule; saving changes it.

### Subdomains

- Creating (084) is refused when the label breaks the rule, its site name is already answered by any site, or the
  Subdomains limit or cap is reached. It makes the folder `public_html/<label>` as the account (a folder that is
  already there is used; a file of that name refuses it) and writes the site again.
- A subdomain is a site of its own on `<label>.<domain>` with its own two logs; it has no `www.` name. It uses the
  domain's pool, mime types, handlers, protected folders and error-page rule; redirects and pointers belong to the
  domain alone.
- "Delete selected" removes the ticked subdomains from the site. With "Remove directory contents" ticked the folder
  goes too, with everything in it; without it the folder stays and is still reachable as a folder of the domain.
- The "Usage log" and "Error log" links lead to Logs for that subdomain.

### Domain pointers

- A pointer is a second name for a domain. Adding (139) is refused by the same checks as a domain, with the Domain
  pointers limit and cap.
- With "Create as an alias" the domain's site also answers on the pointer and `www.` plus it. Without it the two
  names answer with a permanent redirect to `http://<domain>/` and the same path.
- "Points at this server": when the page is shown, `panel-web` asks DNS for the pointer's IPv4 addresses, all
  pointers within 2 seconds. "Yes" when one of them is the account's address, "No, points at <the first address>"
  when none is, "No address" when there is none or no answer came in time. What DNS said for a name, "no answer"
  included, is kept in memory for 60 seconds, so reloading the page sends nothing new; a name that is no longer a
  pointer drops out when its minute is over.

### Site redirection

- A redirect has a path, a destination and a kind, 301 or 302; any other kind is refused. A path occurs once per
  domain.
- The path is 1 to 200 bytes: `/` alone, or `/` and segments of A-Z, a-z, 0-9, `-`, `.`, `_` and `~` joined by
  single `/`, no segment `.` or `..`, no `/` at the end; and it may end in `/*`.
- The destination is 12 to 500 bytes: `http://` or `https://`, a hostname, optionally `:` and a port from 1 to
  65535, then optionally `/` or `?` and characters from A-Z, a-z, 0-9 and `-._~/?&=+:@,;%#`. A `%` must be followed
  by two hex digits. `$1` may occur, once, and only when the path ends in `/*`; no other `$`.
- What it does: `/` sends every address of the domain to the destination itself. `/shop` sends `/shop` and
  `/shop/`. `/blog/*` sends everything under `/blog/`, and `$1` in the destination is what stood in place of the
  star. The visitor's query string is carried along (Apache does that). For `/` and `/*` the destination's hostname
  may not be a name the domain answers on (it would never end).
- Written as `RedirectMatch <kind> "<pattern>" "<destination>"`, the pattern made by the root service: `^/` for
  `/`; `^<path>/?$` for a plain path; `^<path>/(.*)$` for `<path>/*`; every `.` of the path written `\.`. Order in
  the file: plain paths, then star paths longest first, then `/`.
- A redirect to HTTPS for the whole site comes with certificates (8).

### Mime types and Apache handlers

- A mime type row is a type and its extensions (136). The type is `<kind>/<name>`: kind one of application, audio,
  font, image, message, model, multipart, text, video; name 1 to 64 of a-z, 0-9, `.`, `+` and `-`, beginning with a
  letter or digit, and not beginning with `x-httpd`, `x-server-parsed` or `x-type-map`. Apache has internal types
  that do something instead of naming a kind of file: its mod_cgi page says the cgi-script handler is "also ...
  activated for any file with the mime-type application/x-httpd-cgi", and that one, `application/x-httpd-status`,
  `application/x-type-map` and `text/x-server-parsed-html` were found in its module files. So those cannot be
  given; the two others found, `httpd/send-as-is` and `httpd/unix-directory`, have a kind that is not on the list.
- An extension is 1 to 16 of a-z and 0-9, typed without the period; a row has 1 to 10 of them, separated by single
  spaces. An extension occurs once among a domain's mime types and once among its handlers. A type occurs once per
  domain. Written as `AddType <type> .<ext> ...`.
- A handler row is a handler and its extensions (137). The handler is `cgi-script` or `server-parsed`. It is a
  fixed choice because a handler can also be `proxy:unix:<socket>|fcgi://...`, which would send a file to another
  account's PHP pool. `cgi-script` is refused unless the account's limits have CGI ticked. The extension `php` is
  refused here.
- Written as `<FilesMatch "\.(<ext>|<ext>)$">` with `SetHandler <handler>`, so only the last extension of a file
  name counts. Tried: `who.cgi` ran, `who.cgi.txt` was sent as text.
- CGI: with the CGI tick a site gets `SuexecUserGroup <username> <username>` and `ScriptAlias /cgi-bin/` for its
  `cgi-bin` folder, and `ExecCGI` when it has a `cgi-script` row. Without the tick it gets none of the three, and
  stored `cgi-script` rows are not written. Tried: a script reached by its extension and one in `cgi-bin` both ran
  as the account (suexec's log: "uid: (1001/alice)").
- When an account's limits change (Modify, or its package edited) and when it is suspended or unsuspended, its
  sites are written again, and those of the users it keeps out with it; before it is deleted they are removed.
  `accounts` calls two functions handed to it by `cmd` for that, so it does not import `sites`, and `sites` never
  calls a method of `accounts` that changes something.

### Directory password protection

- A protected folder is a path under the domain's `public_html`, a prompt and users (098 lists path, prompt and
  number of users).
- The path is 0 to 8 segments joined by `/`, at most 255 bytes; a segment is 1 to 64 of A-Z, a-z, 0-9, `.`, `_` and
  `-`, not `.` and not `..`. No segments means `public_html` itself. Shown as
  `/domains/<domain>/public_html/<path>`.
- Find a directory (099) lists the folders inside one folder, by name, with mode and date, read as the account by
  the root service: at most 200 folders whose names fit the segment rule, and a line "and N folders with names the
  panel cannot protect" for the rest. A name is a link deeper; "Protect" opens 100 for it; "Up a level" stops at
  `public_html`.
- Protect a directory (100), on Save: with the tick set the folder must exist as a folder (asked of the root
  service) and gets the prompt; with a user name given that user is added or gets the new password, and then the
  password is required. Without the tick the protection and its users are removed.
- The prompt is 1 to 64 characters from A-Z, a-z, 0-9, space and `.,'-_!?()`, not spaces only. A user name is 1 to
  32 of A-Z, a-z, 0-9, `.`, `_` and `-`, beginning with a letter or digit. A password is 8 to 72 bytes of valid
  UTF-8 without control characters (a password of 72 bytes was stored and checked back with `htpasswd -v`; longer
  ones are not taken, so that none is cut short unnoticed).
- Stored: the panel's database has the path, the prompt and the user names, each protected folder under a number of
  its own that is never given twice. The passwords are only in the root service's file for that number, hashed by
  `htpasswd` with bcrypt at cost 10. "Delete selected" removes the ticked users.
- Written as a `<Directory>` block for the folder with `AuthType Basic`, `AuthName "<prompt>"`, `AuthUserFile`
  naming the file and `Require valid-user`. A protected folder without users lets nobody in.

### Error pages

- Four pages: 401, 403, 404 and 500. A site shows the account's page for a code when the file `<code>.shtml` exists
  in the site's own folder, and Apache's page otherwise: `<If "-f '%{DOCUMENT_ROOT}/<code>.shtml'">` around
  `ErrorDocument <code> /<code>.shtml`, for each code, in every site. Nothing is written or reloaded when a page is
  saved, and a file of that name put there in any other way counts the same, as 102 says. Tried: with the file a
  missing address answered 404 with the file's text, without it Apache's own page.
- 101 shows "Your page" or "Server's page" per code, read as the account by the root service.
- The text (102) is 1 to 16384 bytes of valid UTF-8 without control characters other than line feed and tab; CR LF
  from the browser is stored as a line feed. (Milestone 1's cap on the request body still holds; a form field takes
  up to three bytes per byte of text, so 16384 stays under it but for a text of line breaks mostly.) Save writes
  `public_html/<code>.shtml` as the account, mode 0644, as a new file renamed over the old one. "Use the server's
  page again" removes the file.
- A file that is there but is no regular file, is larger, or is not such text is shown as "not made on this page";
  the form is empty and saving replaces it.
- The pages are for the domain's own site; a subdomain shows the files in its own folder.

### PHP

- PHP versions (031): the one row, with the number of domains. "Defaults for new sites" are four settings
  (Administrator settings' table): memory limit, largest upload, longest run time, OPcache. On a fresh install
  256M, 64M, 60, on. Any admin may save. A new domain starts with a copy of them, show errors off and no extra
  lines.
- PHP settings (141), per domain. Memory limit is digits and `M`, 16M to 1024M. Largest upload the same, 1M to
  1024M. Longest run time is digits, 1 to 300 (Apache's own `Timeout` in Ubuntu's `apache2.conf` is 300). OPcache
  and "Show errors on the page" are switches. "Reset to server defaults" sets the copy again and removes the extra
  lines.
- Extra php.ini lines: at most the cap, each `name = value` with optional spaces around `=`, empty lines skipped, a
  name once. Only these names, each with its kind of value. A whole number from 0 to 2147483647: `max_input_vars`,
  `max_input_time`, `max_file_uploads`, `session.gc_maxlifetime`, `session.cookie_lifetime`,
  `default_socket_timeout`, `output_buffering`, `error_reporting`. `On` or `Off`: `short_open_tag`,
  `session.cookie_httponly`, `session.use_strict_mode`. `date.timezone`: 1 to 64 of letters, digits, `/`, `_`, `+`
  and `-`. `default_charset`: 1 to 32 of letters, digits, `-` and `_`. Any other name refuses the form and names
  the line. Stored as name and value, never as the typed text.
- The pool file, whole (verified as written here, with `php-fpm8.5 --test` and a request):

```
; Written by the server panel for account <username>.
[panel-<domain>]
user = <username>
group = <username>
listen = /run/php/panel-<domain>.sock
listen.owner = www-data
listen.group = www-data
listen.mode = 0660
pm = ondemand
pm.max_children = 5
pm.process_idle_timeout = 10s
php_admin_value[memory_limit] = <n>M
php_admin_value[upload_max_filesize] = <n>M
php_admin_value[post_max_size] = <n>M
php_admin_value[max_execution_time] = <n>
php_admin_flag[opcache.enable] = <on|off>
php_admin_flag[display_errors] = <on|off>
php_admin_value[session.save_path] = /home/<username>/tmp/<domain>
php_admin_value[upload_tmp_dir] = /home/<username>/tmp
php_admin_value[sys_temp_dir] = /home/<username>/tmp
php_admin_value[session.gc_probability] = 1
php_admin_value[session.gc_divisor] = 100
php_admin_value[<name>] = <value>        (one line per extra setting; php_admin_flag for On or Off)
```

- Sessions live in a folder per domain, `tmp/<domain>` in the account's home, and PHP clears them itself. Ubuntu's
  `php.ini` sets `session.gc_probability = 0` and leaves the clearing to a timer that takes the folder and the
  lifetime from the `php.ini` files (its own comment says so), so a `session.gc_maxlifetime` set in a pool would
  not hold in the shared folder. One folder for all domains of an account would not do either: PHP's clearing
  removes every `sess_*` file older than the lifetime of the pool that runs it. Tried: a pool with a lifetime of 60
  removed a ten-minute-old session file from a folder it shared and left the one in another domain's folder.
- PHP's errors go to the site's error log through Apache (tried: "AH01071: Got error 'PHP message: ...'" in the
  site's own log), so the Logs page shows them and the pool sets no log file.
- Ubuntu's own pool `www` stays as installed. No site uses it.

### Logs and statistics

- Logs (144) reads the files itself in `panel-web`: the choice Visits (the access log, Apache's `combined` format,
  which Ubuntu defines with `%O`, the bytes sent) or Errors, for the domain or, with `site=<label>`, one of its
  subdomains.
- It reads at most the last 1048576 bytes of the file, drops a cut first line, keeps the lines inside the time
  choice that contain the typed text (up to 64 characters, ASCII letters without case) and shows the last 500,
  oldest first. The moment of a line is read from `[10/Dec/2026:11:42:07 +0100]` in the access log and `[Thu Dec 10
  19:33:27.429463 2026]` in the error log; a line without one is shown under Everything only. A line is cut at 2000
  bytes, and bytes that are not UTF-8 are replaced.
- Log lines hold what visitors sent. They are shown through html/template inside a `pre` element and never in any
  other way.
- Backed up logs lists the rotated files in the domain's log folder whose names are `access.log`, `error.log`,
  `<label>.access.log` or `<label>.error.log` followed by `.<1 to 99>` and optionally `.gz`. A download is served
  only for a name in that list, as `application/octet-stream` with `Content-Disposition: attachment`.
- Rotation is logrotate's, from the one file the root service writes: weekly, `maxsize 100M` (logrotate runs
  daily on Ubuntu, so a log over 100 MB is rotated at the next day's run instead of the week's end; `logrotate -d`
  on the file: "log files >= 104857600 are rotated earlier"), `rotate <keep>` with Administrator
  settings' "Apache log backups to keep", `compress`, `delaycompress`, `notifempty`, `missingok`, `create 0640 root
  panel`, `sharedscripts`, and after it `/usr/bin/systemctl reload apache2.service`, for the pattern
  `/var/log/server-panel/sites/*/*.log`. It is written when that card is saved and when the panel starts.
- A site's logs go when its domain is deleted, not before; a subdomain made again under the same label continues
  its old log.

### Installed Perl modules

- The page (140) lists every `.pm` file under Perl's library folders with milestone 2's search and paging. The
  module is the path inside the folder with `/` written `::` and without `.pm`; the version is what the file's
  first line of the form `$VERSION = <number or quoted text>` holds within its first 65536 bytes, or a dash.
- `panel-web` reads the folders itself; no program is run. The folders are what these patterns match, links
  followed and each folder once: `/usr/share/perl5`, `/usr/share/perl/*`, `/usr/lib/*/perl5/*`,
  `/usr/lib/*/perl/*`, `/usr/lib/*/perl-base`, `/usr/local/share/perl/*`, `/usr/local/lib/*/perl/*`,
  `/usr/local/lib/site_perl` (Perl 5.40's own list on Ubuntu 26.04, without `/etc/perl`). The list is kept for 10
  minutes.

### IP addresses

- The IP manager (018) holds the server's addresses. Each has a netmask and a status: Server, Free, Shared or
  Owned. An address other than the Server address may be assigned to one account with Reseller level (a reseller or
  an admin); one that is not assigned is Free.
- "Add IP" takes an address and a netmask (dotted, 8 to 32 leading one-bits). Both must be exactly what one of the
  server's network interfaces carries, read with `net.InterfaceAddrs`; otherwise the form says the server does not
  have this address. The first address added becomes the Server address; later ones start Free and unassigned.
- Admin: "Assign to" gives the ticked addresses to the chosen account; each must be Free and unassigned, and a
  reseller may not get more than its IPs limit. "Remove from reseller" takes back ticked addresses that are Free.
  "Delete" removes ticked addresses that are Free and unassigned; the Server address can be deleted only when it is
  the last address and no domain exists.
- Reseller (070) sees the Server address (when it may use it) and its own. "Share selected" turns its Free
  addresses Shared; "Free selected" turns Shared ones without accounts Free. One ticked address that does not allow
  it refuses the request.
- Every reseller and user has one address, chosen when it is created and not changed afterwards. An admin's own
  domains use the Server address.
  - Create reseller (008), "Domain IP": "Shared - server" gives it the Server address. "Assigned" makes the first
    of its new addresses Shared and gives it that one; it is refused when no address is free.
  - A new reseller gets as many Free, unassigned addresses as its package's IPs, lowest first, as far as there are;
    when there are fewer, the created page warns as drawn on 010.
  - Create account (059), "IP": the Server address (for an admin, or a reseller whose limits have "Share server
    IP"), each of the creator's Shared addresses, and each of its Free ones, which becomes Owned by the new user.
    An address not on that list refuses the form.
- Deleting a user frees an address it owned. Deleting a reseller unassigns its addresses and sets them Free, after
  its users are gone.
- The Users column counts the accounts whose address it is; on 070 an Owned address shows its user. Until an
  address exists no domain can be made, and the create forms say so.
- Every change of the list has the root service write the default sites again: one site for all addresses and one
  per listed address that answer 404 to everything. They come first in Apache's order, so a name no site has never
  shows some account's site. Tried: an unknown name on an address with sites answered 404 from the default.
- What a domain's site is written for is its account's address at that moment.

### Create forms, account lists and deleting

- Create admin has no Domain field. Create reseller and Create account check the Domain and the address choice with
  the rest of the form, before anything is made; a refused domain shows the form again. Then the account is created
  as in milestone 1, its address is stored, and the domain is added as above. When adding the domain fails, the
  account stays, the created page says "Domain <name> could not be created" with the reason, and the domain is
  listed "Not finished" in that account.
- The created pages list "System user created", "Folder /home/<username>/domains/<domain> created" and "Domain
  <domain> created". Milestone 2's welcome words `|domain|` and `|ip|` become the domain of the form and the
  account's address, and the default texts get their "Domain: |domain|" line back.
- The account pages show the first domain ("example.com and 1 more") and the address; the lists show the number of
  domains.
- Deleting an account first removes its domains (configuration, pools, records, logs) and reloads both services,
  then frees its addresses, then removes the system user as before. `userdel` takes the home folder with it. The
  root service refuses `delete_user` while it still has a record of a domain for that name, and ends the account's
  processes before `userdel` (see `delete_user`), since `userdel` refuses a user that still runs one.
- The typed confirmation (148): "Delete" posts the ticked rows; the list is shown again with the dialog open,
  naming what goes ("Deletes the reseller, its 5 users and all their sites. This cannot be undone." and the like),
  with the ticked names inside the dialog's form. The red button posts them with the typed word. The server deletes
  only when the word is the one name ticked, or `delete` for several; a wrong word shows the dialog again with 422.
  `panel.js` opens a dialog marked open with `showModal`.

### Activity: steps, output and Stop

- An Activity entry gets steps (a fixed phrase with checked names, and a state: waiting, running, done, failed, not
  done) and output lines with their moment. The steps are the root operations of the job; the output is what the
  root service answered for each, at most 40 lines of 400 bytes per operation: its own phrases ("wrote
  /etc/apache2/sites-available/panel-example.org.conf") and the last lines of a program whose run failed.
- Written with steps for: adding, deleting, suspending and unsuspending a domain; every change of a domain's site
  or PHP settings; a change of the address list; the start-up run. Saving the PHP defaults does not touch the
  server and is written as milestone 2 writes a settings save.
- "What" in the list (034) is now a link to the entry (035): title, result label, "For", "Started by", start and
  duration, the Steps card, the Output card. While the entry runs the page reloads every 2 seconds.
- "Stop" marks a running entry. The job looks at the mark before it starts each step: it then starts none, the
  remaining steps become "not done" and the entry ends with the new result "Stopped". What was done stays done, as
  after a failed step. Only admins see entries and stop them.
- `sites` reports each step through a function it is given and learns from its answer whether to go on; the page
  handler passes one that writes to `activity`, so `sites` does not import `activity`.

### The root service

How its requests grow:

- A request is still one line of JSON on one connection, now `{"operation":"<name>","fields":{...}}` and at most
  131072 bytes. The line is read into the name and the raw `fields`; `fields` is then read into the struct of that
  one operation with unknown, repeated and case-variant members refused (encoding/json/v2, as now). `create_user`
  and `delete_user` move to this form with their one field.
- The answer is one line of at most 131072 bytes: `ok`, `error`, `output` (the lines above) and, for the three
  operations that read, `result`. `panel-web` waits 90 seconds for it.
- Every field is checked again with the same rule functions `panel-web` uses (package `siterules`), lists against
  the caps above, before anything is touched. A name twice inside one request refuses it.
- "A panel account" below means: the name follows the username rule, the system has that user, it is a member of
  `panel-accounts`, its uid is 1000 or more and its home is `/home/<username>`.
- Still one operation at a time. Every program is started with an argument list, an empty environment but `LANG=C`
  and the fixed `PATH`, and is killed after 60 seconds, `useradd` and `userdel` included. The log line of an
  operation names the operation, the account, the domain and the outcome, and never the fields `password` and
  `text`.
- Work inside a home folder is done by a second copy of the program: `panel-root` starts itself again (the path
  from `os.Executable`) with the one argument `account-work`, with the uid and gid of the account, no other groups,
  the empty environment and working folder `/`, hands it the checked task as one JSON line and reads one line back.
  The copy opens `/home/<username>` with `os.OpenRoot` and reaches everything through it, so a link an account made
  leads nowhere outside its home, and the kernel refuses whatever the account itself could not do. The copy does
  nothing when its own uid is 0 or is not the uid named in its task.
- Staged files: the site files, the default-sites file and the pool files are never loaded untested. Before the
  root service changes or removes such a file F it keeps the old content as `F.previous`, or an empty `F.absent`
  when there was none (neither ends in `.conf`, so Apache and PHP-FPM skip them), unless one of the two is already
  there. New content is written to `F.new` and renamed over F. A file that already holds the asked content is left
  alone and nothing is kept. The two reload operations test first and then either drop what was kept or put it all
  back.

The operations it adds, each with its fields:

- `make_site_folders` (`username`, `domain`). Checks: a panel account; the domain rule. As root, after `Lstat` says
  `/home/<username>` is a folder owned by the account: `Lchown` to group `www-data`, `Chmod` 0750. As the account:
  `domains/<domain>/public_html/cgi-bin` with every folder above it (mode 0755), `tmp` and `tmp/<domain>` (0700),
  and `index.html` in a `public_html` it has just made. No program.
- `make_subdomain_folder`, `remove_subdomain_folder` (`username`, `domain`, `label`) and `remove_site_folders`
  (`username`, `domain`). Checks: a panel account; the rules. As the account: make
  `domains/<domain>/public_html/<label>` (there already as a folder is fine, anything else there refuses); remove
  it with its content; remove `domains/<domain>` and `tmp/<domain>` with their content. Removing what is not there
  is fine. No program.
  - Before a tree is removed, every folder in it gets mode 0700 through the `os.Root` (a walk that does not follow
    links and touches folders only). Without it a tree that holds a folder without write permission can never be
    removed as the account, and the delete would fail at every repeat. Tried as a normal user: `RemoveAll` on a
    tree with folders of mode 0500 and 0555 (what Go's module cache and some installers leave) answered
    "permission denied", and passed after the walk.
- `write_php_pool` (`username`, `domain`, `memory_mb`, `upload_mb`, `run_seconds`, `opcache`, `show_errors`,
  `extra` as a list of `name` and `value`). Checks: a panel account; every value by the PHP rules; no record of
  this domain under another username. Writes the record and stages the pool file from the template above. No
  program.
- `reload_php` (no fields). Runs `/usr/sbin/php-fpm8.5 --test`. Exit 0: drops what was kept in `pool.d`, then runs
  `/usr/bin/systemctl reload php8.5-fpm.service`. Otherwise: puts every kept file back, reloads nothing and answers
  failed with the test's output.
- `write_site` (`username`, `domain`, `address`, `suspended`, `cgi`, `subdomains` as labels, `pointers` as `name`
  and `alias`, `redirects` as `path`, `destination` and `code`, `mime_types` as `type` and `extensions`, `handlers`
  as `handler` and `extensions`, `protected` as `number`, `path` and `prompt`). Checks: a panel account; every
  value by its rule; `cgi-script` only with `cgi`; no record of this domain under another username; no name the
  file would answer on twice; none of those names on a `ServerName` or `ServerAlias` line of another domain's site
  file, whichever account that one belongs to (read from `sites-available/panel-*.conf` as the files are at that
  moment, which the root service wrote from its own template). Writes the record; makes the log folder; makes
  `/etc/server-panel/htpasswd/<domain>/` with an empty file for each `number` that has none and removes the files
  of numbers not in the request; stages the site file from the template below and makes its link. No program.
- `remove_site` (`username`, `domain`). Checks: the username rule and the domain rule; the record is under this
  username or there is none. Stages the removal of the site file and the pool file, removes the link, the htpasswd
  folder, the log folder and the record. Fine when nothing is there. No program.
- `write_default_sites` (`addresses`, at most 256). Checks: the address rule, none twice. Stages
  `000-panel-default.conf` and makes its link.
- `reload_web_server` (no fields). Runs `/usr/sbin/apache2ctl configtest`. Exit 0: drops what was kept in
  `sites-available`, then runs `/usr/bin/systemctl reload apache2.service`. Otherwise: puts every kept file back,
  makes the links match the panel's files, reloads nothing and answers failed with the test's output.
- `set_directory_user` (`domain`, `number`, `name`, `password`). Checks: the rules; the file for that number
  exists. Runs `/usr/bin/htpasswd -i -B -C 10 /etc/server-panel/htpasswd/<domain>/<number> <name>` with the
  password and a line feed on standard input.
- `remove_directory_users` (`domain`, `number`, `names`, at most the cap). Same checks. Runs `/usr/bin/htpasswd -D
  <file> <name>` for each; a name that is not in the file is fine.
- `read_error_pages` (`username`, `domain`): answers which of the four files exist. `read_error_page` (`username`,
  `domain`, `code`): answers the text, or that it is not editable. `write_error_page` (the same and `text`) and
  `remove_error_page`. Checks: a panel account; the rules. All as the account, inside
  `domains/<domain>/public_html`. No program.
- `list_folders` (`username`, `domain`, `path`). Checks: a panel account; the path rule. As the account: reads at
  most 1000 entries of the folder and answers the folders among them as said under Directory password protection,
  and whether the folder itself exists.
- `write_log_rotation` (`keep`, 0 to 99). Writes the logrotate file from its template. No program.
- `delete_user` checks one thing more: no record under `/etc/server-panel/sites/<username>/`. For a panel account
  it then ends the account's processes: the account-work copy, as the account, sends SIGKILL to process -1, which
  for a caller without rights is every process of its own uid and no other. Then `userdel`; while it exits with 8
  ("user ... is currently used by process"), it is run again after one second, five times at most. Tried: a
  `sleep` that an account's PHP had started with `exec` was still there 17 seconds after its pool was removed and
  PHP reloaded (the pool's worker was gone within 3), so waiting alone does not help. Tried under the unit's
  sandbox, with one process each of two accounts: `userdel` exited 8; after the signal the first account's process
  was gone, the second's still ran, and `userdel` passed.
- That a name is answered by one site only is checked twice: by `panel-web` across the server, and by `write_site`
  against the site files the root service wrote itself, pointers and subdomains included, so a request that hands
  one account a name of another is refused whatever the web part checked. The site files are staged and put back
  with a failed test, so they never claim a name that was refused; the records stay empty files. The rule about
  names under and above another account's domain is `panel-web`'s alone: for Apache those are different names.

The site file, whole. Lines in square brackets are written only when the request has them; every site in the file
names the same address:

```
# Written by the server panel for account <username>. A change made by hand is overwritten.
<VirtualHost <address>:80>
    ServerName <domain>
    ServerAlias www.<domain> [<alias pointer> www.<alias pointer> ...]
    DocumentRoot "/home/<username>/domains/<domain>/public_html"
    ErrorLog /var/log/server-panel/sites/<domain>/error.log
    CustomLog /var/log/server-panel/sites/<domain>/access.log combined
    [SuexecUserGroup <username> <username>]
    [ScriptAlias /cgi-bin/ "/home/<username>/domains/<domain>/public_html/cgi-bin/"]
    [RedirectMatch <301|302> "<pattern>" "<destination>"] ...
    <Directory "/home/<username>/domains/<domain>/public_html">
        Options IncludesNOEXEC [ExecCGI]
        AllowOverride None
        Require all granted
        DirectoryIndex index.html index.shtml index.php
        <FilesMatch "\.php$">
            <If "-f %{REQUEST_FILENAME}">
                SetHandler "proxy:unix:/run/php/panel-<domain>.sock|fcgi://localhost"
            </If>
        </FilesMatch>
        [<FilesMatch "\.(<ext>|<ext>)$">
            SetHandler <cgi-script|server-parsed>
        </FilesMatch>] ...
        [AddType <type> .<ext> .<ext>] ...
        <If "-f '%{DOCUMENT_ROOT}/401.shtml'">
            ErrorDocument 401 /401.shtml
        </If>
        (the same for 403, 404 and 500)
    </Directory>
    [<Directory "/home/<username>/domains/<domain>/public_html/<path>">
        AuthType Basic
        AuthName "<prompt>"
        AuthUserFile "/etc/server-panel/htpasswd/<domain>/<number>"
        Require valid-user
    </Directory>] ...
</VirtualHost>
```

- After it, one site per subdomain: the same, with `ServerName <label>.<domain>`, no `ServerAlias`, `DocumentRoot`
  ending in `/public_html/<label>`, its own two logs, no `ScriptAlias` and no `RedirectMatch`; its `<Directory>`
  blocks are the domain's, word for word (a block inside one site does not count for another: tried, a subdomain
  without them answered 403).
- Then one site per pointer that is no alias: `ServerName <pointer>`, `ServerAlias www.<pointer>`, the domain's two
  logs and `Redirect 301 / http://<domain>/`.
- A suspended domain: every site of the file keeps its names and logs and has `Redirect 503 /` and nothing else.
- The default-sites file: `<VirtualHost *:80>` with `ServerName default.invalid` and `Redirect 404 /`, then the
  same for `<address>:80` with `ServerName <address with - for .>.default.invalid`, per address.

The units:

- `panel-root.service` gets four changes, each with its reason in the unit's comments: `CAP_SETUID CAP_SETGID`
  added to `CapabilityBoundingSet` and a line `SystemCallFilter=@setuid` (to become the account);
  `RestrictAddressFamilies=AF_UNIX AF_INET` (`apache2ctl configtest` opens a socket for every `Listen` line;
  `PrivateNetwork=yes` stays, so such a socket reaches nothing); `/var/log` added to `ReadWritePaths` (the site
  logs' folders, and `php-fpm8.5 --test` opens `/var/log/php8.5-fpm.log` for writing). Every other line stays,
  `NoExecPaths=/` with `ExecPaths=/usr`, `MemoryDenyWriteExecute` and `PrivateNetwork` included.
  - Tried on 2026-12-10 in a throw-away Ubuntu 26.04 container running systemd (with the capabilities the try-out
    container gets), from a unit with this file's sandbox lines and each program started with the root service's
    environment. As the unit is today: `apache2ctl configtest` fails ("Address family not supported by protocol:
    AH00078: alloc_listener: failed to get a socket", then "Syntax error on line 5 of /etc/apache2/ports.conf"),
    and `php-fpm8.5 --test` fails ("failed to open error_log (/var/log/php8.5-fpm.log): Read-only file system").
    With the four changes: `configtest` "Syntax OK" exit 0, `php-fpm8.5 --test` exit 0, `systemctl reload` of
    `apache2.service` and of `php8.5-fpm.service` exit 0, `htpasswd -i -B -C 10` exit 0, and a Go program that
    starts itself again with the account's uid and gid made a folder in the home, was refused in `/etc` and sent
    the signal of `delete_user`.
  - With only the one file `/var/log/php8.5-fpm.log` writable and that file moved away before the unit started,
    the test failed with exit 78; hence the folder, which does not depend on what log rotation does to the file.
  - Stage 1 repeats all of it with the real `panel-root` from the real unit, `useradd` and `userdel` included.
- `panel-web.service` additionally allows AF_NETLINK (Go's `net.InterfaceAddrs` asks the kernel over netlink) and
  still runs no program.
- Ubuntu's `apache2.service` and `php8.5-fpm.service` are used as installed.

### The install step

`deploy/install-web-server.sh`, run once as root after the panel's own install, with a step in the README; the
try-out image runs it too. It does exactly this:

- `apt-get install --yes apache2 php8.5-fpm apache2-suexec-custom logrotate` (in 26.04's archive:
  2.4.66-2ubuntu2.9, 8.5.4-0ubuntu1.8, 2.4.66-2ubuntu2.9, 3.22.0-1build1).
- `a2enmod proxy_fcgi include suexec cgid`; `a2dissite 000-default`; `a2disconf serve-cgi-bin` (it maps `/cgi-bin/`
  of every site to `/usr/lib/cgi-bin`); `a2dismod status` (see How accounts are kept apart).
- Writes `/etc/apache2/suexec/www-data` with the two lines `/home` and `public_html/cgi-bin`, so suexec runs
  scripts under `/home` (as shipped it names `/var/www`).
- Makes `/var/log/server-panel` and `/var/log/server-panel/sites` (root, group `panel`, 0750),
  `/etc/server-panel/sites` (0755) and `/etc/server-panel/htpasswd` (group `www-data`, 0750).
- `systemctl restart apache2`.

### Code

- New packages: `internal/siterules` (every rule of this plan that the root service checks again, as pure
  functions: names, address, redirect, mime type, extensions, handler, folder path, prompt, directory user and
  password, PHP settings and extra lines, error page text); `internal/ips` (the address list, assignment, the
  accounts' addresses); `internal/sites` (domains and everything that belongs to one, the name checks across the
  server, the limits, the description of a site, the jobs); `internal/sitelogs` (reading a log's tail, the filter,
  the list of backups); `internal/perlmodules`.
- Grown: `internal/rootapi` (the request and answer forms, the fields of each operation, one client method per
  operation); `internal/rootservice` (the operations, the three templates through text/template, staged files, the
  account-work task); `cmd/panel-root` (the `account-work` mode); `internal/activity` (steps, output, the stop
  mark, the result "Stopped"); `internal/accounts` (the two functions it calls before a delete and after a change
  of suspension or limits, setting the own e-mail address, the confirmation word); `internal/settings` (the four
  PHP defaults); `internal/web` (the pages, the typed confirmation, the home pages); `cmd/panel-web` (wiring, the
  start-up run); `deploy/` (the script, the units, the try-out image).
- Dependencies point one way: `web` uses `sites`, `ips`, `sitelogs`, `perlmodules`, `activity` and `accounts`;
  `sites` reads `accounts`, `ips` and `settings` and uses `siterules`; `ips` reads `accounts`; `rootservice` uses
  `rootapi` and `siterules`; `siterules`, `sitelogs` and `perlmodules` use nothing of the panel. `sites` reaches
  the root service through an interface of its own, as `accounts` does, so its tests run against a stand-in. The
  clock, the DNS lookup, the interface addresses and the folders of logs and Perl come in from `cmd`.
- Database, schema number 3, one transaction from 2 as milestone 2 does it. Tables: `ips` (address, netmask,
  status, the account it is assigned to), `account_ips` (username, address), `domains` (name, username, suspended,
  not finished, the five PHP settings), `php_extra` (domain, name, value), `subdomains` (domain, label), `pointers`
  (name, domain, alias), `redirects` (domain, path, destination, code), `mime_types` (domain, type, extensions),
  `handlers` (domain, handler, extensions), `protected_directories` (number with AUTOINCREMENT, domain, path,
  prompt), `directory_users` (number, name), `activity_steps`, `activity_output`, and the column for the stop mark
  on `activity`. Everything that hangs on a domain refers to `domains (name)` with ON DELETE CASCADE. `domains` and
  `account_ips` refer to `accounts (username)` without it: an account's domains go through the delete steps first.
- Build order, each stage ending with `tools/go vet ./...` and `tools/go test -race ./...` passing: (1) the install
  script and the try-out image, and in it, by hand, the things only a real systemd shows: every program the root
  service runs, started by the real `panel-root` from its real unit (`apache2ctl configtest`, `php-fpm8.5 --test`,
  both `systemctl reload`s, `htpasswd`, `useradd`, `userdel`, and the account-work copy with its folders and its
  signal; see The units for the lines already tried), suexec and reading under `/home` inside Ubuntu's
  `apache2.service`, and `panel-web` reading the log folder; (2) `siterules`; (3) the root service's new request
  form, staged files, account work and operations, with golden files for the templates; (4) `ips` with its pages
  and the default sites; (5) `sites` for domains with 080, 081, the create forms, deleting and the typed
  confirmation; (6) Activity's steps, 035 and Stop; (7) subdomains, pointers, redirects, mime types, handlers; (8)
  protected folders and error pages; (9) PHP settings and 031; (10) logs, rotation, statistics, Perl modules; (11)
  the run in the container.
- If stage 1 shows that suexec cannot work inside Ubuntu's `apache2.service`, CGI is left out: no `cgi-script`
  choice, no `SuexecUserGroup`, `ScriptAlias` or `ExecCGI`, and the install step without `suexec` and `cgid`. It is
  not solved by loosening Ubuntu's unit.

### Tests

- Table tests for every rule in `siterules`, each with the hostile values that matter for its file: a quote, a
  backslash, a line break, `${APACHE_RUN_USER}`, `%{file:/etc/passwd}`, `$2`, `$1` without a star, `..`, an empty
  segment, `proxy:unix:/run/php/x.sock|fcgi://localhost` as handler and as mime type, `application/x-httpd-cgi`,
  `open_basedir = /` and `auto_prepend_file = x` as extra lines, a user name with `:` or a leading `-`, a password
  of 73 bytes or with a line feed, an address with a leading zero, 127.0.0.1 and 0.0.0.0, a netmask with a gap.
- The templates against golden files: a full site, a suspended one, one without CGI, the default sites, a pool, the
  logrotate file. And for any accepted request, built by a table of nasty but valid values: no line of the output
  holds a value outside its quotes, and the count of `<VirtualHost` lines is what the request implies.
- The root service against a stand-in system: every operation with each check failing; a record under another
  username; `delete_user` with a record; staged files (a second write before the reload keeps the first
  `.previous`; a failed test puts back a changed file, removes a new one and restores a removed one; a passed test
  drops them; the same content writes nothing); the log line without password and text; a request of 131073 bytes;
  fields of another operation; a program that hangs; a `write_site` whose pointer, `www.` form or subdomain name
  stands in the site file of another domain, of another account and of the same one; `delete_user` with `userdel`
  answering 8 once and then 0, and 8 every time.
- Account work for real, as the test's own user in a temporary home: the folders and modes; a link named
  `public_html` that points outside; a file where a subdomain's folder should be; an error page over a link; 1001
  entries and odd names in a listing; removing a tree with folders of mode 0500 and 0555; a task that names
  another uid than the copy runs as.
- `sites` against a stand-in root service that fails or gives no answer at each step: the row marks, the undo of a
  row change, the limits of the account and of its reseller, the name checks (the same name, `www.` forms, under
  and above another account's domain, the panel's hostname and previous hostname), the loop check of a redirect,
  Stop between steps, the start-up run; a second change while the stand-in holds the first: busy after the wait
  (a value the test sets short), no row written, and the first job ends as if alone; a failed test shows the
  fixed sentence and its output only in the entry; a second view of the pointers within the minute asks the
  stand-in DNS nothing.
- `ips`: every status change by a table of status, assignment and who asks; the IPs limit; the address list of each
  create form; what deleting a user and a reseller frees; an address the server does not carry.
- Pages by milestone 1's table of role, route and target: another account's domain in every route of this milestone
  answers 403 and changes nothing; a ticked row of another domain refuses the request; the typed confirmation with
  the wrong word, with one row and with several; an acting session leaves its Activity entry; no typed text comes
  out unescaped, log lines included (a request line with `<script>` in the access log).
- `sitelogs`: the two time formats, a cut first line, the 500 and 2000 limits, bytes that are not UTF-8, a backup
  name that is not on the list. `perlmodules`: a folder tree with versions in the forms Perl files use.
- In the container, with real Apache and PHP-FPM: an admin adds the container's address; a reseller and a user are
  created with domains; `curl --resolve` gets the index page, a PHP file that prints its user (the account), a CGI
  script that prints its user (the account), a subdomain, an alias pointer, a redirecting pointer, each kind of
  redirect, a mime type, a protected folder with and without the password, an error page with and without its file,
  503 from a suspended domain and from a suspended account's domain, 404 for an unknown name. A second account's
  PHP cannot read the first one's file; a link to it, made by that PHP with `symlink()`, answers 403; the same PHP
  asking `http://127.0.0.1/server-status` and the account's own address for it gets 404. A session of one domain
  outlives a view of the account's other domain whose `session.gc_maxlifetime` is 1. A redirect destination the
  web part would never send, and a `write_site` that gives the user's domain as a pointer of the reseller's, each
  put into a request by hand over the socket as `panel`, are refused by the root service. A second domain of the
  user in which its PHP made a folder of mode 0500 with a file in it is deleted from 080, and its folder is gone.
  The user's PHP starts a `sleep` with `exec`; deleting the reseller then leaves no site file, pool, record, log
  folder, home folder, process or system user, and both services still pass their tests.

### Rules of earlier milestones that change

- Milestone 1's rule 1: the request form, its size and the list of operations. Rule 3: `delete_user` also refuses
  while the root service has a record of a domain, and ends the account's processes before it removes the user.
  Rule 8: the routes a user reaches. Rule 10: deleting an account removes its sites first, and asks for the typed
  word. Rule 14 gains its twin: after any requests, finished domains match the root service's records and site
  files one for one.
- Milestone 2: "the root service gets no new operation" ends here; the welcome words `|domain|` and `|ip|` are
  known; Administrator settings refuses a hostname a site answers on; "Apache log backups to keep" takes effect.
  The rule-writer gets this list with the plan.

### What later milestones hook into

- DNS (4): adding and deleting a domain or pointer get a step for the zone; the "Name server" columns; "Points at
  this server" can ask the server's own zones.
- Files and FTP (5): the folders made here and the account-work copy of `panel-root`, which is the way to do
  anything in a home folder; "Rename" on 099; the decision about `.htaccess`.
- E-mail (7): the domain as the mail domain; the notification tick of the create forms.
- Certificates (8): a second `<VirtualHost <address>:443>` per site from the same template and description, the
  Let's Encrypt tick on 081, the redirect to HTTPS.
- Usage (10): the access logs are in `combined` format with the bytes sent per request, one file per site; the
  Bandwidth and Disk fields, columns and rows left out above; locking a suspended account's system user.

### Left out

- `.htaccess` (see How accounts are kept apart), so rewrite rules of the account's own do not work yet. Chris may
  rule otherwise before milestone 5.
- IPv6, and servers whose public address is not on an interface (behind NAT): the address check would refuse it,
  and "Points at this server" would compare the wrong address.
- Changing an account's address after it was created; moving a domain to another account; renaming a domain.
- PHP versions other than 8.5, installing one from the page, PHP extensions beyond what `php8.5-fpm` brings
  (databases bring theirs in 6).
- Everything the Pages part names as left out, with its milestone there.
- The API of milestone 2 does not get domains.
- Known limits:
  - No list of public suffixes: an account that adds `co.uk` first keeps every other account from adding a name
    under it until an admin deletes it. Nobody's ownership of a domain is checked.
  - Ubuntu's `apache2.service` mounts `/home` read-only for Apache and what it starts, so a CGI script reads the
    account's files but cannot write there; PHP can, since it runs under PHP-FPM.
  - Apache's documentation on leaving out `FollowSymLinks`: "should not be considered a security restriction, since
    symlink testing is subject to race conditions". The race is open from this milestone on: an account's PHP runs
    as the account in its own home and makes links there (`symlink()` answered true in the container; Ubuntu's
    `php.ini` leaves `disable_functions` empty). An account that wins it reads, through Apache, a file of another
    account that is readable for everyone, since Apache passes through every home by its group; files are made
    with mode 0644 unless a site says otherwise, so another site's configuration file with its passwords counts.
    PHP and CGI of another account stay shut out by the home folder's mode. Nothing in this plan closes the race:
    Apache 2.4 has no option that tests a link without it, and `disable_functions` for `symlink` and `link` is left
    unset because `exec` and CGI make links all the same.
  - The site logs belong to root and count against no quota. `maxsize` bounds a log at each daily run, not between
    two runs, and the backups add up to "backups to keep" times the size per log, until usage accounting (10).
  - `write_site` reads every panel site file for its name check, so the start-up run over N domains reads N times
    N small files. Fine for hundreds of domains; a list kept in memory is the way out beyond that.
  - A file an account's PHP or CGI leaves in `/tmp` belongs to its uid, and `useradd` gives a deleted account's uid
    to the next one.
  - When the root service gives no answer to a change, the system may hold the change although the row was undone,
    until that domain's next change or the next start writes the file again.
  - Suspending an account whose sites cannot be written at that moment keeps it out of the panel but leaves its
    sites up until the next start or change; the list says so.
  - An account whose delete stopped after its sites were removed keeps its sign-in but has no sites and no address,
    and can only be deleted again.
  - "Points at this server" asks DNS at most once a minute per pointer; that view of 139 can take 2 seconds.
  - A reload of PHP is a signal to the one master process of all pools, and one job at a time means a reseller with
    hundreds of domains holds other changes while its sites are written: they get the "busy" answer after 10
    seconds and have to be sent again.
  - The Server address cannot be changed without deleting every domain.

Needs Chris: nothing. Apache, PHP-FPM, suexec and logrotate are in Ubuntu 26.04's archive, and no Go dependency is
added. Worth Chris's eye all the same, because they are choices he may want otherwise: `.htaccess` off, CGI through
suexec with the fallback of leaving CGI out, the panel never changing the network, one pool per domain, the link
race this plan leaves open (Known limits), and deleting an account ending whatever that account still runs.

Checked for this plan, 2026-12-10, in a throw-away `docker.io/library/ubuntu:26.04` container (removed afterwards;
nothing was installed on this machine), with `apache2`, `php8.5-fpm`, `apache2-suexec-custom` and `logrotate` from
the archive, two test accounts and the files of this plan written by hand:

- The package versions above; Apache's enabled modules and confs as installed (`proxy_fcgi`, `include`, `suexec`
  and `cgid` are off, `serve-cgi-bin` and `000-default` are on); `apache2.conf` (`Timeout 300`, `<Directory />`
  denied, the `combined` format with `%O`, `IncludeOptional sites-enabled/*.conf`); what `a2ensite` makes (a link
  to `../sites-available/<file>`).
- `apache2ctl configtest` answers "Syntax OK" with exit 0 and names file and line with exit 1; `php-fpm8.5 --test`
  answers exit 0, and exit 78 with "cannot get uid for user" for a pool of a user that does not exist; `php-fpm8.5
  --help` for `--test`; the units of both services (`ExecReload`, Apache's `ProtectHome=read-only` and
  `PrivateTmp`, no sandboxing on PHP-FPM); the pool `www` and `/run/php`.
- Served for real, without systemd: PHP as the account from the pool file as written above, with these lines seen
  in effect: `memory_limit`, `opcache.enable` on and off, `max_input_vars`, `session.save_path`, `display_errors`;
  a static file through a home of mode 0750 and group `www-data`; the other account's PHP refused; the link
  refused; CGI by `FilesMatch` and by `ScriptAlias` as the account, with `suexec -V` (`AP_UID_MIN=100`, its
  settings folder) and the settings file; `IncludesNOEXEC`; basic authentication from a bcrypt file;
  `ErrorDocument` inside `<If -f>`; `RedirectMatch` with `\.`, `$1` and the carried query string; `${...}` replaced
  and `%{...}` not; `Redirect 301 / http://...` keeping the path; `Redirect 404 /` and `Redirect 503 /`; the
  default site winning for an unknown name; PHP's errors in the site's error log; both log formats; a `<Directory>`
  block not reaching a second site; the `.htaccess` trial above.
- `htpasswd`: its usage text (`-i`, `-B`, `-C`, `-D`), `/usr/bin/htpasswd`, the file keeping owner, group and mode
  0640 across updates, exit 0 for deleting a name that is not there, a 72-byte password checked back with `-v`,
  exit 6 for a name with `:`.
- Apache's internal types and handler names, read out of its module files. Perl's `@INC` and where versions stand
  in its files. `logrotate -d` on the planned file (with a pattern one folder less deep), with `rotate 3` and
  `rotate 0` ("no old logs will be kept"); its daily timer; `su root adm` in `logrotate.conf`.
- With `tools/go doc` on Go 1.27.5: `os.Root` (methods cannot leave the folder, links included; `MkdirAll`,
  `RemoveAll`, `Rename`, `WriteFile`, `ReadFile`, `Lstat`), `syscall.Credential`, `exec.CommandContext`,
  `net.InterfaceAddrs`; in Go's source, that it uses netlink.
- On the web: php.net's supported versions (8.5: security fixes until 31 December 2029); Apache's mod_alias page
  ("If the status is not between 300 and 399, the URL argument must be omitted"; `Redirect` appends the rest of the
  path; expression syntax only for `Redirect` inside `<Location>`), its mod_cgi page (the sentence on
  `application/x-httpd-cgi` quoted above) and its core page (the sentence on `FollowSymLinks` quoted above;
  `IncludesNOEXEC`: "the #exec cmd and #exec cgi are disabled"; `<If>`: "Only directives that support the directory
  context can be used within this configuration section").
- Not checked then, and so stage 1 of the build order: anything that needs systemd (the reloads through
  `systemctl`, both sandboxes), since the throw-away container had none. The root unit's sandbox was tried after
  the critic (see The units); suexec inside Ubuntu's `apache2.service` and `panel-web`'s sandbox remain.

### Changed after the critic (2026-12-10)

One critic went over this plan. Each of its eleven findings was checked against the plan, the drawings and the
code, and those about a program in two throw-away `ubuntu:26.04` containers (one running systemd; both removed)
and one throw-away program under `tools/go`. What was tried stands where the plan changed.

Changed:

- 1, `/server-status`: confirmed (200 on 127.0.0.1 and on the machine's own address). The install step runs
  `a2dismod status`; How accounts are kept apart says why.
- 2, links: confirmed. The known limit no longer says that no account can make a link; it names the race as open
  now and what it gives away.
- 3, a name of another account: `write_site` refuses a name that stands on a `ServerName` or `ServerAlias` line
  of another domain's site file. The critic's fix, the names in the record file, was not taken: the record is not
  staged, so after a failed test it would claim names that were refused, and staging it beside the records would
  put `.previous` and `.new` files where a domain can be called `x.new`.
- 4, the lock: a request waits 10 seconds for it and then answers 503 without storing anything; a job that runs
  is not cut short by the browser.
- 5, a delete that wedges: folders get mode 0700 before a tree is removed; `delete_user` ends the account's
  processes and repeats `userdel` on exit 8. The critic's fix for the second, waiting 15 seconds, was not enough:
  a process started by PHP's `exec` does not end by itself, while the pool's worker ends with the reload.
- 6, the unit: tried instead of left to stage 1. Two programs fail under today's unit (`apache2ctl configtest`
  for the address family, `php-fpm8.5 --test` for its log); the four changes under The units settle them.
  `MemoryDenyWriteExecute`, `NoExecPaths` and `PrivateNetwork` did not stand in the way. Stage 1 names every
  program.
- 7, sessions: a folder per domain, `tmp/<domain>`; confirmed with two pools.
- 8, log size: `maxsize 100M`, and the limit of it under Known limits.
- 9, the test's output: a fixed sentence on the form, the output in Activity and the server's log only.
- 10, 082: the bandwidth sentence is listed as left out (10); the "Warning address" card is listed under "Differs
  from the drawing on purpose" with a helper line that says what it saves.
- 11, DNS lookups: answers are kept for 60 seconds.
- Tests: a point each for the request to `/server-status`, `symlink()` from PHP, a tree with folders that cannot
  be written, a process that outlives its pool, the wait for the lock, another account's name in `write_site`,
  the sessions of two domains, the fixed sentence and the kept DNS answers.

Turned down:

- 2, in part: `disable_functions` for `symlink` and `link`. `exec` and CGI make links all the same, so it would
  close nothing.

Seen while checking and not settled here, because no finding asked for it:

- A reload of PHP-FPM ends the PHP requests that run at that moment, in every pool: a request that slept got 503
  two seconds in, when `systemctl reload php8.5-fpm.service` was sent (Ubuntu's `php-fpm.conf` leaves
  `process_control_timeout` at 0). Every added domain and every saved PHP setting reloads PHP.
- The address pages write the default sites and reload the web server; the plan does not say that they take the
  lock of `sites`.

### As built (2026-12-11, awaiting Chris's review)

Built by agents in the eleven stages of the build order; the Go code grew from about 31,700 to about 57,700 lines
with tests. New packages: `siterules`, `ips`, `sites`, `steps`, `sitelogs`, `perlmodules`; the root service gained
the 18 site operations and the account-work copy. Stage 1 found suexec working inside Ubuntu's `apache2.service`,
so CGI stayed in. Stage 11 walked the panel's real pages with curl in a freshly built `server-panel-try` (admin,
reseller, two users, every domain page, Stop, the start-up run, deleting a reseller with its users and a running
process) and every check passed with nothing to fix. The archive now has apache2 2.4.66-2ubuntu2.10 (the plan
names 2.9).

Choices the agents made where the plan was silent:

- Install: `deploy/try-out/check-install.sh` checks the install step's rules in the container (modules, site and
  confs as `a2query` sees them, the suexec file, folder owners and modes, the units' effective properties) and
  `start.sh` fails when it fails; the Containerfile installs the web server before the two programs, so a rebuilt
  program reuses the cached apt layer.
- `siterules` also holds what both sides need the same answer to: `AnsweredNames`, `SubdomainSiteName`,
  `RedirectLoops`, `Repeated`, `IsFolderName`, `ExtraSettingIsSwitch`, `ErrorPageCodes`, the redirect and error page
  code checks and the netmask. `ParseExtraLines` drops all white space around line, name and value, a browser's CR
  included. A subdomain's site name has no length check: 63 plus 80 bytes stays inside the hostname rule.
- Root service: `write_site` also refuses redirect loops and a protected path or number given twice; an error page
  counts as there only when it is a regular file (links, pipes and folders are "not editable" and never read);
  `list_folders` answers how many folders cannot be protected and whether the list was cut; `remove_site` also
  removes the account's empty record folder and names only what was there; `delete_user` ends processes only for a
  full panel account and stops when that fails. Every changing client method answers its output lines beside the
  error, except `CreateUser` and `DeleteUser`, which `accounts` uses unchanged.
- IP addresses: a ticked address not on the actor's page answers 403, one whose state does not allow the button 422
  with a sentence above the list. A reseller with unlimited IPs gets no address by itself, and one for "Assigned".
  "Assign to" lists resellers, then admins. The server's address goes only when it is the last, no domain exists and
  no account has it. Deleting a reseller first lets its addresses go (`accounts.Service.CallBeforeDelete`, which
  runs the removal of the account's sites and then `ips.Release`).
- Sites: every job takes one server-wide lock (10 seconds, then 503 with `Retry-After: 10`) and runs on without the
  browser. A change of an account (suspension, package, limits) is stored even when its sites cannot be rewritten,
  and answers a 500 page saying so. When removing an account's sites or addresses fails, its "not finished" mark is
  put back, so the account stays usable and the delete can be sent again. Suspending or deleting several domains
  reloads per domain.
- Activity: package `steps` holds the job runner, which both `sites` and `ips` use without importing each other;
  the activity log follows it through a `Watcher` of four methods, so 035 lists every step before the first runs.
  Step phrases name their domain. A failed step's reason is its last output line; Stop adds "Stop asked by
  <admin>". A stopped job answers like a failed one, 500 with "An administrator stopped this before it was
  finished."; a Stop asked during the last step changes nothing. An entry without steps has a page too.
- Pages: 079 has a "Choose" button for the domain list (no script). 099 has the action "Protect this directory" for
  the folder shown, so `public_html` itself can be protected, and says when the list was cut. 100 asks
  `list_folders`, `write_site` and a reload on every Save with the tick; a user is listed only after
  `set_directory_user` succeeded. Saving or resetting an error page is a one-step job under the lock, so it has an
  Activity entry, and reloads nothing. 141's helper lists the 13 names an extra line may set; extra lines are shown
  in the order typed; a Save that changes nothing still writes the pool and reloads PHP. PHP defaults are stored as
  the form's text ("256M"). Logs (144) has a "Show" button, and "Follow new lines" sends `Refresh: 5`. An unknown
  `site=` label answers 404. Backed up logs lists every file name of the right shape, a deleted subdomain's
  included. The Perl list shows a module found in two folders twice and takes a version only when it looks like
  one. Error-log times are read in the server's zone. The own e-mail on 082 can be saved in an acting session and is
  written to Activity only then. Saving the server settings card writes the log rotation, unwatched under the
  lock; when that fails the setting stays stored, the page answers 500 and the next start writes it again.
- Test panels carry 203.0.113.10 to .13; hostco's test package has "Share server IP" so every test user can answer
  on the server's address.

Deviations from the plan or the drawings, each with its reason:

- `install-web-server.sh` restarts Apache only when `/run/systemd/system` exists, because no systemd runs during an
  image build; `apt-get update` is left to the Containerfile and the README.
- The hostname rule stands a second time in `siterules` (`isHostname`), because `siterules` may use nothing of the
  panel; `hostname_agreement_test.go` fails when it and `settings.CheckHostname` disagree.
- After a failed web server test the log folders of the put-back site files are made again, because Apache does
  not start with a missing log folder.
- The log rotation file is written in place, not staged, because logrotate would read a leftover `.new` in
  `/etc/logrotate.d`.
- After a passed test a failed `systemctl reload` puts nothing back, because what was kept is dropped first, as the
  plan orders it.
- `set_directory_user` does not count a folder's 50 users; `sites` does.
- The default sites are written and the web server reloaded only when an address is added or deleted: assign,
  unassign, share and free do not change the set of addresses. `ips` takes its own lock, not that of `sites`
  (the plan's open point).
- Deleting several addresses is one job with one entry; assign, unassign, share and free stay entries without steps.
- A handler a domain already has is refused ("Delete it to give it other extensions") instead of merged.
- A whole-site redirect to the domain's own subdomain is refused as a loop, and a pointer or subdomain is refused
  while a whole-site redirect leads to its name, because the root service counts all answered names.
- Folders of deleted subdomains are removed after the reload; when that fails the page says the subdomains are
  deleted but not every folder is removed. A DNS error and a timeout both show "No address".
- 084 shows only the column Subdomain plus the two log links; "Statistics" is left out by the plan.
- 031 also labels the run time "Longest run time (seconds)", because one rule reads both fields. A posted version
  other than 8.5 is refused at its field.
- `panel-web set-hostname` does not refuse a name a site answers on; only the Server card does.

Checked: in each stage rules were broken on purpose one at a time and a test failed for all but four of 315.
Not caught: an IP manager route moved to Reseller level, the POST of 141 registered without its domain guard (both
still refused inside `ips` and `sites`), the read cap of an error page (memory only) and one netmask clause that
`netip.ParseAddr` already covers. No breaker rule check and no fresh verifier ran on this milestone.

Known limits, not built:

- `write_site` removes the password files of folders no longer protected at once, not staged: when the web
  server's test then fails on an unprotect, the rows come back with their users but nobody gets in until a password
  is saved again.
- A job stopped or unanswered between `write_php_pool` and `reload_php` undoes the rows while the staged pool stays
  until that domain's next change or the next start.
- PHP's ini words (`no`, `none`, `null`, `false`) pass the rule as values of `date.timezone` and `default_charset`.
- The schema stayed at 3 while stages added tables: a database file made during the build lacks some and needs a
  fresh file.
- `accounts` waits 30 seconds for the root service while the client waits up to 90.
- Apache makes a site's logs root:root 0644; they are 0640 root:panel only after the first rotation.
- The API's suspend answers an account change its sites do not follow as its generic 500.
- A Stop for an entry number that does not exist answers 303 to a page that answers 404.
- No page and no dialog script was seen in a browser; they are checked through their HTML only.
- `write_site` takes any address that passes the address rule, also one the server does not carry (a breaker had
  10.0.0.147 written): the plan has the root service check every field by its rule, and no more. `panel-web`
  sends only the account's address, which the IP manager took from the server's interfaces.
- Add another domain answers "This domain is on the server already." for a name another account has, so the form
  tells that the name exists; the name has to be refused all the same.
- A `.cgi` file in a site whose account has no CGI is served as text, source and all; it is the account's own file.
- Site files and pool files are readable by everyone (0644). They hold no secret, but show how other accounts'
  domains are laid out.
- Ubuntu's own `www` pool runs as www-data and stays up. No site uses it; PHP-FPM needs one pool to start.

Changed after the breakers (2026-12-11; 24 breaker runs on the 12 rules, two angles each, about 2,000 attempts;
results in the session). Nine runs came back broken, on rules 1, 3, 4, 7, 9 and 12, and Claude judged them with
the observations. Each change below was first shown by a test that failed, then made:

- Rule 12 and m3r6-state, not finished means not served: a Stop between `write_site` and `reload_web_server` left
  the staged site file and its link, so the Not finished domain answered 200 after the next reload of any other
  change; a stopped delete left `panel-<domain>.conf.previous` and the domain answering. Now, when an add or a
  delete fails or is stopped, `sites` takes the domain off the server (`Service.runOnNotFinished`): `remove_site`,
  then a reload of PHP and one of the web server, each tried on its own, followed by nobody and not held back by
  Stop. A failed removal reloads nothing, since a reload would load what it was to remove. The reloads drop what
  was kept, so no `.previous` file stays. The folder and the row stay, and the domain can only be deleted. This
  replaces "may or may not answer" and, for the site and the pool, "nothing is cleared away" under Domains. Tests:
  `TestAddStoppedBetweenSteps`, `TestAddStopsAtTheStepThatFails`, `TestDeleteTellsTheWatcherAndStops`,
  `TestStopEndsARunningJobBeforeItsNextStep`.
- Rule 1: `/user?domain=<own>&domain=<another's>` answered 200, because only the first value was read. A `domain`
  given more than once now gets the same 403 (`chosenDomain`; `TestDomainOfAnotherAccountIsRefused`).
- Rule 3, another account's domain: `make_site_folders`, `remove_site_folders`, `make_subdomain_folder`,
  `remove_subdomain_folder`, `list_folders` and the four error-page operations did not look at the records. They
  pass through `accountOfDomain`, which now refuses a domain recorded under another username, as `write_site`,
  `write_php_pool` and `remove_site` did. `set_directory_user` and `remove_directory_users` named no account and
  rewrote another account's password file; they now take `username` (`panel-web` sends the domain's owner) and
  make the same panel-account and record checks
  (`TestOperationsRefuseADomainWithARecordUnderAnotherUsername`).
- Rule 3, a user taken out of `panel-accounts`: `remove_site` checked the username rule only, as the plan had it
  ("asks for no system user"), and removed everything. It now asks for a panel account like every other operation
  (`TestRemoveSiteRefusesAUserThatIsNoPanelAccountAnyMore`, `TestOperationsRefuseAUserThatIsNoAccountOfThePanel`).
  A user removed by hand keeps its sites until it is a panel account again.
- Rule 4: a `make_site_folders` refused at a file `tmp/<domain>` left `domains/<domain>`, `public_html` and
  `cgi-bin` behind. When it fails it now removes the folders it made, the last made first, and a folder whose mode
  could not be set is removed at once (`TestAccountWorkRefusesWhatStandsWhereAFolderGoes` compares the home before
  and after).
- Rule 7: `panel-web set-hostname` refuses a name a site answers on, as the Server card does (`TestSetHostname`).
  The deviation above that says it does not no longer holds.
- m3r11-state, an observation: a reseller's Create account whose address an admin took back at the same moment
  made the account without an address and without its domain, and Activity said done. The IP manager now holds the
  address for a create form from its check until the new account has it (`ips.HoldForNewAccount`). Assign, take
  back, delete, share and free wait for it, and the take-back is then refused, since a user owns the address.
  Adding an address, giving a new account its address and `Release` do not wait; `Release` runs inside a create
  that failed (`TestAnAddressTakenBackDuringACreateIsHeldForIt`).
- m3r2-boundaries, an observation: `set_directory_user` refuses a 51st user that its password file does not hold;
  one it holds gets the new password at the cap (`TestSetDirectoryUserKeepsToTheCapOfUsers`). The Protect form
  refused the 51st already (`TestProtectCaps`, and tried again through the form with 50 users); the breaker's extra
  users came in through the socket, which the form does not count. The deviation above that says
  `set_directory_user` does not count no longer holds.
- m3r2-boundaries, an observation: `write_site` writes an address the server does not carry. The plan has the root
  service check addresses by their rule only, so nothing changed; it stands under Known limits.

Reported, judged by Claude not to be faults, and left as built:

- m3r9-shape: a protected folder with a 72-byte password also lets that password in with bytes added. Apache's
  bcrypt reads 72 bytes, and getting in still takes all 72 bytes of the real password.
- m3r4-hostile: deleting a domain removes a folder the account had made read-only (0555). The account owns the
  folder and may change its mode, so this is within what its own uid may do.
- m3r7-hostile, first part, and m3r7-state: a name saved as hostname and replaced before anyone signed in under it
  is not kept as the previous hostname (milestone 2's design). The panel no longer answers on it, so a site may
  take it.
- m3r9-shape, an observation: on a suspended domain a path with an encoded slash or a null byte gets Apache's own
  404 or 400 before any rewrite, as on a healthy domain; no content is served.
- The observations listed under Known limits above: the existing name told by Add another domain, `.cgi` served as
  text without CGI, readable site and pool files, Ubuntu's idle `www` pool.

Round 2 on the fixed image: the breakers of rules 12, 1, 3 (two angles), 7, 11 and 2 held. m3r4-state came back
broken and was judged not a fault: a Stop while panel-root is paused lets the `make_site_folders` already sent
finish, and the stopped add keeps its folder, as Domains says ("the folder stays, because it may hold files"). The
operation itself succeeded, and deleting the Not finished domain removes the folder. A refused `make_site_folders`
also leaves the home's group as www-data, because the home is opened for the web server before the account-work
copy runs; the plan wants that group for every account anyway, so it stays.

Verify round 1 (four fresh verifiers, 2026-12-11) found, and what was done:

- Medium: a request answered 503 because the server-wide lock stayed busy wrote a Failed Activity entry ("Add a
  domain, Failed, took 10 seconds"), where rule 12 says a busy request writes no row. The guard that writes the
  entry (`recorded` in `web/activitylog.go`) now writes nothing for a 503, on every route
  (`TestABusyRequestIsNotWrittenToActivity` runs every route with a phrase). Entries a handler noted before it
  met the busy lock are still written.
- Low: the root service took a request whose `fields` member was missing or null with every field at its zero
  value, so `write_log_rotation` wrote `rotate 0`. `readFields` now refuses fields that are not a JSON object;
  `panel-web` always sends one, `{}` for `reload_php` and `reload_web_server`.
- Low: the wiring in `cmd/panel-web/main.go` (`CallBeforeDelete` removing the sites, then `ips.Release`, and
  `CallAfterChange(domains.WriteSitesOf)`) had no test. `TestServedPanelLetsTheServerFollowTheAccounts` starts
  `newServer` with a root service on a socket of its own; removing any of the three lines fails it.
- Low: this record lacked the round-2 results; they are above.
- The page findings of the browser look follow in the next part.

#### Changed after the browser look (2026-12-11)

A verifier looked at the pages of a seeded try-out panel in headless Chromium against the drawings. Each fault
below was seen in the browser before the change and again after it, in a `server-panel-try` rebuilt from the code:

- Text areas had no inner padding (102, 141, the Comments boxes of 010, 012, 061, 063): `panel.css` set the
  outline offset of form controls to a bare `0`, and PatternFly takes that offset from a text area's padding
  inside a `calc()`, where a number without a unit throws the value out. Both offsets are now `0px`; text areas
  read 8px by 16px, and a focused text box and the list search box still show one outline
  (`TestStylesheetGivesOutlineOffsetsAUnit`).
- 011 had no Users column and 012 no Users and Domains rows. The list of resellers and the page of one now show
  the reseller's users and its domains, its own and its users', as they count against its limit (`accountCounts`;
  `TestDomainCounts`). The page of a user (063) has neither.
- The typed confirmation (148) opened with the focus on the close X. The box the word is typed in now has
  `autofocus`, which `showModal` follows.
- The line under the title of an Activity entry (035) read "For example · started by". It now reads "For account
  example", or "For Server". The drawing has "For user example", but an entry may be for a reseller or an admin.
- Installed Perl modules (140) listed a module found in two library folders twice and counted it twice; each name
  and version is now listed once (928 rows became 866 in the try-out). The choice above that says the list shows
  such a module twice no longer holds.

Left as they are, cosmetic and more than a line each: the 40 px gap above the Error pages table (101), no folder
icons on 099, no monospace font for addresses, mime types, handlers, extensions, paths and module names, the helper
lines under the OPcache and Show errors switches not indented under the label (031, 141), "Started by" cut short at
1440 px on 034, no magnifier icon in the Find box of Logs (144), and the Status labels stretched to the column's
width in the stacked rows at 400 px (080, 018).

## Milestone 4: DNS (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: on a server set up with the install steps, BIND 9.20 answers for every domain of the panel
and for nothing else (no recursion, no zone transfers). A domain's zone is made with the domain and goes with it;
subdomains bring their record and pointers their zone. An account with DNS control adds and deletes the records of
its domains (085) and their MX records (129); an admin does the same for every domain under DNS administration
(019, 020). Admins and resellers make name servers for a domain on two of their addresses (071), a reseller package
has that done when the reseller is created, and NS1 and NS2 of Administrator settings name the name servers of
everybody else's new zones. Nothing an account types reaches a zone file, the name server's configuration, a path
or a command without a rule below, and no zone is loaded untested.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- Admin level: DNS administration (019), one zone (020).
- Reseller level: Name servers (071).
- User level: DNS records (085), MX records (129).
- Added to earlier pages: the "Name server" column of IP manager (018) and IP assignment (070); "Name servers" in
  the Account card of Statistics / logs (082); the steps "Create DNS zone <domain>" and "Reload name server" on an
  Activity entry (035); "DNS administration" on the admin home (005), "Name servers" on the reseller home (058),
  "DNS records" and "MX records" on the user home (079), these two only for an account with DNS control; under NS1
  and NS2 on Administrator settings (023) the line "Name servers of new zones, for accounts without name servers of
  their own. A zone that exists keeps its NS records.", and above the form a warning for a name of the server
  that has no address in a zone here (see Name servers); on the reseller created page (010) a warning when the
  package's name servers could not be made.
- Left out of these pages: nothing that is drawn. What is worded or filled differently follows.
- Differs from the drawing on purpose:
  - 019: the description ends "Open one to change its A, AAAA, CNAME, MX, NS and TXT records." PTR records are not
    offered: they belong in the reverse zone of an address, which the provider of the address serves, and in a
    domain's own zone they do nothing (DirectAdmin's own guide: "PTR records are only effective if named.conf is
    manually edited and the proper zone information is added."). Pointers are not rows of the list; the zone page
    of their domain names them.
  - 020, 085: the type choice holds A, AAAA, CNAME, MX, NS and TXT. A new zone has 8 records where 7 are drawn:
    `mail` gets an A record, because the drawn MX record names `mail.<domain>.` and a mail server without an address
    receives nothing. Under the table of a domain with pointers stands "The pointers example.net and example.org
    answer with the same records."
  - 129: the priority choice holds 0 to 100 in steps of 10, with 10 chosen. The drawing shows the form filled in
    (`mail2.example.com.` typed, 20 chosen), not its empty state.

### Routes

Every route needs a session of its level. POST changes, GET shows. The status codes, the 422 form and the
`?notice=` message are milestone 2's, the 503 "busy" answer is milestone 3's.

- Admin level: `/admin/dns` (milestone 2's list: search on the domain, sorted by Domain, Owner or Records),
  `/admin/dns/{domain}`, POST `/admin/dns/{domain}/add`, POST `/admin/dns/{domain}/delete`. `{domain}` is any
  finished domain of the server; anything else is 403.
- Reseller level: `/reseller/name-servers`, POST `/reseller/name-servers/create`, POST
  `/reseller/name-servers/delete`.
- User level, under `/user/domains/{domain}` by milestone 3's rule for `{domain}`, and only for a finished domain
  of an account whose limits have DNS control (anything else 403): `/dns`, POST `/dns/add`, POST `/dns/delete`;
  `/mx`, POST `/mx/add`, POST `/mx/delete`.
- A delete route takes the ticked rows by record number (milestone 2's `{number}` form). Each must be a record of
  the domain in the address, on `/mx/delete` an MX record at the domain itself; one that is not refuses the whole
  request and changes nothing. Deleting asks through the list's ordinary confirm dialog, without a typed word.
- A reseller or admin works on a user's records by "Sign in as", or an admin on 020. Every POST route gets its
  phrase in milestone 2's table for acting sessions.

### Names, numbers and where things live

Each is stated here once.

- A zone is the set of records of one domain. Every domain has one; every pointer has one written from the records
  of its domain.
- Record types: A, AAAA, CNAME, MX, NS, TXT.
- Labels. A plain label is 1 to 63 of a-z, 0-9 and `-`, not beginning or ending with `-`. A service label is `_`
  followed by a plain label, at most 63 bytes together (`_dmarc`, `_acme-challenge`). A star label is `*` alone and
  can only be the first label of a name.
- A record's name is kept as the part before the domain: nothing for the domain itself, otherwise labels joined by
  single dots; with the domain it is at most 253 bytes. Typed, it is that part (`ftp`) or the full name with a
  period at the end (`ftp.example.com.`, and `example.com.` for the domain itself). A full name that is not the
  domain and does not end in `.<domain>.`, and an empty field, are refused. Lower case only; nothing is trimmed or
  lower-cased. Shown: `<domain>.` for the domain itself, the part otherwise.
- A target (the value of CNAME and NS, and the second half of MX) is typed like a name: the part before the domain,
  which then lies under it, or any full name with a period at the end. It is kept as the full name without the
  period and shown with it. It must be a hostname by milestone 2's rule; in a CNAME's target every label but the
  last may be a service label.
- Per type, the name and the value:
  - A: plain labels, a star label first allowed, or the domain itself. Value: an IPv4 address exactly as
    `netip.Addr.String` writes it.
  - AAAA: the same names. Value: an IPv6 address exactly as `netip.Addr.String` writes it (lower case, shortened),
    without a zone and not an IPv4-mapped one.
  - CNAME: plain or service labels, a star label first allowed, never the domain itself. Value: a target.
  - MX: the names of A. Value: a priority (ASCII digits without a leading zero, 0 to 65535), one space, a target.
    Kept as priority and target.
  - NS: the domain itself only. Value: a target.
  - TXT: plain or service labels, a star label first allowed, or the domain itself. Value: 1 to 1000 bytes, each
    from 0x20 to 0x7E and none of them `"` or `\`. Typed and shown without quotes.
- TTL is not a choice (the drawn form has no field for it): NS records get 86400, shown "1 day"; every other record
  3600, shown "1 hour". Not stored.
- Rules for a zone as a whole. BIND refuses or drops a zone that breaks one of the first four or the sixth (tried,
  see Checked):
  1. A name with a CNAME record has that one record and nothing else.
  2. The zone has at least one NS record.
  3. An NS record whose target is the domain or lies under it needs an A or AAAA record under that target's name.
  4. At most 20 records of one type under one name (BIND stops loading a zone at 101).
  5. No two records with the same name, type and value. At most 300 records.
  6. Every record's name is at most 253 bytes with the zone's name. A pointer can be longer than its domain (80
     bytes against 4), so a record that fits under the domain can be too long under a pointer; the refusal then
     names it: "<name> is too long under the pointer <pointer>."
- A zone is also full when the request that carries it would pass the root service's 131072 bytes; an add is then
  refused like the 301st record.
- Serial: stored with the zone. When the zone is made it is the Unix time of that moment; at every change of its
  records it becomes the Unix time of the change, or the stored serial plus one when that is higher. An undone
  change puts the old serial back. It is 1 to 4294967295.
- Files the root service writes, all owned by root with mode 0644 in folders of mode 0755:
  `/etc/bind/server-panel/zones/<domain>/<zone>.db`, where `<zone>` is the domain or one of its pointers, and
  `/etc/bind/server-panel/zones.conf`, the list of zones. Whose domain it is stays milestone 3's record,
  `/etc/server-panel/sites/<username>/<domain>`.
- The server's own names: the panel's hostname and previous hostname, and NS1 and NS2 of Administrator settings.

### Zones

- A domain's zone is made in the step "Create DNS zone <domain>" of the job that adds the domain, with these
  records, in this order, `<address>` being the account's address of milestone 3:
  the domain itself A `<address>`; `www` CNAME `<domain>.`; `ftp` A `<address>`; `mail` A `<address>`; the domain
  itself NS, twice (see next point); the domain itself MX `10 mail.<domain>.`; the domain itself TXT
  `v=spf1 a mx -all`.
- The two name servers of a new zone, the first that applies:
  1. The own name servers (see Name servers) of the account above the domain: the domain's owner when that is an
     admin or a reseller, otherwise the account that created the owner.
  2. NS1 and NS2 of Administrator settings, when set.
  3. `ns1.<domain>` and `ns2.<domain>`.
  For each of the two names that lies under the new domain the zone also gets an A record: with the address the
  pair has for that name when the names come from a pair, otherwise with the account's address. So a zone always
  passes rule 3, also on a server where nothing was set up, and a server with one address gets working name
  servers from two names under the admin's own domain: `ns1` and `ns2` of a zone made while NS1 and NS2 were empty
  have their A records already, and a zone made after NS1 and NS2 were set gets them here. Names set later under a
  zone that exists get no record by themselves; Administrator settings warns then (see Name servers). A name that
  already has one of the eight records gets none; should the zone then break a rule, the step fails and the domain
  stays "Not finished".
- After that the NS records are records like the others: they change only on the zone's page. Saving NS1 and NS2
  or making or deleting a pair touches no NS record. Claude's choice: it keeps "what the page shows is what is
  served" true without a second source for NS records.
- A zone exists whether or not the account has DNS control, and for a suspended domain or account as well: the
  site answers 503, its names still resolve. A domain that is "Not finished" has its rows but no pages; when it was
  a step after the name server's reload that failed, its zone is served all the same, and goes when the domain is
  deleted.
- Subdomains. Creating the subdomain `<label>` adds the record `<label>` A `<address>`, marked as the subdomain's,
  unless the zone already has a record of any type under that name: then nothing is added and the notice says "The
  zone already has a record for <label>. It was left as it is." A zone that is full refuses the subdomain.
  Deleting the subdomain removes the record that carries its mark and no other. A record that was there before
  (the default `mail` or `ftp`, a name server's `ns1`) or that was added on DNS records has no mark and stays; a
  marked record deleted on DNS records is gone with its mark. When taking the marked record away would break a
  zone rule in the domain's zone or a pointer's (an NS record added since names it, rule 3), the record stays and
  loses its mark, the subdomain goes, and the notice says "The record <label> was kept: <label>.<domain> is a name
  server of this zone."
- Pointers. A pointer's zone holds every record of its domain under the pointer's name: the same part before the
  name, the same type, the same value, the same serial. Values are not rewritten, so `www.<pointer>` is a CNAME to
  the domain and the pointer's mail goes where the domain's goes. The pointer's zone must pass the zone rules
  itself (rule 3 can fail when the domain's NS records name a host under the pointer, rule 6 when a record's name
  is too long under it); adding the pointer is then refused with that reason. A pointer has no page of its own and
  no records of its own.
- The same account may hold a domain and another domain or pointer under it (`example.com` and
  `shop.example.com`, which milestone 3 allows inside one account). Both are zones; the name server answers from
  the longer name's zone, so records of the shorter zone at or under the longer name are not served (tried).
- The account's address does not change after the account is made (milestone 3), so no record follows an address
  change.
- At start, after milestone 3's start-up run, `panel-web` gives every finished domain without a zone its default
  records (domains made before this milestone, and domains whose zone step never ran), sends every finished
  domain's zones again and reloads the name server once, as the Activity entry "Bring the name server in step"
  started by "Panel". A failure is logged and the panel serves all the same.

### DNS records, MX records and DNS administration

- Who: at User level the account itself (or a session acting as it) for its own finished domains, when its limits
  have DNS control; an admin has every limit. At Admin level any admin for any finished domain, whatever the
  owner's limits say. There is no zone page at Reseller level.
- The zone page (020, 085) shows all records of the domain in the order they were added, with name, type, value and
  TTL. Values are shown as kept: a target with its period, MX as `10 mail.example.com.`, TXT as typed.
- Add: name, type and value by the rules above. Refused, with the reason under the field: a rule of the type; a
  record that exists; a CNAME under a name that has records, or a record under a name that has a CNAME ("<name> is
  a CNAME and can hold nothing else."); the 21st of a set; a full zone; a zone rule that the change would break in
  the zone of one of the domain's pointers, with the pointer named.
- Delete selected: refused as a whole when the zone, or the zone of one of its pointers, would then break a zone
  rule: no NS record left ("A zone needs at least one NS record."), or an NS record of rule 3 left without its
  address ("ns1.example.com is a name server of this zone and needs an address.").
- MX records (129) lists the MX records at the domain itself, by priority, then name. Add takes a mail server,
  which here must be a full name with the period at the end (the page says so), and a priority; it adds the same
  record the zone page would. Delete selected removes them; a domain may be left without MX records.
- DNS administration (019) lists every finished domain with its owner, the number of its records and the targets of
  its NS records in the order they were added, joined with ", " and without the period.
- Statistics / logs (082) shows the same NS targets of the chosen domain as "Name servers".
- Every value is stored as checked, shown through html/template and never written out as HTML.

### Name servers

- A pair is `ns1.<domain>` on one address and `ns2.<domain>` on another. A domain has at most one pair and an
  address carries at most one name. Pairs carry a number that is never given twice.
- Name servers (071) is for an account with Reseller level and lists the addresses of IP assignment (070) with the
  name each carries. "Create nameservers for" needs: exactly two ticked addresses, both assigned to the account,
  whatever their status and whoever's sites use them (for an admin the Server address counts as its own), neither
  carrying a name; a domain from the choice, which holds the finished domains of the account and of the users it
  created; no pair for that domain yet. One thing wrong refuses the request and changes nothing.
- Creating stores the pair, `ns1` on the lower of the two addresses, and sets the records in that domain's zone:
  every A record named `ns1` or `ns2` is replaced by one with the pair's address. A record of another type under
  one of these names refuses the request ("ns1.<domain> has other records. Delete them on DNS records first.").
  The zone is then written and the name server reloaded like any change of records.
- What a pair does beside its two records: a pair for one of an account's own domains is that account's own name
  servers, and new zones of the account and of the users it created name them (see Zones); with several such
  pairs the one made first counts. A pair for a user's domain is that domain's alone and no other zone is given
  it, because the user can change its two records.
- "Delete nameservers" removes the pair of every ticked address as a whole, also when only one of its two
  addresses is ticked; an address that carries no name, or is not the account's, refuses the request. No record is
  touched, and the notice says so: "The records ns1 and ns2 and the NS records that name them stay until they are
  changed on DNS records."
- A pair goes with its domain, and milestone 3's typed confirmation names it then ("... and its name servers
  ns1.<domain> and ns2.<domain>"). An address that carries a name cannot be taken from its reseller or deleted on
  018 ("Delete its name servers first."); its status and its use for sites are not affected.
- The "Name server" column (018, 070, 071) shows the name an address carries, or a dash.
- The package's personal name servers act once, when the reseller is created (008), after its addresses are
  assigned (milestone 3: lowest first). The add of the reseller's domain carries the two addresses, and the pair
  is stored in one transaction with the zone's row and default records, after the domain's row is written and
  before the zone step runs. A domain that is refused, or never gets its row because the server is busy, leaves
  no pair behind. "Uses 2 IPs": the pair is made
  for the new domain on the first and second of the reseller's new addresses. "Uses 3 IPs": on the second and
  third, so that with "Domain IP: Assigned" the domain has the first to itself. This is DirectAdmin's reading of
  the two choices ("2 IP addresses (ns1/web site and ns2)", "3 IP address (web site, ns1, ns2)"). With fewer new
  addresses than 2 or 3 no pair is made and the created page warns "Name servers were not made: the reseller got
  <n> of the <2 or 3> addresses they need." The reseller can make them on 071 later. "None" makes nothing; 071 is
  open to every account with Reseller level all the same. Claude's choice: the setting says what happens at
  creation and is not a permission (DirectAdmin's guide: "This feature creates personalized name servers for the
  Reseller").
- A reseller package, and limits set by hand, with "Uses 2 IPs" need an IPs limit of 2 or more or unlimited, with
  "Uses 3 IPs" 3 or more; the form is refused otherwise, under the name servers field. Stored packages are not
  touched; the shortage rule above covers them.
- NS1 and NS2 (023): each a hostname by milestone 2's rule or empty, as stored until now. New: both are set or both
  are empty, and they differ. Saving writes nothing to the server.
- The server's own names and other people's zones. Whoever holds the zone above a name answers for that name, so:
  - Adding a domain or pointer (milestone 3's list of refusals) is also refused for an account that is not an
    admin when the name equals one of the server's own names or lies above one (`example.net` above
    `panel.example.net`).
  - Administrator settings refuses a hostname, NS1 or NS2 that equals, or lies under, a domain or pointer of an
    account that is not an admin. This widens milestone 3's "a hostname that a site answers on".
  - Nothing writes a record for one of these names into a zone that exists. So Administrator settings shows a
    warning, whenever it is shown and after a save, for the hostname, NS1 and NS2 each: when the name lies in a
    zone of this server (an admin's, by the point above; the longest zone name counts) and that zone has no A or
    AAAA record of exactly that name, and for the hostname no CNAME either: "<name> has no address in the zone
    <domain> on this server. Add an A record under DNS administration." Nothing is refused: the record can follow
    the save, and the zone here need not be the one the world asks.

### How a change reaches the name server

- Used from milestone 3, as its plan sets them: the request form of the root service and its 131072 bytes; staged
  files with a test before the reload; the record `/etc/server-panel/sites/<username>/<domain>` as the root
  service's word on whose domain it is; the jobs of `sites` with their steps, their one lock and the "Not finished"
  mark; Activity's steps, output and Stop; the fixed sentence for a failed test; the start-up run; the account's
  address and the address list of `ips`; the rule functions of `siterules`. Milestone 3 names its hooks for this
  milestone as "a step for the zone", the "Name server" columns and "Points at this server"; the first two are
  taken, the third is left as it is (see Left out).
- Everything here runs as a job under the one lock of `sites`, with its 10-second wait and 503; the name-server
  pages take that lock too.
- A change of records (add, delete, MX, a pair): the rows and the serial are written, the domain's zones are sent
  (`write_zones`), the name server is reloaded (`reload_name_server`). `panel-web` checks the zone rules for the
  domain and for each pointer before it sends anything, with the functions the root service uses.
  - The root service refuses a field: the rows and the serial go back and the form shows the root service's reason.
  - The reload's test fails: the root service has put the files back; the rows and the serial go back and the form
    shows "The name server did not accept the change. Nothing was changed." The test's output names files of other
    accounts, so it goes to the Activity entry and the server's log only.
  - No answer: the rows go back and the page says the change failed (milestone 3's known limit applies).
- Adding a domain (milestone 3's steps, with two more): create the folders; "Create DNS zone <domain>"; "Reload
  name server"; write the PHP configuration; reload PHP; write the web server configuration; reload the web server.
  The zone step stands where 035 draws it, with its reload directly behind it, so that no zone file waits untested
  while other steps run. A failed step leaves the domain "Not finished", as before.
- Deleting a domain: milestone 3's steps, and before the folder is removed "Remove DNS zones of <domain>"
  (`remove_zones`) and "Reload name server"; then the rows, the pair of that domain included.
- A pointer or subdomain, added or deleted, changes both services. Milestone 3's steps keep their order, and the
  two zone steps (`write_zones`, `reload_name_server`) stand directly before `write_site`. When the zone half fails
  the rows go back and the web server was not touched. When the web half fails the rows go back and the zones are
  sent and reloaded once more from the rows as they then are; if that fails too it stands in Activity and the log,
  and the next change of that domain or the next start sets it right.
- Suspending and unsuspending send nothing to the name server.
- Activity entries with steps: "Add DNS record to <domain>", "Delete DNS records of <domain>", "Add MX record to
  <domain>", "Delete MX records of <domain>", "Create name servers of <domain>", and the start-up run. Deleting a
  pair and saving NS1 and NS2 touch no file and are written as milestone 2 writes a settings save.

### The root service

Its protocol, its checks of a "panel account", its staged files and its way of running programs are milestone 3's.
Every field is checked again with the functions of package `dnsrules`, before anything is touched.

- `write_zones` (`username`, `domain`, `pointers` as names, `serial`, `records` as `name`, `type`, `value` and
  `priority`). Checks: a panel account; the domain rule for the domain and each pointer; at most 50 pointers
  (milestone 3's cap), none twice and none the domain; no record of this domain under another username; the serial's
  range; every record by the rule of its type (`value` is the address, the target without its period or the text;
  `priority` is 0 unless the type is MX); the rules for a zone as a whole, for the domain and for each pointer;
  none of the zone names has a file `<name>.db` in the folder of another domain; none of them lies under or above
  a zone name in the folder of a domain whose record is under another username, or that has no record. (For Apache
  `shop.example.com` and `example.com` are different names; for the name server the longer one cuts its names out
  of the shorter one's zone. This repeats `panel-web`'s refusal in case of a mistake there. It does not hold back
  a web part that was taken over, which can send any username.) Then it writes milestone 3's record, makes the
  folder, stages one file per zone name from the template below, and stages the removal of every other `.db` file
  in the folder (the zone of a pointer that is gone). No program.
- `remove_zones` (`username`, `domain`). Checks: the username rule and the domain rule; the record is under this
  username or there is none. Stages the removal of every `.db` file in the domain's folder. Fine when nothing is
  there. No program.
- `reload_name_server` (no fields). Stages `zones.conf` anew from the folders as they are: one line per file, in
  the order of the zone names. It takes only folders and files whose names pass the domain rule and names anything
  else in its log; the same zone name in two folders fails the operation like a failed test. Then it runs
  `/usr/bin/named-checkconf -z /etc/bind/named.conf`, which reads the whole configuration and loads every zone the
  way the name server would. Exit 0: drops what was kept, removes folders left empty, then runs
  `/usr/bin/systemctl reload named.service`. Otherwise: puts every kept file back, `zones.conf` included, reloads
  nothing and answers failed with the test's output.
- Why the test carries the weight: `rndc reload`, which the unit's reload runs, answered "server reload successful"
  with exit 0 while the name server had refused a changed zone and kept serving the old one (tried).
- Why `systemctl` and not `rndc`: the root unit has `PrivateNetwork=yes`, and `rndc` talks to 127.0.0.1 port 953
  (tried under the unit's sandbox lines: "connect failed: 127.0.0.1#953: connection refused").
- A line of `zones.conf`: `zone "<zone>" { type primary; file "/etc/bind/server-panel/zones/<domain>/<zone>.db"; };`
- The zone file, whole. Every owner name is written in full with its period, so no line begins with `$`, `@` or a
  space and `$ORIGIN` plays no part; a record at the domain itself has `<zone>.` alone as its name; the records
  follow in the order of the request; `<first NS>` is the target of the first NS record:

```
; Written by the server panel for account <username>, domain <domain>. A change made by hand is overwritten.
$TTL 3600
<zone>. 3600 IN SOA <first NS>. hostmaster.<zone>. <serial> 3600 900 1209600 3600
<name>.<zone>. 3600 IN A <address>
<name>.<zone>. 3600 IN AAAA <address>
<name>.<zone>. 3600 IN CNAME <target>.
<name>.<zone>. 3600 IN MX <priority> <target>.
<zone>. 86400 IN NS <target>.
<name>.<zone>. 3600 IN TXT "<up to 255 bytes>" ["<the next 255 bytes>" ...]
```

- A TXT value is cut into pieces of 255 bytes, each in quotes, on one line (one piece of 256 bytes is a syntax
  error for BIND; 1000 bytes in four pieces were served whole). Its rule leaves out `"`, `\` and everything outside
  0x20 to 0x7E, so nothing ends the quotes and nothing inside them is read as zone-file syntax. Tried: the value
  `$INCLUDE /etc/passwd ; not a comment ( still text ) @ $ORIGIN x. <a href=x>&` came back from the name server
  byte for byte.
- The log line of an operation names the operation, the account, the domain and the outcome.
- `delete_user` needs nothing new: it already refuses while a record of a domain exists, and a domain's record goes
  only after its zones.
- The units stay as milestone 3 leaves them. Tried on 2026-12-10 in a throw-away Ubuntu 26.04 container running
  systemd, from a unit with today's sandbox lines plus milestone 3's four changes and the root service's
  environment: writing under `/etc/bind/server-panel`, `named-checkconf -z` ("zone s.example/IN: loaded serial 7",
  exit 0) and `systemctl reload named.service` (exit 0, the new zone answered afterwards). Ubuntu's `named.service`
  is used as installed.

### The install step

`deploy/install-name-server.sh`, run once as root after milestone 3's script, with a step in the README; the
try-out image runs it too. It does exactly this:

- `apt-get install --yes bind9` (in 26.04's archive: 1:9.20.24-1ubuntu0.5; it brings `bind9-utils` with
  `named-checkconf`).
- Writes `/etc/bind/named.conf.options`, which as shipped holds the `directory` line only, as below. A file that
  already begins with the comment line is left alone, so a second run keeps what an admin changed in it; any other
  file is kept as `named.conf.options.before-server-panel` first, unless that copy exists.

```
// Written by the server panel's install step. A second run leaves this file as it is.
options {
	directory "/var/cache/bind";
	recursion no;
	allow-transfer { none; };
	notify no;
	minimal-responses yes;
	rate-limit { responses-per-second 10; };
};
```

  `recursion no` because BIND's built-in default answers recursive questions from the server's own networks;
  `allow-transfer { none; }` is the built-in default of 9.20, written down so that it stays; `notify no` because
  there is no second server to tell. `rate-limit` and `minimal-responses` because the server answers anybody over
  UDP, where the asker's address can be forged, and an account can store a TXT record of 1000 bytes: the answer to
  a question of about 40 bytes was 1082 bytes. With the limit, one network (a /24) gets the same answer ten times
  a second in the long run, what goes beyond is dropped or cut short, and an answer carries no more than was asked.
  Tried: of 40 identical questions sent at once 25 were answered whole and 15 not ("rate limit drop" and "rate
  limit slip" in the name server's log); 40 over TCP were all answered, and so were the default records asked one
  after the other.
- Makes `/etc/bind/server-panel/zones` and an empty `/etc/bind/server-panel/zones.conf`, and adds the line
  `include "/etc/bind/server-panel/zones.conf";` to `/etc/bind/named.conf.local` when it is not there.
- `systemctl restart named`.

### Code

- New packages: `internal/dnsrules` (the rules of Names and numbers as pure functions: labels, names, targets, the
  value of each type, the zone as a whole, the caps, the TTL of a type; it uses `siterules` for the hostname,
  domain and address rules) and `internal/dns` (zones, records and pairs in SQLite, the default records, the
  serial, the description of a domain's zones, the jobs of this plan).
- Grown: `internal/rootapi` (the three operations, their fields, a client method each); `internal/rootservice`
  (the operations, the zone template and the list through text/template, the folder listing); `internal/sites` (an
  interface of its own, `Zones`, with one method per event: domain added (with the two addresses of a pair when
  Create reseller asks for one), domain about to be removed, pointer
  added or removed, subdomain added or removed; each gives the steps to run and a function that puts its rows
  back; also a way to run a job under its lock, and the refusal for the server's own names); `internal/ips` (a
  function it is handed that says whether an address carries a name server); `internal/settings` (the rule for
  NS1 and NS2 as a pair, and the functions it is handed for names under other people's domains and for the
  warning about a name without an address);
  `internal/accounts` (the IPs a personal name servers choice needs); `internal/web` (the five pages, the columns,
  the home links, the warning on 010); `cmd/panel-web` (wiring, the start-up run); `deploy/` (the script, the
  README, the try-out image).
- Dependencies point one way: `web` uses `dns`; `dns` reads `sites`, `ips`, `accounts` and `settings` and uses
  `dnsrules`; `sites` reaches `dns` only through its interface `Zones`, handed over by `cmd`, and `ips` and
  `settings` through the functions handed to them; `rootservice` uses `rootapi`, `siterules` and `dnsrules`;
  `dnsrules` uses `siterules` and nothing else of the panel. `dns` reaches the root service through an interface
  of its own, so its tests run against a stand-in. The clock comes in from `cmd`.
- Database, schema number 4, one transaction from 3 as before. Tables: `dns_zones` (domain, serial), referring to
  `domains (name)` with ON DELETE CASCADE; `dns_records` (number with AUTOINCREMENT, domain, name, type, value,
  priority, the subdomain's mark; unique over domain, name, type, value and priority), referring to `dns_zones
  (domain)` with ON DELETE CASCADE; `name_servers` (address, pair number, domain, position 1 or 2; unique over
  domain and position), referring to `ips (address)` without it and to `domains (name)` with ON DELETE CASCADE, so
  a pair is never stored without its domain's row and goes with it. Every column is NOT NULL: the name of a record
  at the domain itself is the empty text and the priority of a record that is not MX is 0, because SQLite counts
  two NULLs as different in a unique key (tried with SQLite 3.46.1 from Python, not with the project's driver: the
  same record with a NULL name was stored twice, with an empty name it was refused).
- Build order, each stage ending with `tools/go vet ./...` and `tools/go test -race ./...` passing: (1) the install
  script and the try-out image, and in it by hand, from the real `panel-root` under its real unit,
  `named-checkconf -z` and `systemctl reload named.service`; (2) `dnsrules`; (3) the three operations with golden
  files; (4) `dns` with its store, the default records, the interface in `sites` and the start-up run; (5) the
  pages 085, 129, 019 and 020; (6) name servers: 071, the columns, NS1 and NS2, the package setting, the server's
  own names; (7) the run in the container.

### Tests

- Table tests for `dnsrules`, with the values that matter for a zone file: `$INCLUDE /etc/passwd` and `$GENERATE`
  as a name and as a target; `@`; a name or target with a space, a tab, a line feed, `;`, `(`, `"`, `\`; a full
  name of another domain (`www.other.example.`) and one that only ends like the domain (`xexample.com.`); upper
  case; a label of 64 bytes; a name of 254 bytes with the domain; `*` as a second label; `_x` under A, MX and as an
  MX or NS target; an NS record under the domain; a CNAME at the domain itself; `203.0.113.011`, `1.2.3`,
  `2001:DB8::1`, `2001:db8:0:0::1`, `::ffff:192.0.2.1`, `fe80::1%eth0`; a priority of `010`, `65536` and two spaces
  before the target; TXT of 1001 bytes, with `"`, with `\`, with a byte of 0x7F or above; the zone rules, each
  broken once, the 21st record of a set and the 301st of a zone; a name of 253 bytes with a domain of 4 bytes,
  which passes alone and is refused, with the pointer named, beside a pointer of 5 bytes or more.
- The templates against golden files: a new zone by each of the three sources of name servers, a zone with every
  type, a TXT of 255, 256 and 1000 bytes, a pointer's zone, the list. And for any accepted request, built from a
  table of nasty but valid values: every line of a zone file is the comment, the `$TTL` line, or begins with a full
  name of that zone, and there are as many lines as records plus three.
- The root service against a stand-in system: each check of `write_zones` failing; a record under another
  username; a zone name that has a file in another domain's folder; a zone name under and above a zone of another
  username, of the same username and of a folder without a record; 51 pointers; a pointer that is gone loses its
  file; staged files as in milestone 3 (a failed test puts back a changed file, removes a new one, restores a
  removed one and the list); a folder and a file with names outside the domain rule are left out of the list; a
  request of 131073 bytes; a test program that hangs.
- `dns` against a stand-in root service that fails or gives no answer at each step: the default records by source
  of name servers, with and without names under the domain; every refusal of Add and Delete; the same record at
  the domain itself added twice; rows and serial put back; the serial with a set clock (two changes in one second,
  a clock set back); the subdomains `mail` and `ns1` made and deleted, which leaves the records that were there;
  a subdomain whose record was deleted and added again on DNS records, which stays; a subdomain whose record an NS
  record names by then, which is kept with the notice; a pointer whose zone breaks rule 3 and one that breaks rule
  6; both halves of a pointer job failing; every refusal of creating and deleting a pair; a pair for a user's
  domain, which no new zone names; two pairs for a reseller's own domains, of which the first counts; Create
  reseller with each package choice and 0 to 3 new addresses, and one whose domain is refused or meets the busy
  answer, which leaves no pair; a pair gone with its domain's row; a domain without a zone at start; busy after
  the wait.
- `settings` and `sites`: NS1 without NS2, both equal, a hostname or NS1 under a user's domain and under an admin's;
  a user, a reseller and an admin adding the domain above the panel's hostname and above NS1; the warning for NS1
  and for the hostname under an admin's zone, with and without the record, and none for a name outside every zone.
- Pages by milestone 1's table of role, route and target: an account without DNS control (403 on all six routes,
  no links on its home); another account's domain; a ticked record of another domain; an A record's number on
  `/mx/delete`; a reseller on `/admin/dns`; an admin on a user's zone; an unfinished domain; an acting session
  leaves its Activity entry; a TXT value of `<script>alert(1)</script>` comes out escaped on 020 and 085.
- In the container, with the real name server asked by `dig @<the container's address>` (the try-out image gets
  `bind9-dnsutils` for it): a new user's domain answers its eight records; one record of each type is added and
  answered, then deleted and gone; the TXT value tried above comes back as typed; a subdomain and a pointer answer,
  and stop when they are deleted; a deleted domain is answered REFUSED; a question for `ubuntu.com` is answered
  REFUSED and a zone transfer fails; a reseller made with "Uses 2 IPs" has `ns1` and `ns2` on its two addresses
  and its user's new domain names them; a request over the socket as `panel` with a line feed in a TXT value, and
  one that gives a second domain's name as a pointer of the first, are refused and change no file; a zone file
  broken by hand makes the next change fail with the fixed sentence and leaves every answer as it was; a zone file
  removed by hand is back after `panel-web` restarts. An answer that is expected after a change is asked for again
  for up to 2 seconds, because the name server loads a changed zone after its reload has returned (see Checked).
  For a question nothing else in the run asks: of 40 identical ones sent at once over UDP fewer than 40 are
  answered whole, and the same 40 over TCP all are. The install script is run a second time over
  an options file with a line added by hand, and the line is still there.

### Rules of earlier milestones that change

- Milestone 1's rule 1: the list of operations. Rule 12: a personal name servers choice needs its IPs.
- Milestone 2: NS1 and NS2 take effect and are saved as a pair; the hostname's refusal is wider.
- Milestone 3: the refusals of adding a domain or pointer (the server's own names); the steps of adding and
  deleting a domain, a pointer and a subdomain; an address with a name server stays with its reseller; the parts
  left out "until 4" on 018, 070, 082 and 035 are there. Rule 14 gains a second twin: after any requests, every
  finished domain and each of its pointers has exactly one zone file, and every zone file is that of a domain that
  has a row, finished or not, or of one of its pointers. A domain that is "Not finished" may or may not have its
  zone, as it may or may not answer (milestone 3): the zone step and its reload stand before the PHP and web
  steps. The rule-writer gets this list with the plan.

### What later milestones hook into

- E-mail (7): every zone already has `mail`, the MX record and the SPF text; whether this server takes a domain's
  mail is read from its MX records; the records mail needs beside them (keys and policies as TXT records under
  service labels such as `_domainkey` and `_dmarc`) are added through `dns`, started by "Panel", under the rules
  above. Milestone 7 checks their exact form and whether 1000 bytes hold its key.
- Certificates (8): before a certificate is asked for, milestone 3's "Points at this server" check says whether
  the names reach this server from outside. Should milestone 8 use Let's Encrypt's check through DNS, it adds and
  removes the TXT record certbot asks for through `dns` (a service label such as `_acme-challenge` passes the name
  rule). The job returns when the reload has returned, and the name server loads the changed zones a moment after
  that (see Checked), so milestone 8 asks this server's name server for the record and lets Let's Encrypt check
  only when it answers. A CAA type, if wanted, is one more row of the type table.
- Usage (10): Reseller statistics shows the account's own name servers as "Name server 1" and "Name server 2"; the
  firewall's rule for port 53. Monitoring (11): the "DNS record" kind of site check, `named` among the services.

### Left out

- SRV, CAA and PTR records and reverse zones; NS records under a domain (handing a part of a zone to other name
  servers); a TTL per record; DNSSEC; a second name server on another machine and zone transfers to it.
- Changing the NS records of zones that exist in one go, when NS1 and NS2 are saved or a pair is made.
- Records of a pointer's own; a zone page for a pointer.
- "Points at this server" (139) keeps asking public DNS and not the server's own zones: the server's zone says
  what it would answer, not whether the world asks it.
- The API of milestone 2 does not get records.
- Known limits:
  - Both name servers of a pair, and usually NS1 and NS2, are this one machine. When it is down, so are its zones.
  - Nobody's ownership of a domain is checked (milestone 3), so an account can have the server answer for a name
    that is not its own. That harms nobody while the name's real name servers are elsewhere, and the rule about the
    server's own names covers the names this server depends on.
  - Whether the registry knows a pair's names and addresses (glue) is not checked and cannot be set from here.
  - An account's own name servers are named by its users' zones. Deleting the domain they belong to, or its `ns1`
    and `ns2` records, leaves those zones naming name servers that no longer resolve, and nothing stops it
    (DirectAdmin's guide warns of the same for deleting them).
  - `named-checkconf -z` loads every zone at every change, and one job at a time holds for the name server too.
    Measured (see Checked): 0.4 seconds for 5100 zones of 8 records and 3.7 seconds for 5100 zones of 300, which is
    100 domains with 50 pointers each and every zone full, against the 60 seconds the root service gives a
    program. There is no cap on the records of the whole server: the package limits bound an account's domains and
    pointers, and at these sizes the name server's memory (682 MB for those 1.5 million records) runs out before
    the test's time does. Checking only the changed zones with `named-checkzone` is the way out beyond that.
  - The check of a zone name against other domains' folders looks into every folder, 51 times for a domain with 50
    pointers, and reads the record of every other domain.
  - An MX record whose target lies in the zone and has no address is allowed; BIND only warns about it.
  - While the name server is stopped a change is shown as failed, because the reload fails, and the root service
    puts every file back as after a failed test (changed after the breakers; before, the change stayed in the
    files and the name server loaded it when it started).
  - Port 53 is as open as the machine's firewall leaves it until 10. The rate limit counts answers that are the
    same, per network of the asker; many different questions with one forged address still get their answers.
  - A second run of the install step leaves an options file of its own alone, also when a later version of the
    script would write other options; the README says to remove the file first then.

Needs Chris: nothing. BIND is in Ubuntu 26.04's archive and in Chris's decision, and no Go dependency is added.
Worth Chris's eye all the same, because they are choices he may want otherwise: PTR left out and the sentence of
019 changed; which name servers a new zone gets (the own pair of the account above, then NS1 and NS2, then `ns1`
and `ns2` of the domain itself); the package's personal name servers acting at creation only; NS records never
rewritten after a zone is made; pointers sharing their domain's records; the install step replacing
`/etc/bind/named.conf.options` (the shipped one is kept beside it) and limiting the same answer to ten a second
per network; the server's own names being closed to accounts that are not admins, and only a warning when one of
them has no address in a zone here.

Checked for this plan, 2026-12-10, in three throw-away containers (all removed; nothing was installed on this
machine): two of `docker.io/library/ubuntu:26.04` with `bind9` and `bind9-dnsutils` from the archive and the name
server started by hand, and one from the try-out image, running systemd, with `bind9` and `systemd-resolved` added.

- The package version above; `/usr/bin/named-checkconf`, `/usr/bin/named-checkzone`, `/usr/sbin/rndc`,
  `/usr/sbin/named`; `named.conf` (it includes `named.conf.options`, `named.conf.local` and
  `named.conf.root-hints`) and `named.conf.options` as shipped; `/etc/bind` (root, group `bind`, mode 2755); the
  unit (`ExecStart=/usr/sbin/named -f $OPTIONS` with `-u bind`, `ExecReload=/usr/sbin/rndc reload`, alias
  `bind9.service`); the AppArmor profile in the package (`/etc/bind/** r`), which the containers do not enforce,
  so the first install on a real server is where reading `/etc/bind/server-panel` under it is seen.
- `named -C` for the built-in defaults: `recursion true`, `allow-recursion { localnets; localhost; }`,
  `allow-transfer {none;}`, `notify yes`, `check-names primary fail`, `check-integrity yes`,
  `max-records-per-type 100`.
- The man page of `named-checkconf` from the package: `-z` "performs a test load of all zones of type primary
  found in named.conf", exit 1 "if errors were detected and 0 otherwise". With the planned files: a missing
  `zones.conf` fails ("file not found"), an empty one passes, a zone whose file is missing fails.
- The planned zone file with every type, service labels, a star label and a 1000-byte TXT: loaded by
  `named-checkconf -z` and answered by the name server; a question for another name answered REFUSED, a zone
  transfer "Transfer failed."
- What `named-checkconf -z` refuses: a zone without NS ("has no NS records"); an NS target in the zone without an
  address ("has no address records (A or AAAA)"); a CNAME beside another record and at the domain itself ("CNAME
  and other data"); two CNAMEs under one name; `_x` under an A or MX record and as an MX or NS target ("bad owner
  name (check-names)", "bad name (check-names)"); a serial of 4294967296 ("out of range"; 4294967295 loads); a TXT
  piece of 256 bytes. What it only warns about: an MX target in the zone without an address. What it lets through
  although the name server then refuses the zone: 101 A records under one name ("too many records (must not exceed
  100)" in the name server's log, the old zone kept, `rndc reload` exit 0). `named-checkzone` on its own takes
  check-names as a warning (its `-k` defaults to warn), which is why the test is `named-checkconf -z`.
- `rndc reload` on the running name server: a zone new in `zones.conf` answers; a zone taken out is answered
  REFUSED; a changed file with the same serial and with a lower one is loaded; a broken file leaves the old answers
  and still reports success. A zone and a zone under it side by side: the longer one answers.
- Under systemd: `named.service` and `systemd-resolved.service` run side by side (the name server on port 53 of
  each address of the machine and of 127.0.0.1, the resolver on 127.0.0.53 and 127.0.0.54); the sandbox trial
  under The root service; `systemctl reload named.service` while it is stopped: "named.service is not active,
  cannot reload.", exit 1.
- With `tools/go doc` and a throw-away program on Go 1.27.5: `netip.ParseAddr` refuses `203.0.113.011` and
  `1.2.3`; `Addr.String` gives `2001:db8::1` for `2001:DB8::1` and for `2001:db8:0:0::1`; `Is4In6` and `Zone`.
- DirectAdmin's legacy guides (old.site-helper.com/dns.html, reseller.site-helper.com/nameserver.html,
  admin.site-helper.com/rpackages.html, /dnsadmin.html and /settings.html): a name is "the full hostname followed
  by a period" or "the subdomain alone"; the record types named are A, CNAME, NS, MX and PTR; the MX page has a
  priority choice ("usually 10"); the Name Servers page makes name servers "for your customer's web sites" on two
  ticked addresses ("It does not matter if the IP is owned by a different User") for a domain from a choice, and
  warns "Deleting your own nameservers may cause your site and the sites of your customers to stop working."; the
  package choices quoted under Name servers; "The NS1/NS2 fields define the default (or primary) nameservers for
  the server."; DNS control "permits Users to alter their DNS records". The guides do not say which name servers
  a new domain's zone gets or which records a pair makes; those rules are Claude's. The pages were read through
  a fetch tool that answers with quotes, not seen raw.
- After the critic, in four more throw-away `ubuntu:26.04` containers with the name server started by hand (all
  removed):
  - A record whose name is 253 bytes under `a.io` loads; the same part under a pointer of 79 bytes (328 bytes)
    makes `named-checkconf -z` fail with exit 1 ("ran out of space", "not loaded due to errors").
  - `rndc reload` returns before the changed zones are loaded. One changed zone of 300 records answered the first
    question after it; with 51 zones of 300 records changed at once the first question for the new record got no
    answer and one 29 ms later did; a zone of 50000 records took 121 ms.
  - `named-checkconf -z` took 0.1 seconds for 1000 zones of 8 records, 0.4 seconds for 5100 zones of 8 records
    and 3.7 seconds for 5100 zones of 300 records (81 MB of files); the name server loaded those and held 682 MB.
  - The options file above passes `named-checkconf`; `named -C` shows `minimal-responses no-auth-recursive` and
    `max-udp-size 1232` as built in; an NS answer still carries the name servers' addresses with
    `minimal-responses yes`; the burst under The install step. Two seconds after a burst twelve other questions
    of the same network were all answered: the limit holds back the one answer that was asked too often.
- Not checked: the AppArmor profile in force; a resolver on another machine following a delegation to this server;
  the times above on a server's own disk and processor.

### Changed after the critic (2026-12-10)

One critic went over this plan. Each of its twelve findings was checked against the plan, the drawings' sources
and the code (which stands at milestone 1), and those about a program in four throw-away `ubuntu:26.04` containers
with `bind9` 1:9.20.24-1ubuntu0.5 (all removed). What was tried stands under Checked and where the plan changed.

Changed:

- 1, a subdomain's record: confirmed from the text (a subdomain `mail`, `ftp` or `ns1` took the record that was
  there with it). The record a subdomain adds carries a mark, and only the marked record goes with the subdomain;
  when taking it away would break a zone rule it stays, with a notice. The critic's fix, the record's number in
  the subdomain's row, was not taken as worded: that row is milestone 3's, the mark is a column of `dns`'s own.
- 2, length under a pointer: confirmed (exit 1, "ran out of space"). Zone rule 6, checked per zone by `panel-web`
  and the root service, with the pointer named in the refusal; a test in `dnsrules` and in `dns`.
- 3, rule 14's twin: confirmed. The twin now says what holds: one zone file for every finished domain and
  pointer, and no zone file without a domain's row. The zone of a "Not finished" domain is not removed when a
  later step fails; it goes with the domain, like everything else milestone 3 leaves of it.
- 4, rate limiting: confirmed that both options pass, and tried what they do. They are in the options file; the
  container run sends a burst.
- 5, the server's own names in a zone that exists: holds in part. `ns1` and `ns2` of an admin's zone made while
  NS1 and NS2 were empty have their records, so the plan's sentence was true for that case and is now worded for
  it; other names, and the hostname, get no record. Administrator settings warns and refuses nothing.
- 6, the reload: confirmed, `rndc reload` returns before the zones are loaded (tens of milliseconds at this
  plan's sizes). The promise to milestone 8 is taken back: it asks this server for the record before it lets
  Let's Encrypt check. The container run waits for an answer the same way. The critic's other fix, `rndc
  zonestatus` from the root service, cannot work: the unit has no network.
- 7, a pair without a domain: confirmed from the text. The pair is stored with the zone's rows, after the
  domain's row, and `name_servers` refers to `domains` with ON DELETE CASCADE.
- 8, zones under and above another account's: taken, as a second check against a mistake in `panel-web`. The
  finding's reason, a web part that was taken over, does not hold: that one can send any username, and no check
  of names stops it.
- 9, NULL in the unique key: confirmed for SQLite. Every column NOT NULL, the empty text and 0, and a test.
- 10, the time of the test: measured instead of left open (3.7 seconds for 5100 full zones), and the figures
  stand under Known limits.
- 11, 129: the plan did list the priority under "Differs from the drawing on purpose"; it now also says that the
  drawn 20 is a filled-in form.
- 12, a second run of the install step: the options file gets a first line that marks it, a marked file is left
  alone, and the file it replaces is kept beside it.

Turned down:

- 10, in part: a cap on the records of the whole server and a timing check in stage 7. The measurement leaves
  the test sixteen times under its 60 seconds at 1.5 million records, the package limits already bound what one
  account adds, and a test that measures time fails on a slow machine for no fault of the code.
- 11, in part: "Changing NS records can make the site stop working." needs no mention. It is drawn, and the Pages
  part leaves out nothing that is drawn.
- 3, in part: removing the zone when a later step of adding a domain fails. Milestone 3 clears nothing away for
  a "Not finished" domain, and its zone harms nobody: the names resolve to the account's address, where the
  default site or the unfinished one answers.

Seen while checking and not settled here, because no finding asked for it:

- The root service's part says "a domain's record goes only after its zones", but in the order of deleting a
  domain `remove_site`, which removes the record, runs before `remove_zones`. `remove_zones` allows for it ("or
  there is none"), and deleting an account stops at a failed step before `delete_user`, so nothing follows from
  it but the sentence being wrong. Putting the two zone steps first in the delete would make it true.
- A domain delete that stopped between those two steps leaves a zone folder without a record; finding 8's check
  then refuses a zone under or above that name, also for the same account, until the delete is repeated.

### As built (2026-12-11, awaiting Chris's review)

Built by agents in the seven stages of the build order. New packages: `dnsrules` and `dns` (schema 4, with
`dns_zones`, `dns_records`, `name_server_pairs` and `name_servers`); the root service gained `write_zones`,
`remove_zones` and `reload_name_server`. Stage 7 rebuilt `server-panel-try` with BIND 1:9.20.24-1ubuntu0.5 and
walked the milestone over HTTPS with curl as an admin, three resellers and four users, asking the real name server
with `dig @127.0.0.1` after each change; it found one fault, the tick boxes of 085, 020 and 129 read "Select 21"
to a screen reader, and `Row` got a `Label` ("Select shop A 203.0.113.4", "Select 10 mail2.example.net.").

Choices the agents made where the plan was silent:

- Install: `zones.conf` is made only when it is missing, so a second run does not empty the panel's list; the two
  folders are made root:root explicitly, because `/etc/bind` is root:bind 2755 and they would take the group bind;
  `named` is restarted only when systemd runs, as `install-web-server.sh` does. `check-install.sh` fails
  `start.sh` unless named runs, `named-checkconf -z` passes, the options as `named-checkconf -p` reads them hold
  the plan's five, the include line is there and the folders are root:root 755. The image adds `bind9-dnsutils`.
- `dnsrules`: an A value is checked by its own rule (IPv4 as `netip.Addr.String` writes it), not by
  `siterules.CheckAddress`, which refuses 127.0.0.1 and 0.0.0.0 that a record may hold. A CNAME target is judged
  by `siterules.IsHostname` with each service label stood in for by a plain label of its length.
- Root service: `writeZones` checks in the order domain, pointers (50, the domain rule, "The zone X is given
  twice."), serial, each record, the zones, the panel account, the record, then the two folder checks. A zone in
  two folders fails as "the name server did not accept its configuration; every file was put back". The reload
  plumbing of milestone 3 now takes a `keptFiles` function and an `afterDropping` hook, which removes empty zone
  folders; PHP and Apache behave as before.
- `dns`: the A records of name servers under the domain follow the eight default records. NS1 and NS2 are used
  only when both are set and differ. A finished domain without a zone gets its default zone the first time any
  event or page reads it, not only at start. The pair is stored in the transaction of the zone's default records,
  so a domain that never gets its zone leaves no pair. `name_server_pairs` hands out pair numbers, so none is given
  twice; `name_servers.address` is the primary key. Each page change runs under `sites.RunAlone` and checks again
  that the domain is still a finished domain of the same owner.
- Pages: a refusal that concerns the zone as a whole (a duplicate, a CNAME conflict, the 21st of a set, a full zone,
  a pointer's zone) stands under Value on 085 and 020 and under the mail server on 129, where the plan says only
  "under the field"; a refused delete is the page message. A ticked number that is not a record of the domain, or on
  `/mx/delete` not an MX record at the domain itself, answers 403 as the other row pages do. An admin's change on
  020 is entered in Activity for the owner, started by the admin. 019's Name servers column sorts like every column
  of milestone 2's lists. `CreateSubdomain` and `DeleteSubdomains` return a notice, because it names the label and
  a `?notice=` key cannot carry it; the five row pages show it with a 200.
- Wording the plan does not give is Claude's: the refusals of name, value, priority, duplicate, 21st and 301st;
  "The name server has the zone X for another domain already."; "X lies under or above the zone Y, which is not this
  account's."; the dialogs and notices of 085 and 129; "The pointer X answers with the same records."; on 071
  "Tick exactly two addresses: ns1 goes on the lower one and ns2 on the higher.", "%s is the server's address and
  not one of yours."; on 023 "This name lies in a domain of an account on this server, whose zone would answer for
  it." and the warning split into a title and the sentence "Add an A record under DNS administration.".

Deviations from the plan or the drawings, each with its reason:

- `siterules.isHostname` and `isLabel` are exported as `IsHostname` and `IsLabel` (and `export_test.go` is gone),
  because `dnsrules` needs milestone 2's hostname rule and the label rule and should not write them a second time.
- What `reload_name_server` leaves out of the list is named in the operation's output, which reaches the Activity
  entry and `panel-web`'s log, not in `panel-root`'s own log: the job has no logger, and that log line stays
  operation, account, domain and outcome.
- When the web half of a pointer or subdomain change fails, the zone re-send runs without a watcher and its error
  joins the logged one, because a second Activity entry under the change's name read as "done".
- The refusal of a hostname, NS1 or NS2 inside a non-admin's domain lives in `web` (`refuseServerNames`, through
  `sites.LiesInAccountsDomain`), beside the "A site on this server answers on this name." check, not in functions
  handed to `settings`: simpler. `ips` is handed a function that returns the name of each address, not a yes or no,
  because the columns need the name.
- 071's Delete posts without a confirm dialog, as drawn. An address on 071 that is not on the account's page
  answers 403, not 422.
- The failed test's fixed sentence ("The name server did not accept the change. Nothing was changed.") is shown in
  the page alert with status 500, not under the form field, as milestone 3's sentences are.
- Zone files and folders are root:panel 0644 and 0755, because `panel-root` runs with `Group=panel`; the plan says
  only "owned by root". Milestone 3's Apache files are the same.
- Stage 1 tried `named-checkconf -z` and `systemctl reload named.service` under `panel-root.service`'s sandbox
  lines through a runtime drop-in that swapped only `ExecStart` for a script, because `panel-root` had no zone
  operation before stage 3; stage 7 ran them through `panel-root` itself.
- Values on 085, 020 and 129 are not set in a monospace font, because `Cell` has no style for it; 129's empty box
  says "Mail server", where the drawing shows it filled in.

Checked: stages 2 to 5 broke the new code on purpose one change at a time, and a test failed for 78 of 80 (stage
6 reports no count). Of the two that passed, one was a `CheckRecord` call that did nothing and was removed; the
other, the `Chmod` after the zone folder's `Mkdir`, stays uncaught because the umask is 022 where the tests run.
No breaker rule check and no fresh verifier ran on this milestone yet.

Known limits, not built:

- The account's delete question does not name its domains' name servers; the domain's delete question does.
- The zone re-send after a failed web half has no Activity entry of its own.
- No `dns` test for busy after the wait (`sites` tests `RunAlone`'s busy answer; a `dns` test would wait 10
  seconds); no `web` test for a domain refused or busy during Create reseller, or for 0 new addresses.
- Not tried in the container: rule 6 under a pointer and an unfinished domain (the `dns` and `web` tests cover
  both), and the AppArmor profile in force, which the container does not enforce.
- named logs "Unable to fetch DNSKEY set '.'" for its managed keys in the try-out, which has no outside network;
  the options file stays as the plan gives it.

Changed after the breakers (2026-12-11; 24 breaker runs on the 12 rules, two angles each, about 1,500 attempts;
results in the session). Twelve runs came back broken, on rules 1, 3, 6, 7, 8, 9, 10 and 12, and Claude judged
them. Each change below was first shown by a test that failed, then made:

- m4r3-shape and m4r3-boundaries: `/mx/add` stored any priority from 0 to 65535 (5 and 110 were tried), though
  129 offers 0 to 100 in steps of 10. `dns.AddMXRecord` now takes only a priority of that choice, written as the
  choice writes it, and refuses anything else under the priority field ("Choose one from the list.", 422) before
  anything is stored; the page builds its choice from the same `dns.MXPriorities`. An MX record typed as
  "priority target" on 085 and 020 keeps the MX value rule of `dnsrules` (`TestMXRecords`, `TestZonePagesRefuse`).
- m4r6-shape: `write_zones` took as a pointer a domain recorded under another username once that domain's zone
  files had been removed with `remove_zones`, because only the folders were looked at. Each pointer now passes
  `checkDomainIsNotAnothers` as the domain does, whether or not a zone file exists
  (`TestWriteZonesRefusesAPointerWhoseRecordIsAnotherAccounts`).
- m4r7-state and m4r7-hostile: with named stopped, `named-checkconf -z` passed, the reload failed ("named.service
  is not active, cannot reload.") and the new zone files stayed, so named served the change when it started,
  while the page said "Nothing was changed". A failed reload of the name server now puts every kept file back,
  `zones.conf` included, as a failed test does; what was kept is dropped only after the reload succeeded, and the
  empty zone folders are removed then. PHP and the web server keep milestone 3's rule that a passed test counts
  as loaded (`isPutBackAfterFailedReload`; `TestAFailedReloadOfTheNameServerPutsEveryFileBack`). The known limit
  above is changed to match.
- m4r8-state and m4r12-state: a zone change stopped in Activity after `write_zones` and before
  `reload_name_server` left the files out of step with the rows: a pointer add left `<pointer>.db` and its
  `.absent` file without a pointer row, a pointer delete left the row with only `<pointer>.db.previous`, and a
  record add left the record and the new serial in the file, served once named restarted. A stopped change now
  ends like a failed one: the rows and the serial go back, and the domain's zones are sent again from the rows as
  they then are and the name server reloaded, unwatched as the re-send after a failed web half already was. This
  lives in `sites` where every zone change passes (`ZoneChange.notingSteps` and `sendAgainIfKept`, used by
  `FollowZones` for the zone pages and the name-server pairs and by the change of a site for pointers and
  subdomains). The zones are sent again when the name server loaded the change, or when the zones were written
  and the job stopped before the reload; a failed reload or test needs nothing, because the root service put the
  files back (`TestRecordChangeStoppedBeforeTheReload`,
  `TestAChangeStoppedBeforeTheNameServersReloadSendsTheZonesAgain`).
- m4r10-boundaries and m4r10-shape: `panel-web set-hostname` refused only a name a site answers on, and stored
  `x.alice.test`, `ns1.hostco.test` and `x.alias-alice.test`, which Administrator settings refuses. The command now
  makes the same check through `sites.LiesInAccountsDomain` and stores nothing for such a name (`TestSetHostname`).

Reported, judged by Claude not to be faults, and left as built:

- m4r1-boundaries: a route with a trailing slash (`/admin/dns/`, `/user/domains/<domain>/dns/`) answers the
  router's 404 to everyone, admins included, before any check; nothing is shown or changed.
- m4r6-hostile: `$INCLUDE` inside a quoted TXT value is data, and the name server answers it byte for byte, as
  the plan asks.
- m4r9-boundaries: a record at `x.ns1` is not a record named `ns1`, so it does not stop a name-server pair.

Round 2 re-ran the breakers of rules 3, 6, 7, 8, 10 and 12 on the fixed image; five held. m4r10-boundaries came
back broken: after `panel-web set-hostname` and a restart, a user could add the old hostname as a domain, because
the command keeps no previous hostname. Judged not a fault: milestone 2 made the command set the name outright,
so the panel no longer answers on the old name and there is nothing left to guard.

Open after the verifiers (2026-12-11, all low, for Chris's review):

- `CreatePair` holds the lock of `sites` while `ips.Unassign` holds the lock of `ips`, so in theory an admin's
  "Remove from reseller" landing between the pick of the addresses and the insert leaves a pair on an address the
  reseller no longer has. Reasoned from the code, not reproduced.
- The start-up run stops at the first finished domain whose zone cannot be built, and the domains after it are
  not sent until the next start.
- No test proves that `main` hands `panel-web set-hostname` the real `sites.LiesInAccountsDomain`.
- From the browser look: the NS help line on 023 stands under NS1 only; a CNAME refusal is shown under Value,
  not Name; 019 also sorts by Name servers, which the plan does not list; values are not in monospace; at 400
  pixels the add form's fields have uneven widths. The rows-per-page menu spanning the window in Chromium 124 and
  the user menu covering the level tabs at 400 pixels come from milestone 2's frame.

## Milestone 5: files and FTP (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: on a server set up with the install steps, an account works in its home folder from the
panel. It browses, makes files and folders, edits, uploads, downloads, renames, copies, moves and deletes them and
sets their permissions. Each of these is done by a process that runs as the account's own system user and reaches
nothing outside `/home/<username>`; `panel-web` still cannot see `/home` at all, and file contents of any size pass
through it in pieces. ProFTPD 1.3.9 serves FTP: the account named after the user, further FTP accounts per domain
with a password and a folder of their own, anonymous FTP on an address of the account's own behind the package
tick, the FTP accounts limit, and no FTP for an account that is kept out. The Timeout and Max file upload size
settings take effect. Apache reads `.htaccess` files from here on, for a fixed list of directives. Nothing an
account types, and no name of a file it made, reaches a command line or a configuration file without a rule below.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- User level: File manager (094), Edit a file (095), Upload files (096), Rename (097), FTP accounts (103), Create
  FTP account (104), Modify FTP account (105), Anonymous FTP settings (106).
- Added to earlier pages: on the user home (079) the links "File manager" (it opens the chosen domain's
  `public_html`, or the home folder for an account without a domain) and "FTP accounts" (the chosen domain's 103,
  or 105 for the account named after the user when the account has no domain), and the real count in "FTP
  accounts 3 of 5"; on 082 the row "FTP accounts"; "Rename" on 099, which opens 097 for that folder; the typed
  confirmation (148) on 094's "Delete".
- Left out of these pages until their milestone (the number in brackets):
  - The folders `private_html` (8), `mail` (7) and `backup` (9), which 094's destination example and 104's Domain
    line name. The texts stay as drawn; the folders come with their milestones.
  - Disk space used and the disk limit (10): an upload is refused for its own size only.
- Differs from the drawing on purpose:
  - 094: "Date" is the moment the file was last changed, in the one form the panel writes moments in (milestone
    2's messages), not "Today 09:40".
  - 094: the destination of "Move to" and "Copy to" is a text box that holds a path as the breadcrumb writes it,
    with `/` in front, and offers the folders the page knows of as suggestions (`<datalist>`: the home folder,
    each domain's folder and its `public_html`, the folders listed on the page). A select would have to hold the
    whole tree. Exactly one `/` at the start of what the box holds is taken off before the path rule, and nothing
    else is changed: `/domains/x` and `domains/x` name the same folder, `/` alone and an empty box the home
    folder, and `//x` breaks the rule.
  - 094: a file's name is a link that downloads the file. No drawing has a download, and DirectAdmin's guide names
    none; without it the only way to get a file out would be FTP.
  - 094: "Protect" stands only beside a folder that milestone 3 can protect (see The file manager). A link and a
    special file get "Rename" alone. "../ Up a level" is missing in the home folder. The toolbar reads "5 items"
    as drawn and gets milestone 2's paging when the folder holds more than one page.
  - 095: "Preview HTML" is shown only for a file inside a site's folder and opens the saved file on that site in a
    new tab, `http://<site name>/<path below the site folder>`. It shows what was last saved. The panel never
    sends an account's text out as a page of its own name: a script in it would run with the panel's cookie.
  - 096: the box holds the browser's own file field, which takes dropped files by itself; `panel.js` adds the
    drawn list of chosen files with their sizes and "Remove", and marks a file over the limit before anything is
    sent. Without script the field alone works. The description names the setting's real value.
  - 097: for a folder the label reads "Rename the folder beta to".
  - 103: the row of the account named after the user has no tick box. 105 for that row has no Access choice.
  - 106: when the account cannot have anonymous FTP the ticks are greyed out and one line says why (see Anonymous
    FTP). "Reset" puts the form back as it was loaded and sends nothing.
  - 148: with several rows ticked the word to type is `delete`, as in milestone 3.

### Routes

Every route needs a session at User level. POST changes, GET shows. The account whose home is worked in is always
the session's account, read from the session and never from the address or the form. `{domain}` follows milestone
3's rule (a domain of the session's account, else 403); the FTP routes also refuse a domain that is "Not finished".

- The file manager: `/user/files` (`?path=` the folder, with milestone 2's list words `q`, `sort`, `desc`, `page`,
  `per`); GET `/user/files/download` (`?path=` the file); GET and POST `/user/files/edit` (`?path=` the file);
  GET and POST `/user/files/upload` (`?path=` the folder); GET and POST `/user/files/rename` (`?path=` the file or
  folder). POST only, each with `path` (the folder shown) in its form: `/user/files/folder`, `/user/files/file`,
  `/user/files/duplicate` (the row's "Copy"), `/user/files/permission`, `/user/files/move`, `/user/files/copy`,
  `/user/files/delete`. The four that work on ticked rows take them as `name`, repeated.
- FTP, under `/user/domains/{domain}`: `/ftp`; GET and POST `/ftp/create`; GET and POST `/ftp/accounts/{local}`
  (105); POST `/ftp/delete`; GET and POST `/ftp/anonymous`. `{local}` must be an FTP account of that domain, else
  403.
- FTP, outside a domain: GET and POST `/user/ftp/main`, 105 for the account named after the user, which belongs
  to no domain. The first row of every domain's 103 links to it, and for an account without a domain the home's
  "FTP accounts" link opens it, so that account too can set and change its FTP password. Its breadcrumb and its
  way back are the chosen domain's 103, or the home when there is no domain.
- A path that breaks its rule, and a folder or file that is not there, answer 404 with a link to the home folder.
  A ticked name that breaks its rule refuses the whole request and changes nothing.
- A reseller or admin reaches all of it by "Sign in as" only. Every POST route gets its phrase in milestone 2's
  table for acting sessions; the phrases for files name no file ("Upload files", "Save a file", "Rename a file or
  folder", "Copy files", "Move files", "Delete files", "Set permissions", "Create a folder", "Create a file"),
  because a file name is text someone typed.
- Status codes as before (422, 403, 500, and 503 with `Retry-After: 10` for milestone 3's lock). New: 503 with
  `Retry-After: 10` and "Too many file operations are running. Try again in a moment." when the root service has
  no room for one more (see The root service).
- After a POST that worked the browser goes back to the folder with `?notice=`: `folder-created`, `file-copied`,
  `permission-set`, `files-moved`, `files-copied`, `files-deleted`, `renamed`, `files-uploaded`. "Create file"
  and "Save as" lead to 095 for the file (`file-saved`), so the template is seen at once (Claude's choice).

### Names, numbers and where things live

Each is stated here once; the rest of the plan uses the words.

- A file name is 1 to 255 bytes of valid UTF-8 without `/` and without control characters (U+0000 to U+001F,
  U+007F to U+009F), and is not `.` or `..`. Nothing else is refused, spaces, quotes and a leading `-` included: a
  name travels as a JSON string to a Go function and never to a shell, a program's arguments or a configuration
  file. The same rule holds for a name that exists and for one that is typed.
- A path is 0 to 32 file names joined by single `/`, at most 2048 bytes, counted from the home folder; no names
  means the home folder itself. It is shown with `/` in front, as the breadcrumb draws it. A folder deeper than
  that is listed but cannot be opened in the panel.
- An entry is a folder, a file, a link or a special file (socket, FIFO, device), told apart without following a
  link (`Lstat`).
- A listing shows at most 10000 entries of one folder; when the folder holds more, the page says that the rest is
  not shown. Entries whose names break the rule are counted in one line, "and N entries with names the panel
  cannot show", as 099 does it.
- A size is written `405 B` below 1024 bytes and then in KB, MB or GB in steps of 1024, with one decimal while the
  number is below 10 and the decimal is not 0 (`3.4 KB`, `212 KB`, `10 MB`). Permissions are written as three
  octal digits, or four when one of the upper three bits is set.
- The editor takes a file of at most 1048576 bytes that is valid UTF-8 and holds no zero byte.
- An upload holds at most 50 files; each is at most the Max file upload size setting. A request works on at most
  100 ticked rows.
- A copy of folders holds at most 100000 entries.
- A piece of file content is at most 65536 bytes. A line on the root service's socket stays at most 131072 bytes.
- At most 4 home operations of one account and 32 of the whole server run at one moment.
- An operation that sends no content ends within 60 seconds or is ended. One that sends content is ended when no
  piece moves for the idle time: the Timeout setting's number of seconds, and never more than 60. A place in the
  room below is therefore held without anything moving for 65 seconds at most, whatever the setting says.
- A new file gets mode 0644 and a new folder 0755, set by `Chmod` after it is made, whatever the umask is. A file
  that replaces one keeps the permission bits of the one it replaces.
- A file being written is first `.panel-<16 hex digits>.tmp` in the folder it goes to, mode 0600. That holds for
  an upload, a save and every file a copy makes; no half file ever stands under its final name.
- The row's "Copy" makes `copy-of-<name>` in the same folder.
- The HTML template is these nine lines: `<!doctype html>`, `<html lang="en">`, `<head>`, two spaces and `<meta
  charset="utf-8">`, two spaces and `<title></title>`, `</head>`, `<body>`, `</body>`, `</html>`.
- An FTP account's local part is 1 to 32 of a-z, 0-9, `.`, `_` and `-`, beginning with a letter or digit, and is
  not `anonymous` or `ftp`. Its sign-in name is `<local>@<domain>`, at most 113 bytes. The account named after the
  user signs in as `<username>`.
- An FTP password is 12 to 128 bytes, each from 0x21 to 0x7E (printable ASCII without the space). FTP has no
  agreed character set for a password, hence ASCII.
- Access is one of `domain`, `ftp`, `user`; the root service also knows `main` for the account named after the
  user. The folders: `main` `/home/<username>`; `domain` `/home/<username>/domains/<domain>`; `ftp`
  `.../domains/<domain>/public_ftp`; `user` `.../domains/<domain>/public_html/<local>`.
- Caps beside the package limit: 100 FTP accounts per domain; 256 domains with anonymous FTP on the server (one
  per address, milestone 3's cap on addresses); 10 anonymous visitors per domain at one moment. ProFTPD counts
  the rest per address of the server that is connected to: 30 signed-in sessions; 10 connections from one client
  address, signed in or not. A connection that has not signed in is closed after 30 seconds. On the whole server
  100 FTP connections at one moment, signed in or not.
- The anonymous welcome message is 0 to 1000 characters by milestone 2's rule for a text of several lines.
- Files the root service writes, owned by root, both in a folder the package knows nothing of:
  `/etc/proftpd/server-panel/proftpd.conf` (the whole file) and `/etc/proftpd/server-panel/ftpd.passwd` (mode
  0600). Ubuntu's own `/etc/proftpd/proftpd.conf` stays as the package wrote it and the server never reads it (see
  The FTP server). ProFTPD's logs are `/var/log/proftpd/proftpd.log` and `/var/log/proftpd/xferlog`, where
  Ubuntu's package puts them.
- Passive FTP uses ports 49152 to 65534.

### How file contents travel

- The question: a request to the root service is one line of at most 131072 bytes, a file can be 2 GB, and
  `panel-web` must not get a way into a home folder. Its unit keeps `ProtectHome=yes`, so `/home` is an empty
  folder for it; no file descriptor is ever passed to it; it runs no program.
- The answer: three operations are a conversation of several lines on one connection instead of one line and one
  answer (`read_file`, `write_file`, `list_folder`). Every line is JSON and at most 131072 bytes, so both sides
  keep one reader with one cap. Content goes as `{"data":"<base64>"}`, one piece per line; 65536 bytes are 87384
  characters of base64.
- `write_file`: `panel-web` sends the request line. The root service checks it, starts the account-work copy and
  answers `{"ok":true}` or a refusal. `panel-web` then sends data lines and, last, `{"end":true}`; the root service
  answers once more with the outcome. The copy writes the pieces to the temporary file and renames it over the
  name only after `end`. On anything else (a line that is no data line, a piece over 65536 bytes, more bytes than
  the request's cap, the connection closed, the idle time passed) the temporary file is removed and the name keeps
  what it had.
- `read_file`: after the request the root service answers `{"ok":true,"result":{"size":N,"mode":"644"}}` or a
  refusal, then sends data lines for exactly N bytes and `{"ok":true,"end":true}`. A file that turns out shorter
  ends with `{"ok":false,"error":"changed"}` instead.
- `list_folder`: after `{"ok":true}` come lines `{"entries":[...]}` (name, kind, size, mode, moment of change as
  Unix seconds), each line filled up to the cap, then `{"ok":true,"end":true,"result":{"more":false,"unshown":0}}`.
- The root service never hands its socket to the copy. It reads each line from one side, checks its length and
  shape and, for data, counts the bytes itself, and writes it to the other side; the copy's side is the two pipes
  the root service made for it. Tried: a second process of the account could not open those pipes through
  `/proc/<pid>/fd` ("Permission denied" for the pipe it reads and the pipe it writes).
- In the browser's direction `panel-web` passes the pieces on as they come and keeps none: an upload is read with
  `http.Request.MultipartReader`, part by part, and a download is written to the response as it arrives. Memory
  per transfer is one piece on each side.
- A transfer may take longer than the 30 seconds `panel-web` gives a request to arrive (`readTimeout` in
  `cmd/panel-web`): the upload and download routes set their own deadline with `http.ResponseController`
  (`SetReadDeadline`, `SetWriteDeadline`) and move it on by the idle time whenever a piece has moved.
- The two routes that carry more than milestone 1's 64 KiB get their own cap in its place and nothing else changes
  for them (the checks of Host, Origin and session come first, as for every route): upload, per file the Max file
  upload size, 50 files, and 4096 bytes for anything that is not a file; edit, 6295552 bytes, which is six times
  the editor's 1048576 bytes and 4096 for the rest of the form. A browser sends a line break of a text box as
  `%0D%0A`, six bytes for what the file holds as one line feed; any other byte takes three at most. A body over
  the cap answers 413, as milestone 1's cap does.
- What the copy answers is the account's word, not the root service's: it runs as the account, and the account's
  other processes can stop or kill it. So the copy answers with a code from a fixed list (`missing`, `exists`,
  `denied`, `not_folder`, `not_file`, `not_empty`, `outside`, `too_large`, `too_many`, `not_text`, `changed`,
  `disk_full`, `failed`) and never with a sentence, `panel-web` shows its own sentence for each code, names and
  contents are shown through html/template's escaping like any typed text, and nothing that is decided for anyone
  but that account may rest on what a copy said. The copy's first step is `prctl(PR_SET_DUMPABLE, 0)`, after which
  the kernel lets no other process of the account attach to it or read its memory.

### The file manager

- Where: everything under `/home/<username>`, hidden files included; no folder is left out or protected. What a
  later milestone puts into a home is the account's to change; what must be kept from the account lives outside.
- How an operation is kept inside the home, twice over: it runs with the uid and gid of the account and no other
  group, so the kernel refuses whatever the account's own PHP could not do either; and it reaches every file
  through `os.OpenRoot("/home/<username>")`, so a path with `..` or a link that leads out is refused ("path escapes
  from parent"; tried with an absolute link, a relative one and `..`). A link inside the path is followed only
  when its target is written relative and stays inside the home. A link whose target begins with `/` is refused
  even when the target lies in the home, because `os.Root` takes no absolute target (tried: `rel -> a/sub` was
  read through, `abs -> <home>/a/sub` gave "path escapes from parent"). Deploy tools' `current` link and
  Laravel's `storage` link are of that kind. Both refusals are the code `outside`, answered with 404 and "This
  path goes through a link that the file manager does not follow. Open the folder it points to instead." The link
  itself is still listed, renamed and deleted. Neither wall depends on the order of two steps: where this plan
  looks first and acts
  second (`Lstat`, then open), a change in between can only make the account's own operation hit another of the
  account's own files.
- 094 lists one folder: folders first, then by name, or by the column clicked; search on the name; milestone 2's
  paging. A folder's name opens it. A file's name downloads it. "Edit" is offered for a file up to the editor's
  size; "Copy" for a file; "Rename" for everything; "Protect" for a folder that lies in the `public_html` of a
  finished domain of the account at a path milestone 3's folder rule accepts, and it opens milestone 3's page 100
  for that path.
- Download: `read_file` without a size limit. The answer carries `Content-Type: application/octet-stream`,
  `Content-Length` and `Content-Disposition` made by `mime.FormatMediaType("attachment", ...)` with the file's
  name (plain `attachment` when that function returns nothing), so the browser stores the file and never shows it
  as a page of the panel. When the file ends early the connection is cut, so the browser reports a failed download.
- Edit (095): GET reads the file with the editor's size as limit. A file that is larger, is no regular file or is
  not such text shows "This file cannot be edited here. Download it instead." and no form. POST writes the text to
  the name in the "Save as" box, in the same folder, replacing a file of that name, and is refused when that name
  is a folder. CR LF, which browsers send for a line break, is stored as a line feed, so a file with CR LF line
  ends loses the CR at its first save; the page says so under the box (Claude's choice). The text is measured
  after that: one that is then larger than the editor's size, or is not text the editor takes, is refused with
  422, writes nothing, and the form comes back holding it with "The text is larger than 1 MB. Nothing was saved."
  or "This is not text the editor can save." Two saves of one file do not know of each other: the later one
  replaces the earlier, as over FTP.
- Upload (096): each file of the form is written under its own name (`multipart.Part.FileName`, which already
  drops any folder part, then the name rule) into the folder shown, one after the other, and replaces a file of
  that name, as "Save as" and FTP do (Claude's choice; the drawing has no tick for it). A name that is a folder
  there is refused. At the first file that fails nothing more is written; the page is shown again with 422, the
  names that were stored and the reason for the one that was not ("image2.jpg is larger than 10 MB"). The handler
  reads the rest of the request without keeping it, so that the browser gets that page.
- Rename (097): one new file name, in the same folder. Without the tick a name that exists is refused. With it a
  file replaces a file; a folder is never replaced by a file, nor a file by a folder, and a folder replaces only
  an empty folder (how Linux's `rename` is documented; not tried for this plan, the tests pin it). Each of these
  refusals is shown as "cannot be replaced".
- "Copy" on a row: a regular file is copied to `copy-of-<name>` beside it. When that name exists the request is
  refused: "copy-of-index.html is already there. Rename it first." (Claude's choice; DirectAdmin's guide has no
  such link.)
- "Set permission": three octal digits, applied to each ticked file or folder itself, never to what a folder
  holds. Links and special files among them are skipped and named. Setuid, setgid and sticky cannot be typed.
- "Move to" and "Copy to": the destination is a path by the path rule, after the one `/` in front of what the box
  holds is taken off (see Pages), and must be a folder. Nothing is ever
  replaced: a ticked name that exists in the destination is skipped and named in the result ("3 copied. Not
  copied: index.html is already there."). Move is `rename`, so it stays on one file system; a move across file
  systems is refused. Copy takes files and folders with what they hold and their permission bits; links and
  special files are skipped and counted. A destination that is a ticked folder or lies inside one is refused. The
  copy lists the whole of what it will copy before it writes anything, and refuses more than the cap on entries,
  so a destination reached through a link cannot make it copy without end.
- "Delete" asks for the typed confirmation (148): "Delete index.html?" with the file's name as the word, or
  "Delete 3 files and folders?" with `delete`; the text says "Folders go with everything in them. This cannot be
  undone." A folder is removed with milestone 3's walk (every folder in it gets mode 0700 first).
- "Create folder" and "Create file" refuse a name that exists. With "HTML template" ticked the new file holds the
  template, otherwise nothing.
- An operation that is ended after 60 seconds leaves what it had done, which is whole files and folders and
  never half a file; the page says "This took too long and was stopped. Part of it may be done." A large tree is
  better moved over FTP.
- An entry whose name the panel cannot show (control characters, bytes that are not UTF-8; an anonymous visitor
  or a script can make such names) has no row, so it cannot be renamed or deleted by itself here. Deleting the
  folder that holds it removes it: the walk takes every name as it is. The line that counts such entries says
  so: "Delete this folder to remove them." For `public_ftp/incoming`, saving 106 again makes the folder anew.
- The file manager does not know what other pages use. Renaming or removing `public_html`, a subdomain's folder or
  a protected folder is allowed, as it is over FTP and from PHP, and that site answers 404 or loses its protection
  until the folder is back (milestone 3 keeps the path, not the folder).

### What a `.htaccess` file may hold

Milestone 3 left this open. The decision here: Apache reads `.htaccess` in every site folder from this milestone
on and obeys a fixed list; anything else in the file makes Apache answer 500 for that folder, which fails closed.

- In milestone 3's site file the line `AllowOverride None` of the site's `<Directory>` block becomes two lines,
  the same for every site and subdomain:
  `AllowOverride Options=Indexes,MultiViews` and
  `AllowOverrideList <IfModule <Files <FilesMatch DirectoryIndex FallbackResource Redirect RedirectMatch
  RedirectPermanent RedirectTemp ErrorDocument Order Allow Deny`.
- What that gives a site: its own index file and front controller (`FallbackResource /index.php` serves the
  "pretty" addresses of WordPress and the like), redirects, error pages, folder listings on or off, and access by
  address with `Order`, `Allow` and `Deny`, also per file inside `<Files>` and `<FilesMatch>`.
- Tried with Apache 2.4.66 and that list, two accounts, one PHP pool each:
  - Every listed directive worked, all of them in one file too. A file as WordPress writes it (its rules inside
    `<IfModule mod_rewrite.c>`) plus `FallbackResource /index.php` answered 200 from `index.php` with the pretty
    address; the `<IfModule>` block is skipped because the module is not loaded.
  - Each directive that is not listed answered 500 with "<name> not allowed here" in the site's error log, which
    the Logs page shows: `SetHandler`, `AddHandler`, `AddType`, `SetEnv`, `AuthUserFile`, `ProxyPass`, `Require`,
    `Options +FollowSymLinks`, `+ExecCGI`, `+Includes` and `All`, and the sections `<If>`, `<Limit>` and
    `<Directory>`; also inside `<Files>` and inside an `<IfModule>` of a loaded module. `RewriteEngine` and
    `Header` got the same answer while their modules were loaded for the trial. A directive of a module that is
    not loaded answers 500 with "Invalid command" (seen for `php_value` and `Action`).
  - A `.htaccess` reaches its own folder and below, never a folder beside or above it. `DirectoryIndex` and
    `FallbackResource` with `/../../etc/passwd` answered 400.
  - What a listed directive can read: `%{file:...}` and `filesize()` are refused ("not available in restricted
    context"); `${APACHE_RUN_USER}` and `%{osenv:PATH}` in a redirect target gave `www-data` and Apache's own
    `PATH`, which is the same for every account and holds nothing of another one.
- Why the rest is left out, each tried:
  - Rewrite rules: `mod_rewrite` stays switched off for the whole server. With it loaded and `AllowOverride
    FileInfo`, one account's `.htaccess` with `RewriteRule ^job$
    "unix:/run/php/panel-bobby.test.sock|fcgi://localhost/home/bobby/private/job.php" [P]` ran a script of the
    other account, outside its site, as that account ("bobby PRIVATE script, run as bobby"). A rewrite rule can
    name any socket Apache may open, and Apache may open every pool.
  - `Require`: `Require expr "-f '/home/bobby/private/job.php'"` answered 200 when the file existed and 403 when
    not, so it tells one account which files another has; and `<Files ".htaccess"> Require all granted` made the
    file itself fetchable. Hence `Order`, `Allow` and `Deny` for access.
  - Handlers and types: milestone 3 showed a handler that names another pool's socket. `Options +FollowSymLinks`
    from a `.htaccess` made Apache serve a link to the other account's file ("bobbytext"). Passwords for folders
    stay milestone 3's page, whose files the account cannot name.
- PHP reads `.user.ini` files in a site's folders (PHP's default). Tried: `memory_limit` and `upload_max_filesize`,
  which the pool sets as `php_admin_value`, stayed as the pool has them; `auto_prepend_file` from `.user.ini` was
  obeyed. So an account changes those PHP settings milestone 3's page does not pin, for its own scripts, which
  already run as it.
- Found while checking, and closed here: milestone 3's rule against links holds inside `public_html` only. Ubuntu's
  `apache2.conf` gives `<Directory />` `Options FollowSymLinks`, and the site's block begins at `public_html`.
  Tried: with `domains/example.com` made a link to the other account's domain folder, and again with `public_html`
  itself a link, the first account's site served the other account's file ("bobbytext", 200); PHP there answered
  "File not found", since the pool runs as the first account. The install step now writes
  `/etc/apache2/conf-available/server-panel.conf` with `<Directory "/home">`, `Options None`, `AllowOverride None`
  and enables it. Tried with it: both cases 403 ("Symbolic link not allowed or link target not accessible"), a
  normal file and PHP still 200. It also refuses a link above the site folder that stays inside the account's own
  home. Milestone 3's known limit about the race stays as it is.

### FTP accounts

- Every account has the FTP account named after it: sign-in name `<username>`, folder `/home/<username>`. It has no
  row and cannot be deleted; 103 lists it first for every domain, as drawn, with "User" under Access. It has no
  password until one is set on 105, and until then nobody signs in with it (Claude's choice: the panel's own
  password is stored as a hash FTP cannot use, and the create form is not the place to copy it).
- A further FTP account belongs to one domain: a local part, an access and a password. 103 lists the domain's
  accounts with their folder under "Server path"; "change" opens 105.
- Create (104) is refused when: the local part or the password breaks its rule; the domain has that local part
  already; the account has as many FTP accounts as its FTP accounts limit, or its reseller as many as the
  reseller's own; the domain has reached the cap. The first access in the list, Domain, is the one ticked at
  first (Claude's choice).
- Counting: an account's FTP accounts are the one named after it and all rows of its domains, so a new account
  shows "1 of 5". For a user of a reseller they also count against the reseller's limit, with the reseller's own
  and those of its other users (milestone 3's way of counting domains). An empty limit is unlimited. A limit below
  what exists removes nothing and refuses the next one; with a limit of 0 the account named after the user still
  works and the figure reads "1 of 0". On 082 the domain's column counts that domain's rows and the one named
  after the user; the account's column counts all.
- What Create does: the row is written; `set_ftp_account` makes the folder for the access when it is missing (as
  the account), hashes the password and writes the line. When the root service refuses or fails, the row is
  removed again and the form says why. With access `user` a file where the folder should be refuses it.
- Modify (105): the password must be typed every time, "the old one or a new one" as drawn, and the access may
  change; both go out as one `set_ftp_account`. A folder the account no longer points at stays. For the account
  named after the user only the password is set.
- "Delete selected": `remove_ftp_accounts` for the ticked rows, then the rows go. For an account with access
  `user` the folder `public_html/<local>` is then removed when it is empty and no subdomain has that label
  (`remove_empty_folder`); every other folder stays, as 103's note says. No typed confirmation: no file is lost.
- Passwords are in no database. The panel's database has the local part and the access; the hash is only in the
  root service's file, as with milestone 3's folder passwords. So the start-up run cannot write FTP accounts
  again, and does not try: after any requests, the rows and the lines of the file match one for one, apart from
  the lines named after a user and those for anonymous visitors.
- A session that is open when its account is deleted or gets another password goes on until it ends.
- A domain that is suspended keeps its FTP accounts working: suspending a domain stops the site, and the files
  stay the account's to reach. FTP stops when the account itself is kept out (see Suspended accounts).
- Deleting a domain removes its rows and lines first; deleting an account removes every line of it (see The root
  service).
- All of it runs as jobs under milestone 3's one lock, with its 10-second wait and 503. Activity entries with
  steps, as milestone 3 writes them: "Create FTP account <name>", "Modify FTP account <name>", "Delete FTP accounts
  of <domain>", "Save anonymous FTP settings of <domain>"; `<name>` is the sign-in name, made of checked parts.
  The file manager writes no entry of its own; an acting session's are written by milestone 2's rule.

### Anonymous FTP

- An FTP sign-in carries no domain name, so the FTP server can tell the anonymous visitors of two domains apart by
  the address they connect to and by nothing else. Anonymous FTP is therefore possible for a domain only when all
  of this holds: the account's limits have "Anonymous FTP" ticked; the account's address has the status Owned
  (milestone 3: an address only this user has); no other domain of the account has anonymous FTP on; the domain is
  finished, and neither it nor its account is served as suspended. Otherwise 106 shows the ticks greyed out with
  the first reason that applies ("This account's package does not allow anonymous FTP.", "Anonymous FTP needs an
  address that only this account uses. This account shares its address.", "example.org already has anonymous FTP
  on this address.").
- "Allow anonymous access": visitors who sign in as `anonymous` or `ftp` with any password see the folder
  `domains/<domain>/public_ftp` and nothing above it, may list and download, and may change nothing.
- "Allow anonymous upload" counts only with the first tick. Visitors may then store files in
  `public_ftp/incoming`, and only there: no file larger than the Max file upload size setting, never over a name
  that exists, and they can neither list that folder nor read from it, so the server passes nothing on from one
  stranger to another. The account reads the uploads in the file manager or over its own FTP.
- The welcome message is the account's own file `public_ftp/welcome.msg`, which ProFTPD shows at sign-in. 106
  reads it with `read_file` and saves it with `write_file`; an empty text removes the file. A file there that does
  not fit the rule is shown as an empty box with "not made on this page", and saving replaces it. ProFTPD fills in
  its own variables in that file. Tried: `%U`, `%L`, `%{time:%Y}` and `%{env:PATH}` were replaced, the last by
  the `PATH` of the FTP server. The account can write that file in any case, so the page does not forbid `%`.
- Save: the row is written; `make_anonymous_folders`; the welcome file; `write_ftp_server` with the settings and
  every domain that has anonymous FTP on. A failed test of the configuration puts the row back and shows "The FTP
  server did not accept the change. Nothing was changed."; the test's output goes to Activity and the server's log
  only, as in milestone 3.
- When a condition stops holding (the tick is taken from the limits, the account or domain is suspended, the
  domain is deleted), the next `write_ftp_server` leaves the domain out, and that operation is sent at once by
  whatever changed the condition. The row stays, so the setting is back when the condition holds again.

### The FTP server

The root service owns the whole of `/etc/proftpd/server-panel/proftpd.conf` and writes it from one template; the
server is started on that file by a drop-in of its unit (see The install step). Lines in square brackets are
written once per domain with anonymous FTP, the inner ones only with upload:

```
# Written by the server panel. A change made by hand is overwritten.
ModulePath /usr/lib/proftpd
LoadModule mod_ls.c
LoadModule mod_xfer.c
LoadModule mod_delay.c
LoadModule mod_vroot.c
ServerName "FTP server"
ServerType standalone
DefaultServer on
DefaultAddress 127.0.0.1
UseIPv6 off
UseReverseDNS off
ControlsEngine off
Port 21
User proftpd
Group nogroup
MaxInstances 100
TimeoutIdle 1200
TimeoutNoTransfer 600
SystemLog /var/log/proftpd/proftpd.log
TransferLog /var/log/proftpd/xferlog
<Global>
  AuthOrder mod_auth_file.c
  AuthUserFile /etc/proftpd/server-panel/ftpd.passwd id 1000-60000 home ^/home/
  RequireValidShell off
  VRootEngine on
  DefaultRoot ~
  AllowChrootSymlinks off
  RootRevoke on
  CapabilitiesEngine off
  Umask 022 022
  AllowOverwrite on
  PassivePorts 49152 65534
  TimeoutStalled <Timeout setting>
  TimeoutLogin 30
  MaxConnectionsPerHost 10
  MaxClients 30
</Global>
[<VirtualHost <address>>
  ServerName "<domain>"
  Port 21
  <Anonymous /home/<username>/domains/<domain>/public_ftp>
    User anonymous@<domain>
    UserAlias anonymous anonymous@<domain>
    UserAlias ftp anonymous@<domain>
    MaxClients 10
    StoreUniquePrefix <the letter x, 250 times>
    DisplayLogin welcome.msg
    <Limit WRITE SITE_CHMOD SITE_CHGRP>
      DenyAll
    </Limit>
    [<Directory /incoming>
      AllowOverwrite off
      AllowStoreRestart off
      MaxStoreFileSize <Max file upload size setting> B
      DeleteAbortedStores on
      <Limit READ DIRS>
        DenyAll
      </Limit>
      <Limit STOR CWD>
        AllowAll
      </Limit>
    </Directory>]
  </Anonymous>
</VirtualHost>]
```

- Why the whole file and no `Include`: Ubuntu's file reads every file in `conf.d` and loads more than twenty
  modules through `modules.conf`, `mod_exec`, `mod_copy`, `mod_site_misc` and `mod_rewrite` among them; the
  panel's file loads four. And tried: `proftpd -t` with a mistake inside an included file printed "unable to
  include" and still exited 0, while a mistake in the file named with `-c` exits 1. So the root service tests the
  one file it wrote.
- Why not at Ubuntu's path: `/etc/proftpd/proftpd.conf` is the package's to change. It is no dpkg conffile; the
  `postinst` of `proftpd-core` copies whatever stands there, puts `Include /etc/proftpd/modules.conf` in front
  when that line is missing, and offers the result through `ucf` every time the package is configured, an
  upgrade included. Tried with the panel's file at that path and `apt-get install --reinstall proftpd-core`
  without a terminal: the panel's file was kept, and beside it lay `proftpd.conf.ucf-dist`, the panel's file with
  that `Include` as its first line. Asked at a terminal, one keypress takes that version and loads Ubuntu's
  modules into the panel's server. In `/etc/proftpd/server-panel` nothing of the package reaches the file.
- Who may sign in: only names in the panel's file (`AuthOrder mod_auth_file.c`). Tried: a system user with a
  password and `anonymous` without a block were refused ("no such user found"), `root` too (530). A line of that
  file is `<name>:<hash>:<uid>:<gid>::<folder>:/usr/sbin/nologin`, the `passwd` form `AuthUserFile` reads, with
  the uid and gid of the account, so every FTP session is the account's system user. `id 1000-60000 home ^/home/`
  makes ProFTPD itself skip a line with another uid or folder (tried with uid 0 and with `/etc`; 60000 is `UID_MAX`
  in Ubuntu's `login.defs`). The file must not be readable by everyone: tried, `proftpd -t` refuses it with mode
  0644.
- The hash field is `$6$<salt>$<hash>` from `ftpasswd` (SHA-512 crypt), `!` and that hash for an account that is
  locked, or `!` alone for the anonymous lines. Tried: a hash with `!` in front and `!` alone refuse every
  password. ProFTPD reads the file at each sign-in: tried with a running server, a line added, locked and removed
  by writing a new file and renaming it over the old one took effect without a reload.
- The jail: a session is held in its account's folder by ProFTPD's `mod_vroot` and not by `chroot`. Ubuntu's
  AppArmor profile for `/usr/sbin/proftpd` (it comes with the `apparmor` package and is enforced) gives the
  server no `dac_override`, so its root cannot enter a home of mode 0750, and a real `chroot` there failed
  ("Permission denied") unless every FTP name was also put into group `www-data` with an `AuthGroupFile`. That
  group is the one thing a session must not have: it opens every other account's home. Tried without the profile:
  with the group and `chroot`, an account that made its FTP folder a link to another account's site read that
  account's file, as its own FTP account and as `anonymous`; `AllowChrootSymlinks off` refused that sign-in (530)
  for a link at the end of the path and above it, but it is a look before a step and can be raced. With
  `mod_vroot` and no group a session has the account's uid and gid and nothing else (`Groups:` held the
  account's group only), signs in under the enforced profile, and the same links gave 530 for the other
  account's files with the symlink check off as well as on; a link to `/etc` then showed what everyone may read
  there with the check off and gave 530 with it on. So the check stays on. What the jail then guards is the
  account's own home against the holder of one of its FTP accounts and against anonymous visitors: tried, a link
  to `/etc/passwd`, a link to a folder outside, `../`, `%2e%2e/` and `CWD /home/alice` all stayed inside.
- `RootRevoke on` with `CapabilitiesEngine off`: after sign-in the session has no root left to return to (tried:
  all four uids the account's, `CapPrm` 0; without `RootRevoke` the real and saved uid stayed 0). ProFTPD's
  documentation says this switches off active-mode transfers on a port below 1024 (tried: "Failed to do PORT"),
  so FTP is passive only.
- `DefaultAddress 127.0.0.1` with `DefaultServer on`: the main server answers on every address that has no block
  of its own. Tried: on an address without a block an FTP account signed in and `anonymous` got 530; on an address
  with a block both the domain's anonymous visitors and every FTP account signed in. `Port 21` stands in the block
  as well: a block does not take the main server's port (tried with the main server on another port).
- Inside the anonymous block, tried with `mod_vroot`: listing and download worked; upload outside `incoming`,
  `DELE`, `MKD`, `SITE CHMOD` and `RNFR` 550; upload into `incoming` stored; the same name again 550; 5000 bytes
  against a limit of 1000 answered "Exceeded storage allocation" and left no file; reading back and deleting in
  `incoming` refused. The folder must be written `<Directory /incoming>`: with the full path, `~/incoming` or
  plain `incoming` the upload was refused under `mod_vroot`. `APPE` 550, `MFMT` and `MFF` 550 ("Unable to handle
  command"), `SITE UTIME`, `SITE MKDIR` and `SITE SYMLINK` 500.
- `StoreUniquePrefix` is there for `STOU` (store under a name the server picks). Tried without it: `STOU` answered
  550 and still left an empty file `ftpXXXXXX` of mode 0600 each time, in `public_ftp` with upload off and in
  `incoming` with it on, as many as a visitor asked for. ProFTPD makes that file before it looks at any `<Limit>`
  (`xfer_pre_stou` in `mod_xfer.c`, read in the package's source), and its removal after the refusal did not
  work here; `STOU` in the `<Limit>` line changes nothing, and `MaxTransfersPerHost STOU 0` is refused by the
  config test.
  The prefix is the one thing read before the file is made: 250 letters and the six characters ProFTPD adds are
  one more than a file name may have, so no file can be made. Tried with it: `STOU` 450 ("unable to generate
  unique filename") and no new file in either folder, while `STOR` into `incoming` stored as before. It rests on
  the 255 bytes a file name may have on ext4, XFS and Btrfs.
- Connections that do not sign in: tried with the first form of this plan (`MaxInstances 30` and nothing else),
  30 connections that sent nothing held every place for as long as they liked, and nobody could sign in. Now a
  connection must sign in within 30 seconds (`TimeoutLogin`; tried: "421 Login timeout (30 seconds)"), one client
  address has 10 connections per address of the server (`MaxConnectionsPerHost`; tried: it counts signed-in
  sessions as well, 4 of those and 6 idle ones made the next one "530 Sorry, the maximum number of connections
  (10) for your host", while another client address signed in), and the server takes 100 connections, of which
  30 per address may be signed in (`MaxClients`; that it counts per address like the line before is not tried),
  so signed-in sessions cannot take every place either. The per-address counting is `auth_scan_scoreboard` in
  `mod_auth.c`, which compares the address connected to; ProFTPD's documentation says "unauthenticated clients"
  for `MaxConnectionsPerHost` and the program counts all.
- `ControlsEngine off`: the profile refuses the control socket in `/run`. `UseReverseDNS off`: no lookup per
  connection. `TimeoutIdle` and `TimeoutNoTransfer` as Ubuntu's file has them.
- FTP is not encrypted until certificates exist (8): a password crosses the network in the clear.

### The two settings milestone 2 stored

- Timeout (seconds): a file transfer in which nothing moves for that long is cut. It is ProFTPD's
  `TimeoutStalled` in full (documented range up to 65535; the setting's is 1 to 3600) and the idle time of the
  panel's uploads and downloads up to 60 seconds. The panel stops at 60 because a transfer that stands still
  holds one of the 32 places every account shares (see The root service), and an FTP session holds none.
- Max file upload size (bytes): the largest file the file manager's upload takes, and the largest file an
  anonymous visitor may store. An FTP account with a password is not held to it: it is the account's own way to
  bring a large site in (Claude's choice; one `MaxStoreFileSize` line in `<Global>` would hold it to it).
- Saving the card when either changed sends `write_ftp_server`, as an Activity entry with steps. When that fails
  the setting stays saved, the page says "Saved. The FTP server did not take the change; see Activity.", and the
  next start sends it again.
- When `panel-web` starts, after the runs of milestones 3 and 4, it sends `write_ftp_server` and, for every
  account, `lock_ftp` with whether it is kept out, as the entry "Bring the FTP server in step" started by "Panel".
  A failure is logged and the panel serves all the same. This is also what first starts the FTP server after the
  install step.

### Suspended accounts

- An account that is kept out (milestone 1's rule: suspended, or a user whose creator is suspended) has no FTP:
  `lock_ftp` puts `!` in front of every hash of the account, `write_ftp_server` leaves its anonymous domain out,
  and `end_account_processes` ends what the account still runs, its open FTP sessions among them, since those run
  as its uid. The three are steps of the suspend entry, for the account and for each user kept out with it, and
  always in that order: the lock and the configuration come before the processes are ended, so a client that is
  cut off finds the sign-in closed already.
- Ending the processes also ends the account's PHP workers. Its sites answer 503 from then on in any case; that
  PHP-FPM has workers again after an unsuspend is part of the container run.
- Unsuspending sends `lock_ftp` the other way and `write_ftp_server`. Passwords are as before.
- `accounts` calls the function `cmd` handed it for a change of suspension or limits (milestone 3); `cmd` now
  makes that one function call `sites` and then `ftp`. A change of limits sends `write_ftp_server` when the
  account has a row for anonymous FTP.
- The panel's own pages need no lock: a kept-out account has no session, and nobody can sign in as it.

### The root service

Its request form, its checks of "a panel account", its way of running programs and the account-work copy are
milestone 3's. Every field is checked again with the functions of package `filerules`, before anything is touched.

How it grows:

- The conversation of several lines for `read_file`, `write_file` and `list_folder` (see How file contents travel).
  Every other operation stays one line and one answer.
- Home operations are the thirteen operations below that the copy does alone. For them the root service holds its
  one-operation lock only while it checks the request and starts the copy; the copy then runs beside other
  operations. A home operation touches nothing the root service owns, and two of them can only meet inside one
  account's home, where the account's own programs meet already. Starting under the lock keeps milestone 3's
  `delete_user` whole: it holds the lock while it ends the account's processes and removes the user, so no copy
  starts in between.
- Room: the root service counts the copies that run and refuses one more than the two caps with the error `busy`,
  before it starts anything.
- Checked for every home operation: a panel account; `/home/<username>` is a folder owned by the account (`Lstat`
  as root, as milestone 3 does before it works there); every path and name by its rule; lists within their cap and
  without a name twice; numbers within their range.
- The copy, beyond milestone 3: its first step is `prctl(PR_SET_DUMPABLE, 0)`; it answers with the fixed codes;
  it stops and removes its temporary file when its input closes, which it watches while it works. The root service
  ends an operation by closing the copy's input, at 60 seconds for one without content and when the idle time has
  passed for one with content, and kills the copy 5 seconds later if it is still there. So a copy that is stopped
  has the time to remove its temporary file.
- The log line of an operation that changes something names the operation, the account, the outcome and the path
  in Go's quoted form (`%q`); never a password and never content. Listing and reading write a line only when they
  are refused or fail.

The home operations, each with its fields. All of them: as the account, through the `os.Root` of the home, no
program.

- `list_folder` (`username`, `path`). The entries as said above, at most the listing's cap.
- `read_file` (`username`, `path`, `max_bytes` from 0 to 2147483647, where 0 is no limit, `idle_seconds` from 1 to
  60). Opens without waiting (`O_NONBLOCK`, so a FIFO cannot hold it; tried), requires a regular file of at most
  `max_bytes`, and sends it.
- `write_file` (`username`, `folder`, `name`, `max_bytes` from 1 to 2147483647, `idle_seconds`). A name that
  exists must be a regular file. Makes the temporary file with `O_CREATE|O_EXCL`, writes at most `max_bytes`, sets
  the mode, renames. The root service counts the bytes as well.
- `make_folder` (`username`, `folder`, `name`) and `make_file` (the same and `template`, true or false): `Mkdir`,
  or `OpenFile` with `O_CREATE|O_EXCL`; a name that exists answers `exists`.
- `rename_entry` (`username`, `folder`, `name`, `new_name`, `overwrite`): without `overwrite`, `Lstat` of the new
  name first; then `Rename`.
- `duplicate_file` (`username`, `folder`, `name`): a regular file, written to the temporary file and then given
  the name `copy-of-<name>` with `Link`, which never replaces (tried on `os.Root`: "file exists" for a name that
  is there); the temporary name is removed whether that worked or not. `copy_entries` writes every file it
  copies the same way.
- `copy_entries` and `move_entries` (`username`, `folder`, `names`, `to`), `delete_entries` (`username`, `folder`,
  `names`), `set_permission` (the same and `mode`, three octal digits). Each answers how many were done and, for
  those that were not, the name and a code.
- `remove_empty_folder` (`username`, `path`): `Remove`; a folder that is not empty or not there is fine.
- `make_anonymous_folders` (`username`, `domain`, `upload`). Also checks the domain rule and the record of that
  domain under this username. Makes `domains/<domain>/public_ftp` and, with `upload`, `incoming` in it; a folder
  that is there is fine, anything else there refuses.

The FTP operations, under the lock like milestone 3's:

- The account file is read whole, changed in memory, written as `ftpd.passwd.new` with mode 0600 and renamed over
  the old one. Every line in it must have the seven fields in the forms this plan writes; a file with any other
  line is left untouched and the operation fails ("the FTP account file is not as the panel wrote it"). "The
  lines of an account" are those whose name is `<username>` or whose folder is `/home/<username>` or lies in it.
- `set_ftp_account` (`username`, `access`, `domain`, `local`, `password`, `locked`). Checks: a panel account; the
  access; for `main`, `domain` and `local` are empty; otherwise the domain rule, the local-part rule and the
  record `/etc/server-panel/sites/<username>/<domain>`; the password rule; the cap on that domain's lines; a line
  of that name, when there is one, is a line of this account. For `ftp` and `user` it first makes the folder as
  the account (`MkdirAll`, mode 0755; a folder there is fine, anything else refuses and no line is written). It
  runs `/usr/sbin/ftpasswd --hash --sha512 --stdin` with the password and a line feed on standard input, takes the
  one output line `ftpasswd: <hash>`, and requires `$6$`, 1 to 16 of `./0-9A-Za-z`, `$` and 86 of the same. The
  line is written with the uid and gid the root service looks up for the account and the folder it derives from
  the access; no path comes from the request. With `locked` the hash gets `!` in front.
- `remove_ftp_accounts` (`username`, `domain`, `locals`, at most 100). Checks: the rules; the record is under this
  username or there is none. Removes those lines of this account; one that is not there is fine. No program.
- `remove_all_ftp` (`username`, `domain`). With a domain: every line whose name ends in `@<domain>`, the
  anonymous one included, under the same check of the record. With `domain` empty: every line of the account, for
  which the username rule is enough, since the account may be half deleted. No program.
- `lock_ftp` (`username`, `locked`). The username rule. Every line of the account that holds a hash gets `!` in
  front of it, or loses it. No program.
- `end_account_processes` (`username`). A panel account. The copy sends SIGKILL to process -1, as milestone 3's
  `delete_user` does.
- `write_ftp_server` (`stall_seconds` from 1 to 3600, `anonymous_upload_bytes` from 1 to 2147483647, `anonymous`
  as `username`, `domain`, `address` and `upload`, at most the cap). Checks: the ranges; per entry a panel
  account, the domain rule, the record under that username and milestone 3's address rule; no address and no
  domain twice. Writes `/etc/proftpd/server-panel/proftpd.conf.new` from the template and runs
  `/usr/sbin/proftpd -t -c /etc/proftpd/server-panel/proftpd.conf.new`. Any exit but 0: removes the new file,
  changes nothing and answers failed with
  the output. Exit 0: makes the `anonymous@<domain>` lines of the account file match the list, renames the new
  file over `proftpd.conf` and runs `/usr/bin/systemctl reload-or-restart proftpd.service`, which also starts a
  server that is not running; when that fails the new file stays and the answer is failed with the output.
  - What the test is worth, tried on whole files: an unknown directive (also inside `<Anonymous>`), a bad value
    and a section left open exit 1; a folder that does not exist, a `User` in no file, an address the machine
    does not carry and `TimeoutStalled 65536` exit 0. So the template's golden files keep the file right, and the
    test is the last look before the rename.
- `delete_user` checks one thing more: the account file has no line of that account. A username is given again
  after a delete, and an old line would open the new account's home with the old password.

The units:

- `panel-root.service` needs no line beyond milestone 3's four. Tried in a throw-away systemd container, from a
  unit with the sandbox lines milestone 3 plans and the root service's environment: `ftpasswd --hash --sha512
  --stdin` printed a hash, `proftpd -t -c` on this plan's file exited 0, `systemctl reload-or-restart
  proftpd.service` exited 0 for a stopped and for a running server. Not tried there: the copy's `prctl` and a
  long conversation; they are stage 1.
- `panel-web.service` does not change. `ProtectHome=yes` and "runs no program" stay.
- Ubuntu's `proftpd.service` is used with one drop-in, `/etc/systemd/system/proftpd.service.d/server-panel.conf`,
  which empties `ExecStartPre` and `ExecStart` and sets them again with the panel's file written out:
  `/usr/sbin/proftpd --configtest -c /etc/proftpd/server-panel/proftpd.conf` and `/usr/sbin/proftpd -c
  /etc/proftpd/server-panel/proftpd.conf`. The unit takes its file from `CONFIG_FILE`, which
  `/etc/default/proftpd` sets after the unit's own `Environment` line (read in the package), so a drop-in that
  only set the variable would lose to that file. `ExecReload` stays (HUP). The profile lets the server read there:
  `owner /etc/proftpd/** rw`.

### The install step

`deploy/install-ftp-server.sh`, run once as root after the web server's script, with a step in the README. It does
exactly this:

- `systemctl mask proftpd.service`, before the package is there. Ubuntu's own configuration lets every system
  user with a password sign in, unjailed, and the package starts the server when it is installed. Tried: masking a
  unit that does not exist yet works ("proceeding anyway"), and the install then started nothing.
- `apt-get install --yes proftpd-core proftpd-mod-vroot` (in 26.04's archive, both in universe: 1.3.9~dfsg-4 and
  0.9.12-2).
- Makes `/etc/proftpd/server-panel` (root, 0755) and in it an empty `ftpd.passwd` (root, 0600).
- Writes the drop-in for `proftpd.service` (see The root service, The units) and runs `systemctl daemon-reload`.
  From here on the unit can start the server on the panel's file only; Ubuntu's `/etc/proftpd/proftpd.conf` is
  left as the package wrote it.
- `systemctl restart panel-web`, then waits up to 60 seconds until `/etc/proftpd/server-panel/proftpd.conf` is
  there: the start-up run has then written the panel's file. The server is still masked,
  so that run's last step is expected to fail and be logged. When the line does not come, the script stops with a
  message and the server stays masked.
- `systemctl unmask proftpd.service`, `systemctl enable proftpd.service` (tried: after the masked install the unit
  is "disabled") and `systemctl start proftpd.service`. So Ubuntu's file never serves, at the install or at a
  later boot.

Also:

- Milestone 3's `deploy/install-web-server.sh` gains the `/home` block (see What a `.htaccess` file may hold) and
  `a2enconf server-panel`.
- The try-out image starts ProFTPD from a copy of the program, `/usr/local/sbin/proftpd-try-out`, through a
  second drop-in for `proftpd.service` that sets `ExecStartPre` and `ExecStart` once more, with the copy and the
  same file, and `start.sh` runs the script in the started container. The reason is the container, not the
  panel: the host's AppArmor profile is attached by the
  path `/usr/sbin/proftpd` inside a rootless container too, and it lets only an unconfined process signal the
  server, which systemd in the container is not. Tried: `systemctl reload proftpd` failed there ("kill:
  Permission denied") and `stop` left the process; with the copy, start and reload worked. On a real server
  systemd is unconfined, and nothing of this is installed.

### Code

- New packages: `internal/filerules` (the rules of this plan that the root service checks again, as pure
  functions: file name, path, permission digits, FTP local part, password and access, the welcome text, the text
  the editor takes); `internal/accountwork` (what the copy does for this milestone, each task a function over an
  `*os.Root` and the task's fields, so it is tested as the test's own user in a temporary folder); `internal/files`
  (the file manager between the pages and the root service: paths and breadcrumbs, what a row offers, the editor's
  text, an upload as a reader that becomes pieces, the sentence for each code); `internal/ftp` (FTP accounts and
  anonymous settings: the store, the counting against limits, the conditions for anonymous FTP, the jobs, the
  lock, the start-up run).
- Grown: `internal/rootapi` (the conversation: one type that sends and reads lines under the cap, the fields of
  each operation, one client method per operation); `internal/rootservice` (starting copies outside the lock, the
  room, the relay with its counting, the account file, the template, the test and reload); `cmd/panel-root` (the
  new tasks of `account-work`); `internal/sites` (the two `AllowOverride` lines; the FTP steps of a domain delete
  through an interface of its own, as for DNS; its lock offered to `ftp`); `internal/accounts` (nothing but what
  `cmd` hands it); `internal/web` (the pages, the two routes with their own cap and deadlines, the home figures,
  082's row, 099's "Rename", the settings save); `internal/web/static/panel.js` (the chosen files of 096);
  `cmd/panel-web` (wiring, the start-up run); `deploy/` (the script, the `/home` block, the try-out image, the
  README).
- Dependencies point one way: `web` uses `files`, `ftp`, `sites` and `accounts`; `ftp` reads `accounts`, `sites`,
  `ips` and `settings` and uses `filerules`; `files` uses `filerules`; `rootservice` uses `rootapi`, `filerules`
  and `siterules` and starts `accountwork` through `cmd/panel-root`; `accountwork` uses `filerules`; `filerules`
  uses nothing of the panel. `files` and `ftp` reach the root service through interfaces of their own, so their
  tests run against a stand-in. The clock comes in from `cmd`.
- Database, schema number 5, one transaction from 4. Tables: `ftp_accounts` (domain, local, access; primary key
  domain and local) and `anonymous_ftp` (domain as primary key, upload; a row means anonymous access is on), both
  referring to `domains (name)` with ON DELETE CASCADE. The file manager stores nothing.
- Build order, each stage ending with `tools/go vet ./...` and `tools/go test -race ./...` passing: (1) the script
  and the try-out image, and by hand with the real `panel-root` from its real unit: `ftpasswd`, `proftpd -t -c`,
  the reload, a copy with `prctl`, a conversation of 100 MB in each direction, `end_account_processes` ending an
  FTP session; and on a real Ubuntu 26.04 machine or virtual machine, which no container can stand in for:
  ProFTPD starting under the AppArmor profile on port 21 from the unit, a sign-in with `mod_vroot`, the reload,
  and the config test started by the root service's unit; (2) `filerules`; (3) the conversation, the room and the
  home operations with `accountwork`; (4) 094 and 097 with folder, file, copy, permission, move and delete; (5)
  edit, upload and download with their caps and deadlines; (6) the `.htaccess` lines and the `/home` block, with
  the container checks of the list; (7) the FTP operations and the template with golden files; (8) `ftp` with 103
  to 105 and the limits; (9) 106; (10) the settings save, suspension, the start-up run and the deletes; (11) the
  run in the container.
- If stage 1 shows on a real machine that ProFTPD cannot do under Ubuntu's profile what the containers showed,
  the profile is not loosened by the install step; FTP waits and Chris decides (see Needs Chris).

### Tests

- Table tests for every rule in `filerules`, with the values that matter: a name with `/`, a zero byte, a line
  feed, bytes that are not UTF-8, 256 bytes, `.` and `..`; a path with an empty name, 33 names, 2049 bytes, `..`
  in the middle; permission `0644`, `64`, `888`, `4755`; a local part `anonymous`, `ftp`, with `@`, `:`, a line
  feed, a leading `.`; a password of 11 and 129 bytes, with a space, a line feed, a non-ASCII letter.
- `accountwork` for real, as the test's own user in a temporary home: every operation with its refusals; a link
  that leads out, as the last name and in the middle of a path, for reading, writing, listing, copying, moving,
  deleting and permissions; a link that stays inside, once with a relative target (followed) and once with an
  absolute one (`outside`); a FIFO where a file is asked for; a temporary file that is
  gone after a write that was cut, was too large or lost its input; a write over a file keeps its mode; a rename
  with and without the tick over a file, a folder and an empty folder; a copy into itself, plainly and through a
  link, ends; 10001 entries; names that are not UTF-8; a tree with folders of mode 0500 deleted; a task for
  another uid than the copy's; a duplicate and a copy of a folder whose input closes midway leave no file of
  part length under a final name and no temporary file; a duplicate onto a `copy-of-` name that appears while it
  copies is refused and leaves that file as it was; two writes of one name leave the later text whole and no
  temporary file; a folder that holds names with control characters and names that are not UTF-8 is deleted
  with them.
- The conversation against a stand-in copy: a line of 131073 bytes from either side; a piece of 65537 bytes; one
  byte over `max_bytes`, counted by the root service when the copy does not; a line that is neither data nor end;
  the connection closed in the middle; no line for the idle time (a value the test sets short); a copy that
  answers nonsense, a sentence instead of a code, or never; the fifth operation of one account and the
  thirty-third of the server answer `busy`; a home operation runs while a milestone 3 operation holds the lock,
  and `delete_user` waits for none; `idle_seconds` of 0 and of 61 are refused; with eight accounts holding four
  writes each that send nothing, a ninth account is answered `busy` at first and gets its place within 65 seconds;
  an operation without content that is still there at 60 seconds has its input closed and is killed 5 seconds
  later only when it stays.
- The root service against a stand-in system: every FTP operation with each check failing; a domain whose record
  is under another username; a name that is another account's line; an account file with a line of six fields or
  with uid 0, left untouched; the hash's shape, with output that has two lines, no prefix or a short hash; `lock`
  twice and `unlock` twice give the same file as once; `remove_all_ftp` with and without a domain; `delete_user`
  with a line left; the log line without the password; `write_ftp_server` with a failed test (nothing renamed, no
  line changed), with an address or a domain twice, with 257 entries.
- The template against golden files: no anonymous domain, one without upload, two with; and for any accepted
  request built from a table of nasty but valid values, every line is one the template has and the count of
  `<VirtualHost` lines is the count of entries. `stall_seconds` of 1 and of 3600 give `TimeoutStalled 1` and
  `TimeoutStalled 3600`; the idle time `panel-web` asks for is 1 for a Timeout of 1 and 60 for 61 and for 3600.
- `ftp` against a stand-in root service that refuses, fails or gives no answer at each step: the row undone; the
  counting for an account and for its reseller, the one named after the user included; the cap; each condition
  for anonymous FTP and its sentence; a second domain on the same address; the steps of suspend and unsuspend for
  an account and the users kept out with it, the lock before the configuration and both before the ending; the
  settings save that fails; the start-up run; busy after the wait
  for the lock.
- Pages by milestone 1's table of role, route and target: every route of this milestone without a session, at
  the wrong level and for another account's domain; the username always the session's, whatever the form holds; a
  `path` with `..`, an absolute one and one of 2049 bytes answer 404; a ticked name with `/` refuses the request;
  a destination of `/domains/x` and of `domains/x` reach the same folder, `/` the home folder, and `//x` is
  refused; an account without a domain opens `/user/ftp/main` from its home and sets the password there;
  the typed confirmation with the wrong word, for one row and for several; an upload of 51 files, of one file one
  byte over the setting, with a file name that holds a path, with a field that is no file over 4096 bytes; an
  edit of 6295553 bytes (413); an edit of 1048576 line feeds sent as `%0D%0A` is saved as 1048576 bytes; an edit
  that is 1048577 bytes after its line ends are turned answers 422 and writes nothing; a path through a link with
  an absolute target shows its sentence; a download's three headers for a name with a quote, a line feed
  (refused by the rule) and
  non-ASCII letters; a file name and a file's text with `<script>` shown escaped on 094, 095 and 097; an acting
  session leaves its Activity entry without a file name; a code the stand-in root service invents shows the
  sentence for `failed`.
- In the container, with real Apache, PHP-FPM and ProFTPD: a user uploads a site through 096 and the files belong
  to its system user; edits, renames, copies, moves and deletes; a file of 200 MB goes up and comes down again
  with the same checksum while the resident memory (`VmRSS` in `/proc/<pid>/status`) of `panel-web` and of
  `panel-root` each ends at most 20 MB above what it was before; with Timeout at 1 an upload that pauses for 3
  seconds is cut and leaves no temporary file, and one that does not pause arrives; with Timeout at 3600 an upload
  that stalls is cut after 60 seconds and an FTP upload that stalls for 90 seconds is not cut. A second account's
  PHP made a link in its home to the first
  account's file: the second account's file manager refuses to read through it. `domains/<domain>` and
  `public_html` made links to the other account's site answer 403 from Apache. A `.htaccess` with each listed
  directive works; with `SetHandler`, with `Require` and with a `RewriteRule` to the other pool's socket it
  answers 500 and the Logs page names the directive. FTP with `curl`: the account named after the user before
  and after its password is set; an account of each access sees its folder and not the one above; a wrong
  password; a second account's name with the first one's password; a system user with its own password; an FTP
  folder turned
  into a link refuses the sign-in; a session's process has the account's uid and its group alone; anonymous on an
  owned address lists and downloads, uploads only into `incoming`, not over a name, not over the size setting, and
  reads nothing back; anonymous on a shared address is refused. An anonymous visitor sends `STOU`, `APPE`, `MFF`,
  `MFMT`, `DELE`, `MKD`, `RNFR` and `SITE CHMOD`, in `public_ftp` and in `incoming`, with upload off and on: each
  is refused, and afterwards `public_ftp` holds exactly the files it held, plus in `incoming` the one file sent
  with `STOR`. Thirty connections from one address that send nothing: the eleventh is refused with 530, a sign-in
  from another address works while they stand, each is closed after 30 seconds, and a session that is signed in
  stays. Suspending the user ends an FTP transfer that
  runs, refuses the next sign-in and the anonymous one, and a client that connects again in a loop from the
  moment of the click never gets a 230; unsuspending brings both back with the old password, and a
  PHP page of the site answers again. `apt-get install --reinstall proftpd-core` leaves
  `/etc/proftpd/server-panel/proftpd.conf` as it was, and the server that is started afterwards runs on it.
  Deleting the domain and then the user leaves no line in the account file and no block in the configuration, and
  a new user of the same name cannot be reached with the old FTP password. A `set_ftp_account` for another
  account's domain and a `write_file` with `../` in its folder, each put on the socket by hand as `panel`, are
  refused by the root service.

### Rules of earlier milestones that change

- Milestone 1: the cap of 64 KiB on a request body has two routes with a cap of their own. Rule 1: the list of
  operations, and three of them are a conversation. Rule 3: `delete_user` also refuses while the FTP account file
  has a line of the account. Rule 8: the routes a user reaches. Rule 14 gains a second twin: after any requests,
  the FTP rows match the lines of the account file one for one.
- Milestone 2: Timeout and Max file upload size take effect; saving that card can change a server program. The
  panel's own transfers follow Timeout up to 60 seconds and no further. The 30 seconds `panel-web` gives a request
  to arrive do not hold for the upload route.
- Milestone 3: `AllowOverride None` becomes the two lines above, and "`.htaccess` files are not read" ends; the
  `/home` block closes the link above the site folder; "still one operation at a time" holds for everything but
  the home operations; "one line back" holds for everything but the three conversations; a domain delete gets the
  steps "Remove FTP accounts of <domain>" (`remove_all_ftp`) and, when the domain had anonymous FTP, "Write the FTP
  server configuration", both before milestone 3's first step, while the record is still there; an account delete
  gets `remove_all_ftp` for the account before `delete_user`; suspending an account also locks FTP and ends the
  account's processes; suspending or unsuspending a domain that has anonymous FTP also sends `write_ftp_server`;
  099 has its "Rename".
- The rule-writer gets this list with the plan.

### What later milestones hook into

- E-mail (7), Certificates (8), Backups (9): the folders `mail`, `private_html` and `backup` that 104 names; a
  backup's download and upload travel as `read_file` and `write_file` do.
- Certificates (8): FTP over TLS (`mod_tls` is in the archive's `proftpd-mod-crypto`), as lines of the template.
- Usage (10): disk use is counted by root and never taken from a copy's answer; the disk limit refuses an upload;
  `/var/log/proftpd/xferlog` has every FTP transfer with its size; the firewall opens 21 and the passive ports
  and can hold one address to a number of connections to port 21 over all addresses of the server;
  bans for FTP sign-ins that fail; `end_account_processes` for locking a suspended account's system user.
- Monitoring (11): `proftpd` among the services.

### Left out

- FTP over TLS (8), SFTP, active-mode FTP, IPv6, a server behind NAT (`MasqueradeAddress`), the firewall (10).
- An FTP account with a folder typed by hand (DirectAdmin's "Custom"; not drawn). Packing and unpacking archives,
  permissions for a whole tree, a search through folders (none drawn).
- Anonymous FTP for an account that shares its address.
- The API of milestone 2 does not get files or FTP.
- Everything the Pages part names as left out, with its milestone there.
- Known limits:
  - Until milestone 8 an FTP password and every file cross the network unencrypted.
  - The FTP jail is ProFTPD's `mod_vroot`, not the kernel's `chroot`. A flaw in it would let the holder of one FTP
    account, or an anonymous visitor of a domain, reach the rest of that account's home and what everybody on the
    server may read. It would not reach another account: the session has that account's uid and no shared group.
  - Under Ubuntu's AppArmor profile an FTP session cannot read `.ssh` and the like in a home (tried: 550 for
    `.ssh/authorized_keys`, the file beside it was served); the file manager can.
  - No disk limit yet: uploads, FTP and anonymous uploads fill the disk until milestone 10.
  - A copy, move or delete of a large tree is stopped at 60 seconds and leaves a part done: whole files and
    folders, never half a file. A single file that cannot be copied within 60 seconds cannot be copied in the
    panel at all; it is downloaded and uploaded under the new name.
  - A copy that is killed, by the account or by a restart of the root service, can leave a `.panel-*.tmp` file. It
    is listed like any file and can be deleted.
  - The room for home operations is shared: 4 per account, 32 on the server. A transfer that stands still gives
    its place back after 65 seconds at most. One that moves a piece every minute keeps it, so the holders of
    eight accounts, or a reseller signed in as eight of its users, can keep every other account at "Too many file
    operations are running" for as long as they keep that up. The root service's log names the accounts; FTP is
    not touched by it.
  - A link whose target is written with `/` in front is not followed by the file manager, also when it points
    into the account's own home. What FTP under `mod_vroot` does with such a link was not tried.
  - Two people who edit one file in the panel do not see each other: the save that comes later replaces the other
    without a word.
  - A name the panel cannot show is removed only together with the folder that holds it.
  - Rename without the tick looks and then renames; a file the account's own program makes in between is replaced.
  - A `.htaccess` that an application ships with a directive outside the list makes its folder answer 500 until
    the line is removed; the error log names it. Rewrite rules do not work at all.
  - ProFTPD cuts a connection after 3 wrong passwords (its documented default) and bans nobody; the panel's
    blacklist does not see FTP.
  - The FTP server's limits on connections are counted per address of the server. One client address gets 10
    connections for each address the server has, so on a server with ten or more addresses a single client can
    hold all 100 places, and on any server ten clients can, each connection for 30 seconds without a sign-in and
    for `TimeoutIdle` with one. Until the firewall of milestone 10 nothing in front of ProFTPD stops that. One
    client address can also take all 10 anonymous places of a domain.
  - That an anonymous visitor's `STOU` makes no file rests on a file name's 255 bytes (see The FTP server).
  - A failed `write_ftp_server` after a settings save or a suspension leaves the FTP server on the old values
    until the next change or start; Activity shows it. The lock of the accounts does not depend on it.
  - The start-up run sends one `lock_ftp` per account, each rewriting one small file.
  - The passwords in the account file are SHA-512 crypt with `ftpasswd`'s default cost; MD5, SHA-256 and SHA-512
    are what it offers.
  - Activity entries of an acting session say that files were changed, not which.

Needs Chris: nothing that is not Claude's to add. `proftpd-core` and `proftpd-mod-vroot` are in Ubuntu 26.04's
archive (universe), and no Go dependency is added. Worth Chris's eye, because each is a choice he may want
otherwise:

- `.htaccess`: the list, with no rewrite rules and no `Require`. An application that needs rewriting gets it from
  `FallbackResource` or not at all.
- The FTP jail. Three ways were tried: `mod_vroot` without a shared group (this plan); `chroot` with every FTP
  name in group `www-data` and `AllowChrootSymlinks off`, which needs no second package but rests on a check that
  can be raced, with Ubuntu's profile as the only wall behind it; `chroot` without the group, which needs
  `capability dac_override,` added to `/etc/apparmor.d/local/proftpd` and could not be tried from a container.
- Plain FTP until milestone 8, passive mode only.
- The account named after the user has no FTP password until one is set, and counts in the limit.
- Max file upload size holds for the file manager and for anonymous uploads, not for FTP accounts.
- Timeout read as "nothing moved for that long", for FTP in full and for the panel's transfers up to 60 seconds.
- The FTP server's numbers: 100 connections, 30 signed-in sessions and 10 connections of one client per address,
  30 seconds to sign in.
- The file manager follows no link with an absolute target, which keeps it from the `current` and `storage`
  folders of some deploy tools and frameworks.
- Anonymous FTP only on an address the account does not share.
- Suspending ends everything the account runs, as deleting does since milestone 3.
- The file manager shows the whole home and protects no folder of the panel's own.
- An upload replaces a file of the same name without asking.

Checked for this plan, 2026-12-10, in two throw-away containers (`docker.io/library/ubuntu:26.04`, and one
started from the try-out image, which runs systemd; both removed afterwards, nothing was installed on this
machine), with `proftpd-core`, `proftpd-mod-vroot`, `proftpd-doc`, `apache2`, `php8.5-fpm` and `curl` from the
archive, two test accounts and the files of this plan written by hand; and with a throw-away Go program under
`tools/go`. What was tried stands where the plan uses it. Beyond that:

- ProFTPD: `proftpd -v` (1.3.9); the package's files, its unit, `proftpd --help` (`-t`, `-c`); the modules built
  in and those Ubuntu's `modules.conf` loads; Ubuntu's `proftpd.conf` (the `Include` of `conf.d`, its timeouts,
  `DefaultRoot` commented out). `ftpasswd --help` and its output for `--hash --sha512 --stdin`; a hash made that
  way signs in. A sign-in name of 113 bytes with `@` and a password of 128 bytes holding every printable ASCII
  character signed in, and the same password with its last byte changed did not.
- From the package's own documentation (`proftpd-doc`, and `mod_vroot.html` in the module's package):
  `RootRevoke`, `TimeoutStalled`, `MaxStoreFileSize`, `AuthUserFile` with `id` and `home`, the display file's
  variables, `UserAlias`, `AllowChrootSymlinks` (its security note asks for `off` where users can remove folders
  and make links: "This includes sites which are hosting providers"), `MaxLoginAttempts` (default 3),
  `VRootEngine` ("will be used in place of the operating system's chroot(2)"). proftpd.org did not answer, so the
  web was not used for it.
- AppArmor: the profile `/etc/apparmor.d/proftpd` of this machine, read and not changed, and this machine's
  kernel log for what it refused the server in the container (`dac_override`, the control socket, signals from
  the container's processes).
- Apache 2.4.66 with the modules Ubuntu enables plus `proxy_fcgi` and `include`: everything under What a
  `.htaccess` file may hold.
- With `tools/go doc` on Go 1.27.5: the methods of `os.Root` this plan names (`OpenFile`, `Lstat`, `Mkdir`,
  `MkdirAll`, `Rename`, `Remove`, `RemoveAll`, `Chmod`, `ReadFile`) and its note that `Chmod` can be raced onto a
  link; `http.ResponseController`; `multipart.Part.FileName`; `mime.FormatMediaType`. Run as a program: `os.Root`
  refusing links that lead out and following one that stays in, opening a FIFO with `O_NONBLOCK`, `Rename`
  replacing a file, `Remove` refusing a folder that is not empty, `prctl(PR_SET_DUMPABLE, 0)` from Go.
- DirectAdmin's own guide for the file manager and for FTP (old.site-helper.com): the permission values, "Copy
  To" and "Move To" for ticked files, the HTML template, the three access levels and their folders, "The FTP
  directory itself will not be deleted unless it is empty", the password "can be your old password or a new one".
  It names no download, no "Copy" link per file and no size limit.
- Not checked, and so stage 1 of the build order: ProFTPD under the AppArmor profile outside a container (its
  start on port 21 from the unit with the drop-in and the file in `/etc/proftpd/server-panel`, whether the config
  test may be started from the root service's unit, a reload);
  what ProFTPD does at start with a block for an address the machine no longer carries, and what a reload does to
  sessions that are open; the copy's `prctl` and a long conversation under the root unit's sandbox; `rename` of a
  folder over a folder and over a file; the browser side of 096 (`panel.js` changing the chosen files; if a
  browser does not allow it, "Remove" is left out and the list is text).

### Changed after the critic (2026-12-10)

One critic went over this plan. Each of its eleven findings was checked against the plan, the drawings' sources
and the code (which has nothing of this milestone yet), and those about a program in two throw-away
`ubuntu:26.04` containers with `proftpd-core` 1.3.9~dfsg-4 and `proftpd-mod-vroot`, the package's source read
there, and with a throw-away Go program under `tools/go` (containers and the pulled image removed, nothing
installed on this machine). What was tried stands where the plan changed. Every finding held, in whole or in
part; none was turned down outright.

Changed:

- 1, FTP locked out before sign-in: confirmed (30 connections that sent nothing, the 31st got no greeting, no
  sign-in from another address either). The template has `MaxInstances 100` and, in `<Global>`, `TimeoutLogin
  30`, `MaxConnectionsPerHost 10` and `MaxClients 30`; the first two tried against idle connections,
  `MaxClients` only as far as the server starting and taking sign-ins with it. The critic's `MaxClientsPerHost`
  was not
  taken: `MaxConnectionsPerHost` turned out to count signed-in sessions as well, so the second line would never
  be reached. The caps are worded per address of the server, as ProFTPD counts; what many client addresses, or
  one client on a server with many addresses, can still do is a known limit, and the firewall of milestone 10 is
  named for it. The container run opens thirty idle connections.
- 2, `STOU` by an anonymous visitor: confirmed, with upload off in `public_ftp` and with upload on in `incoming`.
  `StoreUniquePrefix` with 250 letters in the anonymous block stops it (450, no file); why that line and no
  other, and what it rests on, stands under The FTP server. `APPE`, `MFF`, `MFMT` and `STOU` are in the tried
  list and in the container run, which now also compares the folder before and after.
- 3, one account's transfers keeping the others out: confirmed from the text. The panel's idle time is the
  Timeout setting up to 60 seconds and `idle_seconds` is 1 to 60 in the root service, so a place that stands
  still is free after 65 seconds. Places kept per account were not taken: 4 for every account is no cap for the
  server. A transfer that moves one piece a minute still keeps its place; that is a known limit.
- 4, links that stay inside: confirmed (`os.Root` refuses an absolute target inside the home). The plan says
  relative targets only, has the sentence for the refusal and tests both kinds.
- 5, the destination box: confirmed from the text. One `/` in front is taken off before the path rule; tested
  with `/domains/x`, `domains/x`, `/` and `//x`.
- 6, the row's "Copy": confirmed from the text. `duplicate_file` and `copy_entries` write to the temporary name
  and give the final name with `Link`, which never replaces (tried), where the critic's rename would have
  replaced a file that appeared meanwhile. Every operation is now ended by closing the copy's input first and
  killed 5 seconds later, so the temporary file is removed. A file that cannot be copied within 60 seconds still
  cannot be copied in the panel; that stays a known limit, now said.
- 7, `proftpd.conf` at Ubuntu's path: held in part. Without a terminal the package kept the panel's file; it did
  not bring Ubuntu's file back. But its `postinst` offers, at every configure, the panel's file with `Include
  /etc/proftpd/modules.conf` put in front, and at a terminal one keypress takes it. The file is now
  `/etc/proftpd/server-panel/proftpd.conf`, and a drop-in sets the unit's two start lines with that path written
  out; a drop-in that only set `CONFIG_FILE` would lose to `/etc/default/proftpd`. The drop-in itself was not
  started here (no systemd in those containers); it is the try-out image's form and is in stage 1.
- 8, the editor's cap: confirmed by arithmetic. 6295552 bytes; a text over the editor's size after its line ends
  are turned answers 422 and writes nothing; tests for the worst case and for one byte over.
- 9, an account without a domain: confirmed from the text. `/user/ftp/main` replaces `/ftp/main` under a domain;
  every domain's 103 links to it and the home of an account without a domain opens it (Claude's choice between
  the critic's two; the other, waiting for a domain, would leave such an account unable to change an FTP
  password that still works).
- 10, the order at a suspension: the plan named no order. Lock, configuration, then the ending of processes; the
  stand-in test checks the order and the container run tries to sign in again in a loop.
- 11, the tests: 20 MB of resident memory for `panel-web` and for `panel-root`; Timeout at 1 and at 3600, in the
  template, in what `panel-web` asks for and in the container; two saves of one file (the later replaces the
  earlier, a known limit now, and the test pins that nothing is left half written); names the panel cannot show
  go with their folder, said on the page, among the known limits and in a test.

Not changed: the critic saw a `<VirtualHost>` for an address the machine does not carry start without trouble.
That was not tried again here, so it stays in stage 1.

Needs Chris after this round: nothing blocks. Three more choices are under "Worth Chris's eye" (the panel's
transfers follow Timeout only up to 60 seconds; the FTP server's connection numbers; no link with an absolute
target in the file manager), and `/user/ftp/main` is Claude's choice.

### As built (2026-12-11, awaiting Chris's review)

Built by agents in eleven stages. New packages: `filerules`, `accountwork`, `files` and `ftp`; the root service
gained the thirteen home operations (`make_anonymous_folders` among them) and the six FTP operations, and `deploy/`
gained `install-ftp-server.sh`. Stage 11 rebuilt `server-panel-try` and walked the milestone over HTTPS as admin,
reseller (hostco) and three users, with the host's curl and Python's ftplib run in the container's network
namespace as FTP clients; it found one fault, the browser's escapes in uploaded file names, fixed below.

Stages 7 and 8 sent no report; a later check read their code and tests against this plan on 2026-12-11. Stage 7
built the six FTP operations in `rootservice` (`ftpaccountfile.go`, `ftpaccounts.go`, `ftpserver.go`), their
client methods in `rootapi`, `delete_user`'s refusal while the account file has a line of the account, and the
template `proftpd.conf.tmpl` line for line as above, with the three golden files, the table of nasty values and
the two `TimeoutStalled` ends. Stage 8 built `internal/ftp` (schema 5's two tables, the counting against the
account's and the reseller's limit, the jobs under the lock of `sites`), pages 103 to 105 with `/user/ftp/main`,
the real count on 079 and the row on 082. Both follow the plan; where the plan was silent:

- The account file is held tighter than "seven fields": a name given twice, a uid or gid outside 1000 to 60000 or
  written with a sign or leading zero, and a folder that the line's name and access would not give all make it
  "not as the panel wrote it". `write_ftp_server` reads it before it writes anything, so such a file changes
  nothing there either. Every line the root service builds is checked by the same rule before it is written.
- The files are root:panel, because `panel-root` runs with `Group=panel`; the account file's mode 0600 gives
  the group nothing.
- Create, Modify and the password of the account named after the user write the line locked when the account is
  kept out. The step phrases are "Write FTP
  account <name>", "Remove FTP accounts <names>" and "Remove folder <path> when it is empty"; the notices are
  `ftp-account-created`, `ftp-account-modified` and `ftp-accounts-deleted`. "Delete selected" with nothing ticked
  goes back to 103 and changes nothing; a ticked name that is not a row of the domain, the account named after the
  user included, answers 403.
- The home's "FTP accounts" link opens `/user/ftp/main` also when the chosen domain is not finished, since 103
  refuses such a domain. The plan says this only for an account without a domain.

Nothing in the two stages went against the plan. The check added one test-only change: the three domain FTP
POST routes were tried without a session only as GET, and `TestFTPRoutesOfAnotherAccountOrNoAccountAreRefused`
now posts to them too (they answered the sign-in redirect already).

Choices the agents made where the plan was silent:

- Install: `ftpd.passwd` is made only when it is missing, as `install-name-server.sh` does with `zones.conf`, so a
  second run keeps the FTP accounts. `start.sh` runs `install-ftp-server.sh` last, after the panel is up, and
  `check-install.sh` has six FTP checks; `ftpd.passwd` is checked by owner and mode only, because what
  `panel-root` writes is root:panel. The try-out image installs `proftpd-core` and `proftpd-mod-vroot` masked at
  build time and starts a copy of the program, `/usr/local/sbin/proftpd-try-out`, through a second drop-in
  `try-out-proftpd.conf` that sorts after `server-panel.conf`: the host's AppArmor profile for ProFTPD attaches by
  path inside a rootless container too and refuses the signals of systemd there, so reload and stop failed.
- `filerules`: a ticked list is 1 to 100 names by the name rule, none twice, the one check of the root service and
  of the pages. A permission is exactly three octal digits; `ShowPermission` writes three, or four with setuid,
  setgid or sticky. Each cap stands where it is first used: 50 upload files in `files`, the 65536-byte piece and
  the 131072-byte line in `rootapi`, the room of 4 and 32 in `rootservice`.
- Root service: a new code `stopped` for the 60-second limit and the idle time, so the page can say "This took too
  long…"; a code the panel does not know shows the `failed` sentence. `Outcome.Skipped` counts the links and
  special files a copy left out, and `set_permission` names those with `not_file`. A listing reads at most 10000
  entries, unshowable names included; a copy reads each folder whole before the 100000 cap is checked. `os.Root`
  renames over no folder at all, so `rename_entry` removes an empty target folder first and answers `not_empty`
  for a full one. `duplicate_file` is refused when `copy-of-<name>` would pass 255 bytes; a destination inside a
  ticked folder is refused by the root service's check with a sentence. Reads are logged only when refused or
  failed, every refusal (busy included) is logged, and the path is `%q`-quoted.
- File manager: ticked rows post as `ticked`, the panel's table field, which reuses the table template and the
  guard against a field given twice. A path that breaks its rule, is missing or is `outside` answers 404 with "Open
  the home folder"; busy 503 with Retry-After 10; a refusal 422; `stopped` 500. A link shows a link icon and gets
  Rename only. Delete is entered in Activity only for an acting session and only once something was deleted; save
  and upload ("Save a file", "Upload files") only for an acting session; no phrase names a file.
- Upload and editor: the upload's body passes `capBody` unread and its handler reads it part by part: at most 50
  files, each part that is not a file at most 4096 bytes (else 413), the body at most 50 × (Max file upload size +
  4096) + 4096; no folder field, or the folder twice, answers 400; the 51st file is refused with 422 after the
  first 50 were stored, and the page names those. `/user/files/edit` has its own cap of 6295552 bytes. The
  download is `application/octet-stream` with `Content-Length` and a `Content-Disposition` built by
  `mime.FormatMediaType`. "Preview HTML" on 095 shows only for a file under a finished domain's `public_html`.
- Deadlines: each piece moves the upload's read deadline or the download's write deadline on by the idle time,
  and only that one: Go's server clears the read deadline during a download's background read and the write
  deadline after every request, and moving the write deadline during an upload could cut the answer page at
  Timeout 1. `statusRecorder` got `Unwrap` so `http.ResponseController` reaches the connection.
- Anonymous FTP (106): own sentences for a domain not finished, a suspended domain and a suspended account. The
  welcome file is read and written with an idle time of 60 seconds as one piece of at most 4000 bytes; a file the
  rule does not take, or one too large or not a file, shows an empty box with the note that saving replaces it.
  Busy while reading it answers 503 through `sites.ErrBusy`. A refused step gets the panel's sentence ("The FTP
  server did not accept the change. Nothing was changed."; busy gets the file-room sentence).
- Suspension and start-up: the FTP steps of an account's suspension run unwatched, as milestone 3's
  `WriteSitesOf`, and a failure shows "The change is stored, but the server does not follow it yet", which names
  sites or FTP accounts. The hook cannot tell a suspension from a change of limits, so every follow sends
  `lock_ftp` and ends the processes of kept-out accounts, and `end_account_processes` runs even when the lock or
  the server write failed. The start-up run "Bring the FTP server in step" sends the locks first and
  `write_ftp_server` last. A domain suspension whose FTP step fails keeps the suspension ("The domain is changed,
  but the FTP server did not take the change; see Activity."); a failed FTP step in a domain delete says "The FTP
  server did not accept the change.". A server-card save that changes Timeout or Max file upload size sends
  `write_ftp_server` as its own Activity entry; on failure the setting stays saved with the notice "Saved. The FTP
  server did not take the change; see Activity."
- Deletes: an account goes FTP first (`RemoveAllOf`), then its sites, then its addresses; a domain delete runs
  its FTP steps first, while the domain's record is there.

Deviations from the plan, each with its reason:

- `.htaccess` (worth Chris's eye): the site block has `AllowOverride None` and the plan's `AllowOverrideList`, not
  `AllowOverride Options=Indexes,MultiViews`. In Apache 2.4.66 any `AllowOverride` category also lets in every
  directive allowed under all categories: `<If "-f '/home/bobby/…'">` and `<IfFile>` answered by whether another
  account's file exists, and `<IfDefine>`, `<IfDirective>`, `<IfSection>`, `<Else>`, XBitHack, ServerSignature,
  LimitRequestBody and the SSI directives got in, which the plan refused `Require` for. With the list alone all 62
  probes answered 500. The cost: a `.htaccess` cannot switch folder listings or MultiViews (`Options` answers
  500); listings stay off by the site's `Options IncludesNOEXEC`.
- The home copy has its own argument `home-work`; milestone 3's `account-work` copy is unchanged. `accountwork`
  imports `rootapi` for the task, line and code types besides `filerules`.
- The welcome text's rule is not in `filerules`: `ftp` uses milestone 2's `plaintext.Rule` (1000 characters,
  several lines), because the root service never sees the text and a second copy of the rule has no use.
- `rootapi.Client.ReadFile` returns `(FileHeader, io.ReadCloser, error)` in place of a concrete reader, which a
  stand-in could not build.
- Anonymous save: when the domain cannot have anonymous FTP the ticks are ignored and the row is kept, because the
  greyed ticks would post "off" and delete it; the welcome message is still saved and `write_ftp_server` sent.
  `make_anonymous_folders` runs on every save, so `public_ftp` exists for the welcome file while anonymous FTP is
  off. An empty welcome removes `welcome.msg` only when it is a regular file, so a folder of that name is never
  deleted with what it holds.
- Uploaded file names: browsers send `"`, CR and LF as `%22`, `%0D` and `%0A`, and Go leaves them so; the name is
  decoded first, and a decoded CR or LF is then refused by the name rule. The cost: a real name holding a literal
  `%22` is stored with `"`.

Checked: `filerules` has full statement coverage and each of 24 mutations made a test fail; eight mutations of the
`ftp` logic did too. Stage 9 fixed `TestEveryOperationIsDoneWithItsAcceptedFields`, which failed because the six
FTP operations had no accepted fields; they are tested in their own files. In the container walk a 200 MB file
went up and came back with the same sha256 (`panel-web` peaked +2.7 MB, `panel-root` +0.5 MB); at Timeout 1 a
paused upload was cut with no `.tmp` left and a moving one arrived; at 3600 a stalled upload stopped at 60 seconds
while a 90-second FTP stall completed; the fifth upload of one account got 503. Each FTP access stayed in its
folder (`../`, `%2e%2e`, `/home/alice`, links); anonymous `STOU`, `APPE`, `MFF`, `MFMT`, `DELE`, `MKD`, `RNFR`
and `SITE CHMOD` were refused with upload off and on; of 30 idle connections the 11th from one address got 530;
a suspension ran `lock_ftp`, `write_ftp_server`, `end_account_processes`, cut the running transfer, and sign-ins in
the 180 ms before the lock were ended; `apt-get install --reinstall proftpd-core` left `proftpd.conf` unchanged. No
report names a breaker rule check or a fresh verifier for this milestone.

Known limits, not built:

- Open for Chris: the check on a real Ubuntu 26.04 machine (ProFTPD under its AppArmor profile on port 21 from the
  unit, a sign-in with mod_vroot, the reload, the configuration test started by the root service's unit). If it
  fails, the profile is not loosened and FTP waits for Chris.
- 096's chosen-files list (`panel.js`, Remove through `DataTransfer`) was not checked in a browser.
- The install script has no automated test; the project has no shell test harness. With the unit masked the
  package's `postinst` prints "deb-systemd-helper: error: systemctl preset failed"; the install still succeeds.
- Before the FTP install `remove_all_ftp` fails (`/etc/proftpd/server-panel` is missing), so deleting an account,
  and the start of `panel-web` with an unfinished account, need the install done.
- After a failed FTP server step on 106 a new welcome text stays, although the sentence says nothing was changed:
  the welcome file is written before the server step, as the plan orders.
- 097 finds an entry by listing its folder, so an entry beyond the 10000 listed answers 404. A rename that fails
  (not one refused with a code) shows the general failure page, not the form. A move across file systems answers
  `failed`.
- Seen in the container: listing `incoming` as an anonymous visitor answers 226 with an empty list, not a refusal;
  a link whose target is an absolute path inside the account's own home is refused over FTP under mod_vroot.
- From milestone 3, not fixed: `removeTree` makes folders writable with `fs.WalkDir` over `home.FS()`, which
  refuses names that are not UTF-8, so `remove_site_folders` fails on a domain folder holding such a name.
  `accountwork` has its own walk.

Changed after the breakers (2026-12-11; 24 breaker runs on the 12 rules, two angles each, about 1,600 attempts;
results in the session). Thirteen runs came back broken, and Claude judged them. Each change below was first shown
by a test or check that failed, then made:

- m5r1-shape: POST `/user/files/edit` with `path` a link that leads out of the home (`lsec -> ../bobby/secret.txt`)
  and Save as `f4` answered 303 and wrote `/home/alice/f4`, while GET on the same path, and every other route,
  answered 404. The save never looked at the file at `path`, only at the folder it lies in. `files.SaveText` now
  reads that file as the editor's page does (`ReadText`) after the name and the text passed their rules and
  before anything is written, and ends with whatever it answers but "cannot be edited here": a path through a
  link that leads out, or a file that is not there, answers 404 and writes nothing
  (`TestSaveTextBesideAFileThatIsNotFoundWritesNothing`; the web tests now give the edited file its content). A
  save therefore reads the file once more, at most the editor's 1 MB. GET `/user/files/rename?path=<link>`
  answering 200 is left as built: it is the rename of the link itself, which does not follow it and which the plan
  allows; a path through a link in the middle answers 404 there as everywhere.
- m5r7-hostile: a `.htaccess` that an account made a link to another account's file (`ln -s
  /home/bobby/secret.txt .../public_html/.htaccess`) gave 500 when the target existed and 200 when not, and Apache
  wrote `Invalid command 'SECRETWORD'`, the first word of the other account's file, into the site's error log,
  which the account reads on the Logs page (both seen in the try-out). Apache 2.4.66 opens a `.htaccess` with
  `ap_pcfg_openfile`, a plain `apr_file_open` that follows a link, and skips only ENOENT and ENOTDIR
  (`ap_parse_htaccess` in `server/config.c`); no directive changes that, and SymLinksIfOwnerMatch applies only to
  the request's own path. Apache reads every home through the group `www-data`. `install-web-server.sh` now
  writes the drop-in `/etc/systemd/system/apache2.service.d/server-panel.conf`, which remounts `/home` in
  Apache's own mount namespace (a mount of its own there through `ProtectHome=read-only`, which Ubuntu's unit has
  and the drop-in repeats) with `nosymfollow` before `apachectl start`, so the kernel follows no link under
  `/home` for Apache. Tried in the try-out: a `.htaccess` link to another account's file, to a missing one and to
  the account's own file all answer 403, the error log names the `.htaccess` and "Too many levels of symbolic
  links" and no content; a `.htaccess` with DirectoryIndex, ErrorDocument and Redirect still works (200, 302,
  404), a link inside the site still answers 403 as before, and a reload keeps the mount. `check-install.sh`
  checks the mount (it failed on the image before this change). The costs: a `.htaccess` that is a link to the
  account's own file now answers 403, and a CGI script, which suexec starts from Apache, can follow no link under
  `/home` either; the drop-in repeats Ubuntu's `ExecStart` line, so a later change of that line by the package is
  not followed.
- m5r9-hostile (not this milestone's rule): a POST to `/user/domains/alice.test/ftp/anonymous` without Origin was
  accepted. Judged not a fault: milestone 1's check wraps every route, and with neither Origin nor Referer, or with
  only the panel's own Referer, the FTP route, a file route and the older `/php/reset` all answered 303, and with a
  foreign Referer all 403 (tried in a test, not kept). That a POST with neither header passes is milestone 1's
  documented rule, next to net/http's own check.
- Verifier, medium: `remove_all_ftp` for a domain removed every account-file line whose name ends in `@<domain>`,
  whoever's it was; a line `stale@alice.test` with bobby's ids and folder was removed for username alice, domain
  alice.test. The root service must never remove a line of another account, so the domain branch now removes only
  a line that is the account's (`isOf`) and of the domain (`isOfDomain`)
  (`TestRemoveAllFTPKeepsALineOfAnotherAccountInTheDomain`). `set_ftp_account`'s per-domain count of the cap of 100
  has the same shape and now counts only the account's lines of the domain, which agrees with the cap, as a domain
  belongs to one account (`TestSetFTPAccountCountsOnlyTheAccountsLinesTowardsTheDomainsCap`).
- Round 2, m5r1-shape: a rename of a link that leads out renames the link itself inside the home and never follows
  it, which the plan allows. "A path through a link" means a link that has to be followed to reach what the path
  names, and a rename of the link does not follow it, so Claude judged this not a fault.

Reported, judged by Claude not to be faults, and left as built (the breakers' sheet, "What the rules mean"):

- Row Copy and Copy to keep the source's permission bits: the plan says "Copy takes files and folders with what
  they hold and their permission bits".
- An upload stops at the first file that fails; the files before it stay stored and are named on the 422 page,
  as the plan says.
- A 6 MB edit form held in memory while it is read: rule 4's 20 MB bound is the 200 MB transfer's.
- A line's length in a conversation and a request's length on the socket count its line feed.
- An unlisted directive inside an `<IfModule>` of a module that is not loaded answers 200: Apache does not read
  that block, so the directive is never obeyed.
- ProFTPD ends a USER name at a NUL, CR or LF byte; such a sign-in is still the name of the account file, with
  its password.
- A visitor signed in when anonymous FTP is switched off keeps the session until it ends; a reload ends no
  session, rule 9 covers new sign-ins and the configuration, and ending kept-out accounts' sessions is rule 12's.
- 106 saves the welcome text, the account's own file, while the ticks are greyed out; no anonymous row and no
  block are stored.
- `remove_all_ftp` for a domain without a record is valid (the record may be gone already at a delete); writing
  an unchanged account file again changes nothing.

Open for Chris's review, not fixed:

- An upload stalled past the idle time answers 500 with no page, not the "stopped" page.
- `write_ftp_server` on the socket does not check that an anonymous entry's address is one of the domain owner's
  addresses; `panel-web` checks it before it sends.
- An `anonymous_ftp` row stays in the database after the package loses the tick; nothing is served for it.
- 106 shows the notice "saved" when the ticks were ignored.
- The `nosymfollow` remount was tried in the rootless try-out container only, not on a real Ubuntu 26.04 machine.
- A home-operation copy killed by `end_account_processes` or by a restart of the panel's root service leaves its
  `.panel-<hex>.tmp` (mode 0600, the account's) for good; nothing sweeps them.
- A Create whose `set_ftp_account` wrote the line but got no answer removes the row and leaves a line without a
  row. Suspected from the code, not tried; a new Create of the same name overwrites the line.
- A server-card save that fails in the certificate or log-rotation step returns before `write_ftp_server`, so
  Timeout and Max file upload size reach ProFTPD only at the next FTP change or at the panel's start.
- The rule text of R3 in `.claude/breaker-rules.md` still says an upload of 51 files changes nothing, while the
  plan and the code keep the first 50. Approved rules are kept unchanged; the plan wins.
- Page details from the browser look: the upload drop box overflows by 29 px at 400 px; the native file field is
  unstyled next to PatternFly; the folder rename's tick still says "Overwrite if a file with that name exists";
  the FTP username on 105 and `/user/ftp/main` is a low-contrast disabled box where the drawing shows plain text;
  106's note and reason line are not indented under the label; 103's Password column has a sort arrow and an empty
  select-all box for an account with only the main row; at 400 px the Access pills stretch and 094's icons sit
  above the names.

## Milestone 6: databases (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: on a server set up with the install steps, MariaDB 11.8 from Ubuntu's archive runs beside
the web server, and every account keeps databases in it at User level. The account lists its databases with their
size, creates one together with its first user, adds users to a database, changes a user's password, removes users
and deletes databases. Database and user names carry the account's username in front, as DirectAdmin's do. A
database user reaches its one database, from the server itself, and nothing else: no other account's database, no
file, no other user's password. The MySQL databases limit of the package holds for the account and for its
reseller, an account that is kept out has its database users locked, and a deleted account leaves nothing behind in
MariaDB. The root service talks to MariaDB as MariaDB's `root` over the local socket, with nine forms of statement;
a name is put into one only after its rule, and a password never. PHP of the sites gets its MariaDB extension.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- User level: MySQL databases (107), Create new database (108), one database (109), Create new database user (110),
  and Change password of a database user (not drawn; 109's "modify" opens it: 110's form without the name field,
  titled "Change password of <user>", with "Save" and "Cancel"; Claude's choice).
- Added to earlier pages: on the user home (079) the link "MySQL databases" and the real count in "Databases 2 of
  5"; on 082 the row "MySQL databases", with "-" in the domain's column as drawn, since a database belongs to the
  account and to no domain; the typed confirmation (148) on 107's "Delete selected"; 148's sentence on the account
  lists, which now ends "... and all their sites and databases." ("mail" joins in 7).
- Left out of these pages until their milestone (the number in brackets):
  - 107: the "Last backup" column (9). 109: the "Last backup" line and the buttons "Export" and "Import" (9).
  - 107: "Open phpMyAdmin", for good unless Chris rules otherwise. phpMyAdmin is not in the chosen stack, and the
    page is whole without the link (see Left out).
- Kept as drawn, with the session's own prefix where the drawing has `example_`: 107's line "Database and user
  names start with the account name: example_"; on 108 and 110 the prefix as fixed text in front of each name
  field, which takes only what follows it; 108's helper texts "May be the same as the database name." and "Not
  the password of the panel." (110 is drawn without helper texts).
- Differs from the drawing on purpose:
  - 107: the column titles sort and the toolbar pages, by milestone 2's list words `sort` (`database`, `users`,
    `size`), `desc`, `page` and `per`. There is no search box, as drawn.
  - 107, 109: "Size" is what MariaDB reports for the data and the indexes of the database's tables, written as
    milestone 5 writes a size ("184 MB in 14 tables", "0 B in 0 tables", "12 KB in 1 table"). It is MariaDB's
    estimate, not the space on the disk.
  - 107, 109: when the database server gives no sizes within 5 seconds the page shows its rows without them and the
    line "The database server did not answer." The Size cell of a database that is "Not finished" holds that label,
    and its name is no link; the cell of a database MariaDB does not have holds "Missing" (see Databases).
  - 109: "Engine" is "MariaDB" and the first two numbers of the version the server reports ("MariaDB 11.8"), and
    "MariaDB" alone when the server did not answer.
  - 109: a user that is "Not finished" has that label where "modify" stands.
  - 108, 110: a form that is shown again has an empty password field; the page never sends a password back.
  - 148 on 107: "Delete database example_site?", "Deletes the database, its 2 users and everything stored in it.
    This cannot be undone.", the database's name as the word and "Delete database" on the red button; with several
    rows "Delete 3 databases?" and the word `delete`, as in milestone 3.
  - 109: "Delete selected" for users asks through the list's ordinary confirm dialog, without a typed word ("Delete
    2 database users? Programs that sign in with them stop working."): no data is lost, and a user can be created
    again.

### Routes

Every route needs a session at User level. POST changes, GET shows. The account is always the session's account,
read from the session and never from the address or the form; the forms take only the part of a name that follows
the prefix (the fields `name`, `user` and `password`), and the prefix is put in front by the program.

- `/user/databases` (107); GET and POST `/user/databases/create` (108); POST `/user/databases/delete`.
- `/user/databases/{database}` (109); GET and POST `/user/databases/{database}/users/create` (110); GET and POST
  `/user/databases/{database}/users/{user}/password`; POST `/user/databases/{database}/users/delete`.
- `{database}` is a whole database name and must be a row of the session's account, `{user}` a whole user name and
  a row of that database; anything else answers 403, the same as one that does not exist. Every name holds a `_`,
  so `create` and `delete` can never be one.
- The two delete routes take the ticked rows by their whole name, at most 100 (milestone 5's number). Each must be
  a row of the session's account, on the users' route a row of the database in the address; one that is not refuses
  the whole request and changes nothing.
- A reseller or admin works on a user's databases by "Sign in as" and in no other way. Every POST route gets its
  phrase in milestone 2's table for acting sessions; the phrases are the Activity entries named below.
- Status codes as before: a refused form 422 with the reason at its field and nothing stored, not allowed 403, a
  failure of the panel, the root service or the database server 500 with the cause in the server's log and in
  Activity, 503 with `Retry-After: 10` for milestone 3's lock.
- After a POST that worked the browser is sent on with `?notice=`: to 109 of the new database with
  `database-created`; to 109 with `database-user-created`, `database-password-changed` or `database-users-deleted`;
  to 107 with `databases-deleted`.

### Names, numbers and where things live

Each is stated here once; the rest of the plan uses the words.

- The prefix of an account is its username and `_`. A username holds no `_` (milestone 1's rule), so the part of a
  name before its first `_` names the one account it can belong to: `abcd_x_y` is `abcd`'s and can never be the
  name of anything of an account `abcd_x`, which cannot exist.
- A database name and a database user name are each the account's prefix followed by 1 to 32 of a-z, 0-9 and `_`: 6
  to 41 bytes. Nothing is trimmed or lower-cased. MariaDB itself takes 64 bytes for a database name (seen: 70 are
  refused, and `mysql.db` keeps `Db` as `char(64)`) and more for a user name (`User` is `char(128)`).
- Databases and users are named apart, so a user may have its database's name, as drawn. A user name is used once
  in an account and belongs to one database.
- A database user is always `'<name>'@'localhost'`: it signs in from the server itself and from nowhere else.
  "Hostname" on 109 is `localhost`.
- A database password follows milestone 5's rule for an FTP password, checked by the same function. The reason is
  the same: the hash is taken over bytes, an application sends the password in the character set of its connection,
  and a letter outside ASCII would sign in from one application and not from another.
- The hash MariaDB keeps for a password is `*` and 40 of 0-9 and A-F: the SHA-1 of the SHA-1 of the password's
  bytes, in upper-case hexadecimal. The root service works it out itself (crypto/sha1).
- Caps beside the package limit: 1000 databases per account; 50 users per database; 30 connections of one database
  user at one moment.
- A database is made with the server's own character set and collation (`utf8mb4`, `utf8mb4_uca1400_ai_ci` as
  installed).
- MariaDB's socket is `/run/mysqld/mysqld.sock`, its data folder `/var/lib/mariadb` (where Ubuntu 26.04 puts a
  fresh install; seen), its client program `/usr/bin/mariadb`. The one file the install step writes is
  `/etc/mysql/mariadb.conf.d/90-server-panel.cnf`. The root service writes no file for MariaDB at all.
- The panel's database holds the names and the "not finished" marks. Passwords and hashes are in no database of the
  panel; the hash is in MariaDB alone, as milestone 5's are in the FTP account file.

### How the root service talks to MariaDB

- By running Ubuntu's own client program as root, once per group of statements, with the statements on standard
  input: `/usr/bin/mariadb --no-defaults --protocol=socket --socket=/run/mysqld/mysqld.sock --user=root --batch
  --skip-column-names --binary-mode --connect-timeout=10 --skip-print-query-on-error`. Argument list, no shell, the
  empty environment of milestone 3, killed after its 60 seconds. No Go driver for MariaDB is added: a driver would
  be a new dependency, and the fixed statements need none.
- Why this is MariaDB's `root` and nobody else can be: Ubuntu's install gives `root@localhost` no password that
  works (`invalid`) and the `unix_socket` way in, which asks the kernel who is at the other end of the socket.
  Tried: the client run as root came in as `root@localhost`; the same command run as the system user `nobody` got
  "ERROR 1698 (28000): Access denied for user 'root'@'localhost'". No password of MariaDB's root exists, so none is
  stored, sent or logged.
- `--no-defaults` keeps every option file out, so nothing in `/etc/mysql` or a home folder changes what the client
  does; the socket is therefore written out. `--binary-mode` turns the client's own commands off; tried: a line `\!
  id` on standard input ended the run with "Unknown command '\!'" and ran nothing. Nothing is given with
  `--execute`, because arguments can be read by every user of the machine in `/proc`.
- The client stops at the first statement that fails and exits with 1 (tried: the statement before it had run, the
  one after it had not); exit 0 means every statement ran. When the server is not there it exits with 1 as well
  ("ERROR 2002").
- What a failed run gives back. Left to itself the client prints the whole failing statement before its error
  line, the hash in it. Tried: a second `CREATE USER` for one name, and an `ALTER USER` for a name that is not
  there, each printed the statement with its `USING '*36BB...'` between two lines of dashes and then "ERROR 1396";
  `--silent` changed nothing. With `--skip-print-query-on-error` the error line came alone (tried, also for the
  second of three statements). An error line can itself quote a piece of the statement (tried with a misspelt
  keyword: "ERROR 1064 ... near 'USINGX '*36BB...''"). So the function that runs the client keeps, of a run that
  failed, only the lines that begin with `ERROR `, and writes `*(hash)` wherever one of them holds `*` and 40 of
  0-9 and A-F. Nothing else of the client's output leaves package `mariadb`: not into `output`, and not into the
  error the root service writes to its log.
- A machine without MariaDB. "Not installed" means: nothing at `/usr/sbin/mariadbd` and nothing at
  `/var/lib/mariadb` (`Lstat`, both). That is a server on which this milestone's install step has not run yet
  (seen in a fresh `ubuntu:26.04`: neither is there, nor the client). The picture is then empty, and the client is
  not started. The data folder is part of the test because removing the packages, with `purge` too, leaves it
  with every database in it (tried), and a later install brings them back with their users and grants: on such a
  machine the picture cannot be read, and that is `unreachable`.
- The nine forms of statement that change something, whole. `D` is a database name, `P` is `D` with `\` written
  before each `_`, `U` is a user name, `H` is a hash:

```
CREATE DATABASE `D`;
CREATE USER 'U'@'localhost' IDENTIFIED VIA mysql_native_password USING 'H' WITH MAX_USER_CONNECTIONS 30;
GRANT ALL PRIVILEGES ON `P`.* TO 'U'@'localhost';
ALTER USER 'U'@'localhost' IDENTIFIED VIA mysql_native_password USING 'H';
ALTER USER 'U'@'localhost' ACCOUNT LOCK;
ALTER USER 'U'@'localhost' ACCOUNT UNLOCK;
KILL USER 'U'@'localhost';
DROP USER IF EXISTS 'U'@'localhost';
DROP DATABASE IF EXISTS `D`;
```

- What may stand in them: `D` and `U` only after the name rule, so they hold a-z, 0-9 and `_` and nothing that
  means anything between backticks or quotes; `H` only as the root service made it, so it holds `*`, 0-9 and A-F. A
  password is never part of a statement, of an argument or of the client's input: the root service takes the hash
  and sends that. In the code a statement is built from values of types that only the rule functions and the hash
  function can make, so a text that was not checked cannot be handed to it.
- The picture. Before any operation decides something it reads what MariaDB has, with three statements that have no
  variable part, and decides in Go:

```
SELECT 'database', HEX(SCHEMA_NAME) FROM information_schema.SCHEMATA;
SELECT 'user', HEX(User), HEX(Host) FROM mysql.global_priv;
SELECT 'grant', HEX(Db), HEX(User), HEX(Host) FROM mysql.db;
```

- Every name comes back as hexadecimal digits, so a name that somebody made by hand with a tab, a quote or a line
  break in it cannot bend the answer (tried with a database called `we ird<tab>tab` and a user `od'd"`). A line
  that is not one of the three words followed by fields of 0-9 and A-F fails the operation. A name read back is put
  into a statement only when it passes the name rule; otherwise the operation refuses and names it in Go's quoted
  form.
- The sizes are read with one more form, for names that passed the rule. Tried: a database without tables came back
  with 0 and 0, one that does not exist not at all:

```
SELECT 'version', VERSION();
SELECT 'size', HEX(s.SCHEMA_NAME), COUNT(t.TABLE_NAME), COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0)
  FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
  WHERE s.SCHEMA_NAME IN ('D', 'D', ...) GROUP BY s.SCHEMA_NAME;
```

- None of the forms holds a `\` inside quotes, and names stand between backticks, so they mean the same whatever
  `sql_mode` an admin sets on the server. Tried with `ANSI_QUOTES,NO_BACKSLASH_ESCAPES` set for the whole server:
  the statements ran, and the grant was kept as `efgh\_a\_b`.
- `IDENTIFIED VIA mysql_native_password USING` takes the hash as it is. Tried: a hash worked out by hand with
  `sha1sum` equalled what MariaDB's own `PASSWORD()` gives for the same bytes (a password holding `"`, `\` and
  `;`), and a user made from it signed in with that password and not with another, from the client and from PHP.
- Why this way of signing in and no stronger one: MariaDB 11.8 as installed has three (`mysql_native_password`,
  `mysql_old_password`, `unix_socket`), and PHP 8.5's own client (`mysqlnd`) lists `mysql_native_password`,
  `mysql_clear_password`, `caching_sha2_password` and `sha256_password`. The one both have is the first. Its hash
  has no salt and is fast to try; that is a known limit below.

### How accounts are kept apart

- The grant names the database with every `_` escaped. In a grant on a database `_` stands for any one character.
  Tried: a user granted `` `abcd_x_y`.* `` as it stands listed and read the tables of `abcd1x_y`, which by its name
  is a database of the account `abcd1x`; a user granted `` `abcd\_x\_y`.* `` saw its own database and
  `information_schema` alone and got "SELECT command denied" for the neighbour's table.
- `ALL PRIVILEGES` on one database (Claude's choice, and what DirectAdmin gives) holds no right to pass rights on
  and none that reaches beyond the database. Tried as such a user, each refused: a grant to another user, `CREATE
  USER`, creating a database of another name, reading `mysql.user`, `SELECT ... INTO OUTFILE`, `SET GLOBAL`, a
  procedure with `root` as its definer; `LOAD_FILE('/etc/passwd')` gave NULL; `SHOW DATABASES` and `SHOW
  PROCESSLIST` showed its own alone.
- No table is put outside MariaDB's data folder. As installed any database user can do that: tried, `CREATE TABLE
  ... DATA DIRECTORY='/tmp/mm'` made the table's file in that folder for MyISAM, Aria and InnoDB, without any right
  beyond its own database (a folder inside the data folder was refused). A table file in a folder that an account's
  own programs can write too is where the known link attacks on database servers begin. The install step writes
  `symbolic-links = 0`; tried with it: `have_symlink` reads `DISABLED`; the same statements answer "DATA DIRECTORY
  option ignored" for MyISAM and InnoDB, for partitions and for `ALTER TABLE`, also with the session's `sql_mode`
  emptied; Aria says nothing; and for none of them a file appeared outside the data folder.
- A dropped database leaves its grants behind. Tried: after `DROP DATABASE` the rows of `mysql.db` were still
  there, and a database made again under that name could be read by the old user at once. So a database is never
  dropped without the users that hold a grant on it (see `remove_database`), no database is created while a grant
  on its name exists, and a username is not given back to the system while MariaDB holds anything under its prefix
  (see `delete_user`).
- The names of all databases cannot be listed from a site. As installed `/var/lib/mariadb` has mode 0755, and any
  system user lists it (tried as `nobody`; the folders in it are 0700). The install step sets 0750. Tried: the mode
  stayed over a restart, PHP as another user still signed in through the socket, and the package's own install
  script changes owners there and no modes (read in the package).
- A database user that is locked, has another password or is removed loses its open connections too: `KILL USER`
  follows in the same run. Tried: a connection that was open when its user was locked went on working until `KILL
  USER` ended it; `KILL USER` for a user without connections, and for one that does not exist, is no error.
- One database user holds at most 30 connections (the cap above), so one site gone wild cannot take all 151 the
  server has as installed. Tried with 3: the fourth got "ERROR 1226 ... has exceeded the 'max_user_connections'
  resource". A pool of milestone 3 has 5 workers.
- MariaDB listens on 127.0.0.1 only, as Ubuntu's `50-server.cnf` sets it, and the panel changes nothing there. An
  application that names `127.0.0.1` instead of `localhost` signs in as well: tried, the server took that
  connection for `localhost`.

### Databases

- A database belongs to one account of any role and has its name and a "not finished" mark. Its users are rows of
  their own.
- Create (108) is refused when: either name breaks the rule; the password breaks its rule; the account has a
  database of that name, or a user of that user name in any of its databases; the account has as many databases as
  its MySQL databases limit, or its reseller as many as the reseller's own (see Limits); the account has reached
  the cap.
- What Create does: the database row and the user row are written, both marked "not finished"; the one step "Create
  database <database> with user <user>" (`create_database`); then the marks are cleared and the browser goes to
  109.
  - The root service answers that nothing was changed (a code other than `failed`, see The root service): the rows
    are removed and the form is shown again with the sentence for the code; for `exists`, "The database server
    already has a database or a user of that name."
  - The root service answers `failed` or does not answer: the job sends `remove_database` for that database and
    user as the step "Remove database <database>". When that works the rows are removed and the page says the
    database could not be created. When it does not, the rows stay "Not finished".
- A database that is "Not finished" is listed with that label, counts against the limit, and the one thing its
  owner can do with it is delete it. Nothing clears it by itself.
- The list (107) shows the account's rows with the number of user rows, and the sizes from `read_databases`. A
  database the server does not have shows "Missing": its own user holds the right to drop it (dropping a table and
  dropping the database are one right in MariaDB) and may create it again under the same name. Deleting it in the
  panel clears the row and its users.
- Sizes are asked for sparingly. A read is always for all finished rows of the account, so 107 and 109 share it.
  `databases` keeps the last answer per account for 30 seconds and lets one `read_databases` per account be on its
  way at a time: a view that finds an answer younger than that uses it, one that finds a read on its way waits for
  that same read, and none starts a second. A view waits its 5 seconds and no longer; the read goes on (milestone
  3's 90 seconds) and its answer is kept for the next view. A job of this milestone that worked drops what was
  kept for its account, and the answer of a read that was on its way at that moment is not kept. The reason: the
  root service runs one operation at a time and does not notice a caller that has given up (`operateOneAtATime`
  in `internal/rootservice/server.go`), so every reload of 107 behind a long operation would otherwise leave one
  more read in its queue, ahead of other accounts' work. This way an account has one read there at most, whatever
  it reloads.
- Deleting (107) asks for the typed confirmation, then per ticked database: `remove_database` with the users of its
  rows, then the rows go. A database that is "Not finished" or "Missing" is deleted the same way. The step can be
  repeated, so a delete that failed is asked again from the list.
- One database (109) shows the card and the users of the rows.
- Everything here and under Database users runs as a job under milestone 3's one lock, with its 10-second wait and
  503, and is written to Activity with steps as milestone 3 writes them: "Create database <database>", "Delete
  database <database>" (one entry per ticked database, as for accounts), "Create database user <user>", "Change
  password of database user <user>", "Delete database users of <database>". The names in them passed the rule.
  "Stop" works between steps.
- A job that has got the lock looks the session's account up again and does nothing when the account is kept out by
  then (403). So no database user is made unlocked for an account whose suspension ran while the request waited.

### Database users

- A user belongs to one database of the account and has its name and a "not finished" mark. In MariaDB it has the
  password's hash, the connection cap and the one grant on its database.
- Create (110) is refused when: the name or the password breaks its rule; the account has a user of that name in
  any of its databases; the database is "Not finished"; the database has reached the cap of users.
- What Create does: the row is written "not finished"; the step "Create database user <user>"
  (`create_database_user`); the mark is cleared. An answer that nothing was changed removes the row and shows the
  form again. `failed` or no answer: the job sends `remove_database_users` for that one name; when that works the
  row is removed and the page says the user could not be created, otherwise the row stays "Not finished" and can
  only be deleted.
- Change password: the one field, by the password rule; the step `set_database_password`. No row changes. When the
  root service answers `missing` the page says "The database server has no such user. Delete it and create it
  again."
- "Delete selected" (109): `remove_database_users` for the ticked rows, then the rows go. A database may be left
  without users. A step that failed leaves the rows and can be repeated.
- The panel never shows or keeps a password. Whoever lost one sets a new one.

### Limits

- An account's databases, unfinished ones included, count against its MySQL databases limit. For a user created by
  a reseller they also count against the reseller's limit, together with the reseller's own databases and those of
  its other users (milestone 3's way of counting domains). An empty limit is unlimited; an admin has none. A limit
  below what exists removes nothing and refuses the next one; the refusal reads "This account has as many databases
  as its package allows."
- Database users count against no package limit, as in DirectAdmin; the cap per database is all.
- The home shows "Databases 2 of 5" (or "2" without a limit); 082 shows the account's count and the limit.

### Suspended and deleted accounts

- An account that is kept out (milestone 1's rule) has its database users locked: `lock_database_users` locks every
  user under the account's prefix and ends their connections. A locked user is refused at sign-in ("ERROR 4151 ...
  this account is locked", tried). Databases, tables, passwords and grants stay as they are. Unsuspending unlocks
  them.
- It is one more step of the suspend entry, "Lock database users of <username>", for the account and for each user
  kept out with it, and "Unlock database users of <username>" the other way. `cmd`'s one function for a change of
  suspension (milestone 5) calls `sites`, then `ftp`, then `databases`. The step needs no place before the ending
  of the account's processes: it ends the connections itself, and a process of another account that holds the
  password is refused from the lock on.
- Suspending a domain does nothing to databases: they belong to the account.
- Deleting an account: after the steps of milestones 3 to 5 and directly before `delete_user`, one step "Delete
  database <database>" (`remove_database`) per database row of the account, unfinished ones included; then the rows
  go. Deleting a reseller does this for each of its users first, as before. `delete_user` then looks for itself
  (see The root service) and refuses while MariaDB holds anything under the prefix, so a new account of the same
  username can never come into an old database, user or grant.
- The panel drops only what it has a row for. A database or user that somebody made by hand under an account's
  prefix is not listed, is never dropped, and stops that account's delete with a message that names it, until the
  server's owner removes or renames it.
- When `panel-web` starts, after the runs of milestones 3 to 5, it sends `lock_database_users` with `locked` true
  for every account that is kept out and has a database row, as the entry "Bring the database server in step"
  started by "Panel". It sends nothing for any other account and never unlocks, so a database user the server's
  owner locked by hand stays locked over a restart of the panel (unsuspending an account still unlocks all of its
  users). A failure is logged and the panel serves all the same. An unsuspend whose unlock step failed is not put
  right at a start: Activity shows the failed step, and suspending and unsuspending the account again repeats it.
  Passwords cannot be sent again, since the panel has none.

### The root service

Its request form, its checks of "a panel account", its one operation at a time and its way of running programs are
milestone 3's. Every field is checked again with the functions of package `dbrules`, before anything is touched. No
operation of this milestone works in a home folder, writes a file or starts a program other than the client above.

How it grows:

- An answer that is not ok carries one code of a fixed list in `error`: `invalid` (a field broke a rule; the reason
  is in `output`), `exists`, `missing`, `too_many`, `not_panel_made`, `unreachable` (the picture could not be read)
  and `failed` (a statement was sent and the client did not exit with 0; its error lines, cut down as said under
  How the root service talks to MariaDB, are in `output`). Every code but `failed` means that nothing was changed.
  `panel-web` has a sentence for each and shows `output` in Activity and the server's log only.
- On a machine where MariaDB is not installed (the same part says what that means) the operations that only take
  away or lock start nothing and answer ok: `remove_database`, `remove_database_users` and `lock_database_users`;
  `delete_user`'s check passes. The other four answer `unreachable`. So an account is created, suspended and
  deleted there as before this milestone, and a database is not created.
- "Under the prefix" means: the name begins with the username and `_`. "The account's name" means: it passes the
  name rule with that username.
- The log line of an operation names the operation, the account, the database, the users and the outcome, and never
  the field `password` nor a hash. The error it ends with after a failed run is made of the kept error lines and
  nothing else of the client's output.

The operations it adds, each with its fields:

- `create_database` (`username`, `database`, `user`, `password`). Checks: a panel account; both names are the
  account's; the password rule. Reads the picture and answers `exists` when it holds that database, a user of that
  name at any host, or a grant row whose `Db` is `D` or `P`; `too_many` when it holds the cap of databases under
  the prefix. Then one run: `CREATE DATABASE`, `CREATE USER`, `GRANT`.
- `create_database_user` (`username`, `database`, `user`, `password`). The same checks. From the picture: `missing`
  when the database is not there; `exists` when a user of that name is, at any host; `too_many` when the cap of
  grant rows on `P` is reached. Then one run: `CREATE USER`, `GRANT`.
- `set_database_password` (`username`, `user`, `password`). Checks: a panel account; the name is the account's; the
  password rule. From the picture: `missing` unless the user is there at `localhost`. Then one run: `ALTER USER ...
  IDENTIFIED`, `KILL USER`. A lock on the user stays (tried, as does the connection cap).
- `remove_database_users` (`username`, `users`, 1 to the cap, none twice). Checks: the username rule, since the
  account may be half deleted; every name is the account's. One run: `DROP USER IF EXISTS` and `KILL USER` for
  each. A user that is not there is fine.
- `remove_database` (`username`, `database`, `users`, 0 to the cap, none twice). Checks: the username rule; every
  name is the account's. From the picture: the users that hold a grant row on `P` or `D`; when one of them is not
  the account's name at `localhost`, `not_panel_made`, with the name in `output`. One run: `DROP USER IF EXISTS`
  and `KILL USER` for each user of the request and each one found, then `DROP DATABASE IF EXISTS`. Fine when
  nothing is there. A client that is killed at its 60 seconds does not stop the server's drop. Tried with a
  database of 4000 tables and the client killed at once: the server went on dropping, a second `DROP DATABASE IF
  EXISTS` waited behind it and exited 0, and nothing was left. So the answer is `failed`, and the repeat finds the
  rest gone or waits for it.
- `lock_database_users` (`username`, `locked`). Checks: the username rule. From the picture: the users at
  `localhost` that are the account's name. One run: `ALTER USER ... ACCOUNT LOCK` and `KILL USER` for each, or
  `ALTER USER ... ACCOUNT UNLOCK`. No such user: nothing is run and the answer is ok. A user under the prefix that
  is not the account's name or stands at another host is left alone and named in `output`.
- `read_databases` (`username`, `databases`, 0 to the cap of databases, none twice). Checks: a panel account; every
  name is the account's. One run of the sizes form. Answers in `result` the version as its leading digits and dots
  (`11.8.6`; empty when the text does not begin so) and, for each database found, its name, its number of tables
  and its bytes. Each line must be the word, a name of the request in hexadecimal and two numbers of digits, or the
  operation fails.
- `delete_user` checks one thing more, before it touches the system and also for a name the system no longer has:
  the picture holds no database under the prefix, no user under the prefix at any host, and no grant row whose
  `Db`, with every `\` taken out, lies under the prefix. Otherwise it answers `exists` and names what it found.
  When the picture cannot be read it answers `unreachable`: it removes a system user only after it has seen that
  MariaDB holds nothing of that name, or that MariaDB is not installed.

The units:

- `panel-root.service` needs no new line. Tried in a throw-away container running systemd, from a unit with the
  sandbox lines of today's file plus milestone 3's four changes, and again with `RestrictAddressFamilies=AF_UNIX`
  alone as the file is today: the client, started with the root service's environment, came in as `root@localhost`
  and ran a create, a grant, a `KILL USER` and both drops, exit 0. `PrivateNetwork=yes` and `ProtectSystem=strict`
  do not stand in the way of a socket in `/run`.
- `panel-web.service` does not change, runs no program and has no way into MariaDB: it is no MariaDB user.
- Ubuntu's `mariadb.service` is used as installed.

### The install step

`deploy/install-database-server.sh`, run once as root after the FTP server's script, with a step in the README; the
try-out image runs it too. The README says what holds until it has run: the database pages list nothing and refuse
a create, and accounts are created, suspended and deleted as before. It does exactly this:

- `apt-get install --yes mariadb-server php8.5-mysql` (in 26.04's archive: 1:11.8.6-5ubuntu0.1 and
  8.5.4-0ubuntu1.8). The second brings `mysqli` and `pdo_mysql` to PHP-FPM (seen in `/etc/php/8.5/fpm/conf.d`),
  which milestone 3 left for this milestone.
- Writes `/etc/mysql/mariadb.conf.d/90-server-panel.cnf` (root, 0644) with the two lines `[mariadbd]` and
  `symbolic-links = 0`.
- `chmod 0750 /var/lib/mariadb`; the script stops when that folder is not there (a machine that keeps its data in
  `/var/lib/mysql` came from an older release).
- `systemctl enable mariadb.service`, `systemctl restart mariadb.service`, `systemctl restart php8.5-fpm.service`.
- Asks the server, as the root service would, for `@@have_symlink` and stops with a message unless the answer is
  `DISABLED`.

What Ubuntu's install leaves, seen in the container and relied on: the users `root@localhost` and `mysql@localhost`
(both without a usable password, both through the socket) and the locked `mariadb.sys@localhost`, and no other; the
databases `information_schema`, `mysql`, `performance_schema` and `sys`, and no test database. None of these names
lies under any account's prefix, since none has 4 to 8 letters and digits before a `_`.

### Code

- New packages: `internal/dbrules` (the rules of this plan that the root service checks again, as pure functions:
  the prefix, the name rule with its two types `DatabaseName` and `UserName`, whose values only these functions
  make; the password rule, which is milestone 5's function in `filerules`); `internal/mariadb` (what is said to
  MariaDB, as pure functions: each statement form from values of the two types, the escaped form `P`, the hash, the
  three picture statements and the reading of their answer and of the sizes; and the one function that runs the
  client through the runner it is given and cuts a failed run's output down to its error lines);
  `internal/databases` (databases and users in SQLite, the counting against limits, the jobs, the sentence for
  each code, the kept sizes with the one read per account, the start-up run).
- Grown: `internal/rootapi` (the seven operations, their fields, a client method each, the codes);
  `internal/rootservice` (the operations and `delete_user`'s check); `internal/sites` (its lock offered to
  `databases`, as to `ftp`); `internal/accounts` (nothing but what `cmd` hands it: the steps before a delete and
  after a change of suspension); `internal/web` (the five pages, the typed confirmation on 107, the home's link and
  figure, 082's row, the sentence of 148 on the account lists, the notices); `cmd/panel-web` (wiring, the start-up
  run); `deploy/` (the script, the README, the try-out image).
- Dependencies point one way: `web` uses `databases`, `accounts` and `activity`; `databases` reads `accounts` and
  uses `dbrules` and the lock of `sites`; `rootservice` uses `rootapi`, `dbrules` and `mariadb`; `mariadb` uses
  `dbrules`; `dbrules` uses `rootapi` for the username rule, which the prefix needs, and `filerules` for the one
  password function, and nothing else of the panel; `rootapi` uses neither. `databases` reaches the root service
  through an interface of its own, so its tests run against a stand-in. `mariadb` declares what it needs of the
  machine as an interface of its own with one method (run a program with an argument list and standard input, and
  give back its output and how it ended); the root service's `System` has that method, so `mariadb` imports
  nothing of `rootservice`, and the operations are tested against a stand-in that plays MariaDB's answers. The
  clock comes in from `cmd`.
- Database, schema number 6, one transaction from 5. Tables: `databases` (name as primary key, username, not
  finished), referring to `accounts (username)` without ON DELETE CASCADE, since an account's databases go through
  the delete steps first; `database_users` (name as primary key, database, not finished), referring to `databases
  (name)` with ON DELETE CASCADE.
- Build order, each stage ending with `tools/go vet ./...` and `tools/go test -race ./...` passing: (1) the script
  and the try-out image, and by hand with the real `panel-root` from its real unit: the client run with a create, a
  lock and a drop; and on a real Ubuntu 26.04 machine or virtual machine: that the package starts the server at its
  install, that the server starts with the panel's file under whatever confinement Ubuntu puts on it, and a PHP
  page of a site signing in from its pool; (2) `dbrules` and `mariadb`, with the statement forms as golden text;
  (3) the root operations against the stand-in; (4) `databases` with 107, 108, deleting and the typed confirmation;
  (5) 109, 110, the password page and deleting users; (6) the limits, the home and 082; (7) suspension, deleting an
  account, the start-up run; (8) the run in the container.

### Tests

- Table tests for the rules in `dbrules`: a name without the prefix, with another account's prefix, with the prefix
  alone, with 33 characters after it, with an upper-case letter, `-`, `.`, a space, a backtick, a quote, `\`, `%`,
  a line feed, a zero byte, a letter outside ASCII; the username `abcd` against the name `abcd1x_y`; a password of
  11 and of 129 bytes, with a space, a line feed, a letter outside ASCII.
- `mariadb`: every statement form against golden text; `P` for names with one, two and neighbouring `_`; and for
  any names the rule accepts, built from a table of the nastiest it accepts, each statement matches one fixed
  pattern for its form. The hash of the bytes `Corr3ct-horse"battery\staple;x` is
  `*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6`, which is what MariaDB 11.8 answered for them. The picture read from
  answers with a name in hexadecimal that decodes to a tab, a quote and a line feed; with a line of a fourth word,
  a field that is not hexadecimal, too few fields; an empty answer. The sizes with a database of no tables, a
  database that is missing, a name that was not asked for, a number that is not digits, a version text that begins
  with a letter. A failed run's output as MariaDB 11.8 printed it, with the statement between its dashes and
  without, and with an "ERROR 1064" line that quotes the hash: what is kept is the `ERROR ` lines, and it holds no
  `*` followed by 40 of 0-9 and A-F.
- The root service against a stand-in that plays MariaDB: every operation with each check failing and each code;
  `create_database` when the picture holds the database, the user at `localhost`, the user at `%`, a grant row on
  `D` and on `P` alone, and 1000 databases under the prefix; `create_database_user` for a database that is missing
  and at the cap; `remove_database` with a grant held by a user of another account and by a user at another host
  (`not_panel_made`, nothing run), with a user the request does not name (dropped), and with nothing there (ok);
  `lock_database_users` both ways, with no user, with a user under the prefix whose name breaks the rule (left
  alone, named); `delete_user` with a database, a user at another host, a grant row with and without `\` under the
  prefix, and with the picture unreadable, each refused before `userdel`; the client exiting with 1 at the first,
  second and third statement (`failed`); the client hanging; the log line and the client's input without the
  password, and the log line without the hash; a `create_database`, a `create_database_user` and a
  `set_database_password` whose client fails and prints its statement: no `*` followed by 40 of 0-9 and A-F in
  `output` nor in the log; with neither `/usr/sbin/mariadbd` nor `/var/lib/mariadb` there, `delete_user` goes on
  to `userdel`, the three operations that take away or lock answer ok and the other four `unreachable`, and the
  client is never started; with the data folder there and the program not, `delete_user` answers `unreachable`;
  fields of another operation; a name twice in a list.
- `databases` against a stand-in root service that refuses, fails or gives no answer at each step: the rows and
  marks after each; the undo step and what stays "Not finished" when it fails too; the counting for an account and
  for its reseller, unfinished rows included, a limit of 0, an empty limit, a limit lowered below what exists; a
  user name already used in another database of the account; a user for a database that is "Not finished"; the
  steps of suspend and unsuspend for an account and the users kept out with it; the steps of an account's delete
  and their place before `delete_user`; a job whose account is kept out by the time it has the lock; the start-up
  run, which sends the lock for a kept-out account with a row and nothing for any other account; busy after the
  wait for the lock; no sizes within the wait (a value the test sets short) shows the rows and the line. Fifty
  views of one account while the stand-in holds the read: one request reached it, and every view came back within
  the wait with its rows and the line; after the answer a view within 30 seconds asks nothing and one after them
  (the clock is the test's) asks once; a create drops what was kept, also when a read was on its way. A step that
  failed with a hash in the client's output leaves none in Activity.
- Pages by milestone 1's table of role, route and target: every route of this milestone without a session, at the
  wrong level, and for another account's database or user (403, nothing changed, nothing asked of the root
  service); the prefix always the session's, whatever the form holds, a `name` that carries another account's
  prefix included (it becomes part of the name after the session's prefix or breaks the rule); a ticked row of
  another account and a ticked user of another database refuse the request; the typed confirmation with the wrong
  word, for one database and for several; 101 ticked rows; a field given twice; no password in any answer, in a
  form shown again, in Activity or in the log; an acting session leaves its Activity entry; the sentence for a code
  the stand-in invents is the one for `failed`.
- In the container, with real MariaDB, Apache and PHP-FPM: a user creates a database with its first user; a PHP
  page of its site signs in with `mysqli` on `localhost` and with PDO, makes a table and reads it back; 109 shows
  the size and the table; a second user is added and signs in; a changed password works, the old one does not, and
  a connection that was open is gone. An account `abcd` with the database `abcd_x_y` and an account `abcd1x` with
  `abcd1x_y`: the user of the first cannot read, list or see the second. That user is also refused a grant, `CREATE
  USER`, `INTO OUTFILE` and a table with `DATA DIRECTORY`, and `scandir('/var/lib/mariadb')` from the site's PHP
  fails. The thirty-first connection of one user is refused. With a limit of 1 the second database is refused, and
  the reseller's limit refuses its user's. Suspending the user refuses the next sign-in and ends an open
  connection; unsuspending brings it back with the same password. A database its own user dropped shows "Missing"
  and is deleted from 107. Deleting a database with two users leaves no database, no user and no row in `mysql.db`;
  a database then created under the same name by a new user cannot be reached with the old user's password.
  Deleting the reseller leaves nothing under either prefix in MariaDB, and a new account of the same username
  starts with an empty list and cannot be reached with an old password. A database made by hand under the user's
  prefix stops that account's delete with its name in the message. A `create_database` with a password of 11 bytes,
  one for another account's prefix, and a `remove_database` for another account's database, each put on the socket
  by hand as `panel`, are refused by the root service. With MariaDB stopped, 107 lists its rows with the line,
  Create answers 500 and stores nothing, and deleting an account is refused. A database user locked by hand
  (`ALTER USER ... ACCOUNT LOCK` as root) is still locked after `panel-web` is started again. A database of some
  thousand tables whose `remove_database` is cut short (the client killed by hand while it waits): the delete
  shows as failed, the server finishes the drop, and deleting it again from 107 leaves no database, no user and
  no row. In a container without this milestone's install step: an account is created, suspended, unsuspended
  and deleted with every step done, and Create on 108 stores nothing.

### Rules of earlier milestones that change

- Milestone 1's rule 1: the list of operations. Rule 3: `delete_user` also refuses while MariaDB holds a database,
  a user or a grant under the prefix, or cannot be asked although it is installed. Rule 8: the routes a user
  reaches. Rule 10: deleting an account deletes its databases first. Rule 14 gains another twin: after any
  requests, the finished database rows of an account match the databases under its prefix one for one, apart from
  a database its own user dropped, and the finished user rows match the users under its prefix at `localhost` one
  for one.
- Milestone 1's clearing of "not finished" accounts when the panel starts reads a refusal of `delete_user` as "not
  the panel's user" and drops the row. A refusal with the code `exists` or `unreachable` is not that: the row stays
  "not finished" for the next start.
- Milestone 2: the table of phrases for acting sessions gains this milestone's routes.
- Milestone 3: 082's row and the home's figure and link are there; the typed confirmation's sentence on the account
  lists; PHP has its MariaDB extension, which "Left out" promised for 6.
- Milestone 5: suspending and unsuspending an account get the step for database users; `cmd`'s function calls
  `databases` after `ftp`.
- The rule-writer gets this list with the plan.

### What later milestones hook into

- Backups (9): "Export", "Import" and "Last backup" on 107 and 109, and "All user databases" of the site backups,
  which are the rows of `databases`. `/usr/bin/mariadb-dump` comes with `mariadb-server` (seen). Two things are
  milestone 9's to settle and are named here because they are easy to get wrong: an import is SQL the account
  wrote, so it must never be run as MariaDB's `root` (a dump can name another database, a grant, a definer), only
  with rights on the one database; and a backup that is to bring the users back needs their hashes, which only
  MariaDB has.
- Usage (10): `read_databases` gives the bytes per database, for "Usage by account" and for the disk limit; until
  then database data counts against no limit. The firewall has nothing to open: MariaDB listens on 127.0.0.1.
- Monitoring (11): Database server status reads connections, slow and running queries through the same client run
  with fixed statements of its own; the owner of a database in "Largest databases" is the part of its name before
  the first `_`; `mariadb` among the services.

### Left out

- phpMyAdmin and its link on 107. It is in Ubuntu's archive (universe, 5.2.3) but not in the stack Chris chose, and
  it would be a PHP application of the server's own that takes passwords next to the panel.
- Access from other machines (DirectAdmin's "Access hosts"; not drawn), a choice of rights per user, one user on
  several databases, renaming, a choice of character set, upper-case letters in names, DirectAdmin's repair, check
  and optimize.
- The API of milestone 2 does not get databases.
- Everything the Pages part names as left out, with its milestone there.
- Known limits:
  - Until milestone 9 brings "Import", an account fills a database through its own site's code or a tool it uploads
    itself; the panel offers no way to run SQL.
  - The hash is SHA-1 twice without a salt, the only form both MariaDB as installed and PHP's client speak. Whoever
    reads `mysql.global_priv`, which is root and MariaDB itself, can try passwords against it fast; the 12
    characters of the rule are what stands against that.
  - A database user may drop its own database and create it again; the panel then shows "Missing" or the new one.
    It may also create events, which do nothing while the server's event scheduler is off, as installed.
  - No disk limit yet: a database grows until the disk is full, and with it every site's (10).
  - One account's heavy queries slow every other account's; nothing in this plan holds a query back. The connection
    cap is per database user, so an account with six users can still hold all 151 connections.
  - Sizes are MariaDB's own figures; for a database of eight small tables they were under a third of what its
    folder took on the disk.
  - While MariaDB is down: the lists show without sizes; no database or user can be created or deleted; no account
    can be deleted, and the undo of an account's create that failed waits too, since `delete_user` refuses while it
    cannot ask; a suspension leaves the database users unlocked until the next start or the next change of that
    account's suspension, an unsuspend leaves them locked until the account is suspended and unsuspended again,
    and Activity shows the failed step.
  - A password is in `panel-web`'s memory and on the root service's socket for the length of one request, as an FTP
    password is.
  - Grants that the server's owner makes by hand with `%` in a database name, or on single tables, are not looked
    at by any check here.
  - A create whose answer is lost is undone by name. Had the server's owner made a database of that very name by
    hand, the undo would drop it.
  - The start-up run starts the client twice per account that is kept out and has a database.
  - Sizes on 107 and 109 can be 30 seconds old, "Missing" with them. A view that has to ask waits its turn behind
    a running root operation, 5 seconds at most, and then shows no sizes. One read per account can still wait in
    the root service's queue, so many accounts looking at once are as many runs of the client.

Needs Chris: nothing. `mariadb-server` and `php8.5-mysql` are in Ubuntu 26.04's archive, the client program comes
with the first, and no Go dependency is added. Worth Chris's eye, because each is a choice he may want otherwise:

- No phpMyAdmin, and so no way to load a dump from the panel until milestone 9.
- Every database user gets all rights on its one database and signs in from the server only.
- A user belongs to one database; names are lower-case, with at most 32 characters after the prefix.
- Anything in MariaDB named with an account's prefix counts as that account's: the panel never drops what it has no
  row for, and such a thing stops the account's delete until it is removed by hand.
- Suspending locks the database users and ends their connections.
- The install step turns off `DATA DIRECTORY` for the whole server and closes the data folder's listing.
- 30 connections per database user.
- The Size column is built now, by a read through the root service, although usage accounting is milestone 10.
- Passwords follow the FTP rule: ASCII without spaces, 12 at least.

Checked for this plan, 2026-12-10, in one throw-away container started from the try-out image (Ubuntu 26.04.1
running systemd; removed afterwards, nothing was installed on this machine), with `mariadb-server`, `php8.5-cli`,
`php8.5-fpm`, `php8.5-mysql` and `xxd` from the archive. What was tried stands where the plan uses it. MariaDB's
documentation on the web was not used: everything this plan leans on was run against the server itself or read from
the programs' own help. Beyond that:

- The package versions above and `mariadb --version` (11.8.6, "client 15.2"); `mariadb --help` for `--no-defaults`
  ("may be given as the first argument"), `--batch`, `--skip-column-names`, `--binary-mode` ("turns off parsing of
  all client commands except \C and DELIMITER in non-interactive mode"), `--connect-timeout`, `--protocol`,
  `--socket`, `--user`, and `--execute`; `mariadbd --verbose --help` for `--symbolic-links` ("Enable symbolic link
  support (Defaults to on; use --skip-symbolic-links to disable.)") and the values in effect (`bind-address
  127.0.0.1`, `max-user-connections 0`, `skip-name-resolve FALSE`, `event-scheduler OFF`).
- As installed: the three users with their entries in `mysql.global_priv`, the four databases, `@@datadir`
  `/var/lib/mariadb/`, `@@socket`, `@@max_connections` 151, `@@sql_mode`, the socket's mode (0777 in a folder of
  0755), the option files under `/etc/mysql`, the unit (`User=mysql`, `ProtectSystem=full`, `ProtectHome=true`,
  `PrivateTmp=false`), the plugins for signing in.
- The statement forms of this plan, each run; `SHOW GRANTS` for the users they make (the grant with `\_` in the
  database's name, and "GRANT USAGE ON *.* ... WITH MAX_USER_CONNECTIONS 3"); `CREATE USER` for a name that exists,
  `ALTER USER` and `DROP USER` without `IF EXISTS` for one that does not (each "ERROR 1396"); `DROP ... IF EXISTS`
  for what is not there (a note, exit 0); the order `WITH MAX_USER_CONNECTIONS ... ACCOUNT LOCK` in `CREATE USER`.
- PHP 8.5.4: `php --ri mysqlnd` for the ways of signing in it has; `mysqli` and PDO on `localhost` going through
  the socket (`mysqli.default_socket` is `/var/run/mysqld/mysqld.sock`), `mysqli` on `127.0.0.1` through TCP.
- Not checked, and so stage 1 of the build order: whether the package starts the server at its install on a real
  machine (the container image forbids starts with its `policy-rc.d`, so the server was started by hand there);
  MariaDB under whatever confinement a real Ubuntu puts on it; the real `panel-root` from its real unit; a pool of
  milestone 3 signing in (PHP was run from the command line as `nobody`); `DROP DATABASE` of a database large
  enough to take longer than the 60 seconds a program gets.

### Changed after the critic (2026-12-10)

One critic went over this plan. Each of its five findings, its list of drawn parts and its list of test gaps was
checked against the plan, the drawings' source (`generator/screens/databases.py`) and the code
(`internal/rootservice` and `internal/rootapi`, which have nothing of this milestone yet), and what it says about
MariaDB in a throw-away `ubuntu:26.04` container with `mariadb-server` 1:11.8.6-5ubuntu0.1, on 2026-12-11 (the
container is removed, nothing was installed on this machine). What was tried stands where the plan changed. Every
finding held; 1 and 3 were settled otherwise than the critic proposed.

Changed:

- 1, the hash in a failed run's output: confirmed for `CREATE USER` and `ALTER USER`. The client gets
  `--skip-print-query-on-error`, and of a failed run only the `ERROR ` lines are kept, with anything shaped like a
  hash written as `*(hash)`. The critic's fix, the `ERROR ` line alone, was not enough: a syntax error's line
  quotes the statement with the hash. Tests in `mariadb`, the root service and `databases` look for the hash's
  shape in `output`, the log and Activity.
- 2, reads that queue behind a long operation: confirmed from `server.go` (one lock, no look at whether the caller
  is still there). `databases` keeps an account's sizes for 30 seconds and has one read per account on its way at
  a time; views share it. The critic's other way, the root service skipping a caller that hung up, was not taken:
  views that still wait would queue all the same. Fifty views against a held stand-in are a test.
- 3, MariaDB needed for every account delete: confirmed from the text; the suspend step and a failed create's undo
  would have failed on such a machine as well. "Not installed" is now a state of its own, in which the operations
  that take away or lock answer ok and the others `unreachable`. It asks for the server program and the data
  folder both to be absent, not the program alone as the critic proposed: removing the packages leaves every
  database in `/var/lib/mariadb` (tried, `purge` too), and a username given out again meanwhile would meet them
  after a new install. The README says what holds before the script has run. Tests in the root service and in a
  container without the install step.
- 4, the start-up run: confirmed from the text. It sends the lock for kept-out accounts that have a database and
  nothing else, so it never unlocks. The run was kept, not dropped: it closes a suspension whose lock step failed,
  which is the side that matters. An unlock that failed waits for a new suspend and unsuspend; that is a known
  limit now. One run for all accounts was not taken: it would need another operation, and kept-out accounts are
  few.
- 5, the Code part: both confirmed. `mariadb` has its own one-method interface, which `System` fulfils; `dbrules`
  uses `rootapi` for the username rule, and `rootapi` uses neither.
- Drawn parts: 107's line about the prefix, the prefix as fixed text before the name fields and 108's two helper
  texts are named under Pages as kept.
- Tests: one or more for each of findings 1 to 4, named there and under Tests; and the killed client. That one
  was tried: the server went on with the drop after the client was killed, a second drop waited behind it and
  exited 0, and nothing was left. It is said under `remove_database` and is a case of the container run.

Not changed: what the plan lists as not checked stays stage 1 of the build order (the package starting the server
on a real machine, the real unit, a real pool signing in, a `DROP DATABASE` of more than 60 seconds on real data).
Nothing was turned down outright.

Needs Chris after this round: nothing. Two more choices he may want otherwise: sizes on 107 and 109 may be 30
seconds old; the panel's start never unlocks a database user, so one locked by hand stays locked until the account
is unsuspended.

### As built (2026-12-11, awaiting Chris's review)

Built by agents in eight stages. New packages: `dbrules`, `mariadb` and `databases`; the root service gained the
seven operations (`databases.go`, `databaseserver.go`) and `delete_user`'s look at MariaDB; `deploy/` gained
`install-database-server.sh`, which the try-out's `start.sh` runs after the FTP script and before
`check-install.sh`. Stage 1 ran the client by hand under a copy of the real `panel-root.service` (same sandbox,
oneshot drop-in), since `panel-root` had no MariaDB operation yet: create, lock and drop worked, a failed run
printed only its `ERROR 1396` line. Stage 8 rebuilt `server-panel-try` and walked the milestone over HTTPS as admin,
reseller and user against MariaDB 11.8.6; nothing it covered failed against the plan and no code changed in it.

Choices the agents made where the plan was silent:

- Install: the image installs `mariadb-server` and `php8.5-mysql` in a layer of its own before the programs are
  copied in; the script itself runs in the started container, because it restarts services and asks the server,
  which needs systemd. `check-install.sh` checks the unit running and enabled, the `.cnf` file's content, owner and
  mode, `/var/lib/mariadb` as mysql:mysql 750, `have_symlink` DISABLED, and `mysqli` and `pdo_mysql` in PHP-FPM.
- `dbrules`: `DatabaseName` and `UserName` are structs with an unexported field; the refusals read "The name does
  not begin with abcd_." and "Give 1 to 32 lower-case letters, digits and _.". `mariadb.Hash` is made only by
  `HashPassword`. A failed run comes back as `*mariadb.FailedRun` with its kept `ERROR ` lines; its `Error()` is one
  line, the runner's error and the lines joined by "; ".
- `ReadPicture` refuses an answer that lists no database (a real server always has `information_schema`), so an
  empty picture can never let `delete_user` through; it accepts MariaDB's anonymous user (empty name).
  `ReadSizes` refuses an answer without a version line, with two, and a database given twice. `SizesStatements`
  for no databases sends the version line alone, since `IN ()` is a syntax error.
- Root service: three new codes `invalid`, `not_panel_made` and `unreachable`; `exists`, `missing`, `too_many` and
  `failed` reuse milestone 5's constants. Any refusal without a code is answered as `invalid`. A coded refusal is
  `{"ok":false,"error":"<code>","output":[...,"<reason>"]}`. The log line also names ` database %q`, ` user %q` and
  ` users %q` where a request has them. The list caps are 50 for `users` and 1000 for `databases`; zero users is
  refused for `remove_database_users` and allowed for `remove_database`. `delete_user` looks at MariaDB after its
  FTP check and before `UserExists`, so it refuses also for a name the system no longer has. With only the data
  folder there it starts the client, which fails, and answers `unreachable`.
- `databases`: the kept sizes are tied to the exact list of finished names asked for, so a view that started before
  a create cannot keep an answer that lacks the new database and show "Missing" for 30 seconds. Every job drops the
  kept sizes when it ends, not only one that worked: one more read, never stale. A refusal that changed nothing
  (`exists`, `too_many`) shows above the form; the other codes give the code's sentence; a code the panel does not
  know gets the `failed` sentence. The caps read "This account has 1000 databases, the most the panel allows." and
  "This database has 50 users, the most the panel allows."; the reseller's limit "The reseller of this account has
  as many databases as its package allows.". The limits are read from the session's account, as `ftp` does, and
  not looked up again under the lock.
- 109 opens for a database that is not finished too: Size shows that label, and creating a user is refused with
  "This database is not finished, so it takes no users. Delete it and create it again.". The password routes
  answer 403 for a user that is not finished. When the server does not answer, the Size line itself says "The
  database server did not answer."; there is no separate line. Names are plain text, not monospace, as on 107
  (Cell has no monospace option). 109's "Delete selected" is a plain secondary button, as drawn. 108 and 110 show
  the prefix in monospace in front of each name box through a new `Field.Before`.
- Start-up clearing: `accounts.ClearNotFinished` leaves an account "not finished" when `delete_user` refuses it
  with `exists` or `unreachable`, goes on with the others and returns `accounts.ErrStaysNotFinished`, which `cmd`
  logs before serving. `accounts` tells the codes apart through a method `DatabaseServerMayHold()` on
  `rootapi.RefusedError`, without importing `rootapi`. `rootapi.Client.DeleteUser` puts the root service's output
  into the refusal's error, so the server's log names a database made by hand that stops a delete (seen: `exists:
  the database server still holds the database "abcd1x_handmade"`).

Deviations from the plan, each with its reason:

- `mariadb`'s runner is `Runner{ RunProgram(program, arguments, input) ([]byte, error) }`, and `System` gained
  `RunProgram` as a thin call to `Run`: `System.Run` takes `rootservice.Command`, which `mariadb` must not import.
- milestone 5's password sentence now reads "A password has 12 to 128 characters." (was "An FTP password ..."),
  since the database forms use the same function.
- `read_databases` and `remove_database_users` read no picture: each is one run and neither decides anything.
  `read_databases` answers `failed`, not `unreachable`, when the client fails or the sizes answer is unknown,
  because a statement was sent.
- The confirm dialog on 109 reads "Delete the ticked database users?" with the plan's second sentence: the count of
  ticked rows is known only in the browser, and the list's ordinary dialog has fixed text.
- The home shows "Databases 2" without a limit, as the plan says, while its other figures show "N of Unlimited";
  the home now mixes the two forms.
- Suspension: `FollowAccount` sends lock or unlock only for accounts with a database row (the start-up run's rule),
  so suspending an account without databases does not need MariaDB or fail when it is down. The hook also fires on
  a change of limits, so such a change on an account that is not kept out and has a row unlocks its database users,
  one locked by hand included; FTP behaves the same.
- The account-delete steps reuse 107's step, so they are called "Remove database D" where the plan says "Delete
  database D"; that job is unwatched, so the phrase shows only in the log.

Checked: the race test run passed at the end of every stage. Stage 3 broke six rules one at a time (the grant on
`D`, the `\` taken out for `delete_user`, the host check in lock, "not installed", `KILL USER` after a new
password, the database cap), stages 4 to 6 eight more, and the matching test failed each time. The stage 8 walk, as
reported (not repeated here): a site's PHP signed in from its pool with `mysqli` and PDO; isolation between
`abcd_x_y` and `abcd1x_y` held (1142, nothing in `SHOW DATABASES` or `information_schema`; GRANT, CREATE USER,
INTO OUTFILE, SET GLOBAL refused, `LOAD_FILE` NULL, DATA DIRECTORY ignored, the 31st connection ERROR 1226,
`scandir('/var/lib/mariadb')` false); suspension ended an open connection and gave ERROR 4151; the start-up run
locked a suspended account whose lock had failed and left a hand lock alone; a 4000-table delete whose client was
killed answered 500 and the repeat left nothing; with MariaDB stopped the pages showed rows without sizes, Create
answered 500 and an account delete was refused; with MariaDB purged and its data folder removed accounts were
created, suspended, unsuspended and deleted. The logs held no password and no hash. No report names a breaker rule
check or a fresh verifier for this milestone.

Known limits, not built:

- Open for Chris: on a real Ubuntu 26.04 machine, that the package starts the server at install (the container's
  `policy-rc.d` blocks that) and that MariaDB starts with `90-server-panel.cnf` under Ubuntu's own confinement (the
  host has no MariaDB AppArmor profile).
- A suspend whose lock step fails, and an account delete stopped by a database step or by `delete_user`, show in
  Activity only as the request ("Suspend or unsuspend users", "Delete users", Failed, "No output") with the
  generic 500 page; the failed step and the hand-made name are in the server's log only, although the plan says
  Activity shows the step. Accounts' hooks run unwatched jobs (milestone 5's design, followed by FTP too); even a
  successful suspend lists no steps. Fixing it changes earlier milestones' hook code.
- An account delete that fails at the database step has already removed the account's sites, zones and FTP
  accounts, because the plan puts the database step last; the account stays and can be deleted again.

Changed after the breakers (2026-12-12; 24 breaker runs on the 12 rules, two angles each, about 1,500 attempts;
results in the session). Four runs came back broken (m6r4-shape, m6r4-hostile, m6r11-state, m6r12-state), and
Claude judged them with the observations of the others. Each change below was first shown by a test that failed,
then made:

- m6r4-shape and m6r4-hostile: the root service acted on a database operation with a member missing or null.
  `remove_database` without `users` dropped the database, `lock_database_users` without `locked` or with `"locked":
  null` unlocked every user of the account, `read_databases` without `databases` ran the client. json/v2 keeps the
  zero value for both, and the zero value is a request of its own. `readFields` in `internal/rootservice`, which
  every operation's fields pass through, now refuses a member of the operation's fields struct that is missing or
  null, before anything runs; the database operations answer it `invalid` through `coded`. The members are those
  the struct marshals to, so the client, which marshals the same struct, always sends all of them; an empty list
  given as `[]` stays valid where the plan allows none (`TestDatabaseOperationsRefuseFieldsThatBreakARule`, nine
  new cases). The weakness was the same for the operations of earlier milestones (`write_site` without `suspended`
  wrote the site unsuspended, `set_ftp_account` without `locked` wrote the account unlocked, `lock_ftp` likewise),
  and since the fix is that one shared function they now refuse such a request too, with their usual "request is
  not valid" answer. Three older test cases sent null or nothing where they meant an empty value; they now send
  `[]` or expect that answer. The socket framing's answers for JSON it cannot read are milestone 1's and did not
  change.
- m6r12-state, with m6r10-hostile and m6r12-boundaries: an account delete that was going to fail at the database
  step was not refused up front. With MariaDB installed but stopped, deleting a user ran `remove_all_ftp`,
  `remove_site` and `remove_zones`, then `delete_user` answered `unreachable` and the account stayed half removed;
  with a database or grant made by hand under one user's prefix, deleting their reseller dropped that user's
  panel-made databases first and then stopped at `not_panel_made`. Now `accounts.Service.Delete`, after its own
  checks and before the first step of any account it removes (sessions, the "not finished" mark, FTP, sites,
  addresses, databases, `delete_user`), calls the function `cmd` hands it through `CallToCheckDelete` for every
  one of them, a reseller's users included; `cmd` hands it `databases.CheckRemovable`. That sends the new
  read-only root operation `check_database_leftovers` (`username`, `databases`, `users`: the account's database
  rows and their user rows, unfinished ones included). The root service reads the picture, takes away what the
  delete's `remove_database` steps would remove (the databases, at `localhost` the users of the rows and every
  user of the account's name that holds a grant on one of the databases, with their grants) and runs
  `delete_user`'s own look (`heldUnderPrefix`) on what is left: anything found answers `not_panel_made` naming it,
  a picture it cannot read `unreachable`, and a machine without MariaDB ok. The panel refuses the delete with
  nothing changed, in the list's message: "<username> cannot be deleted: the database server holds the database
  "abcd_hand", which the panel did not make. The server's owner has to remove or rename it first." or "<username>
  cannot be deleted while the database server cannot be reached." A grant held by another account's user on one
  of the databases is named by the grant's database, never by that user, since a reseller reads the message.
  `delete_user`'s own look stays the last guard. Tests: `TestCheckDatabaseLeftoversPassesWhatTheDeleteRemoves`,
  `TestCheckDatabaseLeftoversNamesWhatThePanelDidNotMake` and the unreachable and not-installed cases in
  `rootservice`, `TestCheckRemovable...` in `databases`, `TestDeleteChecksEveryAccountBeforeItsFirstStep` in
  `accounts`, `TestDeleteIsRefusedBeforeItsFirstStepWhileTheDatabaseServerCannotBeAsked` in `web`.
  Deviation from the plan's order, chosen as the smallest sound way: the plan puts the look at MariaDB in
  `delete_user` alone, at the end; it now runs before the first step as well, through an operation of its own
  rather than a dry run of `delete_user`, because before the steps the panel's own databases are still there and
  `delete_user`'s look would refuse every account that has one. Its costs and limits: one more client run per
  account a delete removes; MariaDB can stop, or something can be made under the prefix, between the look and the
  database step, and then the delete stops halfway as before (the known limit above now holds only for that race).
  The page asks its typed question before the look, so the refusal comes after the word is typed.
- m6r8-state, m6r8-boundaries and m6r11-state (observations): Modify answered 303 and the stored MySQL databases
  limit did not change. Judged not a fault, after reading milestone 1's plan ("Modify gives another package or
  sets the limits by hand"): the Modify page has two forms, Change package (the field `package`) and Manually
  change settings (the limit fields), and a POST that carries `package` is Change package, which copies the
  package's limits and so drops any limit field sent with it. The breakers posted both together (one report says
  so). The page's limits form posts no `package`, and a POST of it alone stored MySQL databases 5 and Domains 7 for
  a user and for a reseller (tried in a test, not kept). The value the form shows is the value stored.

Judged not to be faults (the reasons are those of the sheet's "What the rules mean"):

- The socket framing's answers for JSON it cannot read (a key given twice, two objects on a line, a BOM, an
  operation in other capitals): milestone 1's framing, which answers before any operation's codes apply.
- A "Not finished" row whose create reached MariaDB (m6r11-state: panel-web restarted while the root service was
  paused): the plan says nothing clears it by itself and the owner deletes it.
- A "Missing" row after a delete whose answer was lost: the plan's "Missing", deleted from 107.
- The prefix typed twice (`carol_hu` becomes `carol_carol_hu`): the plan puts the prefix in front of what is typed.
- A create made by hand on the socket writes no row: rows are written by `panel-web`, and the socket is root's
  and `panel`'s alone.

Open, for Chris's review, not fixed:

- `remove_database` drops any user named in its `users` list that passes the name rule, also one that holds its
  grant on another database of the same account: the root service does not check the list against the
  database's grants.
- `remove_database_users` answers ok for a user that does not exist, while `set_database_password` answers
  `missing`.
- Both the users route of 109 and the databases route remove duplicate ticked names before the cap of 100
  (`internal/databases/delete.go` and `deleteusers.go`), so both accept 101 ticks of one name.
- A suspend whose request raced a paused root service answered 500 although the suspension was applied.
- `remove_database` drops every user of the database in MariaDB, also one not in its `users` list (round 2,
  m6r4-shape); the panel always sends the full list, so the list is only a record.
- A database delete refused as `not_panel_made` (a grant held by another account's user) answers 500 "The server
  did not do this" without naming the object, while the account delete names it.
- The refusal text for a grant shows the escaped pattern with doubled backslashes ("a grant on abcd1x\\_y").
- An unknown member name in a socket request's fields is echoed in the answer and in panel-root's log; a caller
  that put a secret as a member name would have it logged. panel-web never sends one.
- A create or user job checks the account's limits as they were when the request came, so a limit lowered during
  the wait of up to 10 s for the lock can be passed once.
- A limits Modify or Change package unlocks database users the server's owner locked by hand, and with MariaDB
  stopped answers 500 "The change is stored, but the server does not follow it yet".
- cmd builds two `databases.Service` values, so their kept-sizes caches are separate (no wrong result found).
- Page details from the browser look: the typed-confirmation field on 148 shows a required asterisk the drawing
  does not have; 109 opened by address for a Not finished database still shows "Create new database user" and
  "Delete selected" (the create is refused after sending); at 400 px the "Not finished" label stretches across its
  cell.

Round 2 (re-runs of m6r4-shape, m6r12-state, m6r10-hostile and m6r8-state): m6r4-shape, m6r12-state and
m6r8-state held. m6r10-hostile reported that a grant made by hand on a database outside every prefix (`hand_db`)
to a panel-made user (`abcd1x_y`) disappears when the account or the database is deleted. Claude judged it not a
fault: the panel drops only the user it made, MariaDB removes a dropped user's privileges with it, the hand-made
database stays, and nothing under the prefix is left; a grant to a panel user is not a database or user made by
hand under the prefix, which is what stops a delete. m6r8-state saw Modify ignore `mysql_databases` again; a form
that carries `package` is Change package, which copies the package's limits, as recorded above.

## Milestone 7: e-mail (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: on a server set up with the install steps, Exim 4.99 takes and sends mail, Dovecot 2.4
serves it over IMAP and POP3 and SpamAssassin 4.0 marks spam, all from Ubuntu's archive. At User level an account
keeps, per domain, mail accounts with a password and a size, a catch-all, forwarders, autoresponders, vacation
messages and spam filters. A mailbox is no system user: it is a folder inside the owning account's home, written
and read as that account's uid, and its password is a hash in one file only the root service writes. The package
limits for e-mail accounts, forwarders and autoresponders hold for the account and for its reseller. A suspended
domain takes no mail and lets nobody sign in to its mailboxes; a deleted domain or account leaves nothing behind in
the mail servers. A signed-in mailbox sends only from the domains of its own account, and a site's script cannot
choose its envelope sender. The panel sends its own mail at last: the link behind "Forgot your password?", copies
of messages and tickets, the e-mail channel of the notifications and the welcome message of a new account. Until
milestone 8 brings certificates the mail servers use a certificate the panel signs itself: no password crosses the
network unencrypted, and no mail program can yet tell this server from one that pretends to be it.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- User level, for the chosen domain: E-mail accounts (113), Create mail account (114), the created page (115),
  Change a mail account (116), Catch-all e-mail (117), Forwarders (118), Create and Modify forwarder (119),
  Autoresponders (120), Create and Modify autoresponder (121), Vacation messages (122), Create and Modify vacation
  message (123), Spam filters (128).
- Not drawn, Claude's choice, in the frame of the sign-in page (001): "Forgot your password?" (one field
  "Username", the button "Send the link" and the link "Back to sign in"); its answer page, which always holds the
  one sentence given under The mail the panel sends; "Choose a new password" (the fields "New password" and
  "Repeat new password", the button "Save"); and the page "This link does not work any more." with a link to the
  sign-in page.
- Added to earlier pages: the link "Forgot your password?" on 001 while the setting allows it; on the user home
  (079) the links E-mail accounts, Catch-all e-mail, Forwarders, Autoresponders, Vacation messages and Spam filters
  and the real count in "E-mail accounts 3 of 25"; on 082 the rows "E-mail accounts", "E-mail forwarders" and
  "Autoresponders"; the typed confirmation (148) where mailboxes are deleted; 148's sentence on the account lists
  as drawn, "... and all their sites, mail and databases."; milestone 3's sentence for deleting a domain names its
  mail as well. On 037 the line "The server cannot send e-mail yet." goes, on the copy-address cards (025 and its
  counterparts) the help "Kept for later: the server cannot send e-mail yet." goes, and the tick "Send e-mail
  notification" of the create forms (008, 059 and Create admin) is shown and works.
- Left out of these pages:
  - 113 and 115: "Open webmail", for good unless Chris rules otherwise. Roundcube is not in the chosen stack and
    both pages are whole without the button (see Needs Chris).
  - 113: the column "Last sign-in" (11, which reads the mail servers' sign-in lines).
  - 082: the row "Mailing lists", and on the home the link of that name (Chris's decision; 124 to 127 are not
    built).
  - 114 and 119: the words "or mailing list" of the helper line.
  - 119: the last part of the destination's helper, `and "|/path/to/script" hands it to a script`. A forwarder
    never starts a program (see Forwarders).
  - 008, 059: "Customize" beside the notification tick stays left out; it is not mail.
- Kept as drawn: every title, label, helper and button not named here; `@example.com` as fixed text behind a name
  field, with the chosen domain; 115's card "Settings for the mail program" with "Password: The one just entered";
  113's note, with the account's own address, "example@example.com belongs to the account and cannot be deleted."
- Differs from the drawing on purpose:
  - 113: the first row is the account's own mailbox, without a tick box. The column titles sort and the toolbar
    pages by milestone 2's list words (`sort`: `account`, `used`; `desc`, `page`, `per`). "Used" is written as
    milestone 5 writes a size, "0.2 GB of 5 GB", and without "of ..." for a mailbox without a size limit; it is "-"
    when the size could not be read. A mailbox that is "Not finished" has that label where "change" stands.
  - 114 and 119: the helper reads "A name that a mail account or forwarder already has cannot be used." An
    autoresponder may share its name with either, which is what 121's own text asks for.
  - 114 and 116: "Mailbox size (MB)" has the helper "0 means no limit." 116 gains that field, which the drawing
    lacks and the roadmap asks for; its "New password" may stay empty, and then the password stays. For the
    account's own mailbox 116 shows the password field alone and the line "This mailbox signs in as example,
    without a domain. It cannot sign in until a password is set here."
  - 115: two lines more in the card. "Ports": "IMAP 993 or POP3 995 for incoming mail, 587 for outgoing mail, each
    with TLS." And "Certificate": "This server signs its own certificate for now, so the mail program asks whether
    to trust it." The second line goes in milestone 8.
  - 113 to 123 and 128: when the domain's MX records name another server (see Whose mail this server takes) the
    page shows above its content "Mail for example.com goes to another server: its MX records do not name this
    one. What is set here works for mail that still arrives here."
  - 119 and 121: opened by "modify" the name is fixed text; 118's description says so already.
  - 121: the description's last sentence, drawn as "Without either, senders also get a failure message.", reads
    "Without either, the catch-all decides: while it is "Fail", mail from other servers is refused and gets no
    reply." (see Autoresponders).
  - 123: the part of the day offers Morning, Afternoon and Evening; "Current server time" names night as well.
  - 148 on 113: "Delete mail account feedback@example.com?", "Deletes the mail account and all mail in it. This
    cannot be undone.", the address as the word and "Delete mail account" on the red button; with several rows
    "Delete 3 mail accounts?" and the word `delete`, as in milestone 3. "Delete selected" on 118, 120, 122 and 128
    asks through the list's ordinary confirm dialog: no mail is lost by it.
  - A form that is shown again has an empty password field; no page sends a password back.
  - The password pages of the admin and the reseller keep their built sentence, "Changes the password of the
    panel sign-in.", without the drawn "and the main e-mail account": the account's own mailbox gets its password
    on its 116 and from nowhere else.
  - While the mail server is not installed, or no hostname is set, every page of this milestone shows its rows
    and refuses every change with one line: "The mail server is not installed on this server." or "The server has
    no hostname yet. An admin sets it in Administrator settings."

### Routes

Every route but the four without a session needs a session at User level. POST changes, GET shows. The account is
the session's; `{domain}` follows milestone 3's rule and must be a finished domain of the session's account, and
`{name}` must be a row of that kind in that domain; anything else answers 403.

- Under `/user/domains/{domain}/mail`: `/accounts` (113); GET and POST `/accounts/create` (114, the POST answers
  with 115); GET and POST `/accounts/{name}` (116); POST `/accounts/delete`.
- GET and POST `/user/mail/main`: 116 for the account's own mailbox, which belongs to no domain, as milestone 5's
  `/user/ftp/main`. The first row of every domain's 113 links to it; its way back is the chosen domain's 113.
- Under the same prefix: GET and POST `/catch-all` (117); `/forwarders` (118), GET and POST `/forwarders/create`
  and `/forwarders/{name}` (119), POST `/forwarders/delete`; `/autoresponders` (120), GET and POST
  `/autoresponders/create` and `/autoresponders/{name}` (121), POST `/autoresponders/delete`; `/vacations` (122),
  GET and POST `/vacations/create` and `/vacations/{name}` (123), POST `/vacations/delete`; `/spam` (128), POST
  `/spam/blocks/create`, `/spam/blocks/delete` and `/spam/adult`.
- No mail name can be `create` or `delete`: both words are refused as names (see Names).
- A delete route takes the ticked rows, at most 100 (milestone 5's number). Each must be a row of the domain in
  the address; one that is not refuses the whole request and changes nothing. A block is ticked by its row number
  in the database, the others by name.
- Without a session: GET and POST `/forgot-password`; GET and POST `/reset-password/{token}`. All four answer 404
  while "Automatic lost password recovery" is off. They pass milestone 1's host rule and are guarded against a
  post from another site the way the sign-in form is.
- A reseller or admin works on a user's mail by "Sign in as" and in no other way. Every POST route with a session
  gets its phrase in milestone 2's table for acting sessions; the phrases are the Activity entries named below.
- Status codes as before: a refused form 422 with the reason at its field and nothing stored, not allowed 403, a
  failure of the panel or the root service 500 with the cause in the server's log and in Activity, 503 with
  `Retry-After: 10` for milestone 3's lock.
- After a POST that worked the browser is sent on with `?notice=` to the list the form belongs to: `mailbox-saved`,
  `mailboxes-deleted`, `catch-all-saved`, `forwarder-saved`, `forwarders-deleted`, `autoresponder-saved`,
  `autoresponders-deleted`, `vacation-saved`, `vacations-deleted`, `block-added`, `blocks-deleted`,
  `adult-filter-saved`; the reset of a password sends to the sign-in page with `password-reset`.

### Names, numbers and where things live

Every number and format of this milestone stands here once. The rules live in the package `mailrules`, which
`panel-web` and the root service both use.

- A mail name (of a mailbox, a forwarder, an autoresponder) is 1 to 32 of a-z, 0-9, `.`, `_` and `-`, beginning and
  ending with a letter or digit, without two periods in a row, and not `create` or `delete`. Capitals typed into a
  form are made small before the check; the root service refuses them. A mailbox or forwarder may not have the
  account's username as its name, which is the name of the account's own mailbox in every domain.
- A mailbox signs in as `<name>@<domain>`, at most 113 bytes as milestone 5's FTP name. The account's own mailbox
  signs in as `<username>`. Dovecot makes a typed sign-in name small before it looks (its default
  `auth_username_format = %{user | lower}`, read from `doveconf -d`).
- A mail password follows milestone 5's FTP password rule: 12 to 128 bytes, each from 0x21 to 0x7E. So it holds no
  line break, which the way it is handed to `doveadm` needs.
- A mailbox size is a whole number of megabytes from 0 to 1000000; 0 means no limit. The account's own mailbox has
  no size of its own (Claude's choice: it is bounded by the account's disk limit, milestone 10).
- An outside address (a forwarder's destination, a catch-all address, a CC, a blocked address, the receiver of
  mail the panel sends) is: a local part of 1 to 64 of A-Z, a-z, 0-9, `.`, `_`, `+`, `-` and `=`, beginning with a
  letter or digit, not ending in a period, without two periods in a row; `@`; a hostname by milestone 2's hostname
  rule, made small; at most 254 bytes in all. This is narrower than milestone 1's e-mail rule on purpose (Claude's
  choice): the characters `:`, `|`, `/`, `\`, `$`, `{`, `}`, `"`, `,`, `;`, `*`, `!`, `^`, space and every control
  character mean something in the files Exim reads, and none of them can occur. An address milestone 1 accepted
  that breaks this rule gets no mail from the panel, and the page that shows it says so.
- A forwarder's destination is `:fail:` alone, `:blackhole:` alone, or 1 to 10 outside addresses with commas
  between them and no spaces, none twice.
- A text (autoresponder, vacation) is 1 to 4096 bytes by milestone 2's text rule, line feeds allowed.
- A block (128) is one of: an address (an outside address, its local part made small too); a domain (the hostname
  rule); a word (2 to 40 bytes of a-z, 0-9 and `-`, with single spaces between, typed capitals made small); a
  size in kilobytes from 1 to 51200. A domain has at most one size block and no block twice.
- Per domain at most 500 mailboxes, 500 forwarders, 500 autoresponders and 200 blocks, whatever the package says,
  and one vacation message per mailbox. Beside that a domain's mail is full when its description for the root
  service would pass milestone 3's 131072 bytes of a request (milestone 4's rule for a zone); the form then says
  "This domain's mail settings are full."
- Largest message the server takes: 50 MB (`message_size_limit`), which is 51200 KB.
- Sending limits: 200 recipients an hour for a signed-in mailbox, 200 recipients an hour for the scripts of one
  account (one count for every way a script hands mail to Exim: `sendmail`, `sendmail -bs` and `-bS`), 300
  messages an hour for the panel's own mail. A recipient counts, not a message.
- An automatic reply goes to one sender at most once in 24 hours per autoresponder or vacation message.
- SpamAssassin looks at messages below 512 KB; a score of 5.0 or more counts as spam.
- A vacation's part of the day: Morning is 06:00, Afternoon 12:00, Evening 18:00, in the server's time zone; the
  "Current server time" line calls 00:00 to 05:59 night.
- A reset link works for 1 hour. One account gets at most 3 reset mails an hour, the server sends at most 60
  reset mails an hour, and one client address may ask 5 times an hour, an IPv6 address counted as its /64. Only a
  mail that was handed to the mail server counts for the account and the server. An account gets at most 60
  copies of messages an hour.
- Where mail lies: `/home/<username>/domains/<domain>/mail/<name>/Maildir` for a mailbox and
  `/home/<username>/Maildir` for the account's own. Exim makes the folders at the first delivery, as the account,
  with mode 0700, and message files with 0600 (tried: in a home of mode 0750 and group `www-data` it made every
  folder on the way). The folder `mail` is the one 104 names since milestone 5.
- Files of the root service for Exim, in `/etc/exim4/server-panel` (root, group `Debian-exim`, folders 0750, files
  0640; an account cannot read them, tried):
  - `hostname`: the hostname, one line.
  - `names`: one line per domain and per pointer, `<name>: user=<username> domain=<domain> address=<IPv4>
    suspended=<yes or no>`. For a pointer `domain=` is the domain it points at, so a pointer's mail is the
    domain's mail.
  - `local`: the lines of `names` whose mail this server takes.
  - `tls/cert.pem` (0644) and `tls/key.pem` (0640).
  - `domains/<domain>/mailboxes`: `<name>: quota=<MB> dir=<folder>`, the account's own mailbox among them as
    `<username>: quota=0 dir=/home/<username>`.
  - `domains/<domain>/forwarders`: `<name>: <destination>`, the addresses joined by a comma and a space, `:fail:`
    written as `:fail: No such person here`.
  - `domains/<domain>/autoresponders`: `<name>: <CC address or nothing>`; `domains/<domain>/vacations`: `<name>:
    start=<Unix seconds> end=<Unix seconds>`.
  - `domains/<domain>/autoresponder/<name>.txt` and `domains/<domain>/vacation/<name>.txt`: the texts, each with
    a line feed at its end.
  - `domains/<domain>/settings`: up to three lines, `catch_all: <address or :blackhole:>`, `max_kb: <number>` and
    `blocked: <pattern>`; `domains/<domain>/blocked_senders`: one line per blocked address and `*@<domain>` per
    blocked domain.
  - The six lookup files of a domain (`mailboxes`, `forwarders`, `autoresponders`, `vacations`, `settings`,
    `blocked_senders`) are all there for as long as the domain has a line in `names`, empty when they have
    nothing to say. Exim stops with a panic at a missing one (tried by the critic: "failed to open
    .../autoresponders for linear search"); with all six empty a mailbox routed and an unknown name was
    "Unrouteable".
- `/var/spool/exim4/server-panel/<domain>/` (owner and group `Debian-exim`, 0750): Exim's own notes of whom an
  autoresponder (`<name>.autoresponder`) or vacation message (`<name>.vacation`) has answered.
- Files of the root service for Dovecot, in `/etc/dovecot/server-panel` (root, group `dovecot`, 0750 and 0640):
  `dovecot.conf`; `passwd`, one line per mailbox that has a password,
  `<sign-in name>:<hash>:<uid>:<gid>::<folder>::userdb_quota_storage_size=<MB>M` (`=0` without a limit), where the
  folder is the `dir` above; `locked`, one sign-in name per line that may not sign in.
- A hash is what `doveadm pw -s SHA512-CRYPT` prints: `{SHA512-CRYPT}$6$`, 16 characters, `$`, 86 characters, all
  of `./0-9A-Za-z` (seen). It is written without the part in braces and stands in no database, as milestone 5's.
- The whole configuration: `/etc/exim4/exim4.conf` (root, 0644; Exim's own search path names it before Debian's
  generated file, read from `exim4 -bV`, and Debian's `update-exim4.conf` leaves when that file exists, read in
  the script) and `/etc/dovecot/server-panel/dovecot.conf`, with unit drop-ins (see The install step).
- spamd listens on `/run/server-panel-spamd/spamd.sock` (owner `debian-spamd`, group `Debian-exim`, 0660) and on
  no TCP port (tried).

### What the mail servers offer before milestone 8

- Offered: SMTP on port 25 (mail from other servers) and on 587 (mail programs), IMAP on 143 and 993, POP3 on 110
  and 995. Exim uses IPv4 only (`disable_ipv6 = true`), as every address the panel knows is IPv4, and Dovecot
  listens on `*`, which is IPv4.
- Encryption: `write_mail_server` makes one pair with `tlscert`'s way of making a self-signed pair (ECDSA P-256)
  for the hostname, when there is none, when it does not name the hostname, or when it ends within 30 days. Exim
  offers STARTTLS on 25 and 587 with it; Dovecot serves 993 and 995 with it and STARTTLS on 143 and 110 (tried:
  both served the pair, Exim with TLS 1.3).
- Passwords: no mail password crosses the network unencrypted. Exim offers sign-in only after STARTTLS (its
  `server_advertise_condition`; tried on 587 from another address: no AUTH line before STARTTLS, one after).
  Dovecot runs with `ssl = required` and `auth_allow_cleartext = no`, of which Dovecot's settings page for 2.4.2
  says: "If `no`, disables the LOGIN command and all other cleartext authentication unless SSL/TLS is used". Both
  let a client on 127.0.0.1 sign in without TLS, where nothing crosses a network.
- What this does not give: the certificate is signed by nobody a mail program knows and names the hostname, not
  `mail.<domain>`. A mail program warns, and whoever sits between it and the server can show a certificate of its
  own and read the password. Mail to and from other servers is encrypted when the other side offers it and not
  checked against any certificate. 115 says the first of these in a sentence.
- Milestone 8 switches on: a certificate per name the mail programs use, put into the TLS lines of the two files
  through `write_mail_server`; nothing else of this milestone changes. Whether 8 also closes 143 and 110 is its to
  say.
- Not tried: a sign-in without TLS from a second machine on 143 and 110. Inside one container the client has the
  server's own address, which Dovecot treats as local. It is a check of the container run (stage 1): the sign-in
  must be refused.

### Whose mail this server takes

- Milestone 4 gave every zone the `mail` name, the record `MX 10 mail.<domain>.` and the text `v=spf1 a mx -all`,
  and left this rule to here: the server takes a domain's mail unless the domain's zone has MX records and none of
  them has the target `mail.<domain>.`, `<domain>.` or the panel's hostname. A domain without a zone, and every
  domain while DNS is not installed, is taken.
- A domain whose mail goes elsewhere stands in `names` and not in `local`. Mail for it that reaches this server
  from outside is refused as a relay; mail a site or mailbox of this server sends to it leaves for the server its
  MX names instead of being put into a local mailbox; its mailboxes still sign in and send.
- A pointer follows its domain (milestone 4 copies the domain's records into the pointer's zone).
- `dns` tells `mail` after every change of a domain's records (a function `cmd` hands it); `mail` then writes the
  domain's description again when the answer to the rule changed.
- Outgoing mail of a domain leaves from the account's address (`address=` in `names`, the address milestone 3
  gave the account), because the SPF text names the domain's own address and nothing else. Mail whose sender is no
  domain of the panel leaves from the address the system picks.
- DKIM and DMARC are not set up (see Left out).

### The two configuration files

The root service writes both from templates in its own code; the only value that enters them is the hostname.
Exim's file, as tried in the container except where the list below says otherwise (`<hostname>` stands for the
value):

```
PANEL = /etc/exim4/server-panel
NAME_LINE = ${lookup{$domain}lsearch{PANEL/names}}
MAIL_USER = ${extract{user}{NAME_LINE}}
MAIL_DOMAIN = ${extract{domain}{NAME_LINE}}
DOMAIN_DIR = PANEL/domains/MAIL_DOMAIN
ONCE_DIR = /var/spool/exim4/server-panel/MAIL_DOMAIN
SENDER_LINE = ${lookup{$sender_address_domain}lsearch{PANEL/names}}
SIGNED_IN_USER = ${if match{$authenticated_id}{@}\
  {${extract{user}{${lookup{${domain:$authenticated_id}}lsearch{PANEL/names}}}}}{$authenticated_id}}
NOT_AUTOMATIC = ${if and{ {!eq{$sender_address}{}} \
  {!match{$sender_address_local_part}{\N(?i)^(mailer-daemon|postmaster|listserv|majordomo|owner-.*|.*-request|.*-bounces?|noreply|no-reply)$\N}} \
  {!def:h_Auto-Submitted:}{!def:h_List-Id:}{!def:h_List-Unsubscribe:}{!def:h_X-Spam-Flag:} \
  {!match{$h_Precedence:}{\N(?i)bulk|list|junk\N}} }}
MAX_KB = ${lookup{max_kb}lsearch{DOMAIN_DIR/settings}{$value}{0}}
SECURE = ${if or{{def:tls_in_cipher}{eq{$sender_host_address}{127.0.0.1}}}}

primary_hostname = <hostname>
domainlist local_domains = @ : lsearch;PANEL/local
disable_ipv6 = true
local_interfaces = 0.0.0.0
daemon_smtp_ports = 25 : 587
acl_smtp_rcpt = acl_check_rcpt
acl_smtp_data = acl_check_data
acl_not_smtp = acl_check_not_smtp
tls_advertise_hosts = *
tls_certificate = PANEL/tls/cert.pem
tls_privatekey = PANEL/tls/key.pem
spamd_address = /run/server-panel-spamd/spamd.sock
never_users = root
keep_environment =
rfc1413_query_timeout = 0s
smtp_accept_max = 100
smtp_accept_max_per_host = 10
message_size_limit = 50M
ignore_bounce_errors_after = 2d
timeout_frozen_after = 7d
log_selector = +smtp_protocol_error +smtp_syntax_error +tls_certificate_verified

begin acl

acl_check_rcpt:
  deny condition = ${if and{{eq{$sender_host_address}{}}{>={$originator_uid}{1000}}}}
       message = Too many messages. Try again later.
       ratelimit = 200 / 1h / per_rcpt / strict / uid$originator_uid
  accept hosts = :
  deny message = Restricted characters in address
       local_parts = ^[.] : ^.*[@%!/|]
  deny authenticated = *
       message = Too many messages. Try again later.
       ratelimit = 200 / 1h / per_rcpt / strict / $authenticated_id
  accept authenticated = *
         condition = ${if and{{!eq{SIGNED_IN_USER}{}}{eq{${extract{user}{SENDER_LINE}}}{SIGNED_IN_USER}}}}
         control = submission/sender_retain
  deny authenticated = *
       message = Send from an address of your own domains.
  require message = relay not permitted
          domains = lsearch;PANEL/local
  defer message = This domain is suspended.
        condition = ${if eq{${extract{suspended}{$domain_data}}}{yes}}
  deny message = The recipient does not take mail from this sender.
       senders = PANEL/domains/${extract{domain}{$domain_data}}/blocked_senders
  require verify = recipient
  warn condition = ${if and{{>{MAX_KB}{0}}{or{{!def:acl_m_max_kb}{<{MAX_KB}{$acl_m_max_kb}}}}}}
       set acl_m_max_kb = MAX_KB
  accept

acl_check_data:
  accept authenticated = *
  deny condition = ${if and{{def:acl_m_max_kb}{>{$message_size}{${acl_m_max_kb}K}}}}
       message = The message is larger than this domain takes.
  warn remove_header = X-Spam-Score : X-Spam-Flag
  warn condition = ${if <{$message_size}{512K}}
       spam = nobody:true/defer_ok
       add_header = X-Spam-Score: $spam_score
  warn condition = ${if >={$spam_score_int}{50}}
       add_header = X-Spam-Flag: YES
  accept

acl_check_not_smtp:
  accept condition = ${if <{$originator_uid}{1000}}
  deny message = Too many messages. Try again later.
       ratelimit = 200 / 1h / per_rcpt / strict / uid$originator_uid
  accept

begin routers

dnslookup:
  driver = dnslookup
  domains = ! +local_domains
  transport = remote_smtp
  ignore_target_hosts = 0.0.0.0 : 127.0.0.0/8
  no_more

panel_host:
  driver = redirect
  domains = @
  data = :blackhole:

panel_suspended:
  driver = redirect
  condition = ${if eq{${extract{suspended}{NAME_LINE}}}{yes}}
  allow_defer
  data = :defer: This domain is suspended.

panel_too_large:
  driver = redirect
  condition = ${if >{$message_size}{${lookup{max_kb}lsearch{DOMAIN_DIR/settings}{$value}{2000000}}K}}
  allow_fail
  data = :fail: The message is larger than this domain takes.
  no_verify

panel_blocked_words:
  driver = redirect
  condition = ${if match{$h_subject: $message_body}{${lookup{blocked}lsearch{DOMAIN_DIR/settings}{$value}{^\$never}}}}
  data = :blackhole:
  no_verify

panel_autoresponder:
  driver = accept
  local_parts = lsearch,ret=key;DOMAIN_DIR/autoresponders
  condition = NOT_AUTOMATIC
  address_data = file=DOMAIN_DIR/autoresponder/$local_part_data.txt \
                 once=ONCE_DIR/$local_part_data.autoresponder \
                 cc=${lookup{$local_part}lsearch{DOMAIN_DIR/autoresponders}}
  unseen
  no_expn
  transport = panel_reply

panel_forwarder:
  driver = redirect
  data = ${lookup{$local_part}lsearch{DOMAIN_DIR/forwarders}}
  allow_fail
  forbid_pipe
  forbid_file
  forbid_include
  forbid_filter_reply

panel_vacation:
  driver = accept
  local_parts = lsearch,ret=key;DOMAIN_DIR/vacations
  condition = ${if and{\
    {>={$tod_epoch}{${extract{start}{${lookup{$local_part}lsearch{DOMAIN_DIR/vacations}}}}}}\
    {<{$tod_epoch}{${extract{end}{${lookup{$local_part}lsearch{DOMAIN_DIR/vacations}}}}}}\
    {bool{NOT_AUTOMATIC}}}}
  address_data = file=DOMAIN_DIR/vacation/$local_part_data.txt once=ONCE_DIR/$local_part_data.vacation cc=
  unseen
  no_verify
  no_expn
  transport = panel_reply

panel_mailbox:
  driver = accept
  local_parts = lsearch;DOMAIN_DIR/mailboxes
  address_data = $local_part_data
  user = MAIL_USER
  transport = panel_maildir

panel_catch_all:
  driver = redirect
  data = ${lookup{catch_all}lsearch{DOMAIN_DIR/settings}{$value}fail}
  forbid_pipe
  forbid_file
  forbid_include

begin transports

remote_smtp:
  driver = smtp
  interface = ${extract{address}{SENDER_LINE}}

panel_maildir:
  driver = appendfile
  directory = ${extract{dir}{$address_data}}/Maildir
  maildir_format
  maildir_use_size_file
  quota = ${extract{quota}{$address_data}}M
  delivery_date_add
  envelope_to_add
  return_path_add
  mode = 0600
  directory_mode = 0700

panel_reply:
  driver = autoreply
  user = Debian-exim
  to = $sender_address
  from = $local_part@$domain
  cc = ${extract{cc}{$address_data}}
  subject = Automatic reply
  headers = Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: 8bit
  file = ${extract{file}{$address_data}}
  once = ${extract{once}{$address_data}}
  once_repeat = 1d
  once_file_size = 64K

begin retry

*  *  F,2h,15m; G,16h,1h,1.5; F,4d,6h

begin authenticators

dovecot_plain:
  driver = dovecot
  public_name = PLAIN
  server_socket = /run/dovecot/auth-client
  server_set_id = $auth1
  server_advertise_condition = SECURE

dovecot_login:
  driver = dovecot
  public_name = LOGIN
  server_socket = /run/dovecot/auth-client
  server_set_id = $auth1
  server_advertise_condition = SECURE
```

- Why it is safe to read: Exim looks every name up in a file the root service wrote and goes on with what the
  file says, never with what the message said. The user a delivery runs as, the folder it writes to and every path
  of a text come out of `names` and `mailboxes`; the local part is used in a path only as the key the file holds
  (`ret=key`). What a lookup returns is not expanded a second time (tried: a text file holding `${run{/bin/id}}`
  was sent as those letters, and a forwarder line holding `${run{...}}@other.test` gave "error in redirect
  data").
- Not tried in exactly this form, each for stage 1 before anything is built on it: the file `local` beside
  `names` (the run had one file for both); the non-empty test on `SIGNED_IN_USER` (the run compared the two users
  only); `interface` with a delivery (the file passed `exim4 -bV` with it; Exim's specification says of the
  option: "Forced expansion failure, or an empty string result causes the option to be ignored"; the container had
  one address); `disable_ipv6` and `local_interfaces` with traffic (accepted by `-bV`); the TLS pair at its final
  path.
- Added after the critic and tried on the file as it stands here (Exim 4.99.1, no systemd, the outside server
  played by `exim4 -bh 192.0.2.9`):
  - The first statement of `acl_check_rcpt`. Without it an account's `sendmail -bs` passed every limit (the
    critic: 250 recipients, 250 times "250 Accepted"). With it, as uid 1500: 200 accepted and 50 answered "550 Too
    many messages. Try again later."; a `sendmail` of the same account right after exited 1, so the two ways
    share one count; another account still sent; `-bS` with 250 recipients exited 2 and queued nothing; root was
    not limited. The `MAIL FROM` of `-bs` is not the sender either: the queued message had `<username>@<hostname>`.
  - `per_rcpt` in both `ratelimit` lines of that ACL. Without the word Exim counts messages (its specification:
    "per_mail ... This is the default if none of the per_* options is specified"). Tried on the first line only;
    the signed-in line is a check of stage 1.
  - `MAX_KB`, the `warn` that keeps the smallest size block among a message's recipients, and the `deny` after
    DATA: see Spam filters. The `warn` reads the domain through `DOMAIN_DIR`, not `$domain_data`, which is empty
    again after `verify = recipient` (tried: with `$domain_data` every RCPT got "451 Temporary local problem").

Dovecot's file, as tried:

```
dovecot_config_version = 2.4.0
dovecot_storage_version = 2.4.0
protocols = imap pop3
protocol imap {
  mail_plugins {
    imap_quota = yes
  }
}
listen = *
ssl = required
ssl_server_cert_file = /etc/exim4/server-panel/tls/cert.pem
ssl_server_key_file = /etc/exim4/server-panel/tls/key.pem
ssl_min_protocol = TLSv1.2
auth_mechanisms = plain login
auth_allow_cleartext = no
first_valid_uid = 1000
last_valid_uid = 60000
mail_driver = maildir
mail_path = %{home}/Maildir
mail_plugins {
  quota = yes
}
quota "Mailbox" {
  driver = maildir
}
namespace inbox {
  inbox = yes
}
passdb deny {
  driver = passwd-file
  deny = yes
  passwd_file_path = /etc/dovecot/server-panel/locked
}
passdb passwd-file {
  default_password_scheme = SHA512-CRYPT
  passwd_file_path = /etc/dovecot/server-panel/passwd
}
userdb passwd-file {
  passwd_file_path = /etc/dovecot/server-panel/passwd
}
service auth {
  unix_listener auth-client {
    mode = 0660
    user = root
    group = Debian-exim
  }
}
```

- Dovecot is the one place that knows passwords. Exim asks it over `/run/dovecot/auth-client` (root, group
  `Debian-exim`, 0660; an account got "Permission denied" there). Dovecot's other socket, `auth-userdb`, is open
  to all by default and safe all the same (tried as an account: its own mailbox answered, another account's
  failed with "userdb uid (1002) doesn't match peer uid (1001)", listing failed).
- Why its own file: Ubuntu's `dovecot.conf` pulls in `conf.d`, which turns on sign-in of system users through PAM
  (read). The panel's file pulls in nothing.
- A lock is a line in `locked`, not a mark on the hash as in milestone 5: a hash with `!` in front made Dovecot
  answer a temporary failure and log "Weak password scheme 'DES-CRYPT' used and refused" (tried). With the deny
  file the sign-in fails with `user_disabled` while another mailbox signs in and delivery goes on (tried).
- Dovecot reads a changed `passwd` or `locked` by itself: a change showed at the next sign-in, a second change
  within the same second about 3 seconds later (tried). A new file must have its owner, group and mode before it
  is renamed into place: one left as root 0600 could not be read and Dovecot went on with the old content (tried).
- An open session is ended with `/usr/bin/doveadm -c /etc/dovecot/server-panel/dovecot.conf kick <sign-in name>`
  (tried: "1 connections kicked", the client got "BYE", another mailbox's session stayed, exit 0 also when nobody
  was signed in). The argument is a mask in which `*` and `?` stand for other characters; a sign-in name holds
  neither.

### Mail accounts

- Create (114): the name by the name rule, free among the domain's mailboxes and forwarders, not the username; a
  password; a size. Refused with a sentence at the field for each, and when a limit or cap is reached (see
  Limits). The job "Create mail account <address>" stores the row marked "Not finished", sends `write_mail_domain`
  with the row in it, sends `set_mail_password`, takes the mark away and answers with 115. When a step fails the
  row stays "Not finished": it is listed, takes mail or not, cannot sign in, and can only be deleted.
- Change (116): a new size, a new password or both, as the job "Modify mail account <address>". A new size is
  stored and sent with `write_mail_domain`; when that is refused the old size is stored again. A new password is
  sent with `set_mail_password`, which also ends the mailbox's open sessions. Nothing of a password is stored by
  `panel-web`.
- The size holds twice from one number: Exim refuses a delivery that would pass it and Dovecot shows it to the
  mail program. Tried with 1 MB: the second message of 700 KB stayed in the queue with "mailbox is full
  (MTA-imposed quota exceeded ...)"; Dovecot answered `GETQUOTAROOT` with 699 of 1024 from the file `maildirsize`
  that Exim keeps. The message waits in the queue under the file's retry rule. The limit Dovecot shows is the
  field of the `passwd` line, not the first line of `maildirsize`, which the account can edit (tried after the
  critic with `doveadm quota get` and no delivery in between: the file said 1 MB and the field 5M, shown 5120;
  the file edited to 1 GB and the field 2M, shown 2048; the field 0 or absent, no limit; each time Dovecot wrote
  the file's first line anew). So a new size on 116 shows at once.
- "Used" (113) is read with `read_mail_usage`, once per showing of the page, with a wait of 5 seconds; without an
  answer every cell is "-".
- Delete (113): the typed confirmation, then the job "Delete mail accounts of <domain>": the rows go and
  `write_mail_domain` is sent (so nothing is delivered and nobody signs in), then `remove_mail_folders` removes
  the folders as the account. When the first step fails the rows are put back; when the second fails the rows stay
  gone and the entry is Failed, naming the folders that are still in the home. A mailbox the catch-all names
  cannot be deleted: "The catch-all sends to this address. Change the catch-all first." A deleted mailbox's
  vacation message goes with it.
- The account's own mailbox exists as soon as the account has a domain: `<username>@` every domain and pointer of
  the account, one folder. It is listed first on each 113, cannot be deleted, counts as one e-mail account, and has
  no password until one is set on its 116 (milestone 5's rule for the account's own FTP account). Its job is
  "Set password of the account's mailbox".

### Catch-all

- 117 stores one of three: "Fail" (the start; unknown addresses are refused while the sender's server is still
  connected, tried: "Unrouteable address" at RCPT), "Ignore" (accepted and thrown away) or an outside address. An
  address at the domain itself or one of its pointers must be a mailbox or forwarder of the domain when it is
  saved.
- Job "Set catch-all of <domain>": the row, then `write_mail_domain`; refused by the root service, the old choice
  is stored again.

### Forwarders

- Create (119): a name free among the domain's mailboxes and forwarders, and a destination by its rule. Modify
  changes the destination. Jobs "Create forwarder <address>", "Modify forwarder <address>", "Delete forwarders of
  <domain>", each the rows and then `write_mail_domain`, undone when it is refused. A forwarder the catch-all names
  cannot be deleted.
- `:fail:` returns the message with "No such person here"; `:blackhole:` throws it away (both tried).
- A destination may be any outside address, at this server or elsewhere. Forwarders that point at each other do
  not go round: Exim stops at the second visit and treats the address as unknown (tried with a pair: the message
  went to the catch-all).
- A forwarder never starts a program and never writes a file: the destination rule leaves no `|` and no `/`, and
  the router forbids pipes, files and includes besides. Tried with lines put into the file by hand: `|/bin/touch
  ...` and a path were accepted and then failed ("pipe_transport unset", "delivery to file forbidden") with no
  file made; `:include:/etc/passwd` gave "error in redirect data".
- Mail a forwarder sends on keeps its sender, so a receiver that checks SPF may refuse it. Not solved here.

### Autoresponders

- Create (121): a name by the name rule (it may be a mailbox's or forwarder's name, or the username), a text, and
  with the tick "Send a CC to" an outside address. Modify changes text and CC. Jobs "Create autoresponder
  <address>", "Modify autoresponder <address>", "Delete autoresponders of <domain>": the row, `set_mail_text`,
  then `write_mail_domain`; undone when a step is refused.
- What it does: every message to the address is answered with the text and then goes on to the mailbox or
  forwarder of that name, or without one to the catch-all. Without one and with the catch-all on "Fail" the
  address does not exist for other servers: their mail is refused at RCPT with "Unrouteable address" and no reply
  is sent (tried after the critic; with "Ignore" it was taken). Only a mailbox or script of this server, whose
  mail is not checked at RCPT, then gets the reply and a failure message, which is what 121 draws for everybody;
  121's sentence is changed to say what happens (see Pages). The reply comes from the address, has the
  subject "Automatic reply" (Claude's choice: no subject is drawn) and the header `Auto-Submitted: auto-replied`
  (Exim adds it, seen), is plain text in UTF-8 whatever the text holds, so HTML arrives as its letters, and goes to
  the CC address too.
- No reply goes to a message without a sender, from an address that looks automatic, with a list or bulk header,
  or marked as spam (the macro `NOT_AUTOMATIC`), and none to the same sender twice in 24 hours (tried: the empty
  sender, the spam mark and a second message of one sender).
- The reply goes to the sender the message names, which can be forged. That is the nature of an autoresponder;
  the once-a-day rule and the spam mark bound it.

### Vacation messages

- Create (123): one of the domain's mailboxes without a vacation message (the account's own among them), a text, a
  start and an end, each a part of the day and a date (`<input type="date">`, read as `2006-01-02`). The end must
  lie after the start and after now. Modify changes text, start and end. Jobs "Create vacation message for
  <address>", "Modify vacation message for <address>", "Delete vacation messages of <domain>", built as the
  autoresponder's.
- From the start to the end every message is answered as an autoresponder answers, without CC, and delivered as
  ever (tried). Before and after, nothing is answered. A message that has ended stays listed until it is deleted.

### Spam filters

- 128 adds one block of the chosen kind ("Block an address", "Block a domain", "Block mail with a word", "Block
  mail larger than (KB)"; the first is drawn, the wording of the rest is Claude's), deletes ticked blocks, and
  turns the adult filter. Jobs "Add block to <domain>", "Delete blocks of <domain>", "Set adult filter of
  <domain>": the rows, then `write_mail_domain`.
- An address or domain block refuses the sender while its server is connected, with "The recipient does not take
  mail from this sender." A domain block is that domain alone, not the names under it; capitals do not matter
  (all tried). It holds for mail from outside; mail a mailbox or site of this server sends is not held against it.
- A word block throws a message away without telling the sender when the word stands in the subject or in the
  first 500 bytes of the text, capitals ignored (tried). The adult filter does the same with a fixed list of words
  in `mailrules`, matched as whole words (tried: "xxx" caught, "xxxy" not). Claude writes that list, at most 30
  English words, and Chris reads it at review.
- A size block refuses a larger message of another server after its DATA, while that server is still connected,
  with "The message is larger than this domain takes.", so this server writes no failure message to a sender
  that may be forged. Tried after the critic with a block of 10 KB: 20 KB got "550" with the sentence, a small
  message was taken, 20 KB to a domain without a block was taken, and 20 KB to both domains at once was refused
  whole (Claude's choice: after DATA a message can only be refused for all its recipients). A larger message
  from a mailbox or script of this server, or one that reaches the domain through a forwarder, is returned to
  its sender by the router `panel_too_large` with the same sentence (tried).
- The root service makes the one pattern of `blocked:` from the words: `(?i)(?:` the word blocks joined by `|`,
  then with the adult filter `|\b(?:` its words `)\b`, then `)`. A word holds no character that means something in
  a pattern.
- SpamAssassin, for every domain and without a setting (128 draws none): a message from outside below 512 KB is
  scored, gets the header `X-Spam-Score`, and from 5.0 the header `X-Spam-Flag: YES`; headers of those names the
  sender put in are taken out first. Nothing is refused or moved by the score: a mail program sorts by the
  header. Tried with the test line GTUBE (score 1002.7, flagged) and an ordinary message (-1.0). When spamd does
  not answer, mail is taken unscored (tried).

### Sending

- A mail program sends through port 587 (or 25) after STARTTLS and sign-in with a mailbox's name and password. The
  envelope sender must be an address at a domain or pointer of the same account; otherwise "Send from an address
  of your own domains." (tried: own domain and pointer taken, another account's domain and an empty sender
  refused). Without sign-in nothing is relayed (tried: "relay not permitted"); the file has no exception for
  127.0.0.1.
- A site's script sends through `/usr/sbin/sendmail`, which is Exim (setuid root as Ubuntu ships it; PHP-FPM's
  unit does not set `NoNewPrivileges`, read). The envelope sender is `<username>@<hostname>` whatever the script
  asks for (tried with `-f`), so every such message names its account in the log. Not tried from a real pool:
  stage 1.
- Mail to the hostname itself, bounces of scripts among it, is thrown away (Claude's choice: no mailbox exists for
  it).
- Over the limit of 200 recipients an hour a mailbox gets "Too many messages. Try again later." and a script's
  `sendmail` exits 1 (tried with a limit of 3). A script that speaks SMTP to `sendmail -bs`, which is what
  Symfony Mailer and so Laravel do by default, gets the same sentence as a 550 at the RCPT that passes the limit,
  from the same count, and cannot choose its envelope sender there either (tried, see The two configuration
  files).
- Failure messages: what this server refuses while the sender's server is connected costs no failure message of
  its own: unknown addresses, blocked senders, suspended domains, size blocks. It still writes one, to a sender
  that mail from outside can forge, for a message it took and then gives up on: a mailbox that stays full to
  the end of the retry rule, a forwarder whose destination elsewhere refuses, a size block met through a
  forwarder. Accepted, as the automatic replies are (Claude's choice).
- Mail that cannot be delivered yet is tried again by the file's one retry rule, for up to 4 days. What Exim does
  with a message at the end of it was not tried.

### Limits

- "E-mail accounts": the account's mailboxes in all its domains, plus one for its own mailbox once it has a
  domain. "E-mail forwarders" and "Autoresponders": the rows in all its domains. Vacation messages and blocks have
  no package limit. Counted for the account and for its reseller as milestone 5 counts FTP accounts, "Not
  finished" rows included; a create that would pass either is refused with milestone 5's sentences for a limit.
- A limit lowered below what exists removes nothing; only creating is refused.
- 079 shows "E-mail accounts <count> of <limit>"; 082 shows the three rows with the domain's count (its mailboxes
  plus one), the account's count and the limit.

### Suspended and deleted

- A domain that is served as suspended (milestone 3's words: its mark, or its account kept out) has
  `suspended=yes` in `names`: mail for it is put off with "This domain is suspended." (the sender's server tries
  again by its own rule; tried at RCPT and for a local sender), and its mailboxes stand in `locked` and are
  kicked. Its mailboxes cannot send, since they cannot sign in. Unsuspending takes both back; nothing was lost
  but what senders gave up on.
- An account that is kept out has its own mailbox locked too (`lock_main_mailbox`), its domains written as
  suspended, and its processes ended by milestone 5's `end_account_processes`, in that order, as steps of the
  suspend entry after the FTP and database steps. Its scripts no longer run, so they send nothing.
- Deleting a domain (milestone 3's job) gains the step "Remove mail" before the folder goes: `remove_mail_domain`.
  The mail itself lies in the domain's folder and goes with it. The rows of this milestone go with the domain's.
- Deleting a pointer or adding one writes the domain's description again.
- The mail step of milestone 3's jobs and of the start-up run takes the answer `unreachable` as done, so a server
  without the mail server creates, suspends and deletes domains as before. The files of a domain need no
  hostname; only the two servers and `send_mail` do.
- Deleting an account deletes its domains so, and `delete_user` takes away what is left (see The root service).
  Mail in `/home/<username>/Maildir` goes with the home.
- When the panel starts, as the entry "Bring the mail server in step" started by "Panel": `write_mail_server`,
  then for every finished domain `write_mail_domain`, then for every account `lock_main_mailbox` with whether it
  is kept out. A failure is logged and the panel serves all the same. This is also what first starts the mail
  servers after the install step. A changed hostname sends `write_mail_server` again.

### The mail the panel sends

- One way out: `mail.Send(to, subject, text)` in `panel-web` calls the root operation `send_mail`. The message is
  plain text from `noreply@<hostname>`. Nothing is sent while the mail server is not installed or no hostname is
  set; every use below then behaves as it did before this milestone and says so where it said so before.
- Why through the root service: `panel-web` runs no program and reaches no network port of the server, and the
  root unit has no network (`PrivateNetwork=yes`). The root service puts the message into Exim's queue
  (`-odq`), and Exim's own queue runner, started every minute, sends it. Tried from the sandbox: queued at once,
  delivered about a minute later.
- Forgot your password: the form takes a username. The answer is always the page "If this account exists and has
  an e-mail address, a message with a link is on its way. The link works for 1 hour.", whatever happened. A mail
  is sent only when the setting is on, the username passes milestone 1's rule, the account exists, is not kept
  out, has an address that passes the outside rule, a hostname is set, and no brake of the numbers above is
  reached. The link is `https://<hostname>:<port>/reset-password/<token>`; the token is 32 random bytes in
  URL-safe base64, of which the database keeps the SHA-256 hash, the account and the end. A new token replaces
  the account's older one once its mail has been handed to the mail server; a request that sends nothing leaves
  the older token as it is.
- The answer is written before the account is looked up. Until then every request does the same work, whatever
  the username: the setting, the client's brake and its row. The rest (the account, the other brakes, the token,
  `send_mail`) runs after the answer, in one goroutine that takes the requests one after another from a queue of
  100; a request that finds the queue full is dropped. So neither the page nor the time it takes tells whether a
  username exists.
- The brakes: a row under the client's address is stored for every request; a row under a username only for a
  mail that was sent, so never for a name that is no account. The account's brake lasts no longer than a link:
  an account at its 3 an hour has a link in its mailbox that still works, so asking for somebody else's reset
  cannot keep them from their own. What is left, and accepted: one account can be sent 72 unwanted reset mails a
  day, and while the server's 60 an hour are used up nobody gets a link (the admin's way on the server itself,
  `panel-web set-password`, stays). The server's number keeps the form from using up `send_mail`'s 300.
- The reset page shows its form while the token's hash is stored and not ended, and the fixed page otherwise (404).
  The POST checks the token again, sets the password by milestone 1's rule with everything a password change does
  since milestone 2 (the account's sessions and trusted devices end), deletes the account's tokens and writes the
  Activity entry "Reset password by e-mail" started by the account. Two-step sign-in is untouched: the next
  sign-in still asks for the code. It works for every level, admins included (Claude's choice: the setting has
  no level; an admin without two-step is as safe as the mailbox of its address from then on).
- Copies of messages and tickets: when a message, a ticket or a reply is stored for an account whose copy tick is
  set, the same text is mailed to the copy address: subject `[<hostname>] ` and the message's subject, text a
  first line "From <sender> in the panel:", the message, and the address of the panel. Over 60 an hour for one
  account the copy is not sent. A failure to send is logged and changes nothing about the message.
- Notifications (037): with the e-mail switch on, what goes to the webhook also goes to the admin's own address
  ("Send a test" and the sign-in from a new device). The test's answer names the mail too: "E-mail handed to the
  mail server." or "The mail server did not take the e-mail."
- "Send e-mail notification" (008, 059, Create admin): with the tick the welcome message that milestone 2 puts
  into the new account's Message system is also mailed to the new account's address. `|password|` stays "(not
  shown)": the panel never mails a password (Claude's choice; the creator passes it on).
- Every one of these writes the subject and the text itself, from fixed sentences and from text that passed
  milestone 2's rules; the receiver is always an address stored for an account, never one from the request.

### The root service

Its request form, its checks of "a panel account", its way of running programs (argument list, the fixed
environment, 60 seconds) and its staged files are milestone 3's; the copy that works in a home as the account is
milestone 5's. Every field is checked again with the functions of `mailrules` before anything is touched.

How it grows:

- An answer that is not ok carries one code in `error`: `invalid` (a field broke a rule; the reason is in
  `output`), `exists`, `missing`, `too_many`, `unreachable` (the mail server is not installed; from `send_mail`
  also: no hostname yet) and `failed` (a program did not exit with 0; its output is in `output`). Every code but
  `failed` means that nothing was changed. `panel-web` has a sentence for each and shows `output` in Activity and
  the log only.
- "Installed" means: `/usr/sbin/exim4` and `/usr/bin/doveadm` are there and so are the folders
  `/etc/exim4/server-panel` and `/etc/dovecot/server-panel`. Where it is not, `remove_mail_domain` and
  `lock_main_mailbox` do nothing and answer ok and `delete_user` skips its mail part; the others answer
  `unreachable`. So accounts and domains are created, suspended and deleted there as before this milestone.
- "The domain is the account's" means: milestone 3's record `/etc/server-panel/sites/<username>/<domain>` exists.
- Every file is written as a new file beside the old one, given its owner, group and mode, and then renamed over
  it. The files Exim looks things up in and Dovecot's `passwd` and `locked` need no reload (tried).
- No value of a request is put into a command line except a sign-in name for `doveadm kick` and the receiver of
  `send_mail`, each after its rule and each a whole argument that cannot begin with `-`. A password travels on
  standard input only. No value becomes a path except a domain and a mail name, each after its rule, as one path
  element.
- The log line of an operation names the operation, the account, the domain, the names and the outcome; never a
  password, a hash or a text.

The operations it adds, each with its fields:

- `write_mail_server` (`hostname`). Checks: the hostname rule. Makes the TLS pair when the rule under What the
  mail servers offer asks for one, writes `hostname`, and stages the two configuration files. Tests them with
  `/usr/sbin/exim4 -C /etc/exim4/exim4.conf.new -bV` and `/usr/bin/doveconf -c
  /etc/dovecot/server-panel/dovecot.conf.new -n` (tried: exit 0 on the tried files; 1 from Exim for an unknown
  option, driver or transport option; 89 from `doveconf` for a broken file). On a failed test the old files stay
  and the answer carries milestone 3's sentence, "The mail server did not accept the change. Nothing was changed."
  Then `/usr/bin/systemctl reload-or-restart exim4.service` and the same for `dovecot.service` (tried from the
  sandbox: a stopped unit was started, a running one reloaded). Exim's test does not find a broken expansion
  (tried: exit 0), so the template is held by a golden file and by the container run.
- `write_mail_domain` (`username`, `domain`, `address`, `pointers`, `suspended`, `local`, `mailboxes` each a name
  and a size, `forwarders` each a name and a destination, `autoresponders` each a name and a CC or none,
  `vacations` each a name, a start and an end, `catch_all`, `blocked_addresses`, `blocked_domains`,
  `blocked_words`, `max_kb`, `adult`). Checks: a panel account; the domain is the account's; the address is an
  IPv4 address in dotted form that is not 0.0.0.0 and not in 127.0.0.0/8 (the root unit sees no network
  interface, so the form is all it can check); every pointer passes the hostname rule, is nobody's domain by the
  records, and has no line in `names` that points at another domain; every name, size, destination, CC and block
  by its rule and the caps; no name twice in its list; no name both mailbox and forwarder, and neither the
  username; a vacation's name is a mailbox of the request or the username, its start below its end, both from 1 to
  4294967295; `catch_all` empty, `:blackhole:` or an outside address; `max_kb` 0 or a size block; the text file of
  every autoresponder and vacation is there (`missing` otherwise). Then, in this order: the six lookup files of
  the domain's folder, each written even when it is empty; the text files and Exim's notes of names that are no
  longer listed are removed; in `passwd` the lines of
  this domain's names that are no longer mailboxes go and the size of the others is set, the hashes untouched; in
  `locked` every sign-in name of the domain stands when `suspended` and none otherwise; `names` and `local` get the
  lines of the domain and its pointers and lose lines of this domain that are no longer asked for; every sign-in
  name that lost its `passwd` line or came into `locked` is kicked. Sent twice it changes nothing the second time.
  A domain gets its lines in `names` and `local` only after its six files are in place, since Exim opens them
  for every domain it finds there.
- `set_mail_text` (`username`, `domain`, `kind`, `name`, `text`). Checks: a panel account; the domain is the
  account's; `kind` is `autoresponder` or `vacation`; the name rule; the text rule and its length. `missing` when
  the domain's folder is not there yet. Writes the one text file.
- `set_mail_password` (`username`, `mailbox`, `password`). `mailbox` is the username, or a name, `@` and a
  domain. Checks: a panel account; for the second form the name rule, that the domain is the account's and that
  the name stands in the domain's `mailboxes` file (`missing` otherwise); the password rule. Runs `/usr/bin/doveadm
  pw -s SHA512-CRYPT` with the password and a line feed twice on standard input (tried: it prints the hash and
  exits 0; given once it says "Passwords don't match!"). The output must be one line of exactly the hash form, or
  the answer is `failed`. Writes the mailbox's line of `passwd` with the uid, gid and folder the root service
  works out itself and the size the `mailboxes` file holds, then kicks the sign-in name.
- `lock_main_mailbox` (`username`, `locked`). Checks: the username rule, since the account may be half deleted.
  Puts the username into `locked` or takes it out; kicks it when it locks.
- `remove_mail_folders` (`username`, `domain`, `names`, 1 to 100, none twice). A home operation. Checks: a panel
  account; the domain is the account's; every name by its rule and no longer in the domain's `mailboxes` file
  (`exists` otherwise, and nothing is removed). The copy, as the account and through `os.OpenRoot` of the home,
  removes `domains/<domain>/mail/<name>` with everything in it, as milestone 3's `remove_site_folders` removes a
  folder; a folder that is not there is fine.
- `remove_mail_domain` (`username`, `domain`). Checks: the username rule and the domain rule; `exists` when a line
  of `names` gives the domain to another username. Removes, in this order, the lines of `names` and `local` whose
  `domain=` is the domain, the lines of `passwd` and `locked` that end in `@` and the domain, kicks those names,
  and only then removes `/etc/exim4/server-panel/domains/<domain>` and `/var/spool/exim4/server-panel/<domain>`.
  Fine when nothing is there.
- `read_mail_usage` (`username`, `domain`). A home operation. Checks: a panel account; the domain is the
  account's. For each line of the domain's `mailboxes` file the copy reads `Maildir/maildirsize` in the mailbox's
  folder, a regular file of at most 65536 bytes: the first line is the limit, every later line two whole numbers,
  bytes and messages, each with or without a minus sign (seen: `0S,0C`, then one line per delivery). The answer
  holds per name the sum of the bytes, 0 when the file is not there, and no entry when the file is anything else.
  The file is the account's own to write, so the number is for the page only; no limit is ever decided by it.
- `send_mail` (`to`, `subject`, `text`). Checks: `to` an outside address; `subject` 1 to 200 bytes by milestone 2's
  one-line rule; `text` 1 to 16384 bytes by the text rule. `unreachable` without the file `hostname`; `too_many`
  from the 301st message within an hour (counted in memory). The root service writes the whole message: `From:
  Server Panel <noreply@<hostname>>`, `To:`, `Subject:` (encoded with `mime.QEncoding` when it is not ASCII),
  `Auto-Submitted: auto-generated`, `MIME-Version: 1.0`, `Content-Type: text/plain; charset=utf-8`,
  `Content-Transfer-Encoding: quoted-printable`, an empty line, and the text through `mime/quotedprintable`. It
  hands it on standard input to `/usr/sbin/exim4 -odq -oi -f noreply -- <to>` (tried as root from the sandbox:
  exit 0, sender `noreply@<hostname>`, `Date` and `Message-Id` added by Exim).
- `delete_user` checks one thing more: it answers `exists` while a line of `names` carries `user=<username>`. Past
  its checks it takes the username out of `passwd` and `locked` and kicks it.

The units:

- `panel-root.service`: `ReadWritePaths` gains `/var/spool/exim4`. Tried in a container running systemd, from a
  unit with the sandbox lines of today's file plus milestone 3's four changes: without the path `exim4 -odq`
  failed with "Failed to create spool file ... Read-only file system"; with it the message was queued. Under the
  same unit `doveadm pw`, `doveconf -n`, `exim4 -C ... -bV`, both `systemctl reload-or-restart`, the making of the
  folders with their owners and the writing of a `passwd` file all exited 0. `doveadm kick` was tried outside the
  sandbox only: stage 1. That unit was put together for the trial; stage 1 runs `doveadm kick` and `send_mail`'s
  `exim4 -odq` once more under `panel-root.service` as milestone 3 ships it.
- `panel-web.service` does not change, runs no program and reads none of the mail files.
- Ubuntu's `exim4.service`, `dovecot.service` and `spamd.service` get one drop-in each (see The install step).

### The install step

`deploy/install-mail-server.sh`, run once as root after the database server's script, with a step in the README;
the try-out image runs it too. The README says what holds until it has run (the mail pages refuse every change,
the panel sends no mail, accounts and domains work as before), that the server needs a hostname, and which ports
the mail servers use. It does exactly this:

- `apt-get install --yes exim4-daemon-heavy dovecot-imapd dovecot-pop3d spamassassin spamd` (in 26.04's archive,
  all in main: Exim 4.99.1-1ubuntu1.7, Dovecot 1:2.4.2+dfsg1-3ubuntu2.1, SpamAssassin and spamd 4.0.2-3). The
  heavy Exim is needed: `exim4 -bV` of the light one lists neither content scanning nor the `dovecot`
  authenticator.
- `systemctl stop exim4.service dovecot.service spamd.service`: the packages start all three with Ubuntu's own
  configuration (seen: active and enabled after the install), which the panel does not want to run for a moment
  longer than that.
- Makes `/etc/exim4/server-panel`, its folders `domains` and `tls` and its empty files `names` and `local`;
  `/etc/dovecot/server-panel` with empty `passwd` and `locked`; `/var/spool/exim4/server-panel`; each with the
  owner, group and mode given under Names.
- Writes three drop-ins named `server-panel.conf` and runs `systemctl daemon-reload` (all three tried under
  systemd: the units came up, Exim as `Debian-exim` with `-bdf -q1m`, spamd's children as `debian-spamd`):
  - `dovecot.service.d`: `ExecStart=` emptied and set to `/usr/sbin/dovecot -F -c
    /etc/dovecot/server-panel/dovecot.conf`; `ExecReload=` to `/usr/bin/doveadm -c <that file> reload`;
    `ExecStop=` to `/usr/bin/doveadm -c <that file> stop`.
  - `exim4.service.d`: `ExecStartPre=` emptied (Debian's generator is not used); `ExecStart=` to `/usr/sbin/exim4
    -bdf -q1m`; `ExecReload=` to `/bin/kill -HUP $MAINPID`.
  - `spamd.service.d`: `RuntimeDirectory=server-panel-spamd`; `ExecStart=` to `/usr/sbin/spamd
    --pidfile=/run/spamd.pid --max-children=5 --username=debian-spamd --nouser-config
    --socketpath=/run/server-panel-spamd/spamd.sock --socketowner=debian-spamd --socketgroup=Debian-exim
    --socketmode=0660` (the options are in `spamd --help`).
- `systemctl enable exim4.service dovecot.service spamd.service spamassassin-maintenance.timer`, `systemctl
  restart spamd.service`, `systemctl start spamassassin-maintenance.timer`. The timer is Ubuntu's daily update of
  SpamAssassin's rules and is off as installed (seen); it needs the network.
- `systemctl restart panel-web.service`, whose start-up run writes the two configuration files and starts Exim and
  Dovecot. Until a hostname is set they stay stopped.

What Ubuntu's install leaves, seen in the container and relied on: the users `Debian-exim`, `dovecot`, `dovenull`
and `debian-spamd`; `/usr/sbin/sendmail` as a link to the setuid `exim4`; no AppArmor profile that confines Exim,
Dovecot or spamd.

### Code

- New packages: `internal/mailrules` (the rules of Names, pure; no other package of the panel in it);
  `internal/mail` (the tables, the jobs, the limits, the description of a domain for the root service, the answer
  to "whose mail", and `Send`); `internal/mailserver` (the root side: the two templates, the lookup files, the
  lines of `passwd` and `locked`, the pattern of blocked words, the message of `send_mail`; functions from values
  to bytes, with the file writing at its edge); `internal/lostpassword` (tokens and brakes).
- Dependencies point one way: `web` uses `mail` and `lostpassword`; `mail` uses `mailrules`, `accounts`, `rootapi`,
  the lock and jobs of `sites`, and reads MX records through `dns`; `rootservice` uses `rootapi`, `mailrules`,
  `mailserver` and `tlscert`; `mailserver` uses `mailrules`. `dns`, `sites`, `accounts`, `messages`, `notify`,
  `welcome` and `lostpassword` do not know `mail`: `cmd` hands them the functions they call (after a change of
  records; on suspension, limits and deletion, after `databases`; and `func(to, subject, text) error` for sending).
- `tlscert` exports its function that makes a self-signed pair. `rootapi` gains the operations and their fields.
- Tables, added by one more schema step: `mailboxes` (domain, name, size in MB, the "Not finished" mark, created);
  `mail_forwarders` (domain, name, destination); `mail_autoresponders` (domain, name, text, CC);
  `mail_vacations` (domain, name, text, start, end); `mail_domains` (domain, the catch-all's kind and address, the
  adult filter); `mail_blocks` (number, domain, kind, value); `password_resets` (the token's hash, username, end);
  `password_reset_requests` (the client's address, or the username for a mail that was sent; moment; rows older
  than an hour go when one is written). Domain and name are the key of the first four. No hash and no password
  is in any of them. The brake
  on copies is counted in memory and starts again with the panel.
- `domains` keeps its rows; a domain's mail rows go in the transaction that removes the domain's.

### Tests

- `mailrules`, table tests: each rule with its edges (lengths, first and last character, two periods, the two
  refused words, every character named as meaning something to Exim, capitals, the caps).
- `mailserver`: golden files for both configuration files, every lookup file, a domain with nothing in it (six
  empty files) and a `passwd` file; a property test
  that no value passing the rules produces a line break, a second `:` before the value, or a line that does not
  parse back to what went in; the pattern of blocked words compiled with Go's `regexp` and matched against the
  tried cases; the message of `send_mail` parsed back with `net/mail` for subjects and texts in ASCII and not.
- `rootservice` against a temporary folder and stand-in programs: every operation refuses each field that breaks
  its rule and touches nothing then; another account's domain; a pointer that is somebody's domain; a text file
  that is missing; the order of `write_mail_domain` (the six files before the line in `names`, also for an empty
  domain) and of `remove_mail_domain`, and that a second run changes nothing; a hash line of the
  wrong form; a new file has owner and mode before the rename; a failed test leaves the old configuration; the
  password in no argument and no log line; `delete_user` with and without lines; not installed.
- `mail` against a stand-in root service that refuses, fails or gives no answer at each step: the row undone or
  "Not finished" as its feature says; the counting for an account and its reseller; each cap; the catch-all's
  guard on deletes; suspend and unsuspend with their order; the start-up run; busy after the wait for the lock;
  the answer to "whose mail" for each shape of MX records.
- `lostpassword`: the same answer for every case; the token works once and for an hour; a second request ends
  the first token; the three brakes; off by the setting; sessions and trusted devices end; two-step still asked.
  After the critic: the answer is written while a stand-in root service still blocks, and before the account is
  read; a request that sends nothing, or whose send fails, leaves the older token and counts for no account; at
  the account's brake the third link still works; an unknown name and one that breaks the username rule store
  no row under the name; two addresses of one IPv6 /64 are one client; a full queue drops the request.
- Pages by milestone 1's table of role, route and target: every route without a session, at the wrong level and
  for another account's domain or name; the username always the session's.
- The container run, on the try-out image with systemd, by a script that is kept in `deploy/try-out`: everything
  marked "tried" above once more against the built panel (delivery as the account, size, sign-in over 993 and 995,
  sending with and without the right sender, the limits, forwarder, autoresponder, vacation, each block, a
  suspended domain, a deleted mailbox and domain, the panel's own mail), and what stage 1 lists as not tried.
  After the critic, each against the built panel: an account pipes 250 recipients through `sendmail -bs` and 200
  are taken; a signed-in mailbox sends one message to 201 recipients and the last is refused; a message over a
  size block from a second machine is refused after DATA and nothing is queued; mail from a second machine to an
  autoresponder without mailbox or forwarder under each catch-all choice; a new size on 116 and then
  `GETQUOTAROOT` with no delivery in between; a domain with no mail rows takes a message for the account's own
  mailbox.

### Build order

Eight stages, each ending with build, vet, gofmt and `test -race`: (1) the install script, the unit lines and the
checks not yet tried, in the container: a sign-in without TLS from a second machine, `doveadm kick` from the
sandbox, the file `local`, the guard on `SIGNED_IN_USER`, `interface` with two addresses, `sendmail` from a real
PHP pool, the TLS pair at its path, 250 recipients through `sendmail -bs` as an account, one message to 201
recipients from a signed-in mailbox, and `send_mail` with `doveadm kick` under the root unit as it ships;
(2) `mailrules`; (3) `mailserver` with its golden files, and
`write_mail_server`; (4) `write_mail_domain`, `set_mail_password` and the other operations; (5) `mail` with 113 to
116, the limits, 079 and 082; (6) 117 to 123 and 128; (7) suspension, deletion, the start-up run and the hook from
`dns`; (8) `send_mail`, `lostpassword` and the three other uses, then the container run. A finding of stage 1
that breaks a line of this plan comes back to Chris before stage 2.

### Rules of earlier milestones that change

- Milestone 1's rule 1: the list of operations. Rule 3: `delete_user` also refuses while a domain of the account
  has mail lines. Rule 8: the routes a user reaches, and the four routes without a session. Rule 10: deleting an
  account removes its mail first. A new twin of rule 14: after any requests, the finished mailbox rows of a domain
  match the lines of its `mailboxes` file one for one, apart from the account's own.
- Milestone 2: "Automatic lost password recovery" takes effect; the copy address, the e-mail switch and the
  notification tick send mail; their "cannot send e-mail yet" lines go; the table of phrases for acting sessions
  gains this milestone's routes; the table of notices gains 13 keys.
- Milestone 3: the jobs that create, suspend and delete a domain and that add or delete a pointer get their mail
  step; 079 and 082 their links, figure and rows; the typed confirmation's sentences name mail.
- Milestone 4: `dns` calls the function `cmd` hands it after a change of a domain's records.
- Milestone 5: suspending and unsuspending an account get the mail steps after the database step and before the
  processes are ended. `end_account_processes` also ends the account's IMAP and POP3 sessions, which run as its
  uid (seen: the `dovecot/imap` process of a signed-in mailbox ran as the account).
- The rule-writer gets this list with the plan. The rules it should come back with, in Claude's words until then:
  no value an account types reaches a file Exim or Dovecot reads other than through a rule of Names; a delivery
  never runs as a user other than the one `names` gives for the domain; a mailbox of one account never reads,
  sends as or signs in as another's; a password is in no argument, log, database or answer; the reset answer is
  the same for every username and does not wait for the account to be read; no way a script hands mail to Exim
  passes the account's 200 recipients an hour.

### What later milestones hook into

- Certificates (8): the two TLS lines of each file, through `write_mail_server`; the certificate line of 115.
- Backups (9): a domain's mail is the folder `domains/<domain>/mail` and the account's own `Maildir`, both in the
  home, and the rows of this milestone's tables. As with the database users, a backup that is to bring mailboxes
  back with their passwords needs the hashes, which only the root service's `passwd` file has; how they travel is
  milestone 9's to settle.
- Usage (10): mail lies in the home and is counted with it by root; `read_mail_usage` is for the page only. The
  rows "E-mail accounts" and "E-mail forwarders" of Reseller statistics are `mail`'s counts for a reseller. What an
  account sent is in Exim's `/var/log/exim4/mainlog`, where every message names the mailbox or the uid it came
  from (seen: `A=dovecot_plain:<mailbox>`, `U=<username>`). The disk limit against deliveries, and the firewall,
  which has to let in 25, 587, 143, 993, 110 and 995, are milestone 10's.
- Monitoring (11): the Mail queue page reads `exim4 -bp` and `-bpc` as root (tried from the sandbox: `-bpc`
  printed the count); Sign-in attempts reads the failed sign-ins of Dovecot and Exim from their logs, whose exact
  lines are its to check; 113's "Last sign-in" comes with it; `exim4`, `dovecot` and `spamd` among the services.
  Until then nothing but Dovecot's own defaults, which were not looked at, slows the guessing of a mail password;
  the password rule of 12 bytes is what stands against it.

### Left out

- Mailing lists (124 to 127) and their limit: Chris's decision.
- Webmail: no program for it is in the stack. See Needs Chris.
- DKIM and DMARC. The roadmap names neither. Measured for milestone 4's question: the public half of a 2048-bit
  RSA key is 392 characters in base64, so a DKIM record fits a TXT record of 1000 bytes. Without them mail from
  the domains passes SPF only, and mail a script sends has the hostname as its envelope sender, so receivers that
  want the sender's domain to match may mark it. Chris may want this in 7 after all.
- A forwarder to a script, drawn in 119's helper: never. It would run what an account typed.
- Per-mailbox spam settings, a spam folder, refusing by score, learning: 128 draws none of them.
- A subject for autoresponders and vacation messages, and HTML in them: not drawn.
- `postmaster@` and `abuse@` are ordinary names: a domain without them and with the catch-all on "Fail" refuses
  mail for them.
- IPv6, in line with the panel's addresses.
- Sieve filters (the package comes with Dovecot and is not switched on), shared folders, aliases across domains
  other than pointers, a size limit for the account's own mailbox, mail for the hostname itself.
- A brake on wrong mail passwords and the "Last sign-in" column (11); real certificates (8); mail in backups
  (9); usage figures and the firewall (10).

### Needs Chris

- Webmail. "Open webmail" stands on 113 and 115. Roundcube is not in the decided stack (whether 26.04's archive
  has it was not looked up), and a webmail program handles every mailbox's password. This plan leaves the button
  out; both pages are true without it. Chris says whether a later milestone adds one.
- No new Go dependency and no program from outside Ubuntu 26.04's archive is planned with. The five packages of
  the install step are the ones the roadmap names, plus `dovecot-pop3d` for POP3 and `spamd`, which 26.04 ships
  apart from `spamassassin`.
- DKIM: left out as said above; one word from Chris moves it into this milestone.

### Changed after the critic (2026-12-10)

Checked on 2026-12-11 in `ubuntu:26.04` (Exim 4.99.1-1ubuntu1.7, Dovecot 2.4.2) and, for the socket, under
systemd in a container made from the try-out image. Nine findings: seven changed the plan, two are turned down
with what the trial showed.

Changed:

- 1 (high), `sendmail -bs` passed the script limit: holds. `acl_check_rcpt` now starts with the script limit for
  uids from 1000, on the count `sendmail` uses; `-bS` goes the same way. Tried: 200 of 250 taken. Sending, Names,
  stage 1, the container run and the rule-writer's list name it.
- 2 (medium), a missing lookup file stops Exim: holds. All six files of a domain are written even when empty,
  before the domain's line in `names`, and removed after it; a golden file and a test of the order.
- 4 (medium), the signed-in limit counted messages: holds by Exim's specification. `per_rcpt` is written out;
  the signed-in line with 201 recipients is a check of stage 1 and of the container run.
- 5 (medium), a size block bounced to a forged sender: holds. Mail from outside is now refused after DATA
  (`MAX_KB`, one `warn`, one `deny`; tried); the router stays for mail of this server's own senders. Sending
  says which failure messages are still written.
- 6 (medium), the reset flow: holds in all three parts. The account's brake is 3 an hour, the life of a link,
  instead of 3 in 24 hours, so nobody can be kept from their own reset; only sent mails count for it; the server
  sends at most 60 reset mails an hour; an IPv6 client is its /64; the answer is written before the account is
  read and the mail is sent after it; no row is stored under a name that is no account.
- 8 (low), 121's "Without either, senders also get a failure message.": holds, and the trial showed more than
  the finding said. With the catch-all on "Fail" mail from other servers to such an address is refused at RCPT
  and gets no reply at all. Autoresponders says so and 121's sentence is changed.
- 9 (low), `send_mail` under the unit as it ships: taken into stage 1 beside `doveadm kick`.

Turned down:

- 3 (medium), `dovecot.socket`: does not hold. Under systemd, after the install with nothing holding back the
  start of services: `dovecot.socket` was disabled and inactive, `dovecot.service` enabled and active; after
  `systemctl stop dovecot.service` a connection to port 143 was refused and started nothing. The package's
  script enables the socket only when it was enabled before, and at an upgrade its `deb-systemd-invoke restart
  dovecot.socket` answered "is a disabled or a static unit not running, not starting it". The install step
  stays as it is.
- 7 (low), the quota field in `passwd` dead or stale: does not hold. The field is what Dovecot shows, whatever
  `maildirsize` says, and without a delivery in between (see Mail accounts). The field stays; the check went
  into the container run.

## Milestone 8: certificates (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: on a server set up with the install steps, Apache answers on port 443 for every domain of an
account with the SSL limit. Such an account chooses per domain, on SSL certificates, between the server's shared
certificate, a free Let's Encrypt certificate that the panel renews by itself, a certificate it signs itself, a
certificate request for an authority to sign, and a certificate and key made elsewhere, with the authority's CA
certificates beside it. One row on Site redirection sends every visitor from http to https. The server gets a
certificate for its hostname, from Let's Encrypt as soon as that name points at the server, and SMTP, IMAP, POP3
and FTP serve it; the panel on port 2222 gets a second one for the same name with a key of its own, so that
`panel-web` never reads the key of the mail servers. FTP takes no session without TLS any more. Every private key
is made or checked by the root service, lies in files that only root and the program that serves it can read, and
is in no page, answer, log line or database row. certbot is the program that talks to Let's Encrypt and nothing
more: it runs as a user without rights in a unit of its own, is handed a certificate request, never sees a key and
never touches Apache's configuration.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- User level, for the chosen domain: SSL certificates (130), Create a certificate (131), Certificate request (132),
  Paste a certificate and key (133), CA root certificate (134).
- Added to earlier pages: the link "SSL certificates" under "Advanced tools" on the user home (079), for an account
  with the SSL limit; the tick "Request a Let's Encrypt certificate" with its helper on 081, for such an account,
  the address in the helper being the account's; the row `http://*` to `https://*` on 138; the step "Request
  certificate from Let's Encrypt" on 035 and the entries "Renew certificate for <name>" started by "Panel" on 034;
  the toast of 150 ("example.org is online", "The certificate was issued and the site answers on HTTPS.", "Open the
  site") as the notice after 081 when the certificate was issued.
- Not drawn, Claude's choice: on Administrator settings (023), under "Server's hostname", one line about the
  server's certificate and the button "Request a certificate now" (see The server's certificate). 023 draws nothing
  about certificates, and without the line an admin cannot see why the panel still warns.
- Left out of these pages:
  - 132: "Copy to clipboard", as 035's "Copy" in milestone 3: the text can be selected.
  - The Certificates page at Admin level (057) and the alerts about certificates: milestone 11.
- Kept as drawn: every title, label, helper and button not named here; the breadcrumb "User level > example.com >
  SSL certificates > page".
- Differs from the drawing on purpose:
  - 130: the card "Current certificate" shows what the domain serves on port 443 at that moment, the server's
    certificate included. "Status" has four labels beside the drawn "Valid" (see SSL certificates). "Renew now"
    stands there only for a Let's Encrypt certificate. Lines the drawing lacks: under the first choice, while the
    domain has a certificate of its own, "This removes the certificate now in use and its key from the server."; a
    line about a waiting certificate request with links to 132 and 133; a line "Not covered: ..." with the names
    the certificate lacks, ending "These names are not sent to https." while the domain has the row of 138; after a
    failed request to Let's Encrypt the reason and certbot's last lines.
  - 131: while a request waits, the line "This replaces the request of <day>. A certificate signed for that one can
    then no longer be used."
  - 132: the second sentence reads "Paste the signed certificate they return on Paste a certificate and key. The
    key stays on this server and is not shown." The drawn one, "under the key on the previous page", cannot hold:
    no page shows a key.
  - 133: while a request waits, a second line "For the request of <day>, paste the certificate alone." After a
    refused paste the box is empty again.
  - 134: the box holds the CA certificates in use. For a domain without a pasted certificate the form is not
    offered and a line says that a CA certificate belongs to a pasted certificate.
  - 081: the tick does its work after the domain is finished, as an Activity entry of its own. 035 draws the step
    between "Write web server configuration" and "Reload web server"; there a failed request would leave the domain
    "Not finished", and a domain whose DNS is not ready yet must still be created.
  - 115: milestone 7's line "Certificate" goes, and "Incoming mail server" and "Outgoing mail server" name the
    server's hostname, the one name the certificate carries (drawn: `mail.example.com`; see The panel, mail and
    FTP, and Needs Chris).
  - 138: the path `http://*` is taken only together with the destination `https://*`.

### Routes

Every route below needs a session at User level whose account has the SSL limit (milestone 1's tick; 082's row
"Secure socket layer (SSL)"); without it 403. `{domain}` is as in milestone 3, and for a domain that is "Not
finished" every POST is refused with 422.

- Under `/user/domains/{domain}`: GET and POST `/ssl` (130; the POST saves the choice); POST `/ssl/renew`; GET and
  POST `/ssl/create` (131; `?kind=self-signed` or `?kind=request` picks the choice, anything else the first); GET
  `/ssl/request` (132; 404 while no request waits); GET and POST `/ssl/paste` (133); GET and POST `/ssl/ca` (134).
- Admin level: POST `/admin/settings/certificate`.
- 081's tick is the field `certificate` of milestone 3's POST `/user/domains/add`; 138's row goes through milestone
  3's `/redirects/add` and `/redirects/delete`.
- No route answers with a private key, and none takes a file name or a path. The answer to a POST of `/ssl/paste`,
  refused or not, never holds the text that was sent.
- Every POST route gets its phrase in milestone 2's table for acting sessions, and the table of notices gets the
  keys of this milestone. Status codes are milestone 3's, the 503 with `Retry-After: 10` included.

### Names, numbers and where things live

Each is stated here once; the rest of the plan uses the words.

- The names of a domain: the names its file answers on (milestone 3). "Points at this server" is milestone 3's
  check with its 2 seconds and its 60 seconds of memory: one of the name's IPv4 addresses in public DNS is the
  account's address. For the hostname it is: one of them is an address of milestone 3's address list.
- A key the panel makes is ECDSA P-256. A certificate the panel signs itself is valid from one hour before it is
  made until 365 days after, has a random 128-bit serial and is for server authentication only, as milestone 2's.
- The store, readable by root only: `/etc/server-panel/certificates` (root, 0700) with `server/pair.pem`,
  `panel/pair.pem` and, per domain with something of its own, the folder `sites/<domain>/` holding `pair.pem` (what
  the domain serves), and while a request waits `request-key.pem` and `request.pem`. Every file is root's with mode
  0600.
- Two pairs carry the hostname, each with a key of its own. "The server's pair" is `server/pair.pem`: Apache's
  default sites, the sites that chose the server's certificate, the mail servers and FTP serve it. "The panel's
  pair" is `panel/pair.pem`: `panel-web` serves it on port 2222 and nothing else does. A pair is "due" when it does
  not cover the hostname, signed itself, or is within 30 days of its end.
- A pair file holds, in this order, the key as one `PRIVATE KEY` block (PKCS#8), the certificate, and the CA
  certificates that belong to it, each as a `CERTIFICATE` block. The root service writes it from the parsed values,
  never from text it was sent, as a new file beside the old one, and renames it; it does so only after the whole
  text loads with `tls.X509KeyPair`. So a pair file in the store is at every moment one that loads.
- The copies each service reads, all written by the root service. From the panel's pair:
  `/etc/server-panel/panel-tls/pair.pem` (folder root and group `panel`, 0750; file the same, 0640) for
  `panel-web`. From the server's pair: milestone 7's `/etc/exim4/server-panel/tls/cert.pem` (the certificate and
  its CA certificates) and `key.pem`, with milestone 7's owners and modes, for Exim and Dovecot;
  `/etc/proftpd/server-panel/tls/pair.pem` (folder root 0700, file 0600) and `chain.pem` (0644) for ProFTPD. Apache
  reads `server/pair.pem` itself.
- certbot's own places: the user and group `panel-acme`; `/etc/server-panel/acme/cli.ini` (root, 0644);
  `/var/lib/server-panel-acme` (root, 0755) with `config` and `work` (`panel-acme`, 0700),
  `webroot/.well-known/acme-challenge` (`panel-acme`, 0755 all the way) and `request` (root, group `panel-acme`,
  0750) holding `request.pem` (root, group `panel-acme`, 0640), `out` (the same owners, 0770) and `output`;
  `/var/log/server-panel-acme` (`panel-acme`, 0700); the unit `server-panel-acme.service`;
  `/etc/apache2/conf-available/server-panel-acme.conf`.
- "The challenge path" is `/.well-known/acme-challenge/`; "the look-ahead" is the text
  `(?!/\.well-known/acme-challenge/)`.
- Sizes: the text pasted on 133 at most 16384 bytes; the text on 134 at most 32768 bytes and 1 to 8 certificates; a
  certificate that is stored has at most 300 DNS names; a file certbot hands back at most 65536 bytes and 1 to 9
  certificates. A field of 131 is at most 64 bytes (the bound X.520 gives an organisation's name).
- A pasted key is RSA of 2048 to 4096 bits or ECDSA on P-256 or P-384.
- Let's Encrypt: at most 100 names in one certificate (its own bound, see Checked); a certificate is renewed from
  30 days before its end (057's sentence); the panel looks once an hour and renews at most 20 certificates per
  look; one try by the panel per certificate per 24 hours; at most 5 requests started by a person per domain, and
  the same for the server, in 7 days; at most 10 requests started by people for all the domains of one account in
  an hour; the root service starts certbot at most 60 times in an hour for sites and, counted apart, at most 6
  times for the hostname.
- Waiting: the unit gives certbot 180 seconds; the root service gives `systemctl start` 200; `panel-web` waits 230
  for the two operations that start it. Every other program and operation keeps milestone 3's 60 and 90.
- What a certificate is called on a page (its "facts"), worked out by the root service: the SHA-256 of the
  certificate as 64 hex digits; "issued by", the first organisation of the issuer or else its common name or else
  `unknown`, cut to 80 bytes, every byte outside 0x20 to 0x7E written `?`; its DNS names, lower-cased, each a
  hostname or `*.` and a hostname (a certificate with any other DNS name is not stored); the two moments of its
  validity; whether it signed itself; how many CA certificates lie with it.
- A day is written as drawn, "14 February 2027, in 66 days", in the server's time zone: whole days until the end,
  "today" under one day, "3 days ago" after it.

### Private keys

This is the rule the rest hangs on, in one place:

- A key comes into being in two ways only: the root service makes it (`crypto/ecdsa`, `crypto/rand`), or an account
  pastes it once on 133. A pasted key crosses `panel-web` on its way in, inside the one request that carries it to
  the root service, and is kept nowhere there: not in the database, not in the session, not in a log line, not in
  the form that is shown again.
- No operation of the root service answers with a key or with any part of one, and none copies a key to a place a
  field names. The places are the fixed ones under Names; the only part of a path that comes from a request is a
  domain, after its rule and after the record says whose it is.
- A key is readable by root, and beside root only by the group of the one program that must read it as itself:
  `panel` for the panel's copy, `Debian-exim` for the mail copy (milestone 7's mode). The key `panel` can read is
  the panel's pair's and is served by `panel-web` alone; no key that another service serves, and no key of a site,
  is readable by `panel`. Apache, Dovecot and ProFTPD read theirs as root (Apache tried with a file and folder only
  root can read; ProFTPD tried with the folder 0700 and the file 0600 planned here, see Checked).
- A key that is no longer chosen is removed: the pair of a domain that goes back to the server's certificate, the
  key of a request that is replaced, everything of a domain that is deleted.
- certbot never holds a key of a site, of the server or of the panel. What it holds is the key of the Let's Encrypt
  account, in `config`, and the right to write the challenge folder.
- What this does not close is said under Known limits: whoever takes over `panel-web` reads keys pasted from then
  on, holds the panel's own key and can store a pair of his own for a domain; whoever takes over `panel-acme` can
  get certificates for names of this server with a key of his own; Exim's group reads the server's key.

### The server's certificate

- There is always a server's pair and a panel's pair (see Names). `keep_server_certificate`, sent with the hostname
  (empty while none is set), does this for each of the two: it leaves a pair alone that covers the hostname and has
  not ended, unless it signed itself and ends within 30 days. In every other case it makes a self-signed pair for
  the hostname, or for `default.invalid` while there is none. It then hands the pairs to the services (see The
  panel, mail and FTP).
- Why two: `panel-web` has to read the key it serves, and it is the program that takes every request from outside.
  With one key for all, whoever takes it over would hold the key of SMTP, IMAP, POP3 and FTP and could stand in for
  them towards mail programs. The price is a second certificate for the same name at every issue and renewal, 2 of
  Let's Encrypt's 5 for the same names in 7 days (see Needs Chris).
- It is sent when `panel-web` starts, before milestone 3's start-up run, as the entry "Bring the certificates in
  step" started by "Panel"; when the hostname is saved; and once a day.
- Let's Encrypt is asked for the hostname by `request_server_certificate` when all of this holds: a hostname is
  set; it points at this server; one of the two pairs is due; the panel has not tried in the last 24 hours. The
  hourly look checks it, and so does the save of a new hostname, right after the save.
- A try asks for each pair that is due, the server's first, each with a key of its own and in a run of certbot of
  its own, and never for a pair that is not due. So the hostname costs two certificates per renewal and no more,
  whoever starts the try. When one run fails the other pair stays as stored, and the next try asks for the one
  that is still due.
- The button "Request a certificate now" on Administrator settings asks at once, under the brake of 5 in 7 days. It
  is refused, with its reason beside the button, while no hostname is set ("Set the server's hostname first."),
  while the name does not point here ("web-01.example.net does not point at this server."), while neither pair is
  due ("The certificate is from Let's Encrypt and not due for renewal yet."), and at the brake.
- The line on Administrator settings reads "Certificate: Let's Encrypt, ends 14 February 2027, in 66 days." or
  "Certificate: signed by this server, so browsers and mail programs warn. Let's Encrypt is asked once
  web-01.example.net points at this server." It describes the panel's pair; while the server's pair is in another
  state a second line "Mail, FTP and the default site: ..." follows with the same words. After a failed try the
  page adds "Last try, <moment>: Let's Encrypt did not issue the certificate; see Activity."
- Each try is an Activity entry "Request certificate for <hostname>", or "Renew certificate for <hostname>" when a
  Let's Encrypt pair is replaced, for "Server", with the steps: check that the name points at this server; request
  certificate from Let's Encrypt (one `request_server_certificate` per pair that is due); reload web server. The
  services other than Apache are reloaded by the root service inside the second step.
- A changed hostname: neither pair covers it any more, so the save's `keep_server_certificate` makes two
  self-signed pairs for the new name, and the try that follows the save replaces them when the name points here.
  The previous hostname is in no pair of the server or the panel; milestone 2's own self-signed pair, which names
  both, answers for it on port 2222.
- The server's pair is for the hostname alone. A site that uses "the server's certificate" therefore serves a
  certificate for another name, and every browser says so; that is what the shared certificate of the roadmap can
  be without a name per site.

### Sites on port 443

- A domain is served on 443 when its account has the SSL limit and the server has `mod_ssl` (the install step of
  this milestone has run). Then every site of its file is written twice: the site of milestone 3 on `<address>:80`,
  and after it the same lines on `<address>:443` with two more, `SSLEngine on` and `SSLCertificateFile <pair>`.
  `<pair>` is `/etc/server-panel/certificates/server/pair.pem`, or
  `/etc/server-panel/certificates/sites/<domain>/pair.pem` when the domain has a certificate of its own. Subdomain
  sites and pointer sites use the domain's pair. Both sites of a pair write to the same two logs.
- One file is named and no `SSLCertificateKeyFile` and no chain line: Apache takes key, certificate and CA
  certificates from the one file (tried), so a renewal is one rename and the three can never be out of step.
- The same folder is served on both ports, `public_html`. The folder `private_html` that milestones 5 and 3 name
  for this milestone is not made: 130 draws no choice between two folders, and a second folder is a second site to
  keep apart.
- The site of a pointer that is no alias redirects on 443 to `https://<domain>/` and on 80 to `http://<domain>/`,
  each with the path. A suspended domain answers 503 on both ports.
- Without the SSL limit, or without `mod_ssl`, the file holds milestone 3's sites and nothing for 443. An account
  that loses the limit keeps its rows and its pair in the store, unserved and not renewed; with the limit back they
  are served again.
- The default sites get a twin as well: `<VirtualHost *:443>` and one per address, with `ServerName` as on port 80,
  `SSLEngine on`, the server's pair and the same 404. A name that has no site on 443 (an account without the limit,
  a name nobody has) therefore gets the server's certificate and 404 (tried), and not whichever account's site
  stands first for that address.
- TLS settings are those of Ubuntu's `mods-available/ssl.conf` as shipped: `SSLProtocol all -SSLv2 -SSLv3 -TLSv1
  -TLSv1.1`, `SSLCipherSuite HIGH:!aNULL`, `SSLSessionTickets off` (read in the container; tried: TLS 1.1 refused,
  1.2 and 1.3 served). The panel writes none of its own.
- What the test before a reload is worth here, tried: `apache2ctl configtest` catches a pair file that is missing
  or empty and does not catch a key that does not fit its certificate ("Syntax OK"), and the reload that follows
  then stops Apache for every site ("AH02565: Certificate and private key ... do not match", "AH00020:
  Configuration Failed, exiting"). Hence the rule under Names that only a pair that loads is ever renamed into the
  store, and a second look in `reload_web_server` (see The root service).

### SSL certificates (130): the five choices

- The card "Current certificate" shows the facts of the pair the domain serves on 443: "Status", "Issued by",
  "Covers" (the first 10 names, then "and N more"), "Expires". "Issued by" is the fact of that name, or "This
  server" for a pair the panel signed.
- "Status" is the first of these that holds: "Expired" (red; the end has passed); "Renewal failed" (red; a Let's
  Encrypt certificate whose last try failed); "Wrong name" (orange; the certificate does not cover the domain
  itself, which is always so with the server's certificate); "Self-signed" (orange; it signed itself); "Valid"
  (green).
- The choice that is marked when the page opens is the one in use: the server's certificate for a domain without a
  pair of its own, else by where the pair came from: Let's Encrypt, self-signed, or pasted (also for a pair that
  came from a request).
- "Save" with "Use the server's certificate": refused while the domain has the row `http://*` ("Remove the redirect
  from http to https first."). Else the site is written with the server's pair and the web server reloaded; after
  that `remove_certificate` takes the domain's pair out of the store. A waiting request stays.
- "Save" with "Get a free Let's Encrypt certificate and renew it automatically" runs the job of Let's Encrypt
  below, also when the domain already has such a certificate.
- "Save" with one of the last three leads to 131 with that choice marked, or to 133, and changes nothing. A choice
  takes the place of the one in use only when its pair is in the store; until then the domain serves what it
  served.
- "Renew now" runs the same job as the second choice.
- "Paste a CA root certificate" leads to 134.
- Every change that reaches the server is an Activity entry with steps, for the account: "Request certificate for
  <domain>", "Renew certificate for <domain>", "Create certificate for <domain>", "Create certificate request for
  <domain>", "Store certificate for <domain>", "Store CA certificates for <domain>", "Use the server's certificate
  for <domain>".
- A change of pair for a domain is: the storing operation; then, when the site file must name another pair or the
  domain has the row of 138 (the names the new pair covers decide which names are redirected), milestone 3's
  writing of the site; then the reload. These last two run under the lock of `sites`. When the root service refuses
  the storing, nothing has changed and the form shows its reason. When the reload's test fails after a pair was
  stored, milestone 3's sentence is shown, the site file is put back by milestone 3's rule, and the new pair stays
  in the store: the rows describe the store, and Apache takes the pair at its next reload that passes.

### A self-signed certificate and a certificate request (131, 132)

- The fields: "2-letter country code", two letters A to Z, small ones made capital; "State / province", "City" and
  "Company", each 1 to 64 bytes by milestone 2's rule for a one-line text; "Company division", 0 to 64 bytes by the
  same rule; "Common name", one of the names of the domain and at most 64 bytes, filled in with `www.` and the
  domain as drawn; "E-mail", an outside address by milestone 7's rule. They become the subject of the certificate
  or of the request and nothing else: no file name, no command, no line of a configuration file.
- "Your own self-signed certificate": `make_self_signed_certificate` makes a key and a certificate with that
  subject for every name of the domain, stores the pair, and the site is written and reloaded. The certificate is
  not renewed by the panel; at its end 130 says "Expired" and the account makes another.
- "A certificate request": `make_certificate_request` makes a key and a request (PKCS#10) with that subject and the
  common name as its one DNS name, and stores both in the domain's folder, in place of a request that waited.
  Nothing the domain serves changes. The page that follows is 132 with the request's text; the text is public, is
  kept in the panel's row with the day it was made, and can be opened again from 130 for as long as the request
  waits.
- The e-mail address is written into the subject as `emailAddress` (1.2.840.113549.1.9.1) with the IA5String type,
  through `pkix.Name.ExtraNames` (tried: `openssl req` read the request back with all seven fields, and its own
  signature checked).
- A request waits until a certificate for its key is pasted, until another request replaces it, or until the domain
  is deleted. It has no end date of its own.

### Pasting a certificate and key (133)

- The text is read with `encoding/pem`. Between and around the blocks only spaces, tabs and line ends may stand.
  Every block must be of one of the types `PRIVATE KEY`, `RSA PRIVATE KEY`, `EC PRIVATE KEY`, `CERTIFICATE` and `EC
  PARAMETERS`; the last is skipped (`openssl ecparam -genkey` writes one before the key). A block with headers and
  the type `ENCRYPTED PRIVATE KEY` are refused with "The key is protected by a passphrase. Take the passphrase off
  first."
- Taken are exactly two shapes. One key and one certificate, in either order: the pasted pair. Or one certificate
  alone while a request waits, when its public key is the one of the request: the pair is the request's key and
  that certificate, and the request is gone from the store and from the row once the pair is stored.
- The key must parse (`x509.ParsePKCS8PrivateKey`, `ParsePKCS1PrivateKey`, `ParseECPrivateKey` by block type) and
  be of a kind and size under Names. The certificate must parse, its public key must be the key's, the moment must
  lie within its validity by the root service's clock, its DNS names must pass the rule of the facts, and it must
  cover at least one name of the domain (`VerifyHostname`, so a certificate for `*.example.com` covers
  `www.example.com`).
- Whether a known authority signed the certificate is not checked: the root service has no network and an authority
  of the account's own is the account's business. A certificate that signed itself is taken and labelled
  "Self-signed".
- Each refusal has one fixed sentence at the box ("Paste one private key and one certificate.", "The key does not
  belong to the certificate.", "The certificate ended on <day>.", "The certificate is for none of this domain's
  names.", and so on). None quotes the pasted text.
- CA certificates that lay with the old pair stay with the new one when the first of them signed the new
  certificate; otherwise they are dropped and the notice says "Stored. Paste the CA certificate again if the
  authority gave you one."
- `panel-web` checks the text with the same functions first, for the sentence at the box, and hands it to
  `store_certificate`, which checks all of it again.

### The CA root certificate (134)

- CA certificates belong to a pasted pair. For any other domain the page shows no form (see Pages) and the POST is
  refused with 422.
- Ticked with a text: the text is read as on 133 and may hold `CERTIFICATE` blocks only. Each must parse, be a CA
  certificate (`IsCA`) and be within its validity. The root service puts them in order: first the one that signed
  the site's certificate, then the one that signed that one, and so on (`CheckSignatureFrom`). A certificate that
  finds no place in that row refuses the paste ("... does not belong to this certificate."); so does a row that
  does not start at the site's certificate.
- Not ticked: the CA certificates are removed and the text is ignored. Ticked with an empty box is refused.
- Either way `store_ca_certificates` writes the pair file anew with the same key and certificate, and the web
  server is reloaded.
- The box is filled from `read_certificate`, which answers the CA certificates as text; they are public.

### Let's Encrypt: how a name is proved

- By HTTP on port 80 (HTTP-01), with certbot's `webroot` way: certbot writes a file into one folder, and Let's
  Encrypt fetches it from `http://<name>/.well-known/acme-challenge/<token>` for every name of the request.
- That folder is one for the whole server, `/var/lib/server-panel-acme/webroot`, outside every home. The install
  step writes one file of Apache's server configuration and enables it:

```
Alias /.well-known/acme-challenge/ /var/lib/server-panel-acme/webroot/.well-known/acme-challenge/
<Directory /var/lib/server-panel-acme/webroot/.well-known/acme-challenge>
    Options None
    AllowOverride None
    ForceType text/plain
    Require all granted
</Directory>
```

- The roadmap's words are "the web folder of the site through Apache". Claude's choice is this one folder, reached
  through Apache under every site's name, for three reasons. A file written into `public_html` by anyone but the
  account follows the links the account put there, or has to go through the account-work copy once per name. What a
  site does with its own paths (a redirect of `/`, a protected folder, a suspension, a `.htaccess`) would stand
  between Let's Encrypt and the file. And the hostname has no site folder at all. See Needs Chris.
- So that no redirect of a site can take the challenge path before the alias does, every redirect the root service
  writes leaves that path alone: each pattern of a `RedirectMatch` begins `^(?!/\.well-known/acme-challenge/)`
  where milestone 3's began `^`; a suspended site has `RedirectMatch 503 "^(?!/\.well-known/acme-challenge/)"` in
  place of `Redirect 503 /`; a pointer that is no alias has `RedirectMatch 301
  "^(?!/\.well-known/acme-challenge/)/(.*)$" "http://<domain>/$1"`; the default sites have `RedirectMatch 404
  "^(?!/\.well-known/acme-challenge/)"`. The redirect to HTTPS leaves it alone as well (see there).
- Tried with these lines: the file answered 200 as `text/plain` under a site whose `/` is redirected, its `www.`
  name, a subdomain behind a password, a pointer that redirects, a suspended site and a name without a site; every
  other path of each still gave its 301, 401, 503 or 404; a `.htaccess` in the site's folder with a `RedirectMatch`
  of `^/` did not reach it; `/.well-known/acme-challengeX/` was redirected as before; a listing of the folder 403,
  a path with `..` 400.
- So an account cannot keep the panel from proving a name of its site, and cannot answer a challenge itself either:
  what lies under that path in its `public_html` is not served. No account, and no site's PHP, can write to the
  shared folder; only `panel-acme` can.
- Left out: the proof through DNS, and with it certificates for `*.<domain>`. Milestone 4's hook for the TXT record
  stays unused.

### Let's Encrypt: the job, the brakes and renewal

- The names asked for: of the names of the domain, those that point at this server at that moment, in the order
  domain, `www.` and the domain, subdomains, pointers; the first 100. The domain itself must be among them; when it
  is not, the job ends at its first step with "example.com does not point at 203.0.113.11, so Let's Encrypt cannot
  check it." The names left out are written to the entry's output and shown on 130 as "Not covered". One name that
  fails at Let's Encrypt fails the whole request (certbot's `--allow-subset-of-names` "cannot be used with --csr"),
  which is why names that do not point here are left out beforehand.
- The steps of the job, for "Save", "Renew now", 081's tick and the panel's own renewals: check which names point
  at this server (in `panel-web`); request certificate from Let's Encrypt (`request_certificate`, output
  "requesting certificate for example.org, www.example.org" as drawn); write web server configuration; reload web
  server.
- `request_certificate` makes a new key every time, also for a renewal, and a request with no subject and the names
  as its DNS names; certbot gets the request and hands back the certificate with its CA certificates; the root
  service takes them only when they fit the key and the names (see The root service) and stores the pair. A failed
  try changes nothing: the domain serves what it served.
- One job of this kind runs at a time, under a lock of `certificates` of its own, and a request waits for it by
  milestone 3's rule (10 seconds, then 503). The lock of `sites` is taken only for the last two steps, so a slow
  answer from Let's Encrypt does not hold up the other changes of the server. The domain may change in between; the
  root service looks at the site file again before it stores.
- The brake on people: the 6th request for one domain within 7 days, counted from the tries that "Save", "Renew
  now" and 081's tick started, is refused before anything is sent: "Let's Encrypt was asked 5 times for example.com
  in the last 7 days. Try again on <day>." The number is Let's Encrypt's own bound of 5 certificates for the same
  names in 7 days.
- A second brake on people, per account: the 11th such request within an hour for the domains of one account is
  refused the same way ("Let's Encrypt was asked 10 times for this account in the last hour. Try again at
  <time>."). Without it one account with a dozen domains could spend the root service's 60 for everyone.
- What counts for the two brakes on people: a try for which `request_certificate` was sent to the root service and
  not answered `too_many` or `unreachable`. A request that ends before that (the domain does not point here, a
  brake, the lock still busy after the wait) starts no certbot and counts for nothing.
- The brake in the root service: the 61st start of certbot for a site within an hour answers `too_many`, whoever
  asked. The runs for the hostname are counted apart, at most 6 in an hour, so no account can use up the
  hostname's. Both are counted in memory and bound what a `panel-web` that was taken over can spend of the server's
  account at Let's Encrypt (300 new orders in 3 hours; 66 an hour is 198). A renewal by the look that is answered
  `too_many` is not a try: the next look takes it up again.
- When the server has no certbot the operation answers `unreachable` and the page says "Let's Encrypt is not set up
  on this server."
- 081's tick: after the domain's own job ended well, the job above runs as a second entry. Issued: the notice of
  150 with a link to `https://<domain>/`. Not issued: the domain is finished and serves the server's certificate,
  and the notice reads "example.org was added. The certificate was not issued; SSL certificates says why." The tick
  is not shown to an account without the SSL limit.
- What the account sees of a failure: on 130, "Let's Encrypt did not issue the certificate." and under it the last
  lines of certbot's output, by milestone 3's bound of 40 lines of 400 bytes, with every byte outside 0x20 to 0x7E
  written `?`, escaped like every text. That output names the names of this request and what Let's Encrypt found
  under them and nothing of another account, which is why it may be shown here while the web server's test output
  may not.
- Renewal, by the panel's hourly look: every Let's Encrypt certificate that is served, of a domain that is not
  served as suspended, with 30 days or less to its end, for which the panel has not tried in the last 24 hours;
  soonest end first, at most 20 per look, one after the other, the lock taken and given back for each. A look
  starts only when the one before has ended.
- A renewal asks for the names as they are at that moment, so a subdomain added since then comes in and a pointer
  that left drops out.
- When the domain itself no longer points here the look writes no Activity entry and sends nothing to Let's
  Encrypt: it notes the try and the sentence above on the row, 130 says "Renewal failed", and the next day it looks
  again. A domain that moved away thus costs one DNS question a day and no line in Activity.
- A certificate is not revoked at Let's Encrypt when it is replaced or its domain deleted; its key is removed.

### The redirect to HTTPS (138)

- The row is the path `http://*` with the destination `https://*`, exactly those two texts, and 301 or 302. Either
  text with anything else beside it is refused by milestone 3's rules, which they do not pass. The row is listed
  and deleted with the others and counts against the cap of 50.
- Adding it is refused while the domain is not served on 443 ("This account has no SSL.") and while it uses the
  server's certificate ("Choose a certificate for this domain first."): the server's certificate is for another
  name, and the redirect would put a warning in front of every visitor.
- With the row, each site of the domain on port 80 (the domain's and every subdomain's, not a pointer's own site)
  is written for the names the stored pair covers (`VerifyHostname` per name, by the root service in `write_site`,
  whatever `panel-web` sent). For those names it keeps its `DocumentRoot` and its logs and has in place of
  everything else:

```
    <LocationMatch "^/(?!\.well-known/acme-challenge/)">
        Redirect <301|302> "https://%{SERVER_NAME}%{REQUEST_URI}"
    </LocationMatch>
```

- Tried: `http://example.test/a/b?x=1&y=2` went to `https://example.test/a/b?x=1&y=2`, a request for the `www.`
  name stayed on that name, `Host: WWW.Example.Test:80` went to `https://www.example.test/...` without the port,
  and the challenge file still answered 200. `%{SERVER_NAME}` is the name the visitor asked for, which is one of
  the site's names, since Apache chose the site by it.
- A name of such a site that the pair does not cover (a subdomain added after the certificate was issued, a `www.`
  name a pasted certificate lacks, a name that was left out because it did not point here) is never redirected: it
  would land on a certificate for other names. The names of a site that are not covered get a second site on port
  80 behind the first, with the first of them as `ServerName`, whole as milestone 3 writes it and with the same
  logs; a site with no covered name is written whole and without the block. Tried: of four names of one folder the
  two in the first site went to https, a protected folder included (301, no 401 first), the two in the second were
  served on http with the folder's 401, and the challenge file answered 200 under all four. 130 names them under
  "Not covered". They join the redirect when a pair that covers them is stored, which is why every stored pair of a
  domain with the row writes the site anew.
- The other rows of the domain work on port 443, where the site is whole.
- The row is written only while the domain is served on 443 with a pair of its own; for an account that lost the
  SSL limit it stays in the list and does nothing.
- No `Strict-Transport-Security` header is sent, by milestone 2's reasoning: it would bind every port of the name
  and outlive the account's choice.

### The panel, mail and FTP

- Handing the two pairs to the services is part of `keep_server_certificate` and `request_server_certificate`: the
  panel's pair goes to `panel-tls` and nowhere else, the server's pair to the mail and FTP places and never to
  `panel-tls`. For each place under Names whose folder exists the root service writes the files when their content
  differs, each as a new file with its owner and mode and then renamed, and then runs `/usr/bin/systemctl
  try-reload-or-restart` for `exim4.service` and `dovecot.service` when the mail files changed and for
  `proftpd.service` when the FTP files changed (tried: exit 0 for a running and for a stopped unit, and the stopped
  one stays stopped). Apache is reloaded by the job's own step.
- The panel on port 2222: `tlscert` gains a third pair, `/etc/server-panel/panel-tls/pair.pem` (the copy of the
  panel's pair, whose key no other service has), read at start, after a job for the server's certificate and once
  a day. Per connection the order is: the owner's pair of milestone 2, then this one, then the self-signed one, and
  a pair is used only when it loaded, is valid at that moment and covers the name the client asks for. So the
  hand-put pair keeps its place, `localhost` keeps the self-signed one, and a pair that ran out steps aside without
  a restart. The root service writes into a folder that is root's; `panel-web` only reads it, and nothing is
  written into `/var/lib/server-panel` by root.
- Mail: milestone 7's two files now come from the server's pair, `cert.pem` holding the certificate and its CA
  certificates. `write_mail_server` no longer makes a pair; it answers `missing` when the two files are not there.
  Tried: Exim on a STARTTLS port and Dovecot on 993 both sent the certificate and its CA certificate from that one
  file; Exim served a pair that was renamed into place within 6 seconds by itself and Dovecot after its reload;
  neither `doveconf` nor Dovecot's reload notices a key that does not fit (993 then fails), so here too only a pair
  that loads is written.
- Ports 143 and 110 stay open, which milestone 7 left to this plan: Dovecot's `ssl = required` already refuses a
  sign-in there before STARTTLS, and closing them is the firewall's page (10).
- The mail servers show the hostname's certificate under every name. A mail program set to `mail.<domain>` would
  warn about the name, so 115 gives the hostname. Milestone 7 expected "a certificate per name the mail programs
  use"; that needs a certificate choice by name in Exim and in Dovecot and a key per domain that `Debian-exim` can
  read, and is left out (see Needs Chris).
- FTP: the template of milestone 5 gains `LoadModule mod_tls.c` and, inside `<Global>`:

```
  TLSEngine on
  TLSProtocol TLSv1.2 TLSv1.3
  TLSECCertificateFile /etc/proftpd/server-panel/tls/pair.pem
  TLSECCertificateKeyFile /etc/proftpd/server-panel/tls/pair.pem
  TLSCertificateChainFile /etc/proftpd/server-panel/tls/chain.pem
  TLSRequired on
  TLSLog /var/log/proftpd/tls.log
```

- `TLSRequired on` holds for every session, the anonymous ones included: FTP on port 21 with `AUTH TLS` first, for
  the sign-in and for the data. Tried: `USER` before TLS is answered "550 SSL/TLS required on the control channel"
  for an FTP account and for `anonymous`; with TLS an account signed in, downloaded and uploaded, and `anonymous`
  downloaded; `PROT C` after the sign-in is answered 534 and a data connection without TLS gets no file; TLS 1.1 is
  refused.
- Why not plain FTP for anonymous visitors only: the one way ProFTPD has for it, `TLSOptions AllowPerUser` with
  `TLSRequired off` inside `<Anonymous>`, cannot stand beside `TLSRequired on` ("cannot enforce both ... at the
  same time"; tried: the test passed with exit 0 and the server did not come up), and it decides after the password
  has crossed. See Needs Chris.
- The `EC` directives are the right ones because the server's key is always the panel's own P-256 key (tried:
  `TLSRSACertificateFile` with such a pair only warns and the test still passes). `chain.pem` holds the CA
  certificates of the server's pair, or the certificate itself while it has none: the line can then stay in the
  template whatever the pair is (tried: with the CA certificate in it the server sent both; with the self-signed
  certificate in it the server sent the one and a client that trusts it signed in; with an empty file the test
  prints an error and still exits 0, so it is never empty). The chain file lies under `/etc/proftpd` because
  ProFTPD refused one under `/var/lib` ("Permission denied", exit 1 from the test), as milestone 5 found for other
  paths outside its AppArmor profile.
- The certificate FTP shows is the hostname's as well; an FTP program that connects to a domain's name warns about
  the name.
- `write_ftp_server` runs milestone 5's test as before, which fails when the pair file is missing or is no key
  (tried: exit 1).

### The root service

Its request form, "a panel account", "the domain is the account's" (the record), its way of running programs, its
staged files and its error codes (`invalid`, `exists`, `missing`, `too_many`, `unreachable`, `failed`) are those of
milestones 3 and 7. Every field is checked again with the functions of `certrules` and `siterules` before anything
is touched. The log line of an operation names the operation, the account, the domain and the outcome, and never
the field `text`.

How it grows:

- The store and `/etc/server-panel/panel-tls` are made by the root service when they are missing. So a server
  without this milestone's install step still has its self-signed pairs, one for the panel's copy and one for
  mail, as before; it has no site on 443, no Let's Encrypt and no TLS for FTP.
- No value of a request reaches a command line in this milestone. The two programs it starts have fixed arguments.
  The names of a certificate travel inside the request file (DER), each after the hostname rule.
- "Let's Encrypt is installed" means: `/usr/bin/certbot`, `/etc/server-panel/acme/cli.ini`, the unit file
  `/etc/systemd/system/server-panel-acme.service` and the folder `/var/lib/server-panel-acme/request` are there.
  "`mod_ssl` is there" means: `/etc/apache2/mods-enabled/ssl.load` is.
- "The lines of the domain's site file" are the `ServerName` and `ServerAlias` lines of
  `sites-available/panel-<domain>.conf` as the file is at that moment, which the root service wrote from its own
  template. An account gets a certificate through the panel only for names that stand there, whatever `panel-web`
  sent.
- Starting certbot: the root service removes everything in `request/out` and `request/request.pem` (through an
  `os.Root` of the folder, without following a link), writes the request file with its owner and mode, and runs
  `/usr/bin/systemctl start server-panel-acme.service`, with a limit of 200 seconds and milestone 3's environment.
  The command returns when the unit has ended, with exit 0 only when certbot's was 0 (tried, also for a failing
  name and for the time limit). The root unit keeps `PrivateNetwork=yes`: certbot is not its child and runs in the
  other unit with the network.
- While that command runs the root service serves other operations. The order of its locks is fixed: the two
  operations that start certbot first take a lock of their own for certbot and hold it from before the folder is
  emptied until the result is stored or refused; inside it they take the one-operation lock twice, once to check
  and prepare and once to read the result and store, and give it back while `systemctl start` runs. No other
  operation takes the certbot lock, and nothing takes it while holding the one-operation lock. So a second request
  cannot empty `out` or write `request.pem` under a run: it waits at the certbot lock before it touches the folder.
  Before it stores, the operation checks the record and the lines of the site file once more.
- What that asks of today's code: `operateOneAtATime` (`internal/rootservice/server.go`) holds the one-operation
  lock around the whole of an operation. These two operations are served beside it: the server takes the certbot
  lock for them and calls their two parts, each under the one-operation lock, with the run in between; every other
  operation stays as it is.
- Reading certbot's result: `request/out/fullchain.pem`, opened through the `os.Root` with
  `O_RDONLY|O_NONBLOCK` and taken only when `Stat` on the opened file says a regular file of at most 65536 bytes.
  `panel-acme` owns `out` and can leave a named pipe there, and a plain open of one waits for a writer for ever,
  with the one-operation lock held (tried: with `O_NONBLOCK` the open of a pipe returns at once and `Stat` says it
  is no regular file; the `os.Root` refuses a link that leads out of the folder, "path escapes from parent", and
  follows one that stays inside, which leads to another file of `panel-acme`'s and is checked like the first). The
  file must hold `CERTIFICATE` blocks only, 1 to 9. The first must carry the public
  key of the key made for this request, exactly the DNS names that were asked for, and a validity that holds the
  moment; each further one must have signed the one before it. Anything else is `failed` with the line "the answer
  does not fit the request", and nothing is stored. The folder is `panel-acme`'s to write, so what lies there is
  taken as text from outside; because it must fit a key that only the root service has, certbot can hand over
  nothing but a certificate for that key and those names.
- The `output` of the two operations is the last 40 lines of `request/output`, the file systemd writes certbot's
  output to.

The operations it adds, each with its fields:

- `keep_server_certificate` (`hostname`, the hostname rule or empty). Does what The server's certificate says for
  the server's pair and the panel's pair, hands them to the services, and answers the facts of both and whether
  each was made anew. Before that it sweeps the store (below). No program but the reloads named under The panel,
  mail and FTP.
- `request_server_certificate` (`hostname`, `pair`: `server` or `panel`). Checks: the hostname rule; the name
  stands on no `ServerName` or `ServerAlias` line of any site file of the panel; that pair is due (`exists`
  otherwise); installed (`unreachable` otherwise); the hostname's 6 an hour (`too_many`). Starts certbot with a new
  key and a request for that one name, stores the result as `server/pair.pem` or `panel/pair.pem`, hands it to the
  services of that pair, answers the facts.
- `request_certificate` (`username`, `domain`, `names`, 1 to 100). Checks: a panel account; the domain is the
  account's; every name by the hostname rule, none twice, the first the domain; every name among the lines of the
  domain's site file; installed; the sites' 60 an hour. Starts certbot, stores the result as the domain's
  `pair.pem`, answers the facts.
- The sweep of the store, when the root service starts and in every `keep_server_certificate` (so once a day):
  each folder under `sites/` of the store whose domain has no record under any username, and whose site file is
  not there or does not name the domain's pair (`remove_certificate`'s own check), is removed with what it holds.
  So a delete job whose last step never reached the root service leaves a key behind for a day at the most.
- `make_self_signed_certificate` and `make_certificate_request` (`username`, `domain`, `country`, `state`, `city`,
  `company`, `division`, `common_name`, `email`). Checks: a panel account; the domain is the account's; each field
  by its rule under 131; `common_name` among the lines of the domain's site file. The first makes the pair for all
  names on those lines, stores it and answers the facts. The second writes `request-key.pem` and `request.pem` and
  answers the request's text. No program.
- `store_certificate` (`username`, `domain`, `text`). Checks: a panel account; the domain is the account's;
  everything under Pasting a certificate and key, the names read from the lines of the domain's site file. Stores
  the pair; for the second shape removes the two request files after the rename. Answers the facts and which shape
  it was. No program.
- `store_ca_certificates` (`username`, `domain`, `text`, empty to remove them). Checks: a panel account; the domain
  is the account's; a pair is stored (`missing` otherwise); everything under The CA root certificate. Writes the
  pair file anew. Answers the facts. No program.
- `remove_certificate` (`username`, `domain`, `with_request`). Checks: the username rule and the domain rule; the
  record is under this username or there is none (the last step of deleting a domain comes after the record went);
  the domain's site file is not there or does not name the domain's pair (`exists` otherwise, and nothing is
  removed). Removes `pair.pem`, with `with_request` the whole folder. Fine when nothing is there. No program.
- `read_certificate` (`username`, `domain`). Checks: a panel account; the domain is the account's. Answers whether
  a pair is stored, its facts, the CA certificates as text, and the text of a waiting request. Never a key.

Operations of earlier milestones that change:

- `write_site` gains `ssl` (whether the account has the SSL limit), `certificate` (`server` or `own`) and
  `https_redirect` (0, 301 or 302). Checks beside milestone 3's: `own` only when the domain's `pair.pem` is there
  and loads (`missing` otherwise); `https_redirect` other than 0 only with `ssl` and `own`. It writes the sites for
  443 and the redirect only when `ssl` is set and `mod_ssl` is there, and the look-ahead in every redirect always.
  It writes the redirect only for the names of a site that the stored pair covers, which it works out itself from
  the pair file (see The redirect to HTTPS), and answers the names it left whole on port 80. Milestone 3's name
  checks count a name once, though it now stands in the file once per port.
- `write_default_sites` writes the twins for 443 when `mod_ssl` is there, and answers `missing` when the server's
  pair is not.
- `reload_web_server` first loads every pair file that the panel's site files and its default-sites file name, with
  `tls.X509KeyPair`; the paths are the two forms the template writes and nothing else is opened. A pair that does
  not load is treated as a failed test: the kept files are put back, nothing is reloaded, and the output names the
  domain. Then milestone 3's `configtest` and reload.
- `write_ftp_server` writes the template with the lines above when `/usr/lib/proftpd/mod_tls.so` and the folder
  `/etc/proftpd/server-panel/tls` are there, and milestone 5's template otherwise; `write_mail_server` makes no
  pair any more.
- Deleting a domain (milestone 3's job) gets a last step, `remove_certificate` with `with_request`, after the
  reload that took the site away. `remove_site` itself leaves the store alone: a failed test puts the site file
  back, and it must then still find its pair. When that last step fails or is never sent, the sweep above removes
  the folder.

The units:

- `server-panel-acme.service`, new, `Type=oneshot`, `User=panel-acme`, `Group=panel-acme`,
  `WorkingDirectory=/var/lib/server-panel-acme/request`, `TimeoutStartSec=180`, `UMask=0077`,
  `StandardOutput=truncate:/var/lib/server-panel-acme/request/output`, `StandardError=inherit`, and one command
  with nothing in it that changes:

```
ExecStart=/usr/bin/certbot certonly --config /etc/server-panel/acme/cli.ini --csr /var/lib/server-panel-acme/request/request.pem --cert-path /var/lib/server-panel-acme/request/out/cert.pem --chain-path /var/lib/server-panel-acme/request/out/chain.pem --fullchain-path /var/lib/server-panel-acme/request/out/fullchain.pem
```

- Its sandbox: `ProtectSystem=strict` with `ReadWritePaths=/var/lib/server-panel-acme /var/log/server-panel-acme`,
  `ProtectHome=yes`, `PrivateTmp`, `PrivateDevices`, `PrivateIPC`, `ProtectHostname`, `ProtectClock`,
  `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectKernelLogs`, `ProtectControlGroups`,
  `ProtectProc=invisible`, `ProcSubset=pid`, an empty `CapabilityBoundingSet`, `NoNewPrivileges`,
  `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6`, `RestrictNamespaces`, `RestrictRealtime`, `RestrictSUIDSGID`,
  `LockPersonality`, `SystemCallArchitectures=native`, `SystemCallFilter=@system-service`,
  `SystemCallFilter=~@privileged @resources`, `SystemCallFilter=@chown` and `SystemCallErrorNumber=EPERM`. The last
  line is needed: without it certbot was killed by the filter (`status=31/SYS`), with it certbot got its
  certificate. `systemd-analyze security` gave the unit 1.4. `MemoryDenyWriteExecute` was not tried and is not set.
- certbot writes its three files only where none are (tried: a second run into the same paths ended with
  `FileExistsError` after the order was made), hence the emptied `out` before every run.
- `panel-root.service`: `ReadWritePaths` gains `-/var/lib/server-panel-acme/request` (the `-` lets the unit start
  on a server without this install step; systemd.exec's man page: such paths "will be ignored when they do not
  exist"). Nothing else changes; `PrivateNetwork=yes` stays. Tried from a unit with the sandbox lines of today's
  file and milestone 3's four changes: preparing the folder, `systemctl start` of the certbot unit, reading the
  result and the output file, exit 0 after 2 seconds; a name that fails, exit 1 with certbot's explanation in the
  output file; a program that outlasts the limit (tried with a limit of 3 seconds), exit 1 at the limit with
  "Failed with result 'timeout'".
- `panel-web.service` does not change and still runs no program; it reads `/etc/server-panel/panel-tls`.
- Ubuntu's `certbot.timer`, which the package enables, is left as installed: it runs `certbot -q renew`, which
  finds nothing to renew, because certbot keeps no certificate of its own under `/etc/letsencrypt` when it is run
  with `--csr` (tried: `/etc/letsencrypt` untouched after the runs; certbot says "Certificates created using --csr
  will not be renewed automatically by Certbot."). Renewal is the panel's.

### The install step

`deploy/install-certificates.sh <e-mail address>`, run once as root after the mail server's script, with a step in
the README; the try-out image runs it too. The README says what holds until it has run (sites answer on port 80
only, the SSL pages refuse Let's Encrypt, FTP is not encrypted), that ports 80 and 443 must be reachable from
outside, and that running it agrees to Let's Encrypt's Subscriber Agreement in the name of whoever runs it, with
the address as the contact of the server's account there. It does exactly this:

- Stops with a message unless the address has the form `^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+$` and the scripts of the
  web server and the FTP server have run (`/etc/apache2/conf-available/server-panel.conf` and
  `/etc/proftpd/server-panel` are there).
- `apt-get install --yes certbot proftpd-mod-crypto` (in 26.04's archive, both in universe: 4.0.0-4 and
  1.3.9~dfsg-4; the second holds `mod_tls.so`).
- `a2enmod ssl` (it brings `socache_shmcb`; Ubuntu's `ports.conf` already has `Listen 443` inside `<IfModule
  ssl_module>`).
- `deploy/server-panel.conf`, the sysusers file that makes `panel`, gains a line for `panel-acme`, a locked system
  user without a shell; the script installs it and runs `systemd-sysusers`.
- Makes the folders and files under Names with their owners and modes, `/etc/server-panel/certificates` with
  `sites`, `server` and `panel`, `/etc/server-panel/panel-tls` and `/etc/proftpd/server-panel/tls`.
- Writes `/etc/server-panel/acme/cli.ini`:

```
non-interactive = true
agree-tos = true
email = <the address>
no-eff-email = true
config-dir = /var/lib/server-panel-acme/config
work-dir = /var/lib/server-panel-acme/work
logs-dir = /var/log/server-panel-acme
max-log-backups = 30
authenticator = webroot
webroot-path = /var/lib/server-panel-acme/webroot
```

- Writes the unit file and `conf-available/server-panel-acme.conf`, runs `systemctl daemon-reload` and `a2enconf
  server-panel-acme`.
- `systemctl restart apache2.service`, then `systemctl restart panel-root.service panel-web.service`. The start-up
  runs then make the server's pair, write every site again with its twin on 443 and the FTP and mail files with the
  pair, and the hourly look asks Let's Encrypt for the hostname.
- certbot registers the account at Let's Encrypt by itself at its first run (seen: "Account registered."). No
  option is used that `certbot --help all` does not list; the one that would do without an address,
  `--register-unsafely-without-email`, is hidden there, hence the address.
- The try-out image additionally installs `pebble` (2.6.0+ds1-1build1, in 26.04's archive; a small test server that
  speaks Let's Encrypt's protocol) and adds `server = https://localhost:14000/dir` and `no-verify-ssl = true` to
  `cli.ini`, so the container run gets real certificates without the internet. Neither is part of a real install.

### Code

- New packages: `internal/certrules` (pure, nothing of the panel in it but the name rules of `siterules` and the
  outside address of `mailrules`: reading a pasted text into key and certificates, the rules of 131's fields, the
  facts of a certificate, the order of CA certificates, whether a pair covers a name, making a key, a request and a
  self-signed certificate from a subject, names, a moment and a source of randomness, and writing a pair file's
  bytes); `internal/certificates` (the web part's side: the rows, the choice of names, the jobs, the two brakes,
  the hourly look, the server's certificate).
- Grown: `internal/rootapi` (the operations and their fields); `internal/rootservice` (the operations, the store,
  the certbot run with its lock and its two counts, the sweep, the hand-over to the services, the templates' new
  lines, the pair check before a reload); `internal/sites` (the three new members of a site's description, the
  special row of 138, the last step of a delete; it owns the two columns below); `internal/tlscert` (the third pair
  and when it is read again; its maker of a self-signed pair moves to `certrules` and `tlscert` calls it);
  `internal/mail` and `internal/web` (115, the pages, 079, 081, 023); `cmd/panel-web` (wiring, the hourly look
  beside the daily one, the start-up entry); `deploy/` (the script, the unit, the try-out image).
- Dependencies point one way: `web` uses `certificates`; `certificates` uses `certrules`, `rootapi`, `accounts`,
  `settings`, `ips`, and from `sites` the names of a domain, the points-at-this-server check, the lock and the
  function that sets a domain's certificate and writes its site; `sites` does not know `certificates`;
  `rootservice` uses `certrules`, `siterules` and `rootapi`. The clock, the DNS lookup and randomness come in from
  `cmd`; `certrules` reads no file and no clock.
- Database, schema number 8, one transaction from 7. `domains` gains `certificate` (`server` or `own`) and
  `https_redirect` (0, 301, 302). New tables: `certificates` (domain as the key, referring to `domains (name)` with
  ON DELETE CASCADE; where the pair came from: Let's Encrypt, self-signed, pasted, or nothing while only a request
  or a failed try is noted; the facts; the names left out; the request's text and day; the last try's moment,
  whether it failed, and its output); `server_certificate` (two rows, the server's pair and the panel's pair, each
  with the same facts and the last try); `certificate_tries` (the domain or the empty text for the server, the
  account the domain was under, the moment, whether a person started it; rows older than 7 days go once a day). No
  key and no pasted text is in any of them.
- When `panel-web` starts, inside "Bring the certificates in step" and after `keep_server_certificate`, it sends
  `read_certificate` for every row and takes the root service's facts where the fingerprint differs. A row whose
  pair is gone loses its facts, the domain goes back to the server's certificate before milestone 3's run writes
  its site, and the log says so.
- After an operation that stores and gave no answer, `panel-web` sends `read_certificate` once and goes by the
  fingerprint: changed means stored.

### Tests

- `certrules`, table tests: every shape of pasted text (the three key types, either order, `EC PARAMETERS` first,
  text between blocks, a passphrase in both forms, two keys, two certificates, no key with and without a waiting
  request, RSA of 1024 and 8192 bits, Ed25519, P-521, a key of another certificate, a certificate before and after
  its validity, one for another name, a wildcard, a name that is no hostname, 301 names, one byte over the size);
  the fields of 131 at their edges; the facts, with an issuer of bytes outside ASCII; CA certificates in every
  order, a stranger among them, nine of them, one that is no CA; a request and a self-signed certificate parsed
  back with `crypto/x509`; a pair file's bytes loaded with `tls.X509KeyPair`.
- `rootservice` against a temporary folder and stand-in programs (the stand-in for `systemctl` writes what certbot
  would): each operation refuses every field that breaks its rule and touches nothing then; another account's
  domain; a name that is not on the lines of the site file, at the request and again when it left the file while
  certbot ran; a result with another key, other names, a link in place of the file, a file over the size, a
  directory, a named pipe (the answer comes at once and the next operation is served); nothing stored after a
  failed run; the 61st run for sites while the hostname's still passes, and the hostname's 7th; a second run waits
  for the first while another operation is served, and while it waits `out` and `request.pem` of the first are
  untouched; not installed; every file's owner and mode before its rename; `remove_certificate` while the site file
  names the pair; the sweep with a folder that has no record, one whose site file still names its pair and one with
  a record; golden files for a site with 443, with the redirect to HTTPS, with the redirect and a name the pair
  does not cover, suspended, a pointer that is no alias, the default sites and the FTP template;
  `reload_web_server` with a pair that does not load; the hand-over with each service's folder there and not there,
  and the key in `panel-tls` never that of the server's pair; `keep_server_certificate` for each case of its rule
  and both pairs; `request_server_certificate` for a pair that is not due.
- One test over every operation: no answer and no log line holds the words `PRIVATE KEY` or a key's bytes, for
  requests that pass and requests that fail.
- `certificates` against a stand-in root service that refuses, fails or gives no answer at each step: what the
  domain serves afterwards; the choice of names with names that do not point here and with more than 100; the brake
  at the 6th request for a domain and at the 11th of an account in an hour, and what counts for each; the look's
  order, its 20, its 24 hours, its 30 days, a renewal answered `too_many`, a domain that moved away, a suspended
  domain, an account without the limit; busy after the wait; the server's certificate through a change of hostname,
  with one pair due, both and neither; the reading of rows at start.
- `tlscert`: the order of the three pairs for each name a client can ask for, with each pair missing, run out or
  for another name; the third pair read again.
- Pages by milestone 1's table of role, route and target: every route without a session, at the wrong level, for
  another account's domain and for an account without the SSL limit; a refused paste whose answer does not hold the
  pasted text; 138's row with every near miss of its two texts.
- The container run, on the try-out image with systemd and `pebble`, by a script kept in `deploy/try-out`:
  everything marked "tried" in this plan once more against the built panel and the units as they ship. A domain
  gets a certificate through 130 and through 081, with a redirect on `/`, a protected folder and a `.htaccess` in
  its way; a renewal by the look after the clock of the row is put forward; a failed request leaves the site as it
  was; a pasted pair, a request with its certificate pasted later, CA certificates; the redirect to HTTPS, with a
  subdomain added after the certificate that stays on http until the renewal; the hostname's certificate on 2222,
  443, 587, 993, 995 and FTP, the one on 2222 with another key than the rest; a plain FTP sign-in refused; the
  certbot unit cannot read the store (`ls` as `panel-acme`), and no file outside the store and the four copies
  holds a key (a search of the file system for `PRIVATE KEY`, certbot's account key under `config` apart).

### Build order

Eight stages, each ending with build, vet, gofmt and `test -race`: (1) the install script, the units and the
try-out image with `pebble`, and by hand in the container what this plan did not try: the certbot unit with fixed
paths in place of the trial's per-name ones, the real `panel-root.service` starting it, Apache reading the store
under Ubuntu's `apache2.service`, `panel-web` reading its copy under its own unit, ProFTPD under its own unit and
its AppArmor profile with the files at their planned paths and modes (tried outside systemd, see Checked), and
`try-reload-or-restart` for the three services from the root unit; (2) `certrules`; (3) the store,
`keep_server_certificate`, the hand-over and `tlscert`'s third pair; (4) the templates with 443, the look-ahead and
the pair check of `reload_web_server`; (5) `store_certificate`, the two makers, the CA certificates, with 130 to
134; (6) the certbot run, `request_certificate`, the job, 081 and the brakes; (7) the hourly look, the server's
certificate from Let's Encrypt, 023 and 115; (8) the redirect to HTTPS, FTP's lines, then the container run. Stage
2 starts only when every check of stage 1 has passed; a finding of stage 1 that breaks a line of this plan comes
back to Chris first.

### Rules of earlier milestones that change

- Milestone 1's rule 1: the list of operations. Rule 8: the routes a user reaches. Rule 10: deleting a domain or an
  account removes its certificates and keys. A new twin of rule 14: after any requests, every site file that names
  a domain's own pair finds one in the store that loads, and every row with facts carries the fingerprint of the
  pair in the store.
- Milestone 2: "Browsers warn about it until milestone 8 brings Let's Encrypt" ends for a server whose hostname
  points at it; `tlscert` chooses among three pairs; saving the hostname also keeps the server's certificate and
  asks Let's Encrypt; Administrator settings gains the line and the button; the table of phrases and the table of
  notices grow.
- Milestone 3: every site may be written for two ports; `write_site`, `write_default_sites` and `reload_web_server`
  change as said; every redirect of the template carries the look-ahead, the suspended and default answers
  included; the delete job gets its last step; 081's tick and 138's row are built; "A redirect to HTTPS for the
  whole site comes with certificates" is this plan.
- Milestone 4: the hook for a TXT record is not used.
- Milestone 5: "FTP is not encrypted until certificates exist" ends, and with it plain FTP; the template gains its
  lines; the install step of this milestone adds `proftpd-mod-crypto`; the folder `private_html` is not made.
- Milestone 7: the pair of the mail servers is the server's and `write_mail_server` makes none; 115 loses the line
  "Certificate" and names the hostname; 143 and 110 stay.
- The rule-writer gets this list with the plan. The rules it should come back with, in Claude's words until then:
  no answer of the panel or of the root service, no log line and no database row holds a private key or a pasted
  text; a key file is readable by root and at most the one group under Names, and the key `panel` can read is
  served by no other program; no name is sent to https that the domain's stored pair does not cover; nothing
  `panel-acme` leaves in its folder makes the root service wait or store; an account gets or stores a
  certificate only for its own domain, and through Let's Encrypt only for names its own site file answers on;
  nothing an account types or pastes reaches a pair file, a site file or a command line except through the rules
  above, and a pasted text reaches a file only as values parsed and written anew; no request of an account can make
  Apache, the mail servers or the FTP server load a pair that does not fit; no site setting of an account keeps the
  challenge path from answering, and no account can put a file under it.

### What later milestones hook into

- Backups (9): a domain's certificate is the folder `sites/<domain>` of the store and its rows. A backup that is to
  bring a site back with its certificate needs the key, which only the root service has. It must go from the root
  service into the backup and back without passing through `panel-web`, as the hashes of milestones 6 and 7; how is
  milestone 9's to settle. A Let's Encrypt certificate needs no backup, a new one is asked for; a pasted one and a
  waiting request do. certbot's account under `config` is not backed up: a new server registers again.
- Usage (10): the firewall has to let in 80 and 443, and FTP's passive ports as before; both ports of a site write
  to the same access log, so the bytes of a site are still one file.
- Monitoring (11): the Certificates page (057) is a read of `certificates`, `server_certificate` and `domains`:
  "Domain" and "Owner" (the hostname with "This panel", its two pairs as one line in the worse state), "Issued by"
  (the fact, or "Pasted by the user" by where the pair came from), "Expires", "Renews by itself" (Let's Encrypt),
  "State" from the end and the last try ("Valid", "Renews today", "Renewal failed"). Its alert "Less than 14 days
  left, or a renewal fails" reads the same columns. The "HTTPS" kind of site check and `apache2` on 443 among the
  services are its own.
- Monitoring (11), the other drawn certificate parts, each a read of the same end, where the pair came from and
  the last try in `certificates`, and nothing this milestone has to add: the stat card "Certificate", "66 days
  left", "Renews by itself" of an account's monitoring (`account_monitoring.py`); the card "Certificate", "12 days
  left", "Its renewal failed on 7 December" and the tick "Warn when the certificate has less than 14 days left" of
  a site check (`site_checks.py`; the tick itself is milestone 11's setting); the line beside "Certificates" on the
  monitoring overview, "26 of 27 are fine. api.shop.example.org has 12 days left and its renewal failed.", and the
  part "the certificate of api.shop.example.org could not be renewed" of its banner (`monitoring.py`).

### Left out

- Proof through DNS and wildcard certificates; a choice of the authority or of Let's Encrypt's test server; Let's
  Encrypt's renewal information (ARI) and its short-lived certificates; revoking a certificate.
- A certificate per domain for mail and FTP; closing 143 and 110.
- `private_html`, a second folder for HTTPS.
- HSTS, OCSP stapling, HTTP/2, a choice of TLS versions or ciphers per site; RSA keys made by the panel; IPv6, in
  line with the panel's addresses.
- "Copy to clipboard" (132); the tick for Let's Encrypt on the create forms 008 and 059, which draw none; a
  certificate of its own for a subdomain.
- The Certificates page and the alerts (11); certificates in backups (9); the firewall (10).
- Known limits:
  - Whoever takes over `panel-web` can read one stored key, the panel's own, which serves port 2222 and nothing
    else, and no key of a site, of mail or of FTP. He can do this: read every key that is pasted from then on;
    store a pair he made himself for any domain whose names it covers, which visitors see as a warning unless he
    also holds a certificate a browser trusts for that name; ask Let's Encrypt for certificates of existing sites,
    up to 60 an hour.
  - Whoever takes over `panel-acme` (certbot, which speaks to Let's Encrypt alone) holds the account's key and
    writes the challenge folder, so he can answer Let's Encrypt for any name that points at this server and get a
    certificate for it with a key of his own. He reads no key of the server and cannot make any service serve his.
  - The server's key is readable by the group `Debian-exim` (milestone 7's mode), and it is also the key of IMAP,
    POP3, FTP and the default sites. Whoever takes over Exim's processes holds it. A key for Exim alone would be a
    third certificate for the hostname (see Needs Chris).
  - The root service counts its starts of certbot in memory; a restart of `panel-root` begins both counts at
    nothing. `panel-web` cannot restart it.
  - A name that was left out, or a subdomain or pointer added later, is not in a Let's Encrypt certificate until
    "Renew now" or the next renewal; 130 lists such names, and until then the row of 138 does not send them to
    https.
  - A pair whose `remove_certificate` failed after its domain went back to the server's certificate stays in the
    store, unserved, until the choice is saved again or the domain is deleted; the Activity entry shows the failed
    step. The sweep takes only the folders of domains that are gone.
  - FTP: ProFTPD gives a file only over a data connection that takes up the TLS session of the sign-in (its
    default; tried: curl with `--no-sessionid` signed in and got no file). `TLSOptions NoSessionReuseRequired`
    would let such programs in and is not set: the rule is what keeps a stranger from taking a data connection.
  - "Points at this server" asks for IPv4 addresses only. Let's Encrypt prefers a name's IPv6 address when it has
    one (its own page, see Checked), so a name with an AAAA record that leads elsewhere fails there, and the output
    says so. A server behind NAT, whose own addresses are not the public ones, gets no certificate by the panel's
    check; milestone 5 lists the same server as left out for FTP.
  - What an account's site holds under the challenge path is not served.
  - The renewal rule is 30 days before the end, 057's sentence. Let's Encrypt's certificates get shorter on dates
    it has set (its page "Decreasing Certificate Lifetimes to 45 Days", see Checked): 90 days today, 64 days for
    certificates issued from 10 February 2027, 45 days from 16 February 2028. The rule holds through all three:
    a certificate of 64 days is renewed after 34, one of 45 days after 15, which is 24 or 25 certificates a year
    per domain, twice that for the hostname, and far under every bound under Checked. A failing renewal keeps its
    30 days of daily tries before visitors see it. The page names as acceptable "renewing certificates at
    approximately two thirds of the way through the current certificate's lifetime", after 30 of 45 days; the
    panel renews sooner than that. Should 057's sentence change, the number is one constant.
  - Every stored pair and every renewal reloads Apache once; the look's 20 an hour bound that.
  - A "Save" for Let's Encrypt holds its browser until certbot is done, a little over 180 seconds at the most; the
    entry in Activity and 130 show the outcome to a browser that gave up. How long Let's Encrypt itself takes for
    100 names was not measured; `pebble` took 3 seconds for 7.
  - The mail files are two; between their two renames, some milliseconds, the key and the certificate do not fit.
  - certbot keeps its own log, `/var/log/server-panel-acme/letsencrypt.log`, with 30 older ones (tried: it rotates
    them itself).
  - A request's key exists on this server only. Replacing the request, or deleting the domain, ends what a
    certificate bought for it is worth; 131 says so for the first.

### Needs Chris

- No new Go dependency and no program from outside Ubuntu 26.04's archive is planned with. New packages: `certbot`
  (Chris's choice) and `proftpd-mod-crypto`, both from universe; `pebble`, from the archive too, in the try-out
  image only.
- The roadmap says certbot is "run by the root service". In this plan the root service starts it as a unit of its
  own under the user `panel-acme`, because the root unit has no network and certbot needs neither root nor any key.
  If Chris wants it as root's own child, the root unit loses `PrivateNetwork=yes`.
- The roadmap says a name is proved through "the web folder of the site". This plan uses one shared folder under
  every site's name, for the reasons under Let's Encrypt: how a name is proved.
- The install step takes an e-mail address and agrees to Let's Encrypt's Subscriber Agreement by being run. Chris
  says whether that is how he wants to agree.
- FTP without TLS ends for everyone, anonymous visitors included, who then need an FTP program that speaks TLS. The
  other choice keeps port 21 open in the clear for all.
- Mail and FTP show the hostname's certificate, and 115 names the hostname where the drawing has
  `mail.example.com`. A certificate per mail name is left out; one word from Chris makes it a plan of its own.
- The hostname gets two certificates from Let's Encrypt, one for the panel on port 2222 and one for mail, FTP and
  the default sites, so that `panel-web` never reads the key that guards mail passwords. The other choice is one
  certificate and one key for all, which a taken-over `panel-web` could then read.
- The server's key stays readable by Exim's group, as milestone 7 set it, though Dovecot, ProFTPD and Apache serve
  the same key. Closing that takes a third certificate for the hostname, for Exim alone; Chris says whether he
  wants it.
- FTP programs that open the data connection with a new TLS session get no file (see Known limits). Chris says
  whether `TLSOptions NoSessionReuseRequired` should let them in.
- `private_html` is not made, though milestones 3 and 5 kept its name for this milestone.
- The four status labels, the lines on 130 to 134 and the line with its button on Administrator settings are not
  drawn; they need a drawing or Chris's nod.

### Checked for this plan (2026-12-10 and 2026-12-11)

In two throw-away containers that are gone again, one `docker.io/library/ubuntu:26.04` and one of the try-out image
running systemd 259, with certbot 4.0.0-4, Apache 2.4.66-2ubuntu2.10, ProFTPD 1.3.9~dfsg-4 with `mod_tls` 2.9.2,
Exim 4.99.1-1ubuntu1.7, Dovecot 2.4.2, OpenSSL 3.5.5 and `pebble` 2.6.0 standing in for Let's Encrypt, and with
throw-away Go programs under `tools/go` (Go 1.27.5). Nothing was installed on this machine.

- certbot: the options of the unit's command and of `cli.ini` are in `certbot --help all` of 4.0.0 (`--csr`:
  "Currently --csr only works with the 'certonly' subcommand"; `--cert-path`, `--chain-path`, `--fullchain-path`,
  `--config-dir`, `--work-dir`, `--logs-dir`, `--webroot-path`, `--agree-tos`, `--email`, `--no-eff-email`,
  `--non-interactive`); `max-log-backups` stands in the `cli.ini` the package ships and was tried. Run as
  `panel-acme` with them it registered an account, got a certificate for 7 names in 3 seconds, wrote the three
  files, removed its challenge files, and left `/etc/letsencrypt` and `/var/lib/letsencrypt` alone. A request
  without a subject was taken. A name that does not resolve: exit 1 with a readable explanation and no file.
  certbot's documentation (eff-certbot.readthedocs.io, "User Guide") was read for the webroot way and for
  `--config`.
- Apache: everything marked tried under Sites on port 443, Let's Encrypt and The redirect to HTTPS; a pair file of
  mode 0600 in a folder of mode 0700, both root's, was read; the alias also answers on 443.
- ProFTPD, Exim and Dovecot: everything marked tried under The panel, mail and FTP. ProFTPD served a pair that was
  renamed into place to its next connection without a reload. ProFTPD's own documentation page for `mod_tls` did
  not answer on either day, so what is said of its directives rests on the program alone.
- systemd: the unit as printed above, in a trial that had one folder per name and a unit name with the name in it;
  this plan's unit has fixed paths instead, and stage 1 runs that form. `systemctl try-reload-or-restart`; the `-`
  in `ReadWritePaths` (man page of systemd 259).
- Go: `tls.X509KeyPair` loads one text that holds key and certificates and refuses a key that does not fit ("tls:
  private key does not match public key"); the three key forms parse with the functions named; the request with
  seven subject fields.
- Let's Encrypt's own pages, read on 2026-12-11. Rate limits: "Up to 300 new orders can be created by a single
  account every 3 hours", "Up to 5 certificates can be issued per exact same set of identifiers every 7 days", "Up
  to 5 authorization failures per identifier can be incurred by one account every hour", "Up to 50 certificates can
  be issued per registered domain ... every 7 days", and up to 100 names in one certificate (the sentences as the
  fetch of the page gave them). Challenge types: "The HTTP-01 challenge can only be done on port 80", redirects are
  followed, "This challenge cannot be used to issue wildcard certificates". IPv6: "Let's Encrypt will always prefer
  the IPv6 addresses for the initial connection".
- Not checked: a run against Let's Encrypt itself, which needs a public name; AppArmor in force on a real server
  for Apache reading the store; the certbot unit with `MemoryDenyWriteExecute`; whether ProFTPD reads `chain.pem`
  anew per connection as it does the pair, which is why the root service reloads it.
- Added on 2026-12-11 for the critic's findings, in two more throw-away `ubuntu:26.04` containers and one
  throw-away Go program:
  - ProFTPD 1.3.9 with the lines of this plan, `pair.pem` root's with mode 0600 in a folder root's with mode 0700
    and `chain.pem` 0644 under `/etc/proftpd/server-panel/tls`: the test passed with exit 0, curl listed,
    downloaded and uploaded over TLS 1.3 and downloaded over TLS 1.2, a plain sign-in got 550, and curl with
    `--no-sessionid` got no file (exit 18). The process ran under the AppArmor profile `proftpd (enforce)` of the
    `apparmor` package of 26.04 (this machine runs 26.04 and its kernel applied it inside the container; the
    profile allows `owner /etc/proftpd/** rw`). That package holds no profile for `apache2`. ProFTPD was started
    by hand there, not by its unit; stage 1 runs it under the unit.
  - Apache 2.4.66, the port-80 site split in two by covered names: see The redirect to HTTPS. A form with
    `<If "%{SERVER_NAME} in { ... }">` inside the `LocationMatch` also passed the test and redirected only the
    listed names, and was not taken, because the rest of the site would then answer for covered names before the
    redirect, a password prompt on http included.
  - Go 1.27.5, `os.Root.OpenFile` with `O_RDONLY|O_NONBLOCK` on a named pipe: returned at once, `Stat` said no
    regular file. On a link that leaves the folder: "path escapes from parent". On a link to a file inside the
    folder: opened, also with `O_NOFOLLOW`, so the plan does not lean on that flag.
  - Let's Encrypt's page https://letsencrypt.org/2025/12/02/from-90-to-45 ("Decreasing Certificate Lifetimes to
    45 Days"): "February 10, 2027: Let's Encrypt will switch our default classic ACME profile to issuing 64-day
    certificates with a 10-day authorization reuse period", "February 16, 2028: We will further update the classic
    profile to issue 45-day certificates with a 7 hour authorization reuse period", and the sentence about two
    thirds quoted under Known limits.

### Changed after the critic (2026-12-10)

Written on 2026-12-11, with the trials under Checked. Nine findings and one remark; all held in substance, one fix
was not taken.

- 1, the server's key readable by `panel-web`: settled. The panel gets a pair of its own for the hostname,
  `panel/pair.pem`, with its own key and its own certificate from Let's Encrypt, and only that pair is copied to
  `panel-tls`; the server's pair goes to mail, FTP and Apache and never there. A try asks only for the pairs that
  are due, and the root service refuses a request for one that is not, so the hostname costs two certificates per
  renewal. "Private keys", "Known limits", the rule for the rule-writer, the tables and the tests follow. The
  button on Administrator settings is refused while neither pair is due. Found on the way and written down, not
  changed: Exim's group reads the server's key (Known limits, Needs Chris).
- 2, lock order of the certbot run: settled. The certbot lock is taken first and held from before the folder is
  emptied until the result is stored; the one-operation lock is taken twice inside it. The plan now says what that
  asks of `operateOneAtATime`, and a test holds that a waiting request leaves `out` and `request.pem` alone.
- 3, a named pipe as `fullchain.pem`: settled. The file is opened with `O_RDONLY|O_NONBLOCK` and taken only as a
  regular file by `Stat` on the opened file (tried); a test with a pipe is added. The words "without following a
  link" went, since an `os.Root` follows a link that stays inside the folder.
- 4, names outside the certificate behind the redirect: settled. `write_site` redirects only the names the stored
  pair covers, which it works out itself; the other names of a site get a site of their own on port 80, whole
  (tried). Every stored pair of a domain with the row writes the site anew, 130 says which names are not sent to
  https, and a golden file and a step of the container run are added.
- 5, the 60 an hour without a share: settled. People get a second brake of 10 requests per account in an hour;
  the hostname's runs are counted apart, 6 an hour, so sites cannot use them up; a try counts only when
  `request_certificate` was sent and certbot could start; a renewal answered `too_many` is no try. That a restart
  of `panel-root` empties the counts is a known limit.
- 6, the lifetime note: settled. Known limits carries Let's Encrypt's dated schedule (64 days from 10 February
  2027, 45 days from 16 February 2028) and what 30 days means under each; the 30 days stay.
- 7, a key left behind by a failed last delete step: settled. The root service sweeps the store at its start and
  once a day and removes the folder of a domain that has no record and whose site file no longer names the pair.
  The like case after a domain went back to the server's certificate is a known limit: the domain still exists,
  and saving the choice again removes the pair.
- 8, drawn certificate parts without a hook: settled. The stat card of account monitoring, the card and the tick
  of a site check, and the overview line with its banner are in "What later milestones hook into" as reads of
  `certificates`.
- 9, ProFTPD at the planned modes: settled for the modes. Tried on 2026-12-11 with the planned paths and modes,
  under 26.04's own AppArmor profile in force; "Private keys" says so, and Build order says stage 2 waits for
  every check of stage 1, the run under ProFTPD's unit among them. Turned down: `TLSOptions
  NoSessionReuseRequired`. It lets in programs that open the data connection with a new TLS session by dropping
  the check that the data connection belongs to the signed-in session; the trial's client needs no such thing.
  It is a known limit and a line of Needs Chris.
- The remark, a taken-over `panel-acme`: settled. Known limits and "Private keys" now say that it can answer
  Let's Encrypt for any name that points at this server and get certificates with a key of its own.

## Milestone 9: backups, cron jobs and deployments (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

Follows the roadmap line 9 and the plans of milestones 2 to 8 as they stand in this file, not the code, which is
behind them: milestone 3's root-service protocol, jobs, lock and Activity steps, milestone 5's account-work copy
and its conversations, milestone 6's client and name rules, milestone 7's files and milestone 8's store and its
unit for certbot. The drawn pages are 111, 112, 135, 142, 032, 038 and 039, two fields of 023, and the backup
parts of 107 and 109. Everything a third-party program is said to do below was tried on 2026-12-11 in throw-away
containers and is listed under "Checked for this plan"; what was not tried is named there too.

What works at the end:

- A signed-in account makes a backup of itself with the parts it ticks (111), sees its backup files, downloads,
  uploads and deletes them, and restores the parts it ticks from one of them (112), which lists only the parts
  that file holds.
- A backup is one file in the account's own folder `backups`. Passwords and certificate keys are in it only sealed
  with a key that root alone has; they never pass through `panel-web`.
- A database is exported and imported as one of its own users, never as MariaDB's root (109's "Export" and
  "Import"), and 107 and 109 show "Last backup".
- An account keeps a list of cron jobs that run as its own system user (135).
- A domain is deployed from a git repository over SSH with a key of its own: "Deploy now", a deploy script, the
  history, and deploying an earlier commit again (142). An admin's API token of the kind "Deploy example.com only"
  starts a deployment from outside.
- An admin sees and starts backups of all accounts, sets a nightly schedule and what is kept (032), names an SFTP
  place they are sent to (038), and pins the host keys of the git servers accounts may deploy from (039).
- The two settings of 023 that milestone 2 only stored take effect.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- User level: Create / restore backups (111), Select restore options (112), Cron jobs (135), Deployments (142).
  Admin level: Backups (032), Backup storage (038), Source control (039). The home pages now link them.
- Pages that are not drawn, each a plain form in the look of milestone 1's forms: Import (one field, from 109);
  Edit repository (two fields, the deploy key, from 142); the output of one deployment (from a row of 142); Edit
  schedule (from 032); Add storage, the page of one storage and Edit storage (from 038); Add a git server and Edit
  a git server (from 039).
- Left out of a page or different from the drawing, each on purpose:
  - 111: while a backup or restore of the account runs, a line above the cards says so and the page loads again
    every 2 seconds, as 035 does; afterwards a card "Last result" says what was done and what was left out.
    Neither is drawn. The row menu holds "Download" and "Delete". Under "Upload a backup" stands "Larger than <Max
    file upload size>? Send it into /backups by FTP.", because the upload is milestone 5's with its cap. When the
    folder holds more backups than the list shows, a line under the table says "Only the newest 200 backups are
    shown. The older ones are in /backups in the file manager; they appear here when newer ones are deleted."
  - 112: one sentence more under the drawn one, "Files that were added since the backup stay.", because that is
    what a restore does (see Restoring).
  - 135: the drawing puts the page under a domain, but a system user has one list of cron jobs. The page stays
    where it is drawn and shows the account's one list under every domain; the sentence "Jobs run as example."
    already says whose they are.
  - 142, "Deploys: Automatically when the branch changes": not built. The panel is not told when a branch changes;
    that needs a call from the git server into the panel or the panel asking every few minutes. The line reads
    "When Deploy now is pressed or the API is called".
  - 142, "Keeps: The last 5 releases, to switch back to": release folders need a link that is turned from one
    folder to the next, and the sites follow no links (milestone 3, no `FollowSymLinks`). The files are checked
    out into `public_html` in place and the line reads "The last 20 deployments; each can be deployed again".
    Switching back is the row menu's "Deploy this commit again".
  - 142: a fourth result label, "Running". A card that shows the domain's deploy key with "Copy", which the
    drawing has on 039 (see Deployments for why the key is the domain's and not the server's). Before a repository
    is set the page shows "No repository yet." and the button "Set up".
  - 032, "Backs up: All sites and all databases" stays a fixed sentence. Two more status labels, "Running" and
    "Stopped". Under the schedule one sentence that is not drawn: "Passwords and certificate keys inside backups
    can only be read with this server's key file /etc/server-panel/backup-secrets.key. Keep a copy of it somewhere
    else." No restore from this page (see Left out).
  - 038: the sentence becomes "Places backups can be sent to. The panel signs in there with a key of its own; the
    private half stays on this server and is never shown." The drawn "Passwords and keys are stored encrypted"
    would promise something this plan does not do: no password is taken at all, and a key file encrypted with a
    key on the same disk is no safer. "Used" is what the panel's own backups hold there, without the drawn "of 1
    TB". The kinds are "This server" and "SFTP"; the drawn "S3-compatible" is under Needs Chris.
  - 039: the drawn providers (GitHub and Forgejo as connected accounts, "Connect a provider") need an application
    registered at each provider and its sign-in flow; not built. The table becomes the list of git servers whose
    host keys the admin pinned (Host, Fingerprints, Used by), the button reads "Add a git server", and the card
    "Deploy key" becomes the list of deploy keys in use (domain, account, fingerprint), since each domain has its
    own.
  - 023: nothing changes on the page; the two fields now act (see Who may back up and restore).
  - 107, 109: the "Last backup" column and line and the two buttons that milestone 6 left out are shown.
  - 036: Create token offers the third kind, "Deploy one site only", with a domain.

### Routes

Every route needs a session of its level. POST changes, GET shows. At User level the account is always the
session's account, read from the session and never from the address or a form. `{domain}` follows milestone 3's
rule and must be finished; `{database}` follows milestone 6's; `{number}` follows milestone 2's.

- Backups: `/user/backups` (111); POST `/user/backups/create`; GET `/user/backups/restore` (`?file=`, 112); POST
  `/user/backups/restore`; POST `/user/backups/delete` (one `file`). `file` must be one of the names 111 itself
  lists at that moment; anything else is 403. "Download" is milestone 5's `/user/files/download` and "Upload a
  backup" its `/user/files/upload`, both with the folder `backups`.
- Databases: POST `/user/databases/{database}/export`; GET and POST `/user/databases/{database}/import`.
- Cron jobs, under `/user/domains/{domain}`: `/cron-jobs` (135); POST `/cron-jobs/add`; POST `/cron-jobs/delete`
  (the ticked rows by their number, at most 100, each a job of the session's account, or the whole request is
  refused).
- Deployments, under `/user/domains/{domain}`: `/deployments` (142); GET and POST `/deployments/edit`; POST
  `/deployments/key` (a new key); POST `/deployments/script`; POST `/deployments/deploy`; POST
  `/deployments/{number}/again`; GET `/deployments/{number}` (the output); POST `/deployments/remove`. `{number}`
  must be a deployment of that domain, else 403.
- Admin level: `/admin/backups` (032, milestone 2's list words); GET and POST `/admin/backups/schedule`; POST
  `/admin/backups/run`; POST `/admin/backups/{number}/delete`. `/admin/backup-storage` (038); GET and POST
  `/admin/backup-storage/add`; GET `/admin/backup-storage/{number}`; GET and POST
  `/admin/backup-storage/{number}/edit`; POST `/admin/backup-storage/{number}/check`; POST
  `/admin/backup-storage/{number}/delete`. `/admin/source-control` (039); GET and POST
  `/admin/source-control/add`; GET and POST `/admin/source-control/{number}/edit`; POST
  `/admin/source-control/delete`.
- API: `POST /api/v1/domains/{domain}/deployments` answers 202 with `{"deployment":<number>}`; `GET
  /api/v1/domains/{domain}/deployments/{number}` answers commit, message, started, took and result. Both take a
  token that can do everything or a deploy token of exactly that domain; a deploy token gets 403 on every other
  address under `/api/`.
- A reseller or admin reaches the User-level routes by "Sign in as" only. Every POST route gets its phrase in
  milestone 2's table for acting sessions: "Create a backup", "Restore a backup", "Delete a backup", "Export a
  database", "Import a database", "Add a cron job", "Delete cron jobs", "Change a repository", "Make a deploy
  key", "Save a deploy script", "Deploy a site", "Remove a deployment".
- Status codes as before (422, 403, 500, and 503 with `Retry-After: 10` for milestone 3's lock). New: 503 with
  `Retry-After: 10` and "Another backup, restore or deployment is running. Try again in a moment." when the root
  service answers `busy`.
- After a POST that worked the browser is sent on with `?notice=`: to 111 with `backup-started`, `restore-started`
  or `backup-deleted`; to 109 with `export-started` or `import-started`; to 135 with `cron-job-added` or
  `cron-jobs-deleted`; to 142 with `repository-saved`, `key-made`, `script-saved`, `deployment-started` or
  `deployment-removed`; to 032 with `backup-run-started`, `schedule-saved` or `backup-run-deleted`; to 038 with
  `storage-added`, `storage-saved`, `storage-checked` or `storage-deleted`; to 039 with `git-server-added`,
  `git-server-saved` or `git-servers-deleted`.

### Names, numbers and where things live

Each is stated here once; the rest of the plan uses the words.

- The parts of a backup, by their form names: `domains_directory`, `subdomain_lists`, `pop_accounts`,
  `forwarders`, `autoresponders`, `vacation_messages`, `email_settings`, `ftp_accounts`, `ftp_settings`,
  `databases`.
- An account's backups lie in `backups` in its home (111's "/backups"), a folder of mode 0700 that the first
  backup makes; a backup file has mode 0600. Both differ from milestone 5's 0755 and 0644 on purpose: the web
  server's group can enter the home and needs nothing here.
- A backup the panel makes is named `backup-<Mon>-<D>-<YYYY>-<n>.tar.gz`: the English month in three letters, the
  day without a leading zero, the year, in the server's time zone, and for `<n>` the lowest number from 1 to 99
  that is free. A database export is `<database>-<Mon>-<D>-<YYYY>-<n>.sql.gz` in the same folder.
- 111 lists the regular files of `backups` whose names follow milestone 5's file name rule and end in `.tar.gz`,
  the newest 200 by their moment of change. "Created" is that moment, "Size" milestone 5's way of writing a size.
- Inside a backup: the manifest `panel.json` is at most 4194304 bytes, the sealed part `secrets.sealed` the same.
  A backup holds at most 2000000 entries. An entry's name is at most 4096 bytes and 255 names deep. A restore
  writes at most 107374182400 bytes (100 GiB) and then stops.
- The copy of a long job (backup, restore, export, import) sends a progress line every 10 seconds from a timer,
  whether or not an entry or a byte moved since the last one; so one slow statement of an import is no silence. A
  job whose copy sent no line for 120 seconds (it hangs or is gone) is ended, and so is one that has run for 21600
  seconds (6 hours), which is the only bound on a program that works without moving bytes. One long job per
  account and 4 on the server run at one moment. `panel-web` waits 150 seconds for each line of a long job.
- The free-space floor: no backup file is written to a filesystem of which less than 10 % is free (`statfs`:
  `Bavail` against `Blocks`).
- The key that seals: `/etc/server-panel/backup-secrets.key`, 32 random bytes, root, mode 0600. The root service
  makes it when it is missing and the mark `/etc/server-panel/backup-secrets.made` (empty, root, 0600) is missing
  too, and writes the mark with it. A key that is gone while the mark is there is never made again by itself (see
  Making a backup), and a restore never makes one.
- A cron job is five fields and a command. A field is at most 100 bytes; a command 1 to 500 bytes, a `%` counted
  as two. An account has at most 50 jobs. The crontab is `/var/spool/cron/crontabs/<username>`, written by
  `/usr/bin/crontab` alone.
- A deployment's files, all in the home and the account's own: `domains/<domain>/deploy/key` and `key.pub`,
  `domains/<domain>/deploy/repo` (a bare repository) and `domains/<domain>/deploy/script`. The site's files go to
  `domains/<domain>/public_html`.
- A repository address is at most 300 bytes, a branch at most 100, a deploy script at most 8192 bytes. One
  deployment runs at most 900 seconds; one per account and 2 on the server run at one moment. Of its output 65536
  bytes are kept, a line cut at 400 bytes. A domain keeps its last 20 deployments. A commit is 40 lower-case
  hexadecimal digits; of its message the first line is kept, at most 200 bytes.
- The root service's files for deployments: `/etc/server-panel/git/ssh_config` and
  `/etc/server-panel/git/known_hosts` (root, 0644, read by every account's git);
  `/var/lib/server-panel-deploy/<username>/` (root, group of the account, 0750) with `task.json` (0640) and
  `output`.
- At most 100 git servers, each with 1 to 5 host key lines. A host key line is a key type, one space and the key
  in base64, at most 1000 bytes; the types are `ssh-ed25519`, `ecdsa-sha2-nistp256`, `ecdsa-sha2-nistp384`,
  `ecdsa-sha2-nistp521` and `ssh-rsa`. A fingerprint is `SHA256:` and the SHA-256 of the decoded key in base64
  without padding, the form `ssh-keygen -l` prints.
- The server's own backups: `/var/lib/server-panel-backups` (root, group `panel-backup`, 0750) with
  `runs/<run>/<username>.tar.gz` (0640), `keys/<number>` (the private key of storage `<number>`, owner
  `panel-backup`, 0600) and `request/` (what one transfer needs). `<run>` is the run's start in UTC as
  `YYYYMMDD-HHMMSS`. At an SFTP storage a file is `<folder>/<run>-<username>.tar.gz`.
- At most 20 storages. One transfer of one file runs at most 21600 seconds; one transfer runs at a time.
- The schedule: off or every night at a whole hour, 0 to 23 (off; 3); daily backups kept, 1 to 90 (14); weekly
  backups kept, 0 to 52 (8).
- The system user `panel-backup`: locked, without a home and a shell, in no group but its own; it runs `sftp` and
  nothing else.

### Who may back up and restore (023's two settings)

- 111, 112 and their routes work on the session's account, for every role.
- "Allow a reseller to back up and restore his users": no reseller page for backups is drawn, so the setting
  governs the one way a reseller reaches a user's backups, "Sign in as". While it is off, every backup route
  answers 403 with "The administrator does not let resellers back up or restore their users." for a session in
  which a reseller acts as one of its users. An admin who acts as somebody is never refused by it.
- "Allow users with less than N % disk usage to create backups (0 is off, 100 is always)" governs "Create backup"
  for an account of the role user; resellers' and admins' own accounts are not bound by it, nor is an admin who
  acts as the user. 0: refused, "The administrator has turned backups by users off." 100, or an account without a
  disk space limit: allowed. Otherwise the job measures first: the request carries `max_home_bytes`, the account's
  disk space limit times N by 100, rounded down, and the account-work copy adds up the sizes of the regular files
  in the home without following a link. At that number or more nothing is written and the result reads "Backups
  are allowed below N % disk usage."; a folder the copy cannot read ends the job the same way with "The disk usage
  could not be measured."
- That figure is the account's word (milestone 5): the copy runs as the account. It is a brake for honest accounts
  until milestone 10 puts root's own figure in its place, and the plan claims no more for it. Databases are not in
  it, as milestone 6 says.
- Restoring, deleting, export and import are not bound by the threshold.

### The backup file

- A gzip stream of a tar archive, written with Go's `compress/gzip` and `archive/tar` in the PAX format; no
  program is run for it. Every entry has the owner 0 and no owner names; who owns a file is never read from a
  backup.
- The first entry is `panel.json`, the manifest: `version` (1), `made` (the moment), `username`, `parts` (the form
  names that were ticked), `domains` (the account's finished domains), and one member per ticked part that is made
  of rows. Each holds, per domain, what the create form of that feature takes and nothing else: `subdomains`
  (labels); `mailboxes` (name and size limit); `forwarders` (name and destinations); `autoresponders` and
  `vacations` (their fields and their text); `email_settings` (the catch-all and the spam filters of milestone 7's
  page); `ftp_accounts` (access and local part); `ftp_settings` (anonymous FTP: on, upload, the welcome message);
  `databases` (each name with the names of its users). No password, no hash and no key is in it. `panel-web`
  writes it from its own tables; it is refused before the job starts when it would be over its cap.
- Then, for `domains_directory`: every entry under `domains` in the home, except each `domains/<domain>/mail` (it
  goes with `pop_accounts`) and each `domains/<domain>/deploy` (a repository is fetched again, and a private key
  does not belong in a file people download). For `pop_accounts`: `domains/<domain>/mail` of every domain and the
  account's own `Maildir`. For `databases`: one entry `databases/<database>.sql.gz` per database. Last, when there
  is anything to seal, `secrets.sealed`.
- An entry is a folder, a regular file or a link. A link is stored as its text and never followed; a file with
  several names is stored once per name; sockets, FIFOs and devices are left out and counted. An entry whose name
  breaks milestone 5's file name rule, or is too long or too deep, is left out and counted, as milestone 5's
  listing counts "names the panel cannot show". Of the mode the nine permission bits are stored.
- A file is opened without waiting and must then be a regular file (milestone 5's way with a FIFO). One that
  shrinks while it is read is filled up with zero bytes to the size its header names, one that grows is cut there;
  both are counted as "changed while they were read". A file or folder the account cannot read is left out and
  counted.
- The sealed part is the JSON of what only root has, encrypted with AES-256 in GCM under the key file
  (`crypto/aes`, `cipher.NewGCMWithRandomNonce`: a random 96-bit nonce in front, 28 bytes more than the text),
  with the associated data `server-panel backup secrets 1`, a line feed and the username. It holds, for the ticked
  parts only: for `ftp_accounts` the hash of each line of the account in `ftpd.passwd`, without a lock's `!`; for
  `pop_accounts` the hash of each of its lines in Dovecot's `passwd`; for `databases` the hash of each database
  user that is the account's name at `localhost`; for `domains_directory`, per domain, `pair.pem` when `panel-web`
  names the domain's certificate as pasted, and `request-key.pem` with `request.pem` when a request waits
  (milestone 8: a Let's Encrypt certificate is asked for again and a self-signed one made again).
- What sealing is worth: the account holds its backup and cannot read or change the sealed part; `panel-web` only
  passes the bytes of the whole file through on a download. A sealed part opens only on a server that has the same
  key file, and only for an account of the same username. On any other server, or when the key file was lost, the
  restore does everything else and says which passwords and certificates it could not bring back.
- A backup of the server (032) is the same file with every part, written to the run's folder instead of the home.

### Making a backup (111)

- At least one part must be ticked. The job is refused before it starts by the two settings above, when a long job
  of the account runs already, and for an account that has no home folder.
- The steps, as an Activity entry "Back up <username>" for the account, started by the session: "Read settings"
  (`panel-web` writes the manifest), "Write backup" (`create_backup`). The entry's output is the root service's
  own phrases and the counts.
- `create_backup` in order: check the request; under the one-operation lock read what is to be sealed and open the
  door of each database (see Databases in backups); start the copy and give the lock back; the copy measures when
  asked to, then writes the archive to `backups/.panel-<16 hex digits>.tmp` (milestone 5's temporary name, mode
  0600) and renames it to the first free backup name when the last byte is written; under the lock again close the
  doors. A job that fails or is ended removes its temporary file; no half backup ever stands under a backup name.
- A database is dumped into a temporary file of the same kind first, because an archive entry needs its size in
  front, and that file is removed when its entry is written.
- The result, kept for 111's card and written to the entry: the file's name and size; how many files, folders and
  links it holds; and, each with a count and at most 20 names: entries left out for their name, special files,
  entries that could not be read, files that changed, databases that could not be dumped (with the reason: no
  user, or the client's last line). A backup with something left out is still a backup and its card says what is
  missing.
- A full disk ends the job with "The disk is full." and nothing is kept. Before that comes the free-space floor:
  whoever writes a file (the copy in the home, the root service in a run's folder) asks `statfs` for the
  filesystem it writes to before the first byte and again after each 67108864 bytes, and below the floor the job
  ends with "Less than 10 % of the disk is free." and nothing is kept. So neither an account's backup nor a
  nightly run takes the last tenth of a disk that MariaDB, Exim and the panel's own database share. Until
  milestone 10 nothing else bounds the size of a backup, as with a file sent by FTP.
- A key file that is gone while its mark is there ends `create_backup` before anything is written, for a run and
  for an account alike: `failed`, with the output line "The key file /etc/server-panel/backup-secrets.key is gone.
  Put the copy back. To go on with a new key remove /etc/server-panel/backup-secrets.made; passwords and
  certificate keys in earlier backups can then never be read again." The account's card reads "Backups are not
  possible until the administrator has repaired this server's key file."; the paths stand in Activity only.
- "Delete" on a row is milestone 5's `delete_entries` for that one name in `backups`.

### Reading a backup file: what is checked before anything is written

A backup file is whatever an account uploaded or renamed into `backups`. The panel takes nothing in it on trust,
its own backups included, since the account can change those too.

- Who reads it: the account-work copy, as the account, through the `os.Root` of the home. Whatever the file says,
  the kernel lets the copy write only what the account itself could write, and the `os.Root` lets no name lead out
  of the home (milestone 5; a link in the way that leaves the home answers "path escapes from parent" and the
  entry is counted as refused).
- The file's own name: one of the names 111 lists, checked again by the root service against milestone 5's file
  name rule and the ending. It is opened without waiting and must be a regular file.
- The manifest: the first entry must be a regular file named `panel.json` of at most its cap, or the file "is not
  a backup made by this panel" and nothing happens. The copy sends it up as data lines; `panel-web` reads it as
  typed text: JSON without unknown, repeated or case-variant members (`encoding/json/v2`), `version` 1, and every
  value by the rule of the feature it belongs to at the moment it is used (see Restoring). The `username` must be
  the session's account, or the restore is refused: "This backup was made for the account <name>." That is no
  protection, since anyone can write a name into a file; it keeps database names and paths fitting. The protection
  is that every change is made for the session's account by that feature's own rules.
- 112 shows the parts the manifest names, in the drawn order; a name that is none of the ten is ignored.
- Every later entry, before it is used:
  - Its type must be a folder, a regular file or a symbolic link. Hard links, devices, FIFOs and every other type
    are skipped and counted.
  - Its name must be valid UTF-8, within the two caps, and every name between its slashes must pass milestone 5's
    file name rule, so no empty name, no `.` and no `..`, hence no leading `/`. Anything else is skipped and
    counted. One `/` at the end of a folder's name is taken off before that check and of no other entry's: the
    panel's writer puts it there, as tar programs do. The check is the plan's own and does not rest on
    `archive/tar`, which hands on a name that is not local unless told otherwise (its documentation, under
    `tarinsecurepath`).
  - Its name must lie in what was ticked and what the root service allowed for this job: `domains/<domain>/...`
    for a domain of the request, outside `mail` and `deploy`, with `domains_directory`;
    `domains/<domain>/mail/<name>/...` for a name that stands in that domain's `mailboxes` file at that moment
    (milestone 7; read by the root service, not sent by anyone), and `Maildir/...`, with `pop_accounts`;
    `databases/<database>.sql.gz` for a database of the request; `secrets.sealed`. Everything else is skipped and
    counted as "outside the chosen parts". Nothing is ever written to the home folder itself or to `backups`.
  - The entries and the bytes are counted against the two caps; at either cap the restore stops and says so. Every
    entry counts toward the entry cap, skipped or not. Bytes count toward the byte cap when they are written into
    the home or handed to the database client; the bytes of a skipped entry are read past and count for nothing.
    What a compressed file unfolds to is bounded by that and by the six hours, not by the size of the upload.
  - Of the mode only the nine permission bits are taken, and a folder the restore makes always gets the owner's
    three. No owner, group, time of access, extended attribute or other header is used. The moment of change is
    set on files.
  - A link's text is at most 4096 bytes without a zero byte and is written as it is. It may name a place outside
    the home, like any link the account can make by FTP; the sites follow none (milestone 3).
- How an entry is written: a folder that is missing is made; a folder that is there keeps its mode. A file goes to
  milestone 5's temporary name in its folder and is renamed over the name; a link replaces a file or link of that
  name. A name that is a folder now and a file or link in the backup, or the other way round, is left as it is and
  counted.
- `secrets.sealed` is at most its cap and goes up to the root service, never further. The root service opens it
  with the key file and the username of the request. One that does not open, or whose inner `username` is not the
  request's, is not used and the result says "The passwords and certificates in this backup cannot be read on this
  server."; no reason is given.
- A broken gzip stream or archive ends the restore where it broke. What was restored up to there stays, and the
  result says how far it came.

### Restoring (112)

- "Restore selected items" starts a job for the ticked parts that the manifest names, as an Activity entry
  "Restore <username> from a backup" with the steps "Read backup", "Restore settings", "Restore files and
  databases", "Restore passwords and certificates". The file's name is text somebody typed and is not in the
  entry's title; the output names it in Go's quoted form.
- A restore works inside the session's account and nowhere else, and it never creates, deletes, suspends or moves
  a domain. A domain in the backup that is not a finished domain of the account now is skipped with everything
  under it and named in the result.
- "Restore settings" is done by `panel-web` and by nothing new: for each row of a ticked part it calls the same
  function the page of that feature calls (milestone 3's subdomains, milestone 7's mailboxes, forwarders,
  autoresponders, vacation messages, catch-all and filters, milestone 5's FTP accounts and anonymous FTP,
  milestone 6's databases and users), for the session's account, in that order. So every rule, limit, cap and name
  check of those plans holds for a restore as for the form, and every change leaves the trace its page leaves. A
  row whose name is there already gets the backup's values; one that is missing is created; one that is refused (a
  rule, a limit, a name another account holds, a server that is not installed) is counted with its reason; nothing
  is deleted.
- A mailbox, FTP account or database user that the restore creates needs a password by its rule. It gets 24 random
  characters of a-z, A-Z and 0-9, which nobody sees (a test holds that each of the three password rules takes
  them); the last step puts the backup's hash in its place.
- "Restore files and databases" is `restore_backup` with the lists the root service checks itself: the domains
  (each the account's by its record), the databases (each a row of the account, with one of its users), and which
  parts were ticked.
- What "replaces what the account has now" means, part by part: a file of the backup replaces the file of that
  name, and files that were added since stay; a table of a dump replaces the table of that name, and other tables
  stay; a row's values replace the row's; a password hash replaces the hash, also of an account that existed
  already; a pasted certificate replaces the stored one.
- "Restore passwords and certificates" is the end of `restore_backup`, under the one-operation lock, with what the
  sealed part held (see The root service). For every certificate it stored, `panel-web` then does what it does
  after a paste on 133 (milestone 8): the row, `write_site`, the reload.
- The result on 111's card: per part how many rows were set or created and how many left out and why; how many
  files, folders and links were written; the counts of skipped entries by their reason; per database whether its
  import ended well, else the client's last line; which passwords and certificates were put back and which were
  not.
- When `panel-web` or the root service stops while a job runs, the job is over: a backup leaves nothing, a restore
  leaves what it had done. At its start `panel-web` marks every job that still reads "running" as failed with "The
  panel was restarted."; a restore can be run again and ends in the same state.

### Databases in backups, Export and Import (107, 109)

- Milestone 6's warning is kept by never giving root's rights to a dump or to SQL from a file. Both run as the
  account's system user (the account-work copy starts the program), signed in to MariaDB as one of that database's
  own users, which has rights on that one database and on nothing else.
- The door: MariaDB lets a user have two ways in. For the length of a job the root service adds the second one to
  the chosen user, sign-in over the socket for exactly the system user of the account, and takes it away
  afterwards. Open: `ALTER USER '<user>'@'localhost' IDENTIFIED VIA mysql_native_password USING '<hash>' OR
  unix_socket AS '<username>'`. Close: the same without the `OR` part. `<hash>` is the user's own, read at that
  moment with a new statement form of milestone 6's client (the words `hash`, then user, host, plugin and
  authentication string of `mysql.global_priv` in hexadecimal); it must be `*` and 40 hexadecimal digits and the
  plugin `mysql_native_password`, or the user is not touched. No password is known or needed, and the user's
  password is the same before and after. Tried on MariaDB 11.8.6: with the door open the system user `alice` came
  in as `alice_site` without a password and another system user was refused (error 1698); after the close `alice`
  was refused too (1045) and the connection cap was as before.
- While a door is open, a program of the account can sign in as that database user without the password. That
  gives the account nothing: the user is its own, with a password it set.
- Which user: the first by name of the database's users in `panel-web`'s rows. The root service checks in its
  picture that it is the account's name at `localhost` and holds the grant on that database. A database without a
  user cannot be dumped or imported: "Create a database user first."
- Doors are closed at the end of each job whether it worked or not, at the start of the next job of that account,
  and by `close_database_doors` for every account with a database when `panel-web` starts (in the entry "Bring the
  database server in step"). Closing sets a user to its own hash again and changes nothing for a user whose door
  was never open.
- A root service that dies in the middle of a job closes nothing. So when the connection of a long job with a door
  breaks before the answer, its row does not read failed at once: `panel-web` sends `close_database_doors` for
  that account, again every 60 seconds until the root service answers, and only then sets the row to failed. The
  door of a root service that was started again is closed within a minute, without a start of `panel-web`.
- The dump, as the account: `/usr/bin/mariadb-dump --no-defaults --protocol=socket
  --socket=/run/mysqld/mysqld.sock --user=<user> --single-transaction --skip-lock-tables --routines --triggers
  --events --no-tablespaces --hex-blob --default-character-set=utf8mb4 <database>`, its output through gzip.
  Tried: exit 0, no `USE` and no `CREATE DATABASE` in it, tables, a view, a trigger, a procedure and an event
  included (the event with its maker as definer; the import below brought it back, enabled); exit 2 for a database
  the user has no rights on, and for a user without the `EVENT` right, which milestone 6's `ALL PRIVILEGES` holds.
- The import, as the account: `/usr/bin/mariadb --no-defaults --protocol=socket --socket=/run/mysqld/mysqld.sock
  --user=<user> --batch --skip-column-names --binary-mode --local-infile=0 --default-character-set=utf8mb4
  --connect-timeout=10 --skip-print-query-on-error <database>`, the SQL on standard input. The client stops at the
  first statement that fails and exits with 1 (tried); what ran before it stays.
- What SQL from a file can do, tried as that user with one statement each, every one refused with exit 1 and
  nothing done: a table in another database (1142), `USE mysql` (1044), `CREATE DATABASE` under its own and under
  another prefix (1044), `GRANT ALL ON *.*` (1698), `CREATE USER` (1227), a procedure, a view and a trigger with
  another user or root as definer (1227, "SET USER privilege"), `LOAD DATA LOCAL INFILE` (4166), `LOAD DATA
  INFILE` (1698), `SELECT ... INTO OUTFILE` (1227), `SET GLOBAL` (1227); the client's own `\!`, `system` and
  `source` were not run ("Unknown command", 1064). Whatever the client itself could be made to do, it runs as the
  account's system user.
- The only two changing arguments are the user and the database, both milestone 6's names (lower-case letters,
  digits and `_` after the prefix), each a whole argument that cannot begin with `-`.
- "Export" on 109 starts a long job that writes the export file into `backups`; the notice links to that folder in
  the file manager. "Import" leads to a page with one field, "File in your home folder" (milestone 5's path rule;
  the name must end in `.sql` or `.sql.gz`; a regular file), and the sentence "Tables in the file replace tables
  of the same name." Its result on 109 is "Imported." or "The import stopped:" and the client's last line, cut at
  400 bytes with every byte outside 0x20 to 0x7E written `?`. That line is the account's own SQL and the server's
  answer to it, shown to that account alone.
- "Last backup" on 107 and 109 is the moment the newest backup of the account, export or backup of the server
  finished that holds that database's dump; "Never" before the first.

### Long jobs

- A backup, a restore, an export and an import can take longer than any page waits and longer than milestone 3's
  60 seconds for a program. They are long jobs: `panel-web` answers the form at once, runs the job in the
  background on a connection of its own to the root service, and the page shows its state.
- On the root service's side a long job is a home operation of milestone 5 with other limits: it is started under
  the one-operation lock and then runs beside other operations; it takes the lock again only for the short root
  parts named in each operation; it is a conversation in which the copy's progress lines (how many entries and
  bytes, which database) are passed on as `{"progress":...}`. The limits are those under Names, numbers; a job is
  also ended when `panel-web` closes the connection. Ending is milestone 5's: the copy's input is closed, it
  removes its temporary file, and what is left of it and of a client it started is killed 5 seconds later, by
  process group.
- One long job per account: a second one is answered `busy` by the root service and refused by `panel-web` before
  that, from its own row. The row, one per account, holds the kind, the state (running, done, failed, stopped),
  start and end, the file's name and the result; it is what 111 and 109 show.
- Stop: an admin stops the entry in Activity (milestone 3). The job looks at the mark before each step and at each
  progress line, and closes the connection.
- Each long job is an Activity entry for the account, started by the session. A backup's and a restore's steps are
  named in their parts; an export and an import have one step each.
- A long job does not hold milestone 3's lock of `sites`. The account can be changed while its backup is written;
  the backup then holds what the copy met when it came by.

### Cron jobs (135)

- A job is added with five fields and a command and is one line of the account's crontab. Rows are deleted by
  ticking them. There is no edit: delete and add.
- A field is `*`, or `*/<step>`, or one to twenty items joined by commas, an item being a number, or a range
  `<low>-<high>` with low not above high, or a range with `/<step>`. Numbers are decimal digits without a sign:
  minute 0 to 59, hour 0 to 23, day 1 to 31, month 1 to 12, weekday 0 to 7. A step is 1 up to the field's highest
  number. No names of months or days, no `@daily` and its kin, no spaces. So a field holds digits, `*`, `,`, `-`
  and `/` and nothing else.
- A command is its 1 to 500 bytes, each from 0x20 to 0x7E, and neither begins nor ends with a space. So it holds
  no line break and no control character and stays one line of the file.
- What is typed is what `/bin/sh` gets. cron ends a command at its first `%` and hands the rest to it as input,
  redirections included, without a word (tried: `echo a%b > file` wrote no file); it turns `\%` into `%` and
  leaves every other backslash (tried, also inside quotes). So `write_crontab` writes each `%` of a command as
  `\%`, and a command in which a `%` stands directly after a `\` is refused, since cron has no way to hand that on
  ("Write % without a backslash in front of it."). With a `%` counted as two bytes the written command stays
  within the 500.
- The same six values twice are refused ("This job is in the list already."), and so is the 51st job.
- `cronjobs` does an add, a delete and the start-up write under one lock of its own, for all accounts: read the
  rows, check the cap and the double, send `write_crontab` or `remove_crontab`, store the change. Two adds at one
  moment therefore cannot each write a file without the other's job, nor pass the cap together. One lock is
  enough: the root service does one such operation at a time anyway.
- The command is the account's own code, run by cron as the account's system user through `/bin/sh`, with what
  that user may do and no more; an account can run its own code already, as PHP and CGI. The rules are there so
  that what is typed stays one job on one line of a file the root service writes, and nothing else in that file.
- The file is written whole from the rows by `write_crontab`: the line `# Written by the server panel. A change
  made by hand is overwritten.`, the line `MAILTO=""`, then per job the five fields and the command (each `%` as
  `\%`) with single spaces between and a line feed. It is handed to `/usr/bin/crontab -u <username> -` on standard
  input. cron refuses a file it does not like and leaves the one that is installed (tried); the operation then
  answers `failed` and the row is not stored.
- With no job left the crontab is removed (`remove_crontab`).
- `MAILTO=""` means cron mails nothing; a job that wants a log writes one.
- Tried on Ubuntu 26.04 with `cron` 3.0pl1-200ubuntu1: a job of a user with the shell `/usr/sbin/nologin` and a
  locked password, as the panel's accounts are, ran at the next minute as that user with `HOME=/home/<username>`
  and `SHELL=/bin/sh`; cron takes a command of 998 bytes and refuses 999; minute 61, weekday 8 and a file without
  a last line feed are refused with exit 1.
- When `panel-web` starts, as the entry "Bring the cron jobs in step" started by "Panel": `write_crontab` for
  every account that has rows and is not kept out, `remove_crontab` for every account that is kept out. A failure
  is logged and the panel serves all the same.

### Deployments (142)

- A deployment brings one branch of one git repository into a domain's `public_html` and then runs the domain's
  deploy script. Everything it does, it does as the account, with the account's rights, inside a unit of its own
  (see the units).
- Only SSH. A repository address has one of two forms, `<user>@<host>:<path>` or
  `ssh://<user>@<host>[:<port>]/<path>`: `<user>` 1 to 32 of A-Z, a-z, 0-9, `_`, `.` and `-`, not beginning with
  `-` or `.`; `<host>` by the hostname rule (a name, not an address); `<port>` 1 to 65535 without a leading zero;
  `<path>` 1 to 200 of A-Z, a-z, 0-9, `.`, `_`, `-`, `/` and `~`, not beginning with `-`. The host, with its port,
  must be one of the git servers of 039, or the form is refused: "The administrator has not added <host> to Source
  control."
- A branch is 1 to 100 of A-Z, a-z, 0-9, `.`, `_`, `-` and `/`; no part between slashes is empty, begins with `.`
  or `-`, or ends in `.lock`; it holds no `..` and does not end with `.` (`git check-ref-format refs/heads/a..b`
  exits 1).
- The deploy key belongs to the domain. The first save of the repository makes it (`make_deploy_key`: Ed25519, no
  passphrase) in the domain's `deploy` folder, and 142 shows the public half as `ssh-ed25519 <key> <domain> deploy
  key` with "Copy" and "Add this key to the repository as a read-only deploy key." The comment is written by the
  panel, not read from the file. "Make a new key" replaces it. The private half lies in the account's home: it
  opens only what that account's repository lets it open.
  - Why not one key for the server, as 039 draws: every account would deploy with it, so any account could name
    another customer's repository and have it checked out into its own site.
- "Deploy now" and "Deploy this commit again" start a deployment in the background; the row reads "Running" and
  the page loads again every 2 seconds. A second one for the same account, or a third on the server, is refused
  (503, as above). At its start `panel-web` sets every deployment row that still reads "Running" to "Failed" with
  the output line "The panel was restarted."; a deploy unit that still runs then is left to its end, and the root
  service answers `busy` for that account until it is over.
- The steps, each a program with these arguments and nothing else that changes. `<repo>`, `<key>`, `<html>` and
  `<script>` are the paths under Names, numbers, built from the checked username and domain:
  - When `<repo>` is missing: `/usr/bin/git init -q --bare <repo>`.
  - For "Deploy now": `/usr/bin/git --git-dir=<repo> fetch --quiet --no-tags --force -- <address>
    +refs/heads/<branch>:refs/heads/<branch>`, then `/usr/bin/git --git-dir=<repo> rev-parse --verify --quiet
    refs/heads/<branch>^{commit}`, whose one line must be a commit. For "again" the commit comes from the row and
    nothing is fetched.
  - `/usr/bin/git --git-dir=<repo> --work-tree=<html> checkout --quiet --force --detach <commit>`.
  - `/usr/bin/git --git-dir=<repo> log -1 --format=%s <commit>` for the message.
  - When the script is not empty: the text is written to `<script>` and `/bin/sh <script>` runs in `<html>`.
- git's environment, whole: `HOME=/home/<username>`, `PATH=/usr/bin:/bin`, `LANG=C`, `GIT_CONFIG_NOSYSTEM=1`,
  `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_TERMINAL_PROMPT=0`, `GIT_ALLOW_PROTOCOL=ssh`, and
  `GIT_SSH_COMMAND=/usr/bin/ssh -F /etc/server-panel/git/ssh_config -i <key>`. That last value is read by a shell;
  the only changing parts in it are the username and the domain, whose rules allow nothing a shell reads
  specially. The script's environment is `HOME`, `LANG=C` and `PATH=/usr/local/bin:/usr/bin:/bin`.
- `/etc/server-panel/git/ssh_config`, whole, the same for everyone:

```
Host *
    BatchMode yes
    StrictHostKeyChecking yes
    UserKnownHostsFile /etc/server-panel/git/known_hosts
    GlobalKnownHostsFile /dev/null
    IdentitiesOnly yes
    IdentityAgent none
    ForwardAgent no
    PreferredAuthentications publickey
    ControlPath none
    UpdateHostKeys no
    CheckHostIP no
    ConnectTimeout 15
    ServerAliveInterval 15
    ServerAliveCountMax 4
```

- What that was seen to do (git 2.53.0, OpenSSH 10.2p1): both address forms fetched; a host that is not in
  `known_hosts`, or is there with another key, is refused ("Host key verification failed.") and nothing is asked;
  a `ProxyCommand` in the account's own `~/.ssh/config` was not run, because `-F` names the file that is read.
  Refused by git before anything ran: `ext::` ("transport 'ext' not allowed"), `file://` and a plain path,
  `https://`, a host or a path that begins with `-` ("strange hostname", "strange pathname"). The address rule
  lets none of these through in the first place; `GIT_ALLOW_PROTOCOL` is the second lock.
- What a checkout does to the site, seen: files of the commit are written, a file that was in the last commit and
  is not in this one is removed, a file git never knew (an upload) stays. An earlier commit checked out again
  brings its files back. The repository is not in `public_html`, so no `.git` folder is served. A link in the
  repository is checked out as a link.
- The deploy script is the account's own text, run as the account. It may hold anything; the limits are those of
  the unit. The drawn script calls `composer`, `npm` and `wp`: the panel installs none of them (see Needs Chris).
- The repository's own configuration and hooks lie in the account's home and can make git run programs. That is
  the same as the script: the account's code, as the account.
- The result: "Failed" with the step that failed when a program exits other than 0 or the time is up; otherwise
  the newest deployment that worked reads "Live" and every earlier one "Replaced". A failed fetch changes nothing
  in the site; a checkout that fails half-way or a script that fails leaves the files as far as it came, and
  "Deploy this commit again" on the last "Replaced" row is the way back.
- The output page shows the kept output of the steps, each byte outside 0x20 to 0x7E written `?`, escaped like
  every text. A commit's message is text from outside and is cut and shown the same way (a message
  `<script>alert(1)</script>` came through git unchanged, so the escaping is what counts).
- "Remove deployment" removes the rows and the history. The `deploy` folder stays for the account to delete in the
  file manager.
- Deployments write no Activity entry: like a file upload they change the account's own content and have their own
  history. The API route starts the same job as "Deploy now", for the domain's account, and the row's "started by"
  names the token as milestone 2 writes it.

### Source control (039)

- The list of git servers: a host (the hostname rule), a port (22 when empty) and the host key lines the admin
  pastes, as `ssh-keyscan <host>` prints them without the host in front; the page says so and shows each line's
  fingerprint to compare with what the provider publishes. A line is checked as said under Names, numbers: a known
  type, base64 that decodes, and decoded bytes that begin with that type's name.
- Every save writes `known_hosts` whole (`write_git_hosts`): per key the line `<host> <type> <key>` for port 22
  and `[<host>]:<port> <type> <key>` for any other (both forms tried; the bracket form does not serve port 22).
  ssh takes whichever of a host's pinned key types the server has (tried with only an ECDSA line, only an RSA
  line, and two lines).
- A server that a deployment row names cannot be deleted: "2 sites deploy from this server."
- "Edit" (the host in the table leads to it) changes the host key lines of a server and nothing else. The host,
  the port and the row's number stay, so the sites that deploy from it are not touched; it is how a host key that
  the provider replaced is put right while sites deploy from that host. It is saved like an add, through
  `write_git_hosts`.
- What the list is and is not: it makes sure a fetch never trusts a host key that nobody looked at. It is no fence
  around accounts: a deploy script, like an account's PHP, reaches the network as it likes until the firewall
  (10).
- "Deploy keys in use" lists, for every domain with a repository, the domain, the account and the key's
  fingerprint, read from the stored public half.

### Backups of the server (032)

- A run backs up every finished account, in the order of their usernames: one `create_backup` per account with
  every part and no threshold, written to the run's folder. It is an Activity entry for "Server": "Nightly backup"
  started by "Panel" for a scheduled run (as 034 draws it), "Backup" started by the admin for "Back up now". Its
  steps are "Back up <username>" and, with an SFTP storage, "Send <username> to <storage>". One run at a time;
  "Back up now" during a run is refused.
- An account whose `create_backup` is answered `busy` (a long job of its own runs, or the server's four places are
  taken) is put at the end of the run and asked again when the others are done, at most 3 times with 600 seconds
  between. After that its step fails with "Another backup or restore of <username> was still running." and the run
  reads "Failed", so a file that is missing from a run is never missing without a word.
- At its start `panel-web` sets a run that still reads "Running" to "Failed", as milestone 2 does with its
  Activity entry; the files it had made stay and count. Otherwise that row would refuse every later run. A
  scheduled run that ended so is not started a second time that day.
- A kept-out account is backed up without its databases: its database users are locked (milestone 6) and the panel
  does not unlock them for a backup. The step's output says so.
- With the storage "This server" the files stay in the run's folder. With an SFTP storage each file is sent when
  it is made and removed here when the send ended well; one whose send failed stays here and is named in the
  output, and the later accounts are still tried.
- The row: "Taken" the start; "Contains" the number of domains and of databases in the files that were made ("12
  sites, 3 databases"); "Size" the sum of the files; "Stored at" the storage; "Status" "Complete" when every step
  ended well, "Failed" otherwise, "Stopped" after Stop. The row menu has "Show in Activity" and "Delete", which
  removes the run's files here and at the storage and then the row.
- The schedule (Edit schedule): on or off, the hour, the two numbers kept, the storage. `panel-web` looks once a
  minute: when the schedule is on, the server's local time is at or past today's hour and no scheduled run started
  today, it starts one. So a panel that was down at 03:00 backs up when it is up again that day.
- What is kept, worked out after every scheduled run whatever its status, over scheduled runs only: the newest N
  Complete runs (the daily ones); of the older Complete runs the newest of each calendar week, Monday first, for
  the newest M such weeks (the weekly ones); a run that is not Complete while it is one of the newest N scheduled
  runs. Every other scheduled run is deleted as the row menu deletes it. So at most 2N + M scheduled runs lie at a
  storage, also when run after run fails. Runs started by "Back up now" are never deleted by the schedule.
- With "This server" those runs lie on the server's own disk, each a copy of every home. The free-space floor
  (Making a backup) ends an account's step before the disk is full; the run then reads "Failed" and says why.
- What a run is not: a way to build a lost server again by itself. The panel's database
  `/var/lib/server-panel/panel.db` (accounts, packages, domains, every row) and the key file are in no run, and a
  restore creates neither an account nor a domain. The server's owner keeps a copy of both next to the runs;
  without the database, accounts and domains are made again by hand before each file is restored on 111, and
  without the key file the passwords and certificate keys of every run are lost. Whether a copied database alone
  brings the system users and homes back was not tried (see Needs Chris).
- A file of a run is restored by hand: the server's owner copies it into the account's `backups` and gives it to
  the account's user; the account then restores it on 111, and its sealed part opens because the server and the
  username are the same. A page for that is not drawn (see Left out).
- A run's files are as readable as the place they lie in. At an SFTP storage they are not encrypted by the panel;
  only the sealed part is.

### Backup storage (038)

- "This server" is always there, cannot be deleted and has no fields: it is the folder under Names, numbers. No
  path is typed anywhere.
- Add storage takes, for the one other kind SFTP: a name (milestone 2's rule for a line of text, 1 to 50
  characters, unique); a host (the hostname rule); a port (22 when empty); a user, 1 to 32 of a-z, 0-9, `_`, `.`
  and `-`, beginning with a letter, a digit or `_`; a folder, 1 to 8 names of A-Z, a-z, 0-9, `.`, `_` and `-`
  joined by `/`, with or without a `/` in front, no name `.` or `..` or beginning with `-`, at most 200 bytes
  (`backups` when empty); and the server's host key lines, as on 039.
- Saving makes the storage's key (`make_storage_key`) and leads to the storage's page, which shows the public half
  with "Copy" and "Add this line to the authorized keys of <user> at <host>, then press Check." No password is
  asked for or stored.
- "Check" and every run's first send do one transfer that makes the folder and lists it; "Status" is "Reachable"
  or "Not reachable" with the moment, and before the first check "Not checked yet".
- A transfer is OpenSSH's `sftp` with a batch file, run by `panel-backup` in a unit of its own that has the
  network (see the units); the root service has none. Sending one file is, as tried: `-mkdir` for each level of
  the folder (the `-` lets a folder that exists pass), `put <file> <name>.part`, `rename <name>.part <name>`.
  Removing is `rm <name>` per file. A batch stops at the first line that fails and `sftp` then exits with 1
  (tried).
- "Used" is the sum of the sizes of the files the panel's rows say are there.
- A storage that the schedule names or that a run's row names cannot be deleted; deleting removes its key.
- "Edit" on a storage's page takes the fields of Add storage again, by the same rules. The row's number and the
  storage's key stay, so the schedule and the runs that name it are not touched, and "Status" goes back to "Not
  checked yet". It is how a host that moved, a changed folder or a replaced host key is put right. The page says
  "Files that were sent before stay where they were sent."; the panel moves none, and deleting such a run later
  removes nothing at the new place (`-rm` passes). "This server" has no fields and no edit.

### Suspended and deleted accounts

- An account that is kept out has no crontab: `remove_crontab` is a step of the suspend entry, "Remove cron jobs
  of <username>", for the account and each user kept out with it, before milestone 5's `end_account_processes`, so
  that no job starts after the processes were ended. The rows stay; unsuspending writes the crontab again.
- A kept-out account has no session and its token-started deployments are refused by `panel-web` (403), so no long
  job and no deployment starts for it. One that runs when the account is suspended is ended by
  `end_account_processes`: the copy and the processes of a deployment are the account's, in whichever unit they
  run, and the job or deployment ends as failed.
- Deleting a domain removes its deployment rows and its deploy tokens (see the tables), so a name that is
  registered again starts without a token; its `deploy` folder goes with the domain's folder. Deleting an
  account removes its crontab (the step above, before `delete_user`), its rows of this milestone and
  `/var/lib/server-panel-deploy/<username>`. Its files in runs of the server stay until those runs go.
- `delete_user` checks one thing more: it removes the account's crontab itself before `userdel` (tried: `userdel
  --remove` leaves `/var/spool/cron/crontabs/<username>` behind, owned by the old uid), with `crontab -u
  <username> -r` while the system has the user and by removing the file when it does not.

### The root service

Its request form, "a panel account", "the domain is the account's" (the record), its one operation at a time, its
way of running programs, the account-work copy with its conversations and fixed codes, and the error codes
`invalid`, `exists`, `missing`, `too_many`, `unreachable`, `failed` and `busy` are those of milestones 3 to 8.
Every field is checked again with the functions of `cronrules`, `deployrules` and `backuprules` and of the earlier
rule packages, before anything is touched.

How it grows:

- What of a request reaches a command line, each a whole argument that cannot begin with `-`: the username
  (`crontab -u`, and inside the unit name `server-panel-deploy@<username>.service`); a database and a database
  user (the dump and the client); a domain (inside the comment and the path of `ssh-keygen`); a storage's number.
  Inside the deploy unit, as the account: the repository address after `--`, the branch inside a refspec, the
  commit. Nothing else.
- What reaches a file the root service writes: a cron job's fields and command (the crontab); a host, a port and
  host key lines (the two `known_hosts`); a storage's host, port and user (its `ssh_config`); a storage's folder,
  a run and a username (the batch file). Each by its rule, and none of the rules allows a space, a quote, a line
  break or a control character, except a cron command, which may hold spaces and printable ASCII and is the rest
  of its line.
- What becomes a path: a username, a domain, a storage's number and a run, each one path element after its rule; a
  backup's file name and an import's path only as names through the `os.Root` of the home.
- The copy now runs three programs, each as the account, with the arguments written in this plan, the environment
  `LANG=C` and `PATH=/usr/bin:/bin` and nothing else, its output read through a pipe: `ssh-keygen`, `mariadb-dump`
  and `mariadb`. Milestone 5's "no program" holds for every other home operation.
- Long jobs, as said under Long jobs. Their room is counted apart from milestone 5's 4 and 32.
- Two units are started with `/usr/bin/systemctl start`, as milestone 8 starts certbot's, each with a lock of its
  own beside the one-operation lock and the same order of locks: the lock of the unit first, inside it the
  one-operation lock once to check and prepare and once to read the result, given back while the unit runs. The
  deploy unit has one lock per account and at most 2 held at a time, with a limit of 920 seconds for the command;
  the transfer unit has one lock and a limit of 21660 seconds. `panel-web` waits 930 seconds for `deploy` and
  21670 for a transfer.
- A unit's `output` file is opened through an `os.Root` of its folder without waiting, must be a regular file, and
  at most 131072 bytes of it are read. It is text from outside: for a deployment the account's, for a transfer the
  other server's.
- "cron is installed" means `/usr/bin/crontab` and `/var/spool/cron/crontabs` are there; "git is installed" means
  `/usr/bin/git`, `/usr/bin/ssh-keygen`, the deploy unit's file and `/var/lib/server-panel-deploy`; "transfers are
  installed" means `/usr/bin/sftp`, the transfer unit's file and `/var/lib/server-panel-backups`. Without them the
  operations that only take away answer ok and the others `unreachable`, so accounts are created, suspended and
  deleted on such a server as before.
- The log line of an operation names the operation, the account, the domain or database and the outcome; never a
  cron command, a deploy script, a repository address, a hash, a key or a file's name other than in Go's quoted
  form.

The operations it adds, each with its fields:

- `write_crontab` (`username`, `jobs`, 1 to 50, each `minute`, `hour`, `day`, `month`, `weekday`, `command`).
  Checks: a panel account; every value by its rule; no job twice. Runs `/usr/bin/crontab -u <username> -` with the
  file on standard input.
- `remove_crontab` (`username`). Checks: the username rule, since the account may be half deleted. When
  `/var/spool/cron/crontabs/<username>` is not there (`Lstat`), nothing. When the system has the user,
  `/usr/bin/crontab -u <username> -r`; otherwise the file is removed.
- `write_git_hosts` (`hosts`, 0 to 100, each `host`, `port`, `keys` of 1 to 5 lines). Checks: the rules; no host
  with the same port twice; no line twice. Writes `ssh_config` from its fixed text and `known_hosts` from the
  list, each as a new file that is renamed. No program.
- `make_deploy_key` (`username`, `domain`, `replace`). A home operation. Checks: a panel account; the domain is
  the account's. The copy makes `domains/<domain>/deploy` (0700) when it is missing, removes `key` and `key.pub`
  with `replace`, and when `key` is not there runs `/usr/bin/ssh-keygen -q -t ed25519 -N "" -C "<domain> deploy
  key" -f /home/<username>/domains/<domain>/deploy/key`. It answers the second field of `key.pub`, read as a
  regular file of at most 1000 bytes. The root service takes it only as base64 of 51 bytes that begin with the
  name `ssh-ed25519`; anything else is `failed`.
- `deploy` (`username`, `domain`, `repository`, `branch`, `commit` empty or a commit, `script`). Checks: a panel
  account; the domain is the account's; the rules; the address's host with its port stands in `known_hosts` as the
  root service wrote it (`missing` otherwise); `key` is a regular file of the account (`Lstat` as root;
  `missing`); room (`busy`). Makes the account's folder under `/var/lib/server-panel-deploy`, writes `task.json`
  (the checked fields), starts the unit and reads `output`. Answers in `result` whether it ended well, the step it
  failed at, the commit and the message, each taken only in its form, and in `output` the kept lines.
- `read_backup_manifest` (`username`, `file`). A home operation, a conversation as `read_file`. Checks: a panel
  account; the file's name. Sends the manifest or answers `missing`, `not_file`, `too_large` or the new code
  `not_backup`.
- `create_backup` (`username`, `destination` `home` or `run`, `run` only with `run`, `parts`, `domains`, `pasted`
  as domains, `databases` each a `name` and a `user`, `max_home_bytes` from 0 to 9007199254740991; then the
  manifest as data lines and `end`). A long job. Checks: a panel account; the home is a folder owned by the
  account; every part a known name, none twice; every domain the account's, none twice; `pasted` among `domains`;
  every database and user the account's name, none twice, and in the picture as said under Databases in backups
  (one that is not is left out and named, not an error). Then what Making a backup says. With `run` the copy sends
  the archive as data lines, as `read_file` sends a file, and the root service writes them to
  `runs/<run>/<username>.tar.gz` through a new file that is renamed. Answers the name, the size and the counts.
- `restore_backup` (`username`, `file`, `parts`, `domains`, `databases` each a `name` and a `user`). A long job.
  The same checks. Under the lock it reads, for `pop_accounts`, the names in each domain's `mailboxes` file and
  opens the doors; the copy then does what Reading a backup file says and sends the sealed part up; under the lock
  again the root service closes the doors, opens the sealed part and puts back, for the ticked parts:
  - for `ftp_accounts`: for each name in it that is a line of this account in `ftpd.passwd` now, the hash, when it
    has milestone 5's form; a lock's `!` stays. The file is written as milestone 5 writes it.
  - for `pop_accounts`: for the username and for each `<name>@<domain>` in it that has a line in Dovecot's
    `passwd` now and whose domain is the account's, the hash, when it has milestone 7's form; then the name is
    kicked, as `set_mail_password` does.
  - for `databases`: for each user in it that is the account's name and stands in the picture at `localhost` with
    the plugin `mysql_native_password`, the close statement with the backup's hash, when it is `*` and 40
    hexadecimal digits, and `KILL USER`.
  - for `domains_directory`: for each domain of the request, a `pair.pem` in it goes through every check of
    milestone 8's `store_certificate` with the names of the domain's site file as they are now and is stored when
    it passes; `request-key.pem` and `request.pem` are written when no request waits, the key loads, the request's
    signature holds and its public key is that key's.
  - It answers per kind which names were set and which were in the backup but not on the server, and the facts of
    each stored certificate. Never a hash and never a key.
- `export_database` (`username`, `database`, `user`) and `import_database` (the same and `path`). Long jobs with
  one door. Checks: a panel account; the names; the user in the picture; for the import milestone 5's path rule
  and the ending.
- `close_database_doors` (`username`). Checks: the username rule. From the picture and the hash form: the close
  statement for every user at `localhost` that is the account's name, has the plugin `mysql_native_password` and a
  hash of the form. No such user, or no MariaDB: ok.
- `make_storage_key` (`storage`, a number from 2 to 2147483647, `replace`) and `remove_storage_key` (`storage`).
  The first runs, as root, `/usr/bin/ssh-keygen -q -t ed25519 -N "" -C "server-panel backup storage <number>" -f
  /var/lib/server-panel-backups/keys/<number>` when the key is not there, gives the key file to `panel-backup`
  with mode 0600 and answers the public half in the form `make_deploy_key` takes.
- `check_storage` (`storage`, `host`, `port`, `user`, `folder`, `keys`), `send_backup` (the same and `run`,
  `username`) and `remove_stored` (the same and `files`, 1 to 500, each a `run` and a `username`). Checks: the
  rules; the storage's key is there (`missing`); for a send the file is there. Writes `request/ssh_config`,
  `request/known_hosts` and `request/batch` (root, group `panel-backup`, 0640), starts the transfer unit, and
  answers ok when the command exits with 0, `failed` with the last 40 lines of `request/output` otherwise. After a
  send that ended well it removes the file from the run's folder.
- `remove_run` (`run`). Checks: the form of a run. Removes `runs/<run>` with what it holds, through an `os.Root`
  of `runs`. Fine when it is not there.
- `delete_user` removes the account's crontab as `remove_crontab` does and
  `/var/lib/server-panel-deploy/<username>`, past its checks and before `userdel`.

A storage's `ssh_config`, whole, and the batch of a send:

```
Host storage
    HostName <host>
    Port <port>
    User <user>
    IdentityFile /var/lib/server-panel-backups/keys/<number>
    IdentitiesOnly yes
    IdentityAgent none
    BatchMode yes
    StrictHostKeyChecking yes
    UserKnownHostsFile /var/lib/server-panel-backups/request/known_hosts
    GlobalKnownHostsFile /dev/null
    PreferredAuthentications publickey
    ForwardAgent no
    ControlPath none
    UpdateHostKeys no
    CheckHostIP no
    ConnectTimeout 15
    ServerAliveInterval 15
    ServerAliveCountMax 4
```

```
-mkdir <first level of the folder>
-mkdir <first level>/<second level>
put /var/lib/server-panel-backups/runs/<run>/<username>.tar.gz <folder>/<run>-<username>.tar.gz.part
rename <folder>/<run>-<username>.tar.gz.part <folder>/<run>-<username>.tar.gz
```

A check's batch is the `-mkdir` lines and `ls <folder>`; a removal's is one `-rm <folder>/<run>-<username>.tar.gz`
per file, so a file that is gone already passes.

The units:

- `server-panel-deploy@.service`, new, a template whose instance is the username: `Type=oneshot`, `User=%i`,
  `Group=%i`, `WorkingDirectory=/home/%i`, `TimeoutStartSec=900`, `UMask=0022`, `StandardInput=null`,
  `StandardOutput=truncate:/var/lib/server-panel-deploy/%i/output`, `StandardError=inherit`, `TasksMax=256`,
  `MemoryMax=1G`, and `ExecStart=/usr/local/bin/panel-root deploy-work %i`. That mode of the program does nothing
  as uid 0 or for a task that names another user; its first step is `prctl(PR_SET_DUMPABLE, 0)`; it reads
  `task.json`, checks every field again, runs the steps under Deployments with the programs' output on pipes, and
  writes `output` itself, within the cap. The account's programs get no handle on that file.
- Its sandbox: `ProtectSystem=strict`, `ProtectHome=tmpfs` with `BindPaths=/home/%i` (the account sees its own
  home and no other; tried), `PrivateTmp`, `PrivateDevices`, `PrivateIPC`, `ProtectHostname`, `ProtectClock`,
  `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectKernelLogs`, `ProtectControlGroups`,
  `ProtectProc=invisible`, `ProcSubset=pid`, an empty `CapabilityBoundingSet`, `NoNewPrivileges`,
  `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6`, `RestrictNamespaces`, `RestrictRealtime`,
  `RestrictSUIDSGID`, `LockPersonality`, `SystemCallArchitectures=native`, `SystemCallFilter=@system-service`,
  `SystemCallFilter=~@privileged @resources` and `SystemCallErrorNumber=EPERM`. It has the network: the root unit
  keeps `PrivateNetwork=yes`, and git is not its child. Tried with a stand-in for the program: a fetch over SSH
  and a checkout ran as the account, `/etc` was read-only, `/home` held the one home, a `sleep` the script left
  behind was gone when the unit ended, an instance for `root` or for a name without a user did not start, and
  `systemd-analyze security` gave 1.3. `MemoryDenyWriteExecute` is not set: deploy scripts run PHP and other
  interpreters.
- `server-panel-transfer.service`, new: `Type=oneshot`, `User=panel-backup`, `Group=panel-backup`,
  `WorkingDirectory=/var/lib/server-panel-backups/request`, `TimeoutStartSec=21600`, `UMask=0077`,
  `StandardOutput=truncate:/var/lib/server-panel-backups/request/output`, `StandardError=inherit`, and one command
  with nothing in it that changes: `ExecStart=/usr/bin/sftp -F /var/lib/server-panel-backups/request/ssh_config -b
  /var/lib/server-panel-backups/request/batch storage`. The sandbox is the deploy unit's with `ProtectHome=yes` in
  place of its two home lines, without `TasksMax` and `MemoryMax`, and with `MemoryDenyWriteExecute`. Tried: a
  file of 3000000 bytes was sent, renamed, listed and removed at an `sshd` in the same container; a batch that
  failed made the command exit with 1; 1.3.
- `panel-root.service`: `ReadWritePaths` gains `-/var/spool/cron/crontabs`, `-/var/lib/server-panel-deploy` and
  `-/var/lib/server-panel-backups`. Nothing else changes; `PrivateNetwork=yes` stays. Tried from a unit with
  today's sandbox lines, milestone 3's four changes and the first of these paths: `crontab -u` installed and
  removed a crontab, and cron ran a job installed so (the file then has the group `panel` instead of `crontab`,
  because `NoNewPrivileges` takes the program's set-group-id away; cron took it); a Go program that starts another
  as the account's uid and gid without other groups ran the dump, the client and `ssh-keygen`. Not tried there:
  `ssh-keygen` as root, and the real `panel-root`; they are stage 1.
- `panel-web.service` does not change and still runs no program. It reads no backup and no key.
- Ubuntu's `cron.service` is used as installed (enabled by the package, seen).

### The install step

`deploy/install-backups-cron-git.sh`, run once as root after the certificates' script, with a step in the README;
the try-out image runs it too. It does exactly this:

- `apt-get install --yes cron git openssh-client` (in 26.04's archive: 3.0pl1-200ubuntu1, 1:2.53.0-1ubuntu1.2,
  1:10.2p1-2ubuntu3.8; `mariadb-dump` came with milestone 6's `mariadb-client`).
- `deploy/server-panel.conf`, the sysusers file, gains the line for `panel-backup`.
- Makes `/etc/server-panel/git` (0755), `/var/lib/server-panel-deploy` (root, 0711),
  `/var/lib/server-panel-backups` with `runs`, `keys` and `request` (root, group `panel-backup`, 0750).
- Writes the two unit files and runs `systemctl daemon-reload`.

The key file and the two files under `/etc/server-panel/git` are made by the root service, so a server without
this step still starts.

### Code

- New packages, each one job: `cronrules`, `deployrules`, `backuprules` (the rules of this plan; they import
  nothing of the panel and both programs use them); `backupfile` (the manifest's type, and the archive's writer
  and reader with every check under Reading a backup file, over `io` and a small file interface, so it is tested
  without root and without a home); `cronjobs`, `gitservers`, `deployments` (rows, service, the background run);
  `backups` (an account's backups, export, import, the long-job rows, the restore of settings); `serverbackups`
  (storages, runs, the schedule, what is kept).
- Changed: `rootapi` (the requests); `rootservice` (the operations, the sealing, the two unit starts; its
  account-work part gets the archive work, the three programs and the mode `deploy-work`); `web` (the pages, the
  home links, 107 and 109); `activity` (the phrases); `apitokens` and `api` (the third kind and the two routes);
  `settings` (the schedule's five values); `accounts` (the suspend and delete steps through the function `cmd`
  hands it); `cmd/panel-web` (wiring, the minute's look, the start-up entries); `cmd/panel-root` (the mode);
  `deploy/` (the script, the units, the try-out image).
- Dependencies point one way: the rule packages and `backupfile` import nothing of the panel; `rootservice`
  imports them and `rootapi`; the feature packages import `rootapi` and their rules. `backups` restores settings
  through one small interface per part that `cmd/panel-web` fills with the functions of `sites`, `mail`, `ftp` and
  `databases`, so it imports none of them and they do not import it; `databases` gets "Last backup" the same way.
  What is kept and whether a run is due are functions of a list and a moment, without a clock or a database.
- No new Go dependency. `archive/tar`, `compress/gzip`, `crypto/aes`, `crypto/cipher`, `crypto/sha256`, `os.Root`
  and `syscall.Statfs` are the standard library's.
- Tables: `cron_jobs` (number, username, the five fields, command, added); `git_servers` (number, host, port, key
  lines, added); `deployments` (domain, username, repository, branch, script, public key, changed);
  `deployment_runs` (number, domain, commit, message, started, milliseconds, result, output, started by);
  `account_jobs` (username, kind, state, started, ended, file, result as JSON); `database_backups` (database,
  moment); `backup_storages` (number, name, kind, host, port, user, folder, key lines, public key, reachable,
  checked; row 1 is "This server"); `backup_runs` (number, run, scheduled, started, ended, started by, storage,
  state, domains, databases, bytes); `backup_run_files` (run, username, bytes, where it lies). The schedule is
  five rows of milestone 2's settings. `api_tokens` gains the domain of a deploy token, referring to `domains
  (name)` with ON DELETE CASCADE like everything that hangs on a domain (milestone 3).

### Tests

- `cronrules`: every field at its two ends and one past them; a step of 0 and one above the range; a range that
  runs backwards; 21 items; names, `@daily`, a space, a tab, a sign; a command of 0, 1, 500 and 501 bytes, with a
  line feed, a tab, a byte of 0x7F, a non-ASCII letter, a space in front and at the end; a `%`, `\%` and `\\%`;
  250 and 251 `%`. The file `write_crontab` builds against a golden file that holds a job with `%`. `cronjobs`:
  two adds of one account at one moment end as two rows and one file with both, and at 49 jobs as one refusal.
- `deployrules`: both address forms; `ext::`, `file://`, `https://`, a path alone, a user, host or path that
  begins with `-`, a space, a quote, `$(`, a backtick, a port of 0 and 65536, an address as host, 301 bytes;
  branches with `..`, `.lock`, a leading `-`, an empty part, 101 bytes. Host key lines: every type from a key
  `ssh-keygen` made, a type that does not match its bytes, broken base64, a second space, 1001 bytes; the
  fingerprint against `ssh-keygen -l`.
- `backuprules`: the backup and export names over a month's end, the 99th and the 100th of a day; storage user and
  folder with `..`, a leading `-`, a space, 9 levels, 201 bytes; a run's form.
- `backupfile`, the writer: a tree with a link, a FIFO, a file that shrinks and one that grows while read, a name
  with a control character, an unreadable folder; read back with the reader and with `tar tzf` in the container
  run.
- `backupfile`, the reader, against archives built by hand, each must write nothing outside what is allowed: a
  name with `..`, an absolute name, an empty name between slashes, a folder with one `/` at its end (taken), with
  two and a file with one (skipped), a name of 4097 bytes, 256 levels; a link to
  `/etc` followed by an entry through it; a hard link; a device; a FIFO; a mode with the set-user-id bit; an entry
  outside the ticked parts, in `backups`, in `deploy`, in the mail folder of a name that is no mailbox; a first
  entry that is not `panel.json`, one over the cap; 2000001 entries, all of them skipped ones; a sparse entry that
  claims more than the cap;
  a gzip stream cut in the middle; a file that is no gzip at all. A fuzz test over the reader with the rule
  "nothing is written outside the folder it was given".
- The manifest: unknown, repeated and case-variant members; a wrong version; another username; a part that is no
  part; every row's value refused by the feature's own rule (a stand-in for the interface records what it was
  called with).
- Sealing: opens again; does not open with another username, another key, one changed byte, a cut end; an empty
  and an over-long part.
- `backups`: the two settings in every combination of role and acting session; one job per account; the result's
  sentences; a job left "running" at a start; a job with a door whose connection breaks asks for the doors to be
  closed until it is answered and reads failed only then.
- `deployments`: a row left "Running" at a start reads "Failed" and the next deployment starts; a deploy token is
  gone with its domain and answers 401 after the name is registered again.
- `serverbackups`: what is kept, over made-up lists (fewer runs than N, failed runs between, nothing but failed
  runs, a week without a Complete run, M of 0); whether a run is due at 02:59, 03:00, after a day without the
  panel, and with the schedule off; a run left "Running" at a start reads "Failed" and "Back up now" works again;
  an account answered `busy` is asked again at the end, and after the third time its step and the run fail; an
  edit of a storage keeps its number and its key. `gitservers`: an edit changes the key lines and nothing else.
- `rootservice`, with a stand-in system as today: every operation's refusals field by field; the crontab,
  `known_hosts`, `ssh_config` and batch files against golden files; the order of the locks around a unit start; a
  second deployment and a second long job answered `busy`; the deploy result when `output` is a FIFO, a link, over
  the cap or full of control characters; a copy that sends no line for 120 seconds is ended and one whose program
  is silent while the timer's lines come is not; the free-space floor before the first byte and in the middle of
  a file, with a stand-in for `statfs`; the key file missing without its mark (made) and with it (refused, for a
  backup; a restore makes none either way).
- `web`: every page against its drawing's texts; the 403s (another account's backup name, deployment number, cron
  job; the reseller setting); the 503; escaping of a commit message, a file name and an import's error line.
- The container run, on the try-out image with systemd, by a script kept in `deploy/try-out`: a cron job runs as
  the account and stops when the account is suspended; a deployment from a git server in the container over SSH, a
  second commit, "again", a failing script, a script that outlives the time, a host that is not pinned; a backup
  of an account with a site, mail, an FTP account, a database with a view, a trigger and an event, and a pasted
  certificate;
  the same account emptied and restored, after which the FTP, mail and database passwords sign in as before and
  the certificate is served; a restore of that file by another account (refused), and of a hostile archive from
  the reader's tests as an upload; an import of each hostile statement under Databases in backups; a door left
  open by a killed root service is closed within a minute of its next start, while `panel-web` runs on; a cron
  job `date +%F > file` writes the date; a run of the server to "This server" and to an `sshd`
  in the container, the schedule's hour, what is kept; a delete of an account leaves no crontab, no door and no
  deploy folder.

### Build order

Each stage ends with its tests green: (1) the trials that this plan could not do with the real program: `crontab`,
the copy with its three programs, the two units, each from `panel-root` under its real unit; (2) cron jobs with
suspend, delete and the start-up entry; (3) git servers, the deploy key, deployments and their page; (4) the token
kind and the API routes; (5) `backupfile`; (6) sealing, `create_backup`, long jobs and 111; (7) `restore_backup`,
the restore of settings and 112; (8) export, import and "Last backup"; (9) storages and transfers; (10) runs, the
schedule and what is kept; (11) the container run.

### Rules of earlier milestones that change

- Milestone 2: the two fields of 023 act; a token has a third kind; Activity gets the entries named above.
- Milestone 3: two more commands may run longer than 60 seconds (the two unit starts), and `panel-web` waits
  longer for them and for the lines of a long job than its 90 seconds; the suspend entry gets one more step and
  `delete_user` removes two more things.
- Milestone 5: the copy runs three named programs; long jobs have their own room and limits; `backups` and the
  files in it get the modes 0700 and 0600.
- Milestone 6: two statement forms more, the read of the hashes and `ALTER USER ... IDENTIFIED VIA
  mysql_native_password USING ... [OR unix_socket AS ...]`; "Bring the database server in step" also closes the
  doors; 107 and 109 are whole.
- Milestones 5 and 7: a restore writes a hash into `ftpd.passwd` and Dovecot's `passwd` that no password program
  made at that moment; it must have the form those programs print.
- Milestone 8: a certificate from a backup comes in through `store_certificate`'s checks. "No operation answers
  with a key" stays true: a key leaves the root service only inside a sealed part.

### What later milestones hook into

- Usage (10): an account's backups lie in its home and count with it; `/var/lib/server-panel-backups` is the
  server's own; the threshold of 023 takes root's figure in place of the copy's; the firewall has to let SSH out
  to the git servers and the storages. The trend of the backup size is not drawn.
- Monitoring (11): an alert for a failed or missing nightly run reads `backup_runs`; `cron` among the services.

### Left out

- Deploying by itself when a branch changes; connected provider accounts (039's GitHub and Forgejo rows); release
  folders; HTTPS repositories.
- S3-compatible storage, encryption of backups at a storage, and restoring a server backup from a page (by hand as
  said under Backups of the server).
- Editing a cron job; mailing a job's output; a "Stop" for the account's own long job (an admin has Activity's).
- Not in a backup, because the drawn parts do not name them: pointers, redirects, PHP settings, protected
  directories' users, DNS records, cron jobs, deployment settings and deploy keys, and files of the home outside
  `domains` and `Maildir`.
- Known limits:
  - A dump that holds a view, trigger, routine or event made by another user of the same database stops at that
    statement on import (error 1227, tried with two users). Most sites have one user per database.
  - Files are read one after the other while the site runs, so a backup is no picture of one moment; a database's
    dump is one (`--single-transaction`), for InnoDB tables.
  - The databases of a kept-out account are in no server backup while it is kept out.
  - An account's own program can call `crontab` and install jobs the page does not list, until the panel next
    writes the file. They run as the account, and suspension and deletion remove the file whatever it holds.
    Whether `/etc/cron.allow` should close that was not looked at.
  - While a door is open the account's programs sign in as that one database user without its password.
  - `panel-web` decides where the server's backups go and whose backup is restored from which file of that
    account's home. A `panel-web` that was taken over can therefore send the runs to a place of its choosing and
    start restores; it cannot read a sealed part, and a restore still writes only as the account.
  - `panel-backup` can read every file under `runs`.
  - A sealed part is bound to the server's key and the username. When an account is deleted and its username given
    again, a file of the old account opens for the new one; only the server's owner has such a file.
  - The size figure of a restored mailbox is the backup's until Dovecot counts again; not tried.
  - Nothing but the free-space floor bounds backups until milestone 10; under it an account's backups and the
    server's runs can take nine tenths of a disk.
  - A cron command with a `%` directly after a backslash is refused; such a job has to be written another way.

### Needs Chris

- S3-compatible storage, drawn on 038. Two ways, neither planned with: `rclone` 1.60.1 from universe has the
  options (`rclone help flags`: `--s3-provider`, `--s3-endpoint`, `--s3-access-key-id`, `--s3-secret-access-key`),
  but the archive has no S3 server to try it against, it would bring stored secrets, and its SFTP side refused a
  server whose pinned key was of one type only (see Checked); or a signer of the panel's own on `net/http`, which
  is code that signs requests with a secret. Until Chris chooses, 038 offers "This server" and SFTP.
- The drawn deploy script calls `composer`, `npm` and `wp`. Whether the install step brings any of them is
  Chris's; none is installed by this plan, and whether the archive has them was not looked up.
- Deploying when the branch changes (142's drawn line): a public address the git server calls with a secret, or
  the panel asking every few minutes. The API route with a deploy token covers a CI that calls the panel.
- A page to restore one account from a server backup is not drawn. By hand it is a copy and a `chown`; a row menu
  "Copy into the account's backups" would be a small addition.
- Whether the databases of suspended accounts belong in the nightly backup; it would mean unlocking their users
  for the dump.
- Whether a run should also hold the panel's own database and the key file, so that a lost server can be built
  again from the storage alone. Today the owner copies both by hand, only the key file's sentence on 032 reminds
  of it, and a key file at a storage would let whoever reads the storage open every sealed part.
- The free-space floor of 10 % and the answer to a key file that is gone (no backup until the owner puts it back
  or removes the mark) are this plan's choices; a setting for the first and a button for the second are not
  drawn.

### Checked for this plan (2026-12-11)

In throw-away containers of Ubuntu 26.04.1 (one running systemd 259 from the try-out image, two plain
`docker.io/library/ubuntu:26.04`), removed afterwards; nothing was installed on the host.

- `apt-cache policy`: `cron` 3.0pl1-200ubuntu1 (main), `git` 1:2.53.0-1ubuntu1.2, `openssh-client`
  1:10.2p1-2ubuntu3.8, `mariadb-client` 1:11.8.6-5ubuntu0.1 (owns `/usr/bin/mariadb-dump`), `rclone`
  1.60.1+dfsg-4ubuntu3.2 (universe).
- cron: everything under Cron jobs; also `crontab -u <user> -` writes the file with owner the user and mode 0600;
  `-r` and `-l` without a crontab exit 1 ("no crontab for"); an unknown user exits 1; `*/5 1-5/2 1,15 * 0,7`, a
  `%` in a command and the line `MAILTO=""` are taken; a refused file leaves the installed one ("errors in crontab
  file, can't install."); the package ships no `/etc/cron.allow` and no `/etc/cron.deny`; `userdel --remove`
  leaves the crontab. After the critic, with jobs that write into a file: `echo a%b > file` and `echo a\\%b >
  file` wrote no file (the command ends at the `%`, the redirection with it); `echo a\%b` wrote `a%b`; `date +\%F`
  the date; `'q\%q'` in single quotes `q%q`; `'a\\\%b'` reached the shell as `'a\\%b'`. So cron turns `\%` into
  `%`, keeps every other backslash, and cannot hand on a `%` behind one backslash.
- `ssh-keygen -q -t ed25519 -N "" -C <comment> -f <path>`, run as an account: exit 0, `key` with mode 0600 and
  `key.pub` as `ssh-ed25519 <68 characters> <comment>`; the decoded key is 51 bytes that begin with a length and
  `ssh-ed25519`; `SHA256:` and the unpadded base64 of its SHA-256 is what `ssh-keygen -lf` prints.
- git and ssh: everything under Deployments and Source control; also a branch that does not exist ("couldn't find
  remote ref", 128), a commit the repository does not have (128), a repository owned by another uid ("dubious
  ownership"), and that `GIT_CONFIG_NOSYSTEM=1` with `GIT_CONFIG_GLOBAL=/dev/null` leaves only the repository's
  own configuration (`git config --list --show-origin`).
- MariaDB 11.8.6: everything under Databases in backups; also `mysql.global_priv` shows the hash at the top and
  the second way under `auth_or` while a door is open, `JSON_VALUE(Priv, '$.plugin')` and
  `'$.authentication_string'` read plugin and hash, and `mariadb-dump --help` has no option about definers. After
  the critic: an event made by the database's user is in the dump (`CREATE DEFINER=<user>@localhost EVENT`), was
  dropped and came back enabled with the import; with the `EVENT` right taken away the dump exits 2 at `show
  events` (1044).
- `sftp -b` and the two units: as said under The units; also `df` and `rmdir` work in a batch and are not used.
- `rclone` 1.60.1 over SFTP with `known_hosts_file`: with only the server's Ed25519 key pinned, "knownhosts: key
  mismatch"; with all three of its keys a copy, a listing and a delete worked, with only the ECDSA one a listing.
  OpenSSH's `sftp` took the single Ed25519 line, and `ssh` a single pinned line of any of the three types.
- Go's documentation (`tools/go doc`): `os.Root` has `OpenFile`, `Lstat`, `Mkdir`, `Rename`, `Symlink`,
  `Readlink`, `Chmod`, `Chtimes` and `Remove`; `archive/tar`'s reader hands on a name that is not local unless
  `tarinsecurepath=0` is set, and never checks a link's target; `cipher.NewGCMWithRandomNonce` puts a random
  96-bit nonce in front and adds 28 bytes.
- Not tried, and therefore stage 1 or the container run: the real `panel-root` in every role above; `ssh-keygen`
  as root under the root unit's sandbox; the Go writer and reader on real homes; a door together with a locked
  database user; Dovecot's size file after a restore; a transfer to a real storage provider.

### Changed after the critic (2026-12-10)

Written on 2026-12-11, with two more trials under Checked (cron's `%`, a dump with an event). Fifteen findings;
fourteen held and are settled, one was turned down.

- 1, host keys and storages that cannot be changed once in use: settled. 039 gets "Edit" for a server's host key
  lines and 038 "Edit" for a storage's fields; both keep the row's number, a storage also its key. Routes,
  notices, the two sections and tests follow.
- 2, rows left at "Running" after a restart of `panel-web`: settled. At its start `panel-web` sets such deployment
  rows and runs to "Failed"; a deploy unit that still runs is covered by the root service's `busy`. Tests added.
- 3, nightly runs that fill the disk: settled. A free-space floor of 10 % for every backup file, asked before the
  first byte and every 64 MiB; what is kept is worked out after every scheduled run, and runs that are not
  Complete are kept only among the newest N, so at most 2N + M scheduled runs lie anywhere.
- 4, a busy account in a run: settled. It is asked again at the end of the run, three times, and then fails by
  name; the run reads "Failed".
- 5, `%` in a cron command: settled, after a trial. `write_crontab` writes `%` as `\%`; a `%` directly after a
  backslash is refused, because cron cannot hand that on; a `%` counts as two bytes.
- 6, two adds at one moment: settled. One lock in `cronjobs` around read, check, write and store.
- 7, a deploy token that outlives its domain: settled. The token's domain refers to `domains` with ON DELETE
  CASCADE.
- 8, the silence rule: settled. Progress lines come from a timer; silence means the copy hangs; skipped entries
  count toward the entry cap, their bytes do not count.
- 9, a folder's trailing slash: settled. The reader takes one `/` off a folder's name before the check.
- 10, `a..b` as a branch: settled. The rule says no `..`.
- 11, a run does not rebuild a server, and a key made again without a word: settled. A mark beside the key file;
  with the mark and without the key no backup is made and the output says what to do. "Backups of the server" says
  what a run does not hold. Whether a run should hold the panel's database and the key is under Needs Chris.
- 12, `--events` not tried: settled. Tried; the container run's database gets an event.
- 13, a door left open when the root service alone dies: settled. The job's own goroutine in `panel-web` asks for
  the doors to be closed every 60 seconds until the root service answers.
- 14, the 200 files of 111: settled. A line under the table says where the older ones are.
- 15, a possible over-build (the bare repository, "again", "Remove deployment", "Make a new key"): turned down.
  The bare repository keeps `.git` out of the served folder; "again" stands for the drawn switching back; without
  "Remove deployment" a git server that a site once used could never be deleted; "Make a new key" is the only
  answer to a deploy key that leaked from the home. Each is one route over an operation the plan has anyway.

## Milestone 10: server care and usage (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: an admin turns on a firewall the panel writes for nftables, adds rules, and sees the
addresses it blocks after failed sign-ins; sees which operating-system updates wait, installs them, restarts the
server and sets Ubuntu's automatic updates; gives SSH keys to root and to the accounts whose package has the SSH
tick; starts, stops and restarts the services; reads the server's logs; and sees which version of the panel runs.
Every night the root service counts each account's bandwidth from the web, FTP and mail logs and its disk space
from its home folder and its databases. The figures stand on the statistics pages, the account lists and the home
pages, and they act: a user over its bandwidth limit is suspended until the next month, a reseller only when
Administrator settings says so, warnings go out at fixed marks, a full account can add nothing through the panel,
and a reseller cannot hand out more than it has unless overselling is on. A suspended account's system user is
locked. Nothing an admin types reaches a firewall file, an SSH file or a command line other than as a number, an
address or a key that the root service parsed and wrote anew.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- Admin level: System / services info (021), Complete usage statistics (022), Panel updates (024) with a licences
  page (not drawn: one heading and one `pre` per piece of software), Firewall (028) with Add firewall rule (149)
  and a Block an address dialog (not drawn: Address, For how long), Operating system updates (029), SSH keys (030)
  with an Add key dialog (not drawn: Name, Public key, Logs in as, Current password), Logs (033).
- Reseller level: Reseller statistics (069), System / services info (072).
- User level: System / services info (087).
- Added to earlier pages: the Bandwidth and Disk columns of the account lists (006, 011, 016, 062) and of Domain
  setup (080); the Bandwidth and Disk usage lines of the account pages (012, 063); the Disk space and Bandwidth
  figures with their bars on the homes (058, 079), and Load, Memory, Disk, "Bandwidth this month" and Updates on
  the admin home (005) with its Reboot button; the rows Disk space and Bandwidth, the second sentence of the
  description and the drawn helper line of the E-mail field on Statistics / logs (082); the label "Suspended
  (bandwidth)" in the lists; the links to all of the above on the three homes.
- Left out of these pages (the number in brackets is the milestone that brings it; no number means not planned):
  - 021, 072, 087: the rows `php8.4-fpm` and `php8.2-fpm`. The archive has PHP 8.5 only (milestone 3).
  - 022, 069: the row "Mailing lists" (Chris's decision on Majordomo).
  - 024: the line "Newest version" with "Check now", the button "Update panel" and the card "Move or back up the
    panel". There is no update server and no signed release to check or fetch; see Panel updates and Needs Chris.
  - 028: blocks for failed mailbox and SSH sign-ins (11, see Blocked addresses for what stands in until then).
  - 030: the row "Server Panel". It is a leftover of the several-servers design: this panel logs in nowhere.
  - 080: "of 40 GB" behind a domain's bandwidth, and 081's Bandwidth and Disk space fields with their ticks. A
    limit per domain would need its own enforcement; the account's limit is the one that acts. See Left out.
  - 005: "Open alerts" (11).
- Differs from the drawing on purpose:
  - 021, 072, 087: the rows are the units this server has, under their unit names (`exim4`, not `exim`), with
    three the drawing lacks (`spamd`, `cron`, `ssh`). "Version" is the package's version.
  - 022: the heading "Usage stats for eth0" names the interface the server really has.
  - 024: the first card holds Version, Root service, Built with, Usage data and Licence, and under them the three
    lines that say how a new version is put in place.
  - 028: HTTPS is "TCP" (Apache serves no HTTP/3). The rows "This panel" and "Default rule" have no row menu: they
    cannot be removed. Reasons of blocks read as under Blocked addresses.
  - 149: "Port or range" takes up to 15 ports or ranges separated by commas, so that a drawn row such as "21, 25,
    587, 143, 993" can be made. "Allow from" is a text field, empty for "Anywhere" (its placeholder): a choice
    that also takes typed text needs a script the panel does not have.
  - 029: the helper lines say what Ubuntu does: "Ubuntu installs them once a day, between 06:00 and 07:00." and
    "The server restarts at 04:00 when an update needs it. If off, this page says when a restart is needed." The
    warning names the packages that ask for the restart and no number of days.
  - 030: the switch has three states (see SSH); its helper line reads "Only keys can log in: the ones below, and
    those of system users the panel does not manage." Keys found in root's own file are listed without a row menu.
  - 033: the time choices are those of 144 (Last hour, Last 24 hours, Everything), and "Follow new lines" reloads
    the page every 5 seconds, as 144 does.
  - 069: "Bandwidth is counted every night at midnight" stays; the count starts at ten past.
  - 082: bandwidth and disk are as of the last count, not of this minute.
  - 088: the drawn message "Your bandwidth is at 80%" is never sent. The mark is 75 %, as 075 and round 6's Usage
    by user draw it, so a user's list reads "Your bandwidth is at 75%".

### Routes

Every route needs a session of its level. POST changes, GET shows. Admin level is never reached through "Sign in
as", so none of the Admin routes has an acting session.

- Admin level: `/admin/services`, POST `/admin/services/control`; `/admin/usage`; `/admin/panel`,
  `/admin/panel/licences`; `/admin/firewall`, POST `/admin/firewall/switch`, GET and POST
  `/admin/firewall/rules/add` (GET is 028 with the dialog open, as milestone 3 opens 148), POST
  `/admin/firewall/rules/delete`, GET and POST `/admin/firewall/blocked/add`, POST
  `/admin/firewall/blocked/remove`; `/admin/updates`, POST `/admin/updates/check`, `/admin/updates/install`,
  `/admin/updates/automatic`; POST `/admin/restart` (from 029's "Restart now" and 005's "Reboot");
  `/admin/ssh-keys`, GET and POST `/admin/ssh-keys/add`, POST `/admin/ssh-keys/delete`, POST
  `/admin/ssh-keys/password-logins`; `/admin/logs` (`?log=`, `since=`, `q=`, `follow=1`).
- Reseller level: `/reseller/services`, `/reseller/statistics`.
- User level: `/user/services`. `/user/domains/{domain}/statistics` is milestone 3's.
- The delete and remove routes take the ticked or the one row by its own name: a rule by its number (milestone
  2's `{number}` rule), a block by its address, a key by its number. One that does not exist refuses the whole
  request and changes nothing.
- `/admin/restart` asks for milestone 3's typed confirmation with the word `restart`.
- Status codes as before: 422 with the reason at its field and nothing stored, 403, 500 with the cause in the
  server's log and in Activity, 503 with `Retry-After: 10` when another change of the same kind holds the lock.
- Notices: `rule-added`, `rule-deleted`, `firewall-on`, `firewall-off`, `address-blocked`, `address-unblocked`,
  `updates-check-started`, `updates-install-started`, `automatic-updates-saved`, `restart-started`, `key-added`,
  `key-deleted`, `password-logins-saved`, `service-started`, `service-stopped`, `service-restarted`. A service
  that did not do what was asked shows 151 with "Show details" leading to its Activity entry.

### Names, numbers and where things live

Each stands here once. The rules of this milestone that both programs use live in the package `carerules`.

- Sizes are counted in bytes. A megabyte is 1048576 bytes and a gigabyte 1024 megabytes; a package limit is in
  megabytes, as milestone 1 stores it. A size is written "640 MB" (whole megabytes, rounded down) below one
  gigabyte and otherwise in gigabytes with one decimal, rounded down, a ".0" left away ("1.3 GB", "38 GB"). With a
  limit it is "18.4 GB of 50 GB", in lists and on pages alike; without one the figure alone.
- A day is a calendar day and a month a calendar month in the server's time zone. A length of time is written in
  its largest unit ("41 days", "6 hours", "12 minutes"), and 021's Uptime in two ("41 days, 6 hours").
- A port is a whole number from 1 to 65535 without sign, space or leading zero. A port item is a port or two
  ports `a-b` with a below b. A rule's ports are 1 to 15 items joined by `,` or by `, `.
- A rule's protocol is `tcp`, `udp` or `both`. Its source is empty (anywhere) or an IPv4 prefix of 8 to 32 bits
  exactly as `netip.Prefix.String` writes it with the host bits zero; a typed address without a slash is taken as
  its `/32` and shown without it. Its note is 0 to 100 characters by milestone 2's rule for a one-line text. The
  firewall has at most 100 rules; two rules with the same ports, protocol and source are one too many.
- A blocked address is one IPv4 address exactly as `netip.Addr.String` writes it after `Unmap`, or, for IPv6, the
  /64 that holds the address, kept as its first address and shown with `/64` behind it (`2001:db8:1:2::/64`): a
  single line has a /64 or more, so one IPv6 address costs an attacker nothing. Neither has a zone, and neither is
  unspecified, loopback, link-local or multicast. At most 1000 are blocked at one moment. A block made by hand
  lasts 3600, 86400, 604800 or 2592000 seconds (an hour, a day, a week, 30 days); one made after failed sign-ins
  3600.
- Failed sign-ins: the number in Administrator settings ("Blacklist IPs after N failed sign-in attempts") within
  600 seconds from one address on one service, an IPv6 address counting as its /64. These are milestone 1's
  numbers; they now hold for FTP as well.
- An SSH key is typed as one line of at most 8192 bytes: a type, one space, base64, and optionally one space and a
  comment, which is thrown away. The type is one of `ssh-ed25519`, `ssh-rsa`, `ecdsa-sha2-nistp256`,
  `ecdsa-sha2-nistp384`, `ecdsa-sha2-nistp521`, `sk-ssh-ed25519@openssh.com` and
  `sk-ecdsa-sha2-nistp256@openssh.com`. The base64 is the standard alphabet with padding and decodes to a text
  that begins with a four-byte length and the same type, as every SSH public key does; an `ssh-rsa` key has a
  modulus of 2048 bits or more. So no option (`command=`, `environment=`) can come before the type. A key's
  fingerprint is `SHA256:` and the base64 without padding of the SHA-256 of the decoded text, which is what
  `ssh-keygen -l` prints (compared). A key's name is 1 to 64 characters by the one-line rule. One login (root, or
  one account) has at most 20 keys, and no key twice.
- Files of the firewall: `/etc/server-panel/firewall/ruleset.nft` (root, 0644) and the unit
  `server-panel-firewall.service`.
- Files of SSH: `/etc/ssh/sshd_config.d/00-server-panel.conf` (root, 0644); `/etc/server-panel/ssh/root` (root,
  0644); `/etc/server-panel/ssh/accounts/<username>` (root, group of the account, 0640; the folders root, 0755).
  The server reads a key file as the user who logs in (tried: a file of mode 0600 and owner root is refused with
  "Could not open user 'alice' authorized keys"; root with the account's group and 0640 works).
- Files of updates: `/etc/apt/apt.conf.d/52server-panel` (root, 0644); `/var/lib/server-panel-updates` (root,
  0700) with the two units' output files, `check-output` and `output`; the units
  `server-panel-apt-update.service` and `server-panel-apt-upgrade.service`.
- The services, each a unit, what it does and the package whose version is shown: `apache2.service` (Web server,
  `apache2`), `php8.5-fpm.service` (PHP, `php8.5-fpm`), `mariadb.service` (Databases, `mariadb-server`),
  `exim4.service` (Sends mail, `exim4-daemon-heavy`), `dovecot.service` (Mailboxes, `dovecot-imapd`),
  `spamd.service` (Spam filter, `spamd`), `proftpd.service` (FTP, `proftpd-core`), `named.service` (DNS, `bind9`),
  `cron.service` (Cron jobs, `cron`), `ssh.service` (SSH, `openssh-server`). The panel's own two units are not in
  the list: stopping one from a page of the panel ends the page.
- The logs of 033, each a key, its name and where it is read: `web-errors` (Web server errors,
  `/var/log/apache2/error.log`), `php` (PHP, `/var/log/php8.5-fpm.log`), `mail` (Mail, `/var/log/exim4/mainlog`),
  `mail-rejected` (Mail, refused, `/var/log/exim4/rejectlog`), `ftp` (FTP, `/var/log/proftpd/proftpd.log`),
  `ftp-transfers` (FTP transfers, `/var/log/proftpd/xferlog`), `updates` (Operating system updates,
  `/var/log/unattended-upgrades/unattended-upgrades.log`), and from the journal by unit: `mailboxes`
  (`dovecot.service`), `dns` (`named.service`), `databases` (`mariadb.service`), `ssh` (`ssh.service`), `cron`
  (`cron.service`), `panel` (`panel-web.service`), `root-service` (`panel-root.service`), and `system` (the whole
  journal from priority warning up). A site's own logs stay on 144.
- What the panel does by itself, started by "Panel": a look every 60 seconds (failed FTP sign-ins, blocks that
  ran out, the state of the services, the network counters), a look every hour (the partitions, when their
  period has passed), and the count at 00:10 (usage, the limits, the waiting updates, old rows).
- Warning marks of an account: 75 % and 100 % of its bandwidth limit and of its disk space limit (Claude's
  choice; 075 draws "Your bandwidth is at 75%" and no setting holds a mark).
- Kept: `bandwidth_days` rows 400 days, `sign_in_failures` rows 30 days; older ones go with the count at 00:10.
  `sign_in_failures` never holds more than 100000 rows: one more makes the oldest go.

### The firewall

- Stored: the setting `firewall_on` (off on a fresh install and after the schema step; Claude's choice, so that
  installing the panel never closes a port by itself) and the rows of `firewall_rules`. The schema step adds five
  rows, the ports the earlier milestones' services need: `22` tcp "SSH"; `80, 443` tcp "Web"; `53` both "DNS";
  `21, 49152-65534` tcp "FTP" (milestone 5's passive ports); `25, 587, 143, 993, 110, 995` tcp "Mail". They are
  ordinary rows: an admin deletes the ones the server does not need. MariaDB needs none (it listens on 127.0.0.1).
- 028 lists the rows by their lowest port, then "This panel" (the port `panel-web` listens on, TCP, Anywhere),
  then "All other, Any, Anywhere, Deny, Default rule". Every stored rule allows; the only refusal is the default.
- The whole firewall is one file that the root service writes from the description `panel-web` sends, and one
  command that loads it. The file, whole; lines in square brackets once per rule or address:

```
# Written by the server panel. A change made by hand is overwritten.
destroy table inet server_panel
table inet server_panel {
    set blocked4 {
        type ipv4_addr
        flags timeout
        [elements = { <address> timeout <seconds>s, ... }]
    }
    set blocked6 {
        type ipv6_addr
        flags timeout
        [elements = { <address> timeout <seconds>s, ... }]
    }
    chain input {
        type filter hook input priority filter; policy drop;
        iifname "lo" accept
        ip saddr @blocked4 drop
        ip6 saddr & ffff:ffff:ffff:ffff:: @blocked6 drop
        ct state established,related accept
        ct state invalid drop
        meta l4proto { icmp, ipv6-icmp } accept
        ip6 saddr fe80::/10 udp dport 546 accept
        tcp dport <panel port> accept
        [[ip saddr <prefix> ]tcp dport { <items> } accept]
        [[ip saddr <prefix> ]udp dport { <items> } accept]
        [[ip saddr <prefix> ]meta l4proto { tcp, udp } th dport { <items> } accept]
    }
}
```

- While the firewall is off the file is its first two lines, so loading it takes the panel's table away and
  leaves every other table alone (tried: a second table stayed).
- What the file means: what comes in from a blocked address is refused first, also on a connection that was open
  before the block and also as an answer to what the server itself began (tried: with the two lines below the
  `established` line, as this plan first had them, a connection opened before the block went on carrying data;
  above it the data stopped); an element of `blocked6` is the first address of a /64 and the line compares the
  sender's first 64 bits with it (tried: the element `2001:db8:1:2::` refused `2001:db8:1:2::abcd`); what else
  comes in is refused unless a line allows it; answers to what the server itself began are allowed; ICMP and the
  DHCPv6 client's port are allowed; what goes out and what is forwarded is not filtered (so git servers and
  backup storages are reached, milestone 9). The table is `inet`: a rule without a source
  holds for IPv4 and IPv6, a rule with a source for IPv4 only, since sources are IPv4 (Claude's choice, in line
  with the panel's addresses). No note and no other typed text is written into the file.
- `nft -f` takes the file whole or not at all. Tried: a file with a mistake in its last rule and one that names a
  set that does not exist both exited 1 and left the loaded rules as they were; overlapping items such as `80,
  70-90` are taken. So the load itself is the test, and there is no state in between.
- Adding a rule (149) is refused when a field breaks its rule or the cap is reached. Deleting removes the ticked
  row. Each change writes the row, sends the whole description (`write_firewall`) and, when the root service
  refuses or the load fails, takes the row change back and shows the form again with "The firewall did not accept
  the change. Nothing was changed."; the program's words go to the Activity entry and the server's log.
- The switch: turning it on sends the description with the rules; turning it off sends it without. Turning it on
  is refused with 422 while a port the SSH server listens on (from `read_ssh`: every port `sshd -T` names and
  every port `ssh.socket` listens on, see there) is in no rule without a source,
  unless the form carries the tick the refusal offers: "Turn on although SSH is closed to some or all addresses".
  The panel's own port is always open, so an admin who reaches the panel by its address can take a change back;
  an admin who reaches it through an SSH tunnel needs SSH, hence the tick.
- When `panel-web` starts it sends the description once, as the Activity entry "Bring the firewall in step"
  started by "Panel". At boot, before the panel runs, the unit loads the file as it was last written.
- Every change is an Activity entry with the one step "Write the firewall rules", runs under one lock in
  `firewall`, and waits for that lock as milestone 3's jobs wait for theirs.
- Without the firewall's program or unit (`write_firewall` answers `unreachable`) the page shows "The firewall is
  not installed on this server." and no form.

### Blocked addresses

- A block is a row: the address, why (`hand` with the admin's name, `panel` or `ftp`), and until when. While the
  row lives the address is in a set of the file with the seconds that remain, so the kernel lets it go by itself
  even when the panel is down. A blocked address reaches nothing on the server, the panel included.
- Blocks exist only while the firewall is on. While it is off, "Block an address" is refused ("Turn the firewall
  on first."), no block is made after failed sign-ins, the section reads "The firewall is off, so no address is
  blocked here.", and the panel's own refusal of milestone 1 goes on as before.
- By hand: an admin gives an address and one of the four lengths; an IPv6 address blocks its /64. Refused: an
  address that breaks the rule, one that is, or whose /64 holds, the address the request itself comes from or one
  the server carries (milestone 3's address list and the interfaces), and one that is blocked already.
- After failed sign-ins on the panel: when milestone 1's count refuses an address (sign-in forms and API tokens,
  milestone 2), `signin` calls a function `cmd` handed it, and the address is blocked until the same moment.
- After failed FTP sign-ins: the look every 60 seconds asks `read_ftp_sign_in_failures` for the failures since the
  last one it knows, stores each in `sign_in_failures` (service, address, moment), and blocks an address that
  reaches the number within the 600 seconds. A failure is a line of ProFTPD's log with "(Login failed)" or "no
  such user found" (see The root service for the exact form).
- SSH: the SSH server brakes failed sign-ins itself. Its `PerSourcePenalties` is on as shipped (`sshd -T`:
  `authfail:5 ... max:600`), so an address that fails is refused by the server for a growing time. The panel adds
  nothing to that in this milestone and does not count SSH failures (11). Mailboxes and sending: milestone 7 gave
  their brake to milestone 11, which adds two readers to what is built here.
- A block that finds the cap reached takes the place of the automatic block that runs out soonest, which is
  named in the server's log. Only when all 1000 were made by hand is an automatic block not made (and named in
  the log) and a block by hand refused. So failed sign-ins from many addresses cannot keep an admin from blocking.
- "Unblock" in the row menu removes the row, writes the firewall and, for a `panel` block, makes `signin` forget
  the address, so the admin's unblocking is whole.
- The reason shown: "Blocked by chris", "12 failed panel sign-ins today" or "212 failed FTP sign-ins today", the
  count being the address's rows of today in `sign_in_failures` (panel failures are stored there too, from the
  same function). "Blocked until" is the row's moment. Rows past their moment are removed by the look.
- Each block and unblock is an Activity entry ("Block 203.0.113.200", started by the admin or by "Panel") with
  the step "Write the firewall rules". When that step fails the row is taken back.

### Operating system updates

- What waits is what `apt-get --simulate --with-new-pkgs upgrade` would install, read by `read_updates`: one row
  per `Inst` line with the package, the installed version ("-" for a package that would be new), the available
  version, and the kind: "Security" when one of the line's suites ends in `-security`, otherwise "Regular". An
  update Ubuntu holds back for phasing is not in the list, since "Install" would not install it (seen). The
  filter is All kinds, Security or Regular; the list has milestone 2's paging. `osupdates` keeps an answer for 60
  seconds.
- "Check now" runs `apt-get update` in its unit (`refresh_updates`), as the Activity entry "Check for operating
  system updates". "Install all N" asks through a plain confirm dialog and runs the upgrade in its unit
  (`install_updates`), as the entry "Install operating system updates" with the steps "Install the updates" and
  "Read what waits now"; the last 40 lines of apt's output go to the entry. Both are long jobs in milestone 9's
  sense for `panel-web`: the form is answered at once with a notice, the job runs on a connection of its own,
  and the page shows "Updates are being installed." and reloads every 5 seconds until the entry has ended. While
  either runs, both buttons are refused (503).
- The upgrade never removes a package and keeps every configuration file as it is (see the unit). It is the one
  place where the running panel installs software; it installs only newer versions of what is installed and the
  packages those ask for. It can restart the services it upgrades. The panel's two programs are no packages and
  are not touched.
- "A restart is needed" is shown while `/run/reboot-required` exists, with the names from
  `/run/reboot-required.pkgs` (at most 20, each shown only when it follows the package-name rule); `panel-web`
  reads both files itself. "Restart now" and 005's "Reboot" ask for the typed word and send `restart_server`; the
  Activity entry "Restart the server" is written as done when the root service has answered.
- Automatic updates: the two switches show what is in effect, read with `read_updates` from apt's own
  configuration (`APT::Periodic::Unattended-Upgrade` not "0", and `Unattended-Upgrade::Automatic-Reboot` "true").
  Saving sends `write_automatic_updates`, which writes the panel's file; nothing about it is stored in the
  database, so the page can never disagree with the server. Until an admin saves, the panel writes no file and
  Ubuntu's own setting stands (on, without restart, as shipped). What is installed by itself is what
  `unattended-upgrades` installs as shipped: the release and security pockets.
- The tick "Security updates are waiting" of 037 acts: at 00:10, when the list holds security updates, each admin
  with the tick gets one notification through the channels it switched on (milestone 2's webhook, milestone 7's
  e-mail), "N security updates are waiting on <hostname>". The admin home's "Updates" line is from the same read.

### SSH keys and shell access

- The SSH server reads keys of panel accounts from files only the root service writes, and reads root's own file
  as before plus one file of the panel. The panel's part of the server's configuration, whole:

```
# Written by the server panel. A change made by hand is overwritten.
[PasswordAuthentication <yes|no>]
[KbdInteractiveAuthentication no]
Match User root
    AuthorizedKeysFile .ssh/authorized_keys .ssh/authorized_keys2 /etc/server-panel/ssh/root
Match Group panel-accounts
    AuthorizedKeysFile /etc/server-panel/ssh/accounts/%u
    PasswordAuthentication no
    KbdInteractiveAuthentication no
```

- Why a file outside the home: an account writes its own `~/.ssh/authorized_keys` through FTP, the file manager
  or PHP, and a key there logs in even when the shell is `nologin`, for forwarding. Tried on OpenSSH 10.2: with
  the shell `/usr/sbin/nologin` and a key, a shell was refused ("This account is currently not available.") and
  `ssh -N -L` still opened a port into the server. With the block above a key in the account's own file was
  refused ("Permission denied (publickey)") and only the root-held file counted; an account without such a file
  cannot log in at all (its system user has no password, milestone 1). So the package's SSH tick decides by
  whether the file exists, not by what the account keeps in its home.
- Why the name `00-`: the server takes the first value it reads, and cloud images bring `50-cloud-init.conf` with
  its own `PasswordAuthentication`. Tried: with the panel's file first its value won, a later file's other
  settings still held for everybody, and the two `Match` blocks did not reach past the end of the panel's file
  (`sshd -T -C user=root` and `user=alice`).
- Shell access: an account has it when it is finished, not kept out, its own SSH tick is on (an admin has it
  without a tick), and, for a user a reseller created, that reseller's tick "SSH access for users" is on. With
  shell access the system user's shell is `/bin/bash` and its key file holds its keys; without it the shell is
  `/usr/sbin/nologin` and there is no key file. `write_account_ssh` sets both from the account's whole
  description. It is sent when a key is added or deleted, as a step "Write SSH access of <username>" of every job
  that changes an account's limits, package or suspension (the function `cmd` hands `accounts`, milestones 3 and
  5), and for every account when `panel-web` starts ("Bring SSH in step", which also sends `write_ssh_server` and
  `write_root_keys`). Losing shell access does not end a session that is open; it ends when its owner leaves or
  the account is suspended.
- A shell gives an account what its PHP, its CGI scripts and its cron jobs already had: its own uid, its own
  home, and what everyone on the machine may read.
- Keys (030): "Add key" takes a name, the key line, "Logs in as" (`root` or an account with shell access, a
  list) and the admin's current password, checked under milestone 2's brake per account as Create token checks
  it, because a key is a way in that outlives the session. The key is refused by the rules under Names; the row
  holds name, type, the decoded key, fingerprint, login and the moment. Then the login's whole key list is sent
  (`write_root_keys` or `write_account_ssh`). The file gets the type and the base64 and nothing else: no
  comment, no option. When the root service refuses, the row is taken back and the dialog shown again with its
  reason. Deleting works the same way. No reload is needed: the server reads the files at each login.
- The list shows the panel's rows and, read with `read_ssh`, the keys in root's own two files, which the panel
  never changes: those rows have the key's comment as name, a dash under "Added" and no row menu, and the page
  says where they are kept. "Fingerprint" is shortened as drawn with the type behind it. "Last used" is the
  newest line "Accepted publickey for <login> ... <type> <fingerprint>" of the SSH server in the journal of the
  last 30 days, or a dash.
- The switch "Password logins over SSH are off": the setting `ssh_password_logins` is empty (the panel writes no
  line and the page shows what `sshd -T` reports), `off` or `on`. Turning it either way asks through a confirm
  dialog that names the consequence, sends `write_ssh_server` and shows what `sshd -T` reports afterwards. The
  panel does not refuse turning passwords off while root has no key: the panel itself stays reachable, and other
  system users may hold keys the panel does not see. Panel accounts never log in by password, whatever the switch
  says.
- Without an SSH server (`read_ssh` answers `unreachable`) the page says so and shows no form; accounts are
  created, suspended and deleted as before.

### Locking a suspended account's system user

- Settled as milestone 1 left it open: an account that is kept out (suspended, or a user whose creator is
  suspended) has its system user expired. `lock_system_user` runs `usermod --expiredate 1` for it and
  `usermod --expiredate ''` when it is let in again. Milestone 1 dropped `usermod --lock` because unlocking
  refuses a user without a password; an expiry date has no such trouble (tried both ways on a user whose password
  field is `!`).
- What it closes: SSH with a key (tried: "Access denied for user alice by PAM account configuration", and the
  login worked again after the date was cleared), `su`, and everything else that asks PAM whether the account is
  valid. What it does not need to close: FTP (milestone 5's own lock), databases (6), mail (7), cron (9, whose
  file is removed) and the sites (503).
- It is one more step of the suspend entry, "Lock the system user of <username>", for the account and for each
  user kept out with it, after the steps of milestones 3 to 9 and directly before milestone 5's
  `end_account_processes`, so that a session that is cut off finds the door closed. Unsuspending has "Unlock the
  system user of <username>". When `panel-web` starts, "Bring SSH in step" sends it for every account with
  whether it is kept out; for an account that is in step already the root service runs no program (see
  `lock_system_user`), as `write_account_ssh` runs none for a shell that is right.

### Services

- 021 shows two things. System information, read by `panel-web` itself: Uptime (`/proc/uptime`), Load (the three
  figures of `/proc/loadavg`), Memory (`MemTotal` less `MemAvailable` of `MemTotal` from `/proc/meminfo`),
  Processor (the number of processors Go reports), System (`PRETTY_NAME` of `/etc/os-release`). And the services,
  read with `read_services`: a row for each unit of the list that systemd has loaded, with Status "Running"
  (active), "Stopped" (inactive), "Failed" (failed), "Starting" or "Stopping"; Memory and "Running since" only
  while it runs (tried: a stopped unit still reports its last memory figure); Version the package's version
  without an epoch and cut before the first `-`, `+` or `~`.
- `services` keeps an answer for 10 seconds, so that the pages of all three levels cost one read.
- Admin level: the row menu has Start (for a unit that does not run), and Stop and Restart (for one that runs).
  Each sends `control_service` and is an Activity entry ("Start proftpd", one step). The entry is done when the
  unit is in the state asked for, and failed otherwise, with the unit's last 20 journal lines as output; the page
  then shows 151 ("Could not start proftpd", "Show details").
- Reseller and User level (072, 087): the same page without the menu and with the drawn sentence.
- A stop from the page lasts until something starts the unit again: a start from the page, a restart of the
  server or of the panel (whose start-up runs start the services they configure), or a change that reloads that
  service with `reload-or-restart`. The page says so in the confirm dialog of Stop.
- "Notify all admins through the message system when a service goes down" (023) acts: when the look every 60
  seconds finds a unit of the list other than `ssh` (which starts with its first connection) loaded, enabled and
  not active twice in a row, and the unit was not stopped from the page, every admin gets one message from "The
  server", "<unit> is not running", with a link to 021. The next message for that unit comes only after it has
  run again. Units stopped from the page are kept in `stopped_services` until they are started.

### Panel updates

- Changed on 2026-12-11 by Chris's choice of releases (see Decided): the panel follows a channel an admin picks
  (Stable, Testing or Rolling) and installs signed releases from GitHub Releases. The package `version` exists
  already: `version.Number` is "dev" in a build by hand and the release's version in a release build
  (`deploy/release/build.sh`). This section is planned again, with its rules, before milestone 10 is built; what
  follows is the plan as it stood before.
- What the page can truthfully do, and does: show the version of `panel-web` (one constant in the package
  `version`, built into both programs, "0.10.0" with this milestone), the version the root service reports
  (`read_root_version`; a second line "Root service" so that a half-done update shows), the Go version it was
  built with, "Usage data: None is collected or sent anywhere", and the link to the licences.
- That sentence is true: the panel opens outside connections only to the webhook addresses admins gave, to Let's
  Encrypt, to the git servers and storages accounts and admins gave, and, through apt, to Ubuntu's archive.
- How a new version is put in place, written on the page as three lines: copy the new `panel-web` and
  `panel-root` to `/usr/local/bin`, run `systemctl restart panel-root panel-web`, and see `deploy/README.md`. The
  database follows by its schema step at the start.
- Licences: one page with the licence text of Go, of every Go module in the build (read from the program's build
  information), of PatternFly's stylesheet and of its fonts. The texts are files in the project, embedded; a
  test of `cmd/panel-web` fails when a module of its build information has no text, or a text no module.
- "Update the panel automatically" (023) stays stored and does nothing; its helper line reads "The panel has no
  update server yet." See Needs Chris.

### Logs

- 033 is for admins. It shows one log of the list under Names, the lines inside the time choice that contain the
  typed text (up to 64 characters, ASCII letters without case), newest at the bottom, through `read_log`. The
  log's key, the time choice (`3600`, `86400` or empty) and the text are the only things the request carries; a
  key outside the list is 404. The text is compared by the root service's own code and reaches no command line.
- Log lines hold what visitors, senders and accounts sent. They are shown through html/template inside a `pre`
  element and never in any other way.
- "Follow new lines" reloads the page every 5 seconds with the same choices.
- A log whose file or unit the server does not have shows "This log does not exist on this server."

### How usage is counted

- The count at 00:10 is the Activity entry "Count usage of <day>" for the day that just ended, started by
  "Panel", with the steps "Read the logs" (`read_bandwidth`), "Count disk space" (`count_disk_usage` per finished
  account, then milestone 6's `read_databases` per account with databases), and "Apply the limits". When
  `panel-web` starts and the last counted day is older than yesterday, it counts each missing day first, at most
  7 back, oldest first; only the newest of them has the steps "Count disk space" and "Apply the limits", the
  older ones get their bandwidth rows and nothing else. A count that broke off is done again. A day's bandwidth
  rows are written once, in one transaction with that day's mark "logs read" in `usage_days`, and a count done
  again skips "Read the logs" for a day that has the mark: rows that stand are never replaced from logs that
  were rotated away in between.
- Bandwidth is the bytes of three logs, each line counted for the day its own stamp names:
  - Web: for each site, the access logs of the domain and its subdomains. A line counts its `%O` field, the bytes
    sent with headers; both ports of a site write to the same log (milestone 8).
  - FTP: each line of the transfer log, uploads and downloads alike, anonymous ones included, for the account in
    whose home the file lies (the line's path begins with `/home/<username>/`) and, when the path goes on with
    `domains/<domain>/`, for that domain.
  - Mail: each message Exim took in, once, with its size. A message a mailbox sent counts for the mailbox's
    domain; one a script or cron job handed over counts for that account; one from outside counts for each of the
    account domains among its recipients. Reading mail over IMAP or POP3 is not counted (see Left out).
- The root service answers in raw keys (a domain, a username); `panel-web` gives each to the account that has
  that domain, pointer or username at that moment and drops what matches nothing, with the dropped sum as an
  output line of the entry. Rows are `bandwidth_days` (username, domain or empty, source, day, bytes).
- An account's bandwidth is the sum of its rows of the running month; a domain's the rows of that domain. A
  reseller's figure, wherever a page shows a reseller, is its own plus that of the users it created (069: "Your
  own site plus all your users"). The server's total (022, 005) is the sum over all accounts.
- Disk space of an account is two figures added: the bytes its home folder takes, counted by root, and the bytes
  of its databases. The home holds the sites, the mail (milestone 7), the account's backups (9) and what FTP
  brought. Counted are the blocks every file and folder under `/home/<username>` takes, links not followed, a
  file with several names once. A domain's figure (080, 082) is the part under `domains/<domain>`; the mail
  figure, kept for milestone 11, the parts under `domains/*/mail` and `Maildir`.
- Not in an account's figure: its sites' logs (they are root's, milestone 3), its files outside its home (`/tmp`,
  its deployment folder under `/var/lib`), and its part of the server's backups.
- A walk that stopped at one of its bounds (see `count_disk_usage`) gives what it had counted until then, which
  is at least what the account takes. That figure is stored with the mark "at least", shown as "at least 38 GB",
  and used for the limits and for milestone 9's threshold like any other, so an account whose home is too large
  to walk does not keep an old or an empty figure. The step is marked failed with the account's name. A count
  that failed for another reason leaves the account's old figure. In both cases the other accounts are counted.
- 022: "Server totals" are the two sums and the counts each feature package gives for the whole server (users,
  resellers, domains, subdomains, e-mail accounts, forwarders, autoresponders, databases, pointers, FTP
  accounts). "Usage stats for <interface>" is what the interface that carries the server's address (milestone 3;
  otherwise the first one that is up and no loopback) received and sent this month: the look every 60 seconds
  reads `/proc/net/dev` and adds the growth of both counters to the month's row, a counter that fell (a restart)
  counting from zero. "File system" is `read_file_systems`.
- 069: the drawn rows with the reseller's figures and limits; "IPs", "Name server 1" and "Name server 2" from
  milestones 3 and 4; the On and Off rows from its limits; the link to `/reseller/users`.
- 082: "Disk space" and "Bandwidth" with the chosen domain's figure, the account's and the limit.

### What happens at a limit

All of it is the step "Apply the limits" of the count. It works on the running month, which is the month of the
day after the counted day (for the nightly count: the month it runs in), and the bandwidth it compares is the sum
of that month's rows. So the count at 00:10 on the 1st, which counts the last day of the old month, compares
nothing of the old month: it lets in who was kept out for it and starts every account at zero. An account that
passes its limit only on a month's last day is not suspended for it, since the month it would be kept out of is
over. A catch-up over the turn of a month applies the newest day's month only (see How usage is counted). An admin
has no limits. A limit that is empty is unlimited.

- A user whose bandwidth is above its limit is suspended, as a person suspends it (milestone 1's mark and every
  step of the later milestones), started by "Panel", with a row in `bandwidth_suspensions` (username, month). Its
  sites stop, as 082 says, and so does everything else of the account. The lists show "Suspended (bandwidth)".
- A reseller whose figure (own plus users) is above its limit is suspended the same way only while "Suspend a
  reseller and his users when the reseller goes over his bandwidth limit" is on; milestone 1's rule then keeps
  its users out. While it is off the reseller only gets the messages below.
- An account that is suspended already when it goes over gets no row and stays as it is.
- Next month: the first count of a month unsuspends every account that has a row of an earlier month and removes
  the row. A person who unsuspends such an account before that marks the row "lifted"; the count leaves a lifted
  account alone for the rest of that month. A person who suspends an account removes its row, so it stays
  suspended into the next month.
- Messages, each from "The server" (milestone 2), each at most once per account, mark and month: at 75 % "Your
  bandwidth is at 75%", at 100 % "Your bandwidth limit is reached"; for disk space "Your disk space is at 75%" and
  "Your disk space limit is reached", sent again only after the figure has been below 75 % at a count. They go to
  the account and, at 100 %, also to the account that created it; the same text goes by e-mail to the account's
  address (082's field, with the drawn helper line back) through milestone 7's `mail.Send` when the server sends
  mail. The texts are fixed phrases with the two figures.
- Disk space: an account at or above its limit is marked "over its disk limit" until a count finds it below.
  While marked, every route of that account that adds data through the panel is refused with 422 and "This
  account is over its disk space limit. Delete something, or ask for more space.": the file manager's upload,
  new file, new folder, save, duplicate and copy (5), creating a backup, restoring one and importing a database
  (9), and a deployment (9, the API route included). The routes are one table in `web`, checked by one guard.
  The table names every POST route at User level and every API route that changes something, each as "adds data"
  or "adds none". A route that is not in it answers 500 before its handler runs, as a POST route without a
  phrase does since milestone 2, so a route a later or parallel milestone adds cannot stay open by being
  forgotten.
  Deleting, moving and everything else stays open. The account is not suspended.
- What the mark does not stop is said under Left out and Needs Chris: the account's own programs, FTP and
  incoming mail write as the account's system user, and only the kernel can refuse them.
- Milestone 9's threshold for backups ("less than N % disk usage") now reads this figure: `usage` gives the
  account's last counted disk space, and the copy's own measuring goes. An account not yet counted is at 0 %.

### Overselling

- "Overselling: allow resellers to sell more than they are allowed" (023) acts. While it is off, a change at
  Reseller level is refused when it would leave the reseller's users with more of something than the reseller
  itself has: for each of the eleven numeric limits of milestone 1 for which the reseller's own limit is not
  empty, the sum of that limit over the users it created (an empty one counts as more than any number) may not be
  above the reseller's limit.
- Checked on: creating a user, giving a user another package, setting a user's limits by hand, and saving a user
  package (which changes every user on it; refused whole). The refusal names the limit and both figures. The
  check and the write happen inside the one call that holds `accounts`' lock for changes (milestone 1 as built:
  every method that changes something holds it), so of two requests at the limit the second sees the first.
- What exists is left alone when the setting is turned off; only the next change is refused. An admin at
  Reseller level has no limits and is never refused. While the setting is on nothing is checked.
- This is about what is handed out. What is used is counted against the reseller's own limit by each feature's
  milestone, whatever the setting says.

### Partitions

- `read_file_systems` gives every mounted file system on a disk. A partition's use is its used bytes of used
  plus available, rounded up to a whole per cent, as `df` shows it.
- "Warn admins at N % partition usage, checked every hour, day or week" (023) acts: the hourly look checks when
  the chosen period has passed since the last check. For each partition at N or above, every admin gets one
  message from "The server", "Partition <mount point> is <n> % full"; the next one for that partition comes after
  it has been below N at a check (`partition_warnings`).

### The root service

Its request form, "a panel account", its one operation at a time, its way of running programs (an argument list,
the empty environment with `LANG=C` and the fixed `PATH`, a time limit), its staged files, the conversation of
several lines and the error codes `invalid`, `exists`, `missing`, `too_many`, `unreachable`, `failed` and `busy`
are those of milestones 3 to 9. Every field is checked again with the functions of `carerules` and of the earlier
rule packages before anything is touched.

How it grows:

- What of a request reaches a command line: a username (after `--`, for `usermod`), a unit and an action, each
  one of a fixed list of the program, and a moment as a whole number. Nothing else. The text an admin types to
  search a log is compared in Go and is no argument.
- What reaches a file the root service writes, in each case a value parsed into a number, an address or bytes
  and written out again by the root service, never the typed text: ports, prefixes, addresses and seconds (the
  firewall file); a key's type, which is one of the list, and its bytes, encoded anew (a key file); one of two
  words (the SSH file, twice; the apt file, twice).
- What becomes a path: a username, as the name of its key file.
- Three units are started with `/usr/bin/systemctl start`, as milestones 8 and 9 start theirs, with one lock for
  the firewall unit and one for the two apt units, taken before the one-operation lock and held while the unit
  runs; the one-operation lock is held only to check, to write and to read the result.
- `read_log`, `read_bandwidth` and `count_disk_usage` hold the one-operation lock only while their fields are
  checked and then read beside other operations. At one moment 2 `read_log`, 1 `read_bandwidth` and 1
  `count_disk_usage` run; one more is answered `busy`.
- A file that is read (a log, root's key files, a unit's output) is opened without following a link at its last
  part, must be a regular file, and is read up to the bound its operation names. What is in it is text from
  outside.
- "The firewall is installed" means `/usr/sbin/nft`, the unit's file and `/etc/server-panel/firewall` are there;
  "apt's units are installed" means `/usr/bin/apt-get`, the two unit files and `/var/lib/server-panel-updates`;
  "an SSH server is installed" means `/usr/sbin/sshd`. Without them the operations answer `unreachable`, except
  `write_account_ssh` and `lock_system_user`, which need only `usermod` and leave the key file out.

The operations it adds, each with its fields:

- `write_firewall` (`enabled`, `panel_port`, `rules` as `ports`, `protocol` and `source`, `blocked` as `address` and
  `seconds`). Checks: every value by its rule (an IPv6 `address` is the first address of a /64, its last 64 bits
  zero); the caps; `seconds` from 1 to 2592000; no address and no rule twice. Stages the file from the template
  (while `enabled` is false: its first two lines) and runs `/usr/bin/systemctl start server-panel-firewall.service`,
  limit 30 seconds. Exit 0: drops what was kept. Otherwise: puts the old file back (the kernel still has the old
  rules, see The firewall) and answers `failed` with the output of `/usr/bin/journalctl
  --unit=server-panel-firewall.service --lines=10 --output=cat --no-pager --quiet`.
- `read_ftp_sign_in_failures` (`since`, seconds since 1970). Reads the last 4194304 bytes of
  `/var/log/proftpd/proftpd.log.1` and of `/var/log/proftpd/proftpd.log`. A failure is a line that begins with a
  moment `2026-12-11 02:46:03,077` (the server's time zone) after `since`, holds `): USER `, and after it either
  ` (Login failed): ` or `: no such user found from `; its address is what stands between `[` and `]` directly
  before `): USER ` and must be an address (seen with milestone 5's file: `... proftpd[3286] 10.0.0.146
  (10.0.0.146[10.0.0.146]): USER web@example.org (Login failed): Incorrect password` and `... USER nobody here: no
  such user found from 10.0.0.146 [10.0.0.146] to 10.0.0.146:2121`). The name after `USER` is what the client
  typed and is not read. Answers at most 2000 failures, oldest first, each a moment and an address, and whether
  there were more. No program.
- `read_updates` (no fields). Runs `/usr/bin/apt-get --simulate --with-new-pkgs upgrade` (limit 60 seconds; it
  needs no network and writes nothing) and `/usr/bin/apt-config dump` (10 seconds). A waiting update is a line
  `Inst <package> [<installed>] (<available> <suite>[, <suite>...] [<architecture>])`, the part in square
  brackets missing for a new package (seen: `Inst tar [1.35+dfsg-4ubuntu0.4] (1.35+dfsg-4ubuntu0.5
  Ubuntu:26.04/resolute-security [amd64])`). A package is 2 to 100 of a-z, 0-9, `+`, `-` and `.`, beginning with
  a letter or digit, optionally `:` and an architecture; a version is 1 to 100 of letters, digits and `.+~:-`. A
  line that does not fit is skipped and counted. Answers at most 1000 updates, whether there were more, and the
  two values of Automatic updates.
- `refresh_updates` (no fields). Runs `/usr/bin/systemctl start server-panel-apt-update.service`, limit 330
  seconds. `install_updates` (no fields). Runs `/usr/bin/systemctl start server-panel-apt-upgrade.service`, limit
  3660 seconds; `panel-web` waits 3670. Both answer with the last 40 lines, of 400 bytes at most, of their unit's
  output file, read as milestone 9 reads such a file, and `failed` when the unit failed.
- `write_automatic_updates` (`install`, `restart`, each true or false). Stages
  `/etc/apt/apt.conf.d/52server-panel` with the four lines `APT::Periodic::Update-Package-Lists "1";`,
  `APT::Periodic::Unattended-Upgrade "<1 or 0>";`, `Unattended-Upgrade::Automatic-Reboot "<true or false>";` and
  `Unattended-Upgrade::Automatic-Reboot-Time "04:00";`, then runs `/usr/bin/apt-config dump` and looks for the
  two values. Found: drops what was kept. Otherwise: puts the old file back and answers `failed`.
- `restart_server` (no fields). Runs `/usr/bin/systemctl reboot`.
- `read_ssh` (no fields). Runs `/usr/sbin/sshd -T` (10 seconds) and takes its `port` lines and its
  `passwordauthentication` line. Runs `/usr/bin/systemctl show ssh.socket --property=LoadState,Listen` (10
  seconds) and, when the unit is loaded, adds the port of every line `Listen=<address>:<port> (Stream)` (seen:
  `Listen=0.0.0.0:22 (Stream)`, `Listen=[::]:2200 (Stream)`; a missing unit gives `LoadState=not-found` alone).
  Both are needed because on 26.04 the socket unit listens, not the server: tried, `Port 2222` in the server's
  configuration changed `sshd -T` at once and the socket only after `systemctl daemon-reload` (the package's
  `sshd-socket-generator`) and a restart of the socket, and a drop-in of the socket's own made it listen on 2200
  while `sshd -T` said 2222. Reads `/root/.ssh/authorized_keys` and `/root/.ssh/authorized_keys2`, 65536 bytes
  of each at most: a key is a line in which a field is a type of the list and the next field base64 by the key
  rule; its comment is the rest of the line, cut at 64 bytes, with every byte outside printable ASCII made `?`;
  at most 50 keys, other lines skipped. Runs `/usr/bin/journalctl --unit=ssh.service --since=-30days
  --output=short-unix --no-pager --quiet --grep=^Accepted publickey for ` (the pattern with its spaces is one
  argument; 20 seconds; 4194304 bytes read at most) and takes from each line the moment, the login (`root`, or a
  name by the username rule), and the fingerprint after the type (seen: `1796956946.135619 host
  sshd-session[3034]: Accepted publickey for root from 127.0.0.1 port 40858 ssh2: ED25519
  SHA256:uvDbb9QMrGDYFQ9/Q2xQGw33taRZByymH//aR+wmal8`). Answers the ports, the word, the keys of root's own files
  and the newest moment per login and fingerprint, 500 pairs at most.
- `write_ssh_server` (`password_logins`: empty, `on` or `off`). Stages the panel's file from the template: with
  `on` the first line with `yes`, with `off` the first two lines with `no`, with the empty word neither. The kept
  and the new copy end in `.previous` and `.new`, which the server's `Include` of `*.conf` skips. Runs
  `/usr/sbin/sshd -t` (10 seconds). Exit 0: drops what was kept and runs `/usr/bin/systemctl
  try-reload-or-restart ssh.service`. Otherwise: puts the old file back, reloads nothing and answers `failed` with
  the test's output (tried: a wrong line exits 255 and names file and line).
- `write_root_keys` (`keys` as `type` and `key`, at most the cap). Checks: each by the key rule, none twice.
  Writes `/etc/server-panel/ssh/root.new` with one line `<type> <base64>` per key, runs `/usr/bin/ssh-keygen -l
  -f` on it (10 seconds), which must exit 0 and report 2048 bits or more for every `ssh-rsa` key, and renames it
  over `/etc/server-panel/ssh/root`. No keys: removes the file. (Tried with one key per file: `256 SHA256:...
  (ED25519)`, and exit 255 with "is not a public key file" for other text. That it prints one line per key of a
  longer file is stage 1's to see; if it does not, the check runs once per key on a file of one line.)
- `write_account_ssh` (`username`, `shell_access`, `keys` as above). Checks: a panel account; the keys; no keys
  without `shell_access`. When the user's shell is not the wanted one, runs `/usr/sbin/usermod --shell /bin/bash --
  <username>` or `/usr/sbin/usermod --shell /usr/sbin/nologin -- <username>`. Writes the account's key file as
  `write_root_keys` writes root's, owner root, group the account's, mode 0640; without keys or without shell
  access it removes the file.
- `lock_system_user` (`username`, `locked`). Checks: a panel account. Reads the user's line of `/etc/shadow`; when
  its eighth field is already what is wanted (`1` for locked, empty otherwise) it runs nothing. Else it runs
  `/usr/sbin/usermod --expiredate 1 -- <username>`, or `/usr/sbin/usermod --expiredate` with an empty argument,
  `--` and the username.
- `read_services` (no fields). Runs `/usr/bin/systemctl show --timestamp=unix
  --property=Id,LoadState,ActiveState,SubState,UnitFileState,MemoryCurrent,ActiveEnterTimestamp --` with the ten
  units (10 seconds; its answer is one block of `Name=value` lines per unit, a unit that does not exist with
  `LoadState=not-found`, a moment as `@1796956781`), and `/usr/bin/dpkg-query --show --showformat` with the
  format `${Package} ${Version}\n` and the ten packages (10 seconds; with a package missing it prints the others
  and exits 1, which is taken).
- `control_service` (`unit`, `action`). Checks: a unit of the list; `start`, `stop` or `restart`. Runs
  `/usr/bin/systemctl <action> -- <unit>`, limit 120 seconds, then reads the unit's state as above. Active after
  `start` and `restart`, not active after `stop`: ok. Otherwise `failed` with the output of `/usr/bin/journalctl
  --unit=<unit> --lines=20 --output=short-iso --no-pager --quiet`.
- `read_root_version` (no fields). Answers the version text built into `panel-root`. No program.
- `read_log` (`log`, `since`, `contains`). Checks: a key of the list; `since` 0, 3600 or 86400; `contains` 0 to
  64 characters by the one-line rule. A file log: the last 1048576 bytes, a cut first line dropped; the moment of
  a line by that log's form (`[Thu Dec 10 19:33:27.429463 2026]` for the web server, `[11-Dec-2026 02:50:56]`
  for PHP, `2026-12-11 02:44:32` at the line's start for mail, FTP and updates, `Fri Dec 11 02:46:03 2026` for
  FTP transfers; each seen), a line without one counting only with `since` 0, as on 144. A journal log:
  `/usr/bin/journalctl --unit=<unit> --output=short-iso --no-pager --quiet --lines=2000`, with
  `--since=@<now less since>` unless `since` is 0, and for `system` `--priority=warning` in place of the unit (20
  seconds, 1048576 bytes read at most). Then: bytes that are not UTF-8 and control characters but the tab are
  replaced, the lines that hold the text are kept (ASCII letters without case), each is cut at 1000 bytes, and the
  answer holds the newest of them, 300 at most and no more than fit its 131072 bytes, oldest first. A file or unit
  that is not there answers `missing`.
- `read_bandwidth` (`day`, as `2026-12-10`). Checks: a real date, not after today, at most 31 days back. Reads,
  for each of the three logs, the file, then the same name with `.1`, then with `.2.gz`, `.3.gz` and so on up to
  `.99.gz` (those that exist; the names logrotate's `delaycompress` leaves, seen), and goes no further back than
  the first file whose first line with a moment is older than the day, since older files hold nothing of it. The
  files of one log are all opened before the first is read, and one reached under two names (same device and
  inode) is read once, so a rotation while the count reads neither doubles nor drops lines. A line
  of more than 65536 bytes is skipped; a `.gz` file is read up to 1073741824 unpacked bytes; limit 1800 seconds.
  - Web: the folders of `/var/log/server-panel/sites` whose names follow the domain rule, and in each the files
    `access.log` and `<label>.access.log` (milestone 3's names). In a line the first `"` that has no odd run of
    backslashes before it opens the request; the 28 bytes before the space in front of it are the moment
    (`[10/Dec/2026:11:42:07 +0100]`); after the request's closing quote come a space, the status, a space and the
    bytes. Anything else is skipped. The visitor's name and what else comes before the moment is never read
    (tried: a name typed at a password prompt is logged as `a\"b [10/Dec/2026`, its quote escaped, its space and
    bracket kept; so the first unescaped quote is the server's own).
  - FTP: `/var/log/proftpd/xferlog`. A line's fields, split at spaces: five of the moment, the seconds, the
    client, the bytes, the path, and three more of which the last is `i` or `o`. The path must begin with
    `/home/<username>/`, the name by the username rule; when it goes on with `domains/<name>/` and the name
    follows the domain rule, that is the domain. What follows those fields is not read: for an anonymous visitor
    it is the password typed, spaces and all (seen: `Fri Dec 11 02:47:32 2026 0 10.0.0.146 6
    /home/carol/domains/example.org/public_ftp/file.txt b _ o a some one@evil.example ftp 0 * c`). ProFTPD writes
    the real path although the session is held by `mod_vroot`, and a space in a file name as `_` (both seen).
  - Mail: `/var/log/exim4/mainlog`. A line counts when its third field is `<=` and the sender after it does not
    begin with `"`. Its size is the first later field `S=<digits>`. With a field `A=<name>:<id>` before the size
    it counts for the id's part after `@`, or for the id as a username when it has none (a mailbox that signed
    in); else with `U=<name>` and `P=local` for that username (a script); else for each different domain after
    `@` in the fields that follow the last field `for` (from outside). Seen: `... <= alice@host U=alice P=local
    S=311` and `... <= ... H=localhost (client.example) [127.0.0.1] P=esmtp S=383 for root@localhost
    alice@localhost`. A sender in quotes can hold spaces and so forge fields (seen: `<= "x
    A=dovecot_plain:victim S=77"@evil.example ...`), hence the rule about `"`.
  - Answers as a conversation: lines of at most 500 entries (a source, a domain or username, bytes), then the
    closing line with the number of skipped lines. A key that breaks its rule is dropped; each source holds at
    most 20000 keys and sums the rest as dropped.
- `count_disk_usage` (`username`). Checks: a panel account; `/home/<username>` is a folder owned by the account
  (`Lstat`). As root, through an `os.Root` of the home, so that a link leads nowhere outside it: walks every entry
  without following links and adds 512 times its blocks, an inode with several names once. Stops after 600 seconds
  or 5000000 entries and then answers what it has counted with the mark `partial`. Answers the bytes of the home, of
  its mail folders, and of each folder under `domains` whose name follows the domain rule (1000 at most). No
  program.
- `read_file_systems` (no fields). Runs `/usr/bin/df --local --block-size=1
  --output=source,fstype,size,used,avail,target` (10 seconds) and answers the rows whose source begins with
  `/dev/` or whose mount point is `/`, 50 at most. The mount point is the rest of its line.
- `delete_user` removes one thing more before `userdel`: `/etc/server-panel/ssh/accounts/<username>`.

The units:

- `server-panel-firewall.service`, new and enabled, so the rules are there before the network at every boot:
  `DefaultDependencies=no`, `Wants=network-pre.target`, `Before=network-pre.target shutdown.target`,
  `After=nftables.service`, `Conflicts=shutdown.target`,
  `ConditionPathExists=/etc/server-panel/firewall/ruleset.nft`, `Type=oneshot`, `StandardInput=null`,
  `ProtectSystem=strict`, `ProtectHome=yes`, `ExecStart=/usr/sbin/nft -f /etc/server-panel/firewall/ruleset.nft`,
  `WantedBy=sysinit.target`. It is Ubuntu's own `nftables.service` with the panel's file. Why a unit: the root
  unit has `PrivateNetwork=yes` and no netlink, so `nft` run by the root service fails ("Unable to initialize
  Netlink socket: Address family not supported by protocol", tried) and would otherwise change a network that is
  not the server's.
- `server-panel-apt-update.service`, new: `Type=oneshot`, `TimeoutStartSec=300`,
  `StandardOutput=truncate:/var/lib/server-panel-updates/check-output`, `StandardError=inherit`,
  `ExecStart=/usr/bin/apt-get update`.
- `server-panel-apt-upgrade.service`, new: `Type=oneshot`, `TimeoutStartSec=3600`, `Environment=LANG=C
  DEBIAN_FRONTEND=noninteractive`, `StandardOutput=truncate:/var/lib/server-panel-updates/output`,
  `StandardError=inherit`, and one command with nothing in it that changes:

```
ExecStart=/usr/bin/apt-get --with-new-pkgs --yes -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade
```

- Neither apt unit has a sandbox: the packages' own scripts run in it as root and need the whole system, as they
  do when Ubuntu's own timer upgrades. apt waits 120 seconds for the package lock by itself
  (`Dpkg::Lock::Timeout "120"` in `apt-config dump`), so meeting Ubuntu's nightly run is a wait or a clean
  failure.
- `panel-root.service` needs no new line. Tried on 2026-12-11 in a throw-away container running systemd, from a
  unit with the sandbox lines of milestone 1's file and milestone 3's four changes: `systemctl show`,
  `dpkg-query`, `journalctl`, `df`, `apt-get --simulate`, `sshd -T`, `ssh-keygen -l`, both `usermod` forms,
  `systemctl try-reload-or-restart ssh.service` and `systemctl start server-panel-firewall.service` all exited 0,
  and after the last one the rules stood in the container's own network. Stage 1 repeats it with the real unit as
  milestone 9 leaves it, with the two apt units and with `control_service`.
- `panel-web.service` loses `ProcSubset=pid`, so that it reads `/proc/uptime`, `/proc/loadavg`, `/proc/meminfo`
  and `/proc/net/dev` (tried as `panel` with `ProtectProc=invisible`: all four readable, other users' processes
  still hidden; with `ProcSubset=pid` the first three are not there). It still runs no program.
- Ubuntu's `ssh.service` and `ssh.socket` are used as installed (the socket is enabled and starts the service
  with the first connection, seen).

### The install step

`deploy/install-server-care.sh`, run once as root after milestone 9's; the try-out image runs it too.

- `apt-get install --yes nftables unattended-upgrades` (in 26.04's archive: 1.1.6-1 and 2.12ubuntu9; a server
  has the second already). It does not install an SSH server: a server has one, and the try-out image adds
  `openssh-server` (1:10.2p1-2ubuntu3.8) in its own file.
- Makes `/etc/server-panel/firewall` and `/etc/server-panel/ssh/accounts` (root, 0755) and
  `/var/lib/server-panel-updates` (root, 0700).
- Writes the three unit files, runs `systemctl daemon-reload` and `systemctl enable
  server-panel-firewall.service`. Nothing is loaded: there is no rules file until an admin turns the firewall on.
- `systemctl restart panel-root.service panel-web.service`. The start-up runs write the SSH file and, for a
  firewall that is on, the rules.
- The README says: Ubuntu's `ufw`, when it is switched on, filters beside the panel's table, and a packet must
  pass both, so it is switched off before the panel's firewall is switched on; Ubuntu's own `nftables.service` is
  disabled as shipped (seen) and, if someone enables it, clears every table at its start, which is why the
  panel's unit comes after it.

### Code

- New packages: `internal/version` (the one constant); `internal/carerules` (the rules under Names as pure
  functions, and the fixed lists of services and logs); `internal/logparse` (pure functions from one line to its
  values: a web visit, an FTP transfer, a mail arrival, a failed FTP sign-in, an accepted key, an `Inst` line, a
  `df` row, a block of `systemctl show`); `internal/firewall` (rules, blocks, failures, the description of the
  file, the lock); `internal/osupdates`; `internal/sshkeys` (keys, shell access, the lock of a kept-out
  account); `internal/services` (the read, the control, the down message, system information);
  `internal/serverlogs`; `internal/usage` (the count, the figures, the limits, the messages, overselling's sums,
  the partitions, the network counters).
- Grown: `internal/rootapi` (the fields of each operation, one client method each); `internal/rootservice` (the
  operations, the three templates through text/template, the walk);
  `internal/accounts` (the overselling check, asked through a function `cmd` hands it; the reason of a
  suspension for the lists); `internal/signin` (tells `cmd`'s function when it refuses an address, forgets one,
  and takes an IPv6 visitor by its /64); `internal/settings` (`firewall_on`, `ssh_password_logins`, log backups
  from 1); `internal/messages` (a message from "The
  server"); `internal/web` (the pages, the columns and figures, the guard for an account over its disk limit, the
  licences); `cmd/panel-web` (wiring, the three looks, the start-up runs); `deploy/` (the script,
  the units, the try-out image with an SSH server).
- Dependencies point one way: `web` uses the six feature packages; `usage` reads `accounts` and `settings` and
  reaches domains, database sizes, the counts of 022, messages, mail and the suspension of an account through
  functions `cmd` hands it, so it imports none of those packages; `firewall` and `services` read `settings`;
  `sshkeys` reads `accounts`; `rootservice` uses `rootapi`, `carerules`, `logparse` and the earlier rule
  packages; `carerules` and `logparse` use nothing of the panel. Each feature package reaches the root service
  through an interface of its own. The clock, `/proc`, the interfaces and the two files under `/run` come in from
  `cmd`.
- Database, schema number 10, one transaction from 9. Tables: `firewall_rules` (number with AUTOINCREMENT, ports,
  protocol, source, note), `blocked_addresses` (address, kind, by, until), `sign_in_failures` (service, address,
  moment), `ssh_keys` (number, login, name, type, key, fingerprint, added; login and fingerprint unique),
  `stopped_services` (unit), `usage_days` (day, logs read, counted), `bandwidth_days` (username, domain, source,
  day, bytes), `disk_usage` (username, counted, at least, home bytes, mail bytes, database bytes),
  `disk_usage_domains` (username, domain, bytes), `usage_marks` (username, month, bandwidth mark, disk mark, over
  disk), `bandwidth_suspensions` (username, month, lifted), `network_months` (month, interface, received, sent, the
  two last readings), `partition_warnings` (mount point). The usage tables refer to `accounts (username)` with ON
  DELETE CASCADE; `ssh_keys` holds `root` beside usernames and is cleared by the account's delete step.

### Tests

- Table tests for every rule in `carerules`, with the hostile values that matter for its file: a port 0, 65536,
  `080`, `80-80`, `90-80`, 16 items, `80;drop`, a newline; a source with host bits set, `/7`, an IPv6 prefix,
  `0.0.0.0/0`; a blocked address with a zone, mapped, loopback, the server's own, an IPv6 one that becomes its
  /64; a key with `command="x"` before
  the type, a type that differs from the one inside the base64, base64 with a line break, a 1024-bit RSA key,
  8193 bytes; a note with a control character.
- `logparse`, one table per form, with the lines seen above and their hostile twins: a visitor's name with a
  forged moment, quote and byte count; a request line with `\"`; an anonymous password with spaces and a forged
  path; a path outside `/home`; a sender in quotes with forged `A=` and `S=`; a `for` inside a message id; a
  failed sign-in whose user name holds `[1.2.3.4]): USER`; an `Inst` line of a new package and one with two
  suites; a line of 65537 bytes.
- The templates against golden files: a firewall with every kind of rule and blocks of both families, one that
  is off, the three forms of the SSH file, the apt file. For any accepted description built from a table of
  valid values: the file holds only digits, addresses and the template's own words outside its fixed lines.
- The root service against a stand-in system: every operation with each check failing; `write_firewall` whose
  unit fails (the old file is back, nothing kept); `write_ssh_server` whose test fails; `write_account_ssh` with
  keys but without shell access, with a user whose shell is already right (no program run), for a user that is
  no panel account; `lock_system_user` both ways; `control_service` with a unit outside the list and with a unit
  that stays inactive; `read_log` with a key outside the list, a link in place of the log, a log of 2 MB, text in
  capitals, an answer that would pass its size; `read_bandwidth` over files, `.1`, `.2.gz` and `.3.gz` with
  lines of four days (each day found, the older files left closed for the newest day), a log that stands under
  two names (read once), a day too far back, a second one at the same time (`busy`); `read_ssh` with a socket
  on another port than the server's and without the socket unit; `lock_system_user` for a user already in step
  (no program run); `delete_user` removing the key file.
- The walk for real, as the test's user in a temporary folder: a link to a folder outside, a file with two
  names, a folder that cannot be read, the entry cap set short (the sum so far, marked `partial`).
- `firewall` against a stand-in root service: add and delete with the row taken back on a failure; the seeded
  rows; the switch with the SSH port open, closed, and closed with the tick; a block by hand of the requester's
  own address and of the server's; the block after N failures inside and outside the 600 seconds; no block
  while the firewall is off; N failures from N addresses of one /64 block that /64; at the cap a new block
  takes the place of the automatic one that runs out soonest, and with 1000 blocks by hand the next is refused;
  the 100001st failure makes the oldest row go; unblocking a panel block lets that address sign in again; rows
  past their moment go.
- `usage` with a set clock: a day counted twice gives the same rows, also when its logs are empty the second time;
  the days missed while the panel was off; the clock from 23:59 on a month's last day to 00:10 on the 1st (who went
  over on the last day is not suspended, who was out is let in, the figures start at zero) and a catch-up over that
  turn; an "at least" figure above the limit marks the account; two users created at the same moment at a reseller's
  limit (one is refused); a domain that changed its account; a user over its limit is suspended once, stays
  suspended that month, is back at the first count of the next, is left alone after a person lifted it, stays out
  after a person suspended it; a reseller with the setting on and off; the messages at each mark, once; the disk
  mark set and cleared; overselling by a table of reseller limit, users' limits and the change asked for, an empty
  limit on either side, the setting on; the partition messages; the network counters over a restart.
- `sshkeys`: shell access by a table of role, tick, reseller's tick, suspended and not finished; what is sent
  when a package loses the tick; the steps of suspend and unsuspend in their order.
- Pages by milestone 1's table of role, route and target: every Admin route of this milestone answers 403 for a
  reseller and a user; the two read-only service pages show no menu and take no POST; a reseller's statistics hold
  its own users only; a route of the disk table is refused for an account over its limit and open for one under it,
  and a POST route that the table does not name answers 500 without its handler running; the typed word of
  `/admin/restart`; a log line with `<script>` comes out escaped; Add key without the current password.
- In the container, with the real programs: the firewall turned on, a port outside the rules refused from a
  second container and one inside reached, a rule added and deleted, an address blocked and let go, an address
  blocked while it holds a connection open (nothing more arrives through it), the rules
  there again after the unit is started alone; N wrong FTP passwords block the address, and the right one from
  another address still works; a key added for root and for an account with the tick logs in, the same key in
  the account's own `authorized_keys` does not, and neither does it after the tick is taken away or the account
  is suspended; `ssh -N -L` as an account without the tick is refused; a `write_firewall` with a rule `80; flush
  ruleset` and a `write_root_keys` with `command="..."` before the type, each sent by hand over the socket as
  `panel`, are refused by the root service; proftpd stopped and started from 021 and seen stopped on 087; "Check
  now" and, in an image built a few updates behind, "Install all"; a visit, an FTP upload and a mail on one day,
  the clock moved past midnight, and the three figures on 082; a file of 20 MB in a home with a limit of 10 MB,
  a count, and an upload refused; a user sent over its bandwidth limit answers 503 after the count and 200 after
  the first count of the next month.

### Build order

Each stage ends with `tools/go vet ./...` and `tools/go test -race ./...` passing: (1) the install script, the
units and the try-out image, and in it by hand, from the real `panel-root` under its real unit, every program of
this plan, with what the plan leaves to this stage (`ssh-keygen -l` on a file of several keys, `control_service`,
the two apt units, `systemctl reboot` in a container that may be lost); (2) `carerules` and `logparse`; (3) the
root service's operations with their golden files; (4) `services` with 021, 072, 087 and the system figures of
005; (5) `firewall` with 028, 149 and the blocks; (6) `sshkeys` with 030 and the lock of a suspended account; (7)
`osupdates` with 029 and the restart; (8) `serverlogs` with 033; (9) the count with 022, 069, 082 and the columns
and figures; (10) the limits, overselling, the messages and the partitions; (11) 024 and the licences; (12) the
run in the container.

### Rules of earlier milestones that change

- Milestone 1: "Suspension lives in the panel's database only" ends: a kept-out account's system user is
  expired. Rule 1: the list of operations. Rule 3: `delete_user` removes the key file. "Table columns for things
  that do not exist yet (bandwidth, disk)" are there. Its count of failed sign-ins also blocks at the firewall,
  and both the count and its refusal take an IPv6 visitor by its /64.
- Milestone 2: the settings marked "10" on 023 act (service down, overselling, suspension over bandwidth, the
  partition warning); "update the panel automatically" stays without effect and says so; 037's tick for security
  updates sends; messages from "The server" begin; the table of notices and the table of Activity phrases grow.
  "Apache log backups to keep" is 1 to 99, no longer 0 to 99, and the schema step makes a stored 0 a 1. With 0,
  logrotate throws a log away when it rotates it (tried: `rotate 0` left an empty `access.log` and nothing
  else), and its timer fires at some moment between 00:00 and 01:00 (`OnCalendar=daily`, `RandomizedDelaySec=1h`,
  as shipped), which can be before the count at 00:10. With 1 or more the day is in `.1` until the next rotation.
- Milestone 3: 080's columns, 082's rows, sentence and helper line are there; `panel-web.service` loses one
  line; the suspend entry gets the steps for SSH access and for the system user; `write_log_rotation` takes a
  `keep` of 1 to 99.
- Milestone 5: in ProFTPD's file `TransferLog /var/log/proftpd/xferlog` moves from the top into `<Global>`. Tried
  with that plan's file: with the line at the top, every transfer over an address that has a `<VirtualHost>`
  block (an address with an anonymous domain) was written to ProFTPD's default `/var/log/xferlog` and not to the
  named file, since a `<VirtualHost>` takes only what `<Global>` holds; with the line in `<Global>` all four
  kinds of transfer stood in the named file. "The disk limit refuses an upload" is this plan's table of routes.
- Milestone 7: Exim's `log_selector` gains `+received_recipients`, which puts the recipients behind `for` on
  the arrival line (tried on Exim 4.99.1).
- Milestone 9: the backup threshold reads root's figure; the copy's own measuring and the field
  `max_home_bytes` go.
- The rule-writer gets this list with the plan. The rules it should come back with, in Claude's words until
  then: nothing typed reaches the firewall file, a key file, the SSH file or a command line except as a value of
  Names that the root service parsed and wrote anew; while the firewall is on the panel's own port is open; an
  account logs in over SSH only with a key the panel stored for it and only while it has shell access; a
  kept-out account cannot log in; a key in an account's home counts for nothing; only an admin reaches the
  routes of this milestone other than the two read-only service pages and Reseller statistics; no log line
  comes out unescaped; no line of a log counts bytes for an account other than the one whose site, home or
  mailbox it names, whatever a visitor, an FTP client or a sender typed; a count done twice gives the same
  figures; an account is suspended for bandwidth only above its limit and is let in again by the first count of
  the next month unless a person suspended it.

### What milestone 11 hooks into

- Sign-in attempts (056): `sign_in_failures` holds the panel's and FTP's failures with service, address and
  moment for 30 days, and the look every 60 seconds is where two more readers go: the SSH server's lines in the
  journal (seen here: "Invalid user nosuch from 127.0.0.1 port 40870", "Connection closed by authenticating user
  bobby 127.0.0.1 port 55642 [preauth]", "Accepted publickey for ...") and Dovecot's and Exim's, which milestone
  7 left to it. Its "Block" and "Unblock" buttons are `firewall`'s two functions, "Blocked now" its rows, and
  "Tried as" needs the name this plan chose not to read.
- Usage by account, Usage by user, Disk usage, Resource history: `bandwidth_days` (per account, domain, source
  and day, kept 400 days), `disk_usage` with its split in files, mail and databases, `network_months`,
  `read_file_systems` and the partition check ("Full in" is a trend over readings it has to keep), and
  `panel-web` reading `/proc`. Processor and memory per account, "Bandwidth today" per site and "Mail sent
  today" need readings during the day, which are its own.
- Service uptime: `read_services` and the look that already sees a unit go down; its history, the restart by
  the panel and the alert are its own. Alerts and the bell: the down message, the partition message, the waiting
  security updates and an account at a mark are the events this plan sends as messages; milestone 11 turns the
  same events into alerts and gives 037's alert ticks their meaning.

### Left out

- A hard disk limit. An account's own programs, its FTP sessions and the delivery of its mail all write as its
  system user, and nothing in this plan refuses them at the limit; the next count marks the account, and from
  then the panel's own routes refuse. Only the kernel's quota stops such a write. See Needs Chris.
- A limit per domain (081's two fields, "of 40 GB" on 080). The package limit of the account acts.
- Bandwidth of reading mail (IMAP, POP3), of DNS, of SSH and of the panel itself; a figure for today.
- Firewall: rules that refuse, rules for what goes out or is forwarded, IPv6 sources, changing a rule (delete it
  and add another), a note of what was refused, and a cap on connections per address to port 21 (milestone 5
  named it; ProFTPD's own caps stand).
- SSH: keys an account adds for itself (no User-level page is drawn), options per key, SFTP without a shell.
- Updates: choosing single packages, removing unused ones, an upgrade to the next Ubuntu release.
- Services: switching a unit off for good, the panel's own two units, a restart by the panel when one goes down
  (11). Logs: downloading, older rotated files, a site's logs (144 has them).
- 024's "Check now", "Update panel", export and import. The API of milestone 2 gets nothing of this milestone.
- Known limits:
  - The limits act once a night. An account passes its bandwidth limit by up to a day's traffic before it is
    suspended, and a suspension or a mark is lifted at a count, not at the moment the cause is gone.
  - `panel-web` decides what the root service is asked. A `panel-web` that was taken over can open every port,
    close all but its own, block up to 1000 addresses, stop the services, install the waiting updates, restart
    the server, read every log on 033's list, and give root a key, which makes it root. It cannot write anything
    but parsed values into a file. The last point is under Needs Chris.
  - The firewall filters beside whatever else the server has in nftables (another program's tables, `ufw`); the
    panel sees and shows only its own table. A block's time starts again when the server restarts.
  - Blocking is by address, for IPv6 by /64: people behind one shared address or in one /64 are blocked together,
    and an attacker with many addresses or many /64s is slowed per address only. The server's own connections to
    a blocked address (a webhook, a git server) get no answer while the block lasts.
  - A stop of a service from 021 is undone by the next thing that starts it (see Services).
  - "Last used" reaches as far back as the journal does. Keys of system users other than root are not listed.
  - `Match User root` names OpenSSH's default key files; a server whose owner moved root's keys elsewhere with
    `AuthorizedKeysFile` has to add that place to the panel's line by hand, and the panel overwrites it.
  - A file counts by the blocks it takes, so a sparse file counts less than its length; a file in `/tmp` counts
    for nobody. A home with more than 5000000 entries, or one that takes more than 600 seconds to walk, has an
    "at least" figure, which can be below what it really takes.
  - Days missed while the panel was off are counted from the rotated logs that are still there. A site with more
    than 100 MB of log a day is rotated daily, so with "Apache log backups to keep" at N a count that comes more
    than N days late has lost that site's older days.
  - The count reads every access log whole once a night; with logs of 100 MB per site (milestone 3's bound) and
    hundreds of sites it takes minutes, beside other operations.
  - Mail from outside counts for every account domain among its recipients, so one message to two accounts is
    counted twice; mail to an alias pointer counts for the domain it points to.
  - The upgrade keeps changed configuration files (`--force-confold`); a new default of a package the panel
    configures arrives only with the panel's own templates.

### Needs Chris

- Disk quota of the kernel. The package `quota` (4.09-1build1, in main) would make the disk limit hard for
  everything an account writes, DirectAdmin's way ("System quotas set" on 010). It needs the file system that
  holds `/home` mounted with quota support, which the install step would have to switch on in `/etc/fstab`, and
  it cannot be tried in the try-out container. Not planned with; this plan counts and refuses in the panel only.
- Root's keys through the panel. The roadmap asks for it and 030 draws it; with it a hole in `panel-web` is a
  login as root. The plan asks for the admin's current password on "Add key" (milestone 2's brake), which stops
  a stolen session and not a taken-over program. The other way: root's keys are listed and deleted on 030 and
  added only on the server.
- How the panel is updated. Without an update server the page shows versions and the three lines. An "Update
  panel" button that takes an uploaded release needs a signing key and a release Chris publishes; "Update the
  panel automatically" needs a place to fetch from. The card "Move or back up the panel" is left out with it:
  the database holds password hashes and two-step keys, and its accounts mean nothing without their system
  users (milestone 9 asks the same about the panel's database in a server backup).
- Whether the firewall should be on from the install. This plan leaves it off until an admin turns it on.
- Whether an account may add its own SSH keys at User level. Not drawn; here only admins give keys.
- The limit per domain of 081, should Chris want it.
- Whether "Apache log backups to keep" may stay 0. This plan makes it 1 to 99 so that the nightly count still
  finds the day after a rotation; keeping 0 would need a count before every rotation (a `prerotate` step).
- No new Go dependency and no program from outside Ubuntu 26.04's archive is planned with. The install step
  adds `nftables` and `unattended-upgrades`. `fail2ban` (1.1.0-9, universe) is not used: the panel reads the
  one log itself.

### Checked for this plan (2026-12-11)

In two throw-away containers from `docker.io/library/ubuntu:26.04` (26.04.1, "resolute"), one of them running
systemd, both removed afterwards; nothing was installed on this machine. Versions: nftables 1.1.6-1, apt
3.2.1ubuntu0.1, unattended-upgrades 2.12ubuntu9, OpenSSH 1:10.2p1-2ubuntu3.8, systemd 259.9, ProFTPD
1.3.9~dfsg-4, Exim 4.99.1, Apache 2.4.66-2ubuntu2.10.

- nftables: `nft --help` (`-f`, `-c`); the file of this plan loaded, loaded again, and listed (`blocked4` with
  `timeout 59m expires 58m59s`); the two failing files and the unchanged rules after them; the off file with
  and without a table present; a second table left alone; overlapping and repeated ports taken; a timeout of
  2592000 seconds and an IPv6 element taken; the DHCPv6 line and the three rule forms with a source pass `nft
  -c`. Ubuntu's `/etc/nftables.conf` (`flush ruleset`) and `nftables.service`, which is disabled.
- apt: the `Inst` lines of `apt-get --simulate --with-new-pkgs upgrade`, with one and with two suites and with
  an update "deferred due to phasing" that has no `Inst` line; the upgrade command of the unit run for real with
  the empty environment (exit 0, 10830 bytes of output, no `Inst` line afterwards); `apt-get update` the same
  way; `20auto-upgrades` and `50unattended-upgrades` as shipped (both periodic values "1"; the release and
  `-security` origins; `Automatic-Reboot` and `Automatic-Reboot-Time` in its comments and in the program);
  `52server-panel` overriding them in `apt-config dump`; `apt.systemd.daily` reading the two periodic values;
  `apt-daily-upgrade.timer` (`OnCalendar=*-*-* 6:00`, `RandomizedDelaySec=60m`); `/var/run/reboot-required` and
  `reboot-required.pkgs` as `unattended-upgrade` and a package's `postinst` name them.
- SSH: `sshd_config` as shipped (`Include /etc/ssh/sshd_config.d/*.conf` first, `UsePAM yes`); the panel's file
  with `sshd -t` and `sshd -T -C` for root, a panel account and another user; a running server with the logins
  described under SSH keys; `ssh-keygen -l -f`; the fingerprint computed by hand from the base64; the first 15
  bytes of a decoded key; the key file's owner and mode; `usermod --expiredate`, `--shell`; the log lines; the
  default `persourcepenalties`; `ssh.service` (its `ExecReload` tests first) and `ssh.socket`.
- systemd: `systemctl show` with the properties named, for a running, a stopped and a missing unit, with
  `--timestamp=unix`; `dpkg-query` with a missing package; `journalctl` with `--unit`, `--since`, `--lines`,
  `--output=short-unix`, `short-iso` and `cat`, `--grep`, `--quiet`, and "-- No entries --" with exit 0 for a
  unit without lines; `systemctl start` of a failing oneshot unit (exit 1); the trial under the root unit's
  sandbox and the one of `/proc` described under The units.
- Logs: ProFTPD's two logs with real transfers and failed sign-ins, with Ubuntu's file and with milestone 5's
  (the finding about `TransferLog`); Exim's arrival lines for a local and an SMTP message with
  `+received_recipients`, and the forged sender; Apache's `combined` line with a hostile name, request, referrer
  and browser; PHP-FPM's and unattended-upgrades' log lines; the logrotate files of Exim (daily, `rotate 10`,
  `delaycompress`) and ProFTPD (`xferlog` monthly, after which it is 0640 for root and `adm`).
- With `tools/go run` on Go 1.27.5: a walk through `os.OpenRoot(...).FS()` gives `*syscall.Stat_t` for every
  entry, does not follow a link to `/etc`, and a file with two names is counted once by its inode.
- Not checked, and so stage 1's or said where it stands: `systemctl reboot`; `ssh-keygen -l` on a file of
  several keys; whether a server install has `ufw` switched on; the kernel's quota; Dovecot's and Exim's lines
  for a failed sign-in (11).

### Changed after the critic (2026-12-10)

One critic went over this plan. Each of its twelve findings was checked against the plan, the drawings' sources
and the code, and those about a program on 2026-12-11 in three throw-away containers made from the project's
try-out image (Ubuntu 26.04.1, systemd 259.9, with nftables 1.1.6-1, OpenSSH 1:10.2p1-2ubuntu3.8, logrotate
3.22.0 and dnsmasq 2.92 added inside them; two of them joined by a network of their own; containers, image and
network removed). What was tried stands where the plan changed.

Changed:

- 1, logs gone before the count: confirmed (`rotate 0` empties the log; logrotate's timer fires between 00:00
  and 01:00). "Apache log backups to keep" is 1 to 99; `read_bandwidth` goes back through the rotated files as
  far as the day needs, opens a log's files before it reads and reads none twice; a day's bandwidth rows are
  written once and never replaced. What a late count can still lose is a known limit.
- 2, open connections of a blocked address: confirmed by trying both orders. The two lines for blocked
  addresses stand above the `established` line.
- 3, the cap and IPv6: IPv6 is counted and blocked by /64, with a mask in the rule and no change to the sets; a
  block at the cap takes the place of the automatic one that runs out soonest, so a block by hand is refused
  only among 1000 blocks by hand; `sign_in_failures` holds 100000 rows at most.
- 4, the walk at its bound: it answers what it counted, marked `partial`; the figure is stored as "at least" and
  used for the limits. Nothing more is built on it: the disk limit stops only the panel's own routes anyway.
- 5, the table of routes: it names every POST route at User level and every changing API route, and a route it
  does not name answers 500. The example of the finding does not exist: milestone 5 leaves packing and
  unpacking out.
- 6, the turn of the month: "Apply the limits" works on the month of the day after the counted day, and a
  catch-up applies its newest day only. The critic's fix was not taken: applying the old month on the 1st and
  letting accounts in only when a day of the new month is counted keeps them out through the 1st, against 082's
  "until next month".
- 7, overselling at the same moment: the check runs under the lock `accounts` already holds for every change
  (seen in the code), and a test creates two users at once.
- 9, the SSH port: confirmed; `read_ssh` also reads the ports of `ssh.socket`, and the guard wants every port
  of either open.
- 10, 088's "80%": listed under "Differs from the drawing on purpose".
- 11, licences: a test compares the build's modules with the embedded texts.
- 12, start-up: `lock_system_user` runs no program for a user already in step (the eighth field of its line in
  `/etc/shadow`, seen both ways). `write_account_ssh` already ran none for a shell that is right.
- Tests: a point each for 1, 2, 3, 4, 5, 6, 7, 9, 11 and 12. Needs Chris: the line about 0 log backups.

Turned down:

- 8, a DHCPv4 line: tried, not needed. Behind this plan's firewall without such a line, Ubuntu's own client
  (systemd-networkd 259.9) got its first lease, renewed it and, with the server made deaf to renewals, rebound
  it. It reads the first lease and the rebinding from a packet socket, which the firewall does not filter
  ("Received message from RAW socket"), and the renewal is an answer to what the server itself began ("Received
  message from UDP socket"). Another DHCP client than Ubuntu's was not tried.

## Milestone 11: monitoring (build plan, 2026-12-10, Claude's proposal within Chris's decisions)

What works at the end: once a minute the panel looks at the server and writes down what it sees: processor, load,
memory, swap, disk and network from `/proc`; what every account runs, from a list of processes the root service
reads; requests, errors and answer times from the sites' own logs; the web server's busy workers, the database
server's connections and slow queries, the mail queue and who sends; the state of every service; failed sign-ins
on the panel, SSH, FTP and mail. Once an hour it adds how full the disks are and what the disks say about
themselves. All of it is kept in SQLite and drawn by the panel as SVG. Admins make checks that ask a site, a port,
a host or a DNS name every minute; users make them for their own sites. Thirteen rules, and the ones an admin
adds, turn what is seen into alerts that open and close by themselves, stand under the bell, and go out by mail
and webhook by severity. A service that stopped is started again, at most 3 times an hour. An account that has
sent 1000 mails in a day sends no more that day. The panel calls an outside address every minute so that somebody
else notices when the server is gone. No monitoring software runs: the panel reads `/proc`, the logs and the
services' own answers, and `smartctl` is run as a reader once an hour.

What it must not become: a way to look into a network (a check reaches only what the reach rule below names), a
way to end a process of the system (only a process of a panel account is ever stopped, and by a copy that runs as
that account), or a way for one account to see another's processes or figures.

### Pages (the drawing each follows is its `export/NNN-*.png`)

- Admin level, all under Monitoring: Monitoring (040), Resource history (041), Processes (042), Disk usage (043),
  Usage by account (044), Site checks (045), one check (046), Add check (047) and the same form as Edit check
  (not drawn), Alerts (048), one alert (049), Alert rules (050) with the heartbeat card, Add rule (051) and the
  same form as Edit rule (not drawn), Service uptime (052), Web server status (053), Database server status
  (054), Mail queue (055), Sign-in attempts (056), Certificates (057).
- Reseller level: Usage by user (078).
- User level: Resource usage (092), Site monitoring (093) with an Add check and Edit check form (not drawn: 047
  without Kind).
- Added to earlier pages: the Monitoring group and "Open alerts" on the admin home (005); "Usage by user" on the
  reseller home (058); "Resource usage" and "Site monitoring" on the user home (079); the bell with its list
  (147) in the top bar of every page an admin sees; the three alert ticks of Notifications (037) act; the column
  "Last sign-in" of E-mail accounts (113), which milestone 7 left to this one.
- Left out of these pages (each again under Left out, with its reason):
  - 042: the row menu on a process that is not a panel account's.
  - 049: the line "38 lines in the web server error log" of "Seen around the same time".
  - 052: the rows `php8.4-fpm` and `php8.2-fpm`.
  - 053: the column "Slow requests today".
  - 054: the column "Slow queries today" of "Largest databases".
  - 056: names in "Tried as" that are no account, FTP account or mailbox of this server.
  - 093: the text field beside "Mail me when a check fails".
- Differs from the drawing on purpose:
  - Every chart starts at zero, has a line at zero and names its highest value at the top left. The drawing's
    charts have no scale; round 6's verifier said so.
  - 041: the description reads "Measured every minute. Kept per minute for 7 days, per hour for 400 days."
  - 042: the description reads "What runs on the server right now, read again every 5 seconds. A row's menu
    stops a process of an account." "Processor" is the share of one core since the read before.
  - 045: the Check cell of a user's check has the account behind the name ("example.com answers (example)").
  - 050: the Load rule is seeded as "Above <the number of processors> for 10 minutes", not "Above 4".
  - 052: the rows are milestone 10's units under their unit names, without `ssh`. "Restarted by panel" is a
    label, "On" or "Off, stopped by hand", and no switch: a unit an admin stopped on System / services info is
    the one the panel leaves alone. "Restarts" counts the starts by the panel in the 30 days.
  - 053: "Busy workers" has "of 150" only when Ubuntu's `mpm_event.conf` names the number. A PHP pool is a
    domain's (milestone 3), so its row reads "shop.example.org (shopco)"; "Busy workers" is "Workers" and
    "Reached its limit" is "At its limit", in minutes of today ("38 minutes today", "Never"). See Web server
    status for why.
  - 054: the description takes its number from the server ("A slow query is one that takes more than 2
    seconds." while MariaDB says 2).
  - 055: "Why" is one of seven fixed phrases. A message's number has Exim 4.99's form (`1xbrX5-0000000010w-0Xh5`).
  - 056: the last line reads "An address is blocked for an hour after N failed sign-ins on one service within
    10 minutes. Administrator settings holds that number; Firewall lists the blocks." "Signed in today" counts
    sign-ins to the panel.
  - 057: a domain's name leads to its owner's account page, the panel's to Administrator settings.
  - 093: the mail goes to the account's own address, which stands beside the tick as text. The figures above
    the list are those of one check, the domain's first or the one a row's name leads to (`?check=`).
  - 147: acknowledged alerts are in the list too, since they are still open.

### Routes

Every route needs a session of its level. POST changes, GET shows. Admin level is never reached through "Sign in
as". Status codes, notices and the 503 of a held lock are those of milestones 2, 3 and 10.

- Admin level, all below `/admin/monitoring`: the page itself (`?period=`); `/resources` (`?period=`) and
  `/resources.csv` (`?period=`); `/processes` (`?q=`, `user=`, `sort=`, `page=`, `follow=1`), POST
  `/processes/stop`; `/disks`; `/accounts` (`?period=`, `reseller=`, `sort=`, `page=`); `/checks`, GET and POST
  `/checks/add` (`?kind=`), `/checks/{number}`, GET and POST `/checks/{number}/edit`, POST `/checks/test`,
  `/checks/pause`, `/checks/delete`; `/alerts` (`?state=`, `severity=`, `page=`), `/alerts/{number}`, POST
  `/alerts/acknowledge`,
  `/alerts/mute`; `/rules`, GET and POST `/rules/add`, GET and POST `/rules/{number}/edit`, POST `/rules/switch`,
  `/rules/delete`, `/heartbeat`; `/services`; `/web-server` (`?period=`); `/database-server` (`?period=`), POST
  `/database-server/stop-query`; `/mail-queue` (`?q=`, `page=`), POST `/mail-queue/send`, `/mail-queue/delete`;
  `/sign-ins`, POST `/sign-ins/block`, `/sign-ins/unblock`; `/certificates` (`?q=`, `state=`, `page=`), POST
  `/certificates/renew`.
- Reseller level: `/reseller/usage` (`?month=`, `sort=`, `page=`).
- User level: `/user/resources`, POST `/user/resources/stop`; `/user/domains/{domain}/monitoring` (`?check=`),
  and below it GET and POST `/checks/add`, GET and POST `/checks/{number}/edit`, POST `/checks/test`,
  `/checks/pause`, `/checks/delete`, `/mail`.
- A `{number}` follows milestone 2's rule. A number, an address or a message that does not exist, or is not the
  session's to touch, refuses the whole request and changes nothing (404 for a page, 403 for a POST).
- `period` is one word of the list under Names; any other value is 404. `sort`, `state`, `severity`, `kind`,
  `user`, `reseller` and `month` are each one value of a fixed list or a name that exists; anything else is 404.
- Every POST route here has its Activity phrase (milestone 2's table) and its line in milestone 10's table of
  User-level routes, all "adds none".
- Notices: `process-stopped`, `check-added`, `check-saved`, `check-paused`, `check-resumed`, `check-deleted`,
  `alert-acknowledged`, `alert-muted`, `rule-added`, `rule-saved`, `rule-on`, `rule-off`, `rule-deleted`,
  `heartbeat-saved`, `query-stopped`, `mail-sent-on`, `mail-deleted`, `address-blocked`, `address-unblocked`,
  `renewal-started`, `check-mail-saved`. "Test now" answers with the form again and the result above it.

### Names, numbers and where things live

Each stands here once. The rules both programs use live in the package `monitorrules`.

- The look: once every 60 seconds, at the start of a minute of the clock. A row's moment is that start, in
  seconds since 1970. A look starts only when the one before has ended; a minute that is skipped so has no row.
  The hourly look and the count at 00:10 are milestone 10's and get more to do.
- Kept: the server's figures per minute for 7 days and per hour for 400 days (the drawing's "a week" and "13
  months"); an account's figures and a check's runs per minute for 24 hours, which is all their pages show; the
  day rows of accounts, sites and file systems, ended outages and resolved alerts with their events for 400
  days, like milestone 10's `bandwidth_days`; rows of `events` and `panel_sign_ins` for 30 days; rows of
  `mail_arrivals` for 5 days. Older rows go with the count at 00:10.
- Periods of a chart, each with the length of one point: `hour` (Last hour, 60 seconds), `day` (Last 24 hours,
  300 seconds; the choice a page opens with), `week` (Last 7 days, 3600 seconds), `month` (Last 30 days, 14400
  seconds), `year` (Last 13 months, 86400 seconds). `hour` and `day` read the minute rows, the others the hour
  rows. A point is the average of its rows; the "Peak" under a chart is the highest row of the period with its
  moment (the highest of an hour row for the longer periods). The hour rows end with the last full hour, so a
  chart of `week`, `month` or `year` is up to 59 minutes behind; the figure of now on its card is the last
  look's at every period.
- How a figure is written: a share as a whole per cent; load with two decimals; a size as milestone 10 writes
  it; a rate as "1.2 MB/s" (bytes a second by 1048576) or "5.2 Mbit/s" (bits a second by 1000000), one decimal;
  an answer time as whole milliseconds; processor time as "14 min" below an hour and "3 h 12 min" from there;
  every other length of time as milestone 10 writes it.
- A process is named by its pid (a whole number from 2 to 4194304) and its start (the clock ticks since the
  server started, field 22 of `/proc/<pid>/stat`, a whole number from 0 to 9223372036854775807). The two
  together are one process: a pid is given out again, a pid with its start is not. A clock tick is a hundredth
  of a second (`getconf CLK_TCK`: 100).
- A check's name and a rule's name: 1 to 64 characters by milestone 2's rule for a one-line text. A check's host: a
  hostname by milestone 2's rule, never an IP address, never the panel's own hostname or its previous one. A check's
  path: empty, or `/` and up to 2000 bytes of visible ASCII without `#` and `\`. "Page must contain": 0 to 200 bytes
  by the one-line rule. Expected status: 100 to 599. "Give up after": 1 to 30 seconds. "Every": 60, 300, 900 or 3600
  seconds. "Count it as down after": 1, 2, 3 or 5 failures in a row. A new check's form opens with status 200, 10
  seconds, every 60 seconds and 2 failures.
- The "Address" of a Web page check (047) is one typed line of at most 2048 bytes, taken apart by a function of
  `monitorrules` and by no URL library: `http://` or `https://` in small letters; then, up to the first `/` or the
  end, the host by the rule above and, when a `:` follows it, a port of 1 to 5 digits from 1 to 65535; then the
  path by its rule. Anything else refuses the form at the field. The host rule has letters, digits, `-` and `.`
  alone, so a name before an `@`, a `\`, an address in brackets, a `%`, a `?` and a space cannot stand before the
  path. Scheme, host, port and path are stored apart; what is shown and asked is put together from them
  (`<scheme>://<host>[:<port>]<path>`). Before a run the panel reads that text with `net/url` as well and does not
  run the check unless it finds the same host and port and no user name.
- Caps: 100 checks made at Admin level; 5 checks per domain made at User level; 20 checks running at a moment, at
  most 10 of them users' and 2 of one account; 10 "Test now" in 600 seconds for one account and one at a moment;
  50 alert rules; 20 ticked rows for "Send now", "Delete selected", "Renew selected", "Block" and "Unblock"; 5000
  processes listed in one read (all are counted); 2000 messages of the queue in one read; 16 disks.
- A message of the mail queue is named as Exim 4.99 names it: 6, 11 and 4 characters of 0-9, A-Z and a-z,
  joined by `-` (seen: `1xbrX5-0000000010w-0Xh5`; the drawing's `1tKx3f-0003Ab-2Q` is the form of older
  versions).
- A sign-in name that may be kept ("Tried as"): 1 to 64 bytes of a-z, 0-9, `.`, `_`, `-` and `@`.
- The numbers that act, each a constant of the program: a slow query takes more than 2 seconds; an account
  sends at most 1000 mails a day (recipients, counted from midnight); a stopped service is started at most 3
  times in 3600 seconds; a busy process is one that used 90 % or more of one core in each of 10 looks in a row;
  a certificate "has little time left" below 14 days; a day of a check or a service is yellow with less than
  300 seconds down and red with more; an admin gets at most 20 notifications an hour through one channel, and
  beside them at most 20 openings of critical alerts; the look starts no service and begins no outage in the
  first 120 seconds after `panel-web` started.
- Files: `/etc/apache2/conf-available/server-panel-status.conf` (root, 0600) and
  `/etc/server-panel/web-status-path` (root, group `panel`, 0640); `/etc/mysql/mariadb.conf.d/90-server-panel.cnf`
  (root, 0644); `/etc/exim4/server-panel/held` (as milestone 7's lookup files); `/var/lib/server-panel-smart`
  (root, 0700) with one `<disk>.json` per disk; the units `server-panel-smart@.service` and
  `server-panel-mail-send@.service`.

### What is measured, and by whom

`panel-web` reads what any user of the machine may read; what only root may read comes through the root service
as a read with fixed fields. A figure that could not be read in a look is stored as empty (NULL) and a chart has a
gap there. Each read below waits at most 20 seconds for the root service; milestone 6's finding about reads that
queue behind a long operation is why every new read holds the one-operation lock only while its fields are
checked.

- The server, by `panel-web` from `/proc` and `/sys`, as growth since the look before where the kernel counts
  from the start (a counter that fell counts from zero):
  - Processor and "Waiting for the disk": the first line of `/proc/stat` (seen: `cpu  60856858 8412 11188042
    407747417 4540583 0 818659 38973 0 0`: user, nice, system, idle, iowait, irq, softirq, steal, guest,
    guest_nice). Processor is the growth of everything but idle and iowait, and "Waiting for the disk" that of
    iowait, each as a share of the growth of the first eight.
  - Load: the first figure of `/proc/loadavg`. Memory: `MemTotal` less `MemAvailable`. Swap: `SwapTotal` less
    `SwapFree`, both from `/proc/meminfo` (milestone 10 reads the same).
  - Disk reads and writes: the sectors read and written (fields 6 and 10 of a line of `/proc/diskstats`, 512
    bytes each) of every name in `/sys/block` that has a `device` entry, which leaves out loop, ram and
    device-mapper names and so counts no byte twice.
  - Network: milestone 10's read of `/proc/net/dev` for the interface that carries the server's address.
- Processes and accounts, through `read_processes` once a look and whenever Processes or Resource usage is
  shown. `processes` keeps an answer, with the moment it came, for 5 seconds and asks one read at a time: a
  caller that comes while a read runs waits for it and takes its answer, and the look takes a kept answer like
  a page does. So every viewer costs one read, and the look never meets the root service's `busy` because a
  page was shown. For each process: its ticks, its resident memory, the bytes it had written to disk
  (`write_bytes` of `/proc/<pid>/io`), and whether its command line begins with `php-fpm: pool panel-`.
  - Processor time is worked out from two answers: a process's ticks now less its ticks then; all its ticks
    when it started after the earlier answer; nothing without an earlier answer. The look and the pages each
    have their own earlier answer. The look compares with the answer the look before it used and with no other,
    so what it writes for the accounts and what the busy process counts is the time between two looks, however
    many pages were shown in between. A page's "Processor" compares with the answer `processes` held before
    the one the page shows, by the seconds between the two.
  - Per account and look, into `account_minutes`: the processor time, the memory, the number and the written bytes
    of the processes whose real uid is its system user's, and its PHP workers. The number is the read's own count
    for that uid, which a list that was cut does not lower. An account that runs nothing gets no row. The same
    sums are added to the day's row in `account_days`.
  - A process that starts and ends between two looks is never seen, and one that ends loses what it used since
    the last look. So short work is counted low: a PHP worker that serves one request and leaves after
    milestone 3's 10 idle seconds is seen about one time in three. A site under load keeps its workers, and they
    are counted whole. See Left out.
  - Memory is resident memory added up, as `ps` and `top` show it per process; pages that processes share are
    counted once for each.
- Sites, by `panel-web` from the access logs milestone 3 lets it read. For every finished domain and subdomain
  it reads what was added to the log since the last look, from the place it stored in `log_positions` (the
  file's inode and the offset; when the inode changed, first the rest of the file now named `.1` if that has
  the stored inode, then the new file from its start; at most 16777216 bytes of one log in one look, the rest is
  skipped and counted in the server's log). A new log starts at its end. Per line: the moment, the status and
  the bytes, by the one function of `logparse` with which milestone 10's `read_bandwidth` reads a web visit
  (it finds the request by its quotes that have no backslash before them, so nothing typed into a request can
  stand where the status and the bytes are read), and the time the answer took. Added to the domain's row of
  `site_days` for the day the line's own moment names, as milestone 10 counts: requests, errors (status 500 to
  599), bytes, the microseconds and the number of requests that had them. The look's sums over all sites go
  into the server's row.
  - The time comes from a field this milestone adds to the sites' log format: `%D`, the microseconds, as the
    last field (tried: `... "GET /sleep.php HTTP/1.1" 200 192 "-" "curl/8.18.0" 3001583`). A visitor cannot put
    a number there: Apache writes a `"` of the request or the browser's name as `\"` (tried with the browser
    name `x" 200 5 "a" "b" 999`: the line ended `"x\" 200 5 \"a\" \"b\" 999" 171`). The field is the digits
    after the last space of a line that ends in `" <digits>`; a line of the old format has none and counts
    without a time. The same holds for the request (tried on Apache 2.4.66 on 2026-12-11: the request line
    `GET /x" 200 5 "a" "b" 999 HTTP/1.1` was answered 400 and written `"GET /x\" 200" 400 524 "-" "-" 144`,
    and `GET /q?a="%20200%205%20" HTTP/1.1` as `"GET /q?a=\"%20200%205%20\" HTTP/1.1" 404 491 "-" "-" 79`; a
    backslash is written as two).
- The web server's workers, by `panel-web`: one GET to `http://127.0.0.1:81<path>?auto`, 5 seconds, the path
  from `/etc/server-panel/web-status-path`. It takes `BusyWorkers` and `IdleWorkers` (see Web server status).
- The database server, through `read_database_status`: connections, the growth of `Questions` and of
  `Slow_queries`, and the highest number of connections it allows.
- Mail, through `read_mail_queue` (how many wait, how many are frozen) and `read_mail_log` (what the accounts
  sent, what bounced, failed sign-ins for sending).
- Services, through milestone 10's `read_services`, which its look already asks.
- Failed sign-ins, through milestone 10's `read_ftp_sign_in_failures`, `read_sign_ins` for SSH and for
  the mailboxes, `read_mail_log` for sending, and `signin` for the panel.
- Once an hour: milestone 10's `read_file_systems`, which now also answers the inodes; `read_disk_health`; the
  hour row of the server (the average and the highest of each figure over the hour's minute rows); the first
  look of a day writes each file system's row of `file_system_days`. The hourly look, and `panel-web` when it
  starts, write the hour row of every ended hour that has minute rows and no hour row yet, so an hour whose end
  the panel missed is made up while its minutes are kept (7 days). An hour without a minute row gets no row
  and is a gap.

### What the stored figures cost

Measured on 2026-12-11 with Python's `sqlite3` module (SQLite 3.46.1) on tables of these shapes filled with figures
of realistic size, each table `WITHOUT ROWID` on its key, after `VACUUM`.

| Table | Rows | Bytes a row | In all |
| --- | --- | --- | --- |
| `server_minutes` (25 figures) | 10080 (7 days) | 99 | 1.0 MB |
| `server_hours` (50 figures) | 9600 (400 days) | 196 | 1.9 MB |
| `account_minutes` | 1440 per account that runs something all day | 35 | 50 KB per such account |
| `account_days` | 400 per account | 49 | 20 KB per account |
| `site_days` | 400 per site | 59 | 24 KB per site |
| `check_runs` | 1440 per check asked every minute | 15 | 22 KB per such check |
| `file_system_days` | 400 per file system | 49 | 20 KB per file system |

- A server with 100 accounts that all run something all day, 100 sites and 100 checks holds about 15 MB of
  figures and does not grow past that; a look writes about 300 rows in one transaction. The other tables
  (outages, alerts, events, positions, arrivals) are small beside these: `mail_arrivals` is one row of about 40
  bytes per mail an account sent in the last 5 days, at most 5000 per account by the daily limit.
- The drawing's numbers hold: 7 days of minutes are 10080 rows and 13 months of hours fewer than 10000. Kept
  per minute for a week is not done for accounts and checks, where it would be multiplied by their number (350
  KB per busy account, 150 KB per check) for pages that show 24 hours.

### How the charts are drawn

- By the package `charts`, as pure functions from a list of points (moment, value or empty) to the numbers a
  template writes into an inline `<svg>`; no script, no library, no picture file. The page's
  Content-Security-Policy stays as it is: an `<svg>` element in the page is markup, and it carries no `style`
  attribute.
- One chart: `<svg viewBox="0 0 600 120" preserveAspectRatio="none" role="img" aria-label="...">` with a
  `<line>` at the bottom (zero) and one `<polyline>` per unbroken run of points. A point's x is its place in the
  period times 600; its y is 120 less its value by the top value times 110. The top value is the highest value
  of the series and at least a floor per figure (100 for a share is not used: a chart of 3 % would be a flat
  line; the floors are 10 for a share, 1 for load, and 1 of the figure's unit otherwise). A run of one point is
  drawn as a short line. The label says what a blind reader needs: "Processor, last 24 hours: now 31%, highest
  41% at 09:10".
- The card around it is 040's: the title, the figure of now, the chart, the top value as small text at its top
  left, and the "Peak" line. A period without any row shows "Nothing was measured in this period."
- Colours and line widths are classes in `panel.css` on PatternFly's own tokens (the brand colour for the line,
  the border colour for the zero line; `vector-effect: non-scaling-stroke`), so the dark appearance follows.
- The 30 days of a check or a service are 30 `<span>` blocks in one element with `role="img"` and a label
  ("Last 30 days: 2 days with an outage"), each with a `title` ("3 December: 4 minutes down") and a class for
  green, yellow or red from PatternFly's status tokens. The colour is never the only carrier: the Uptime column
  and the outage list say the same.
- Nothing that came from outside is written into a chart: its points are numbers the panel formatted and its
  texts fixed words.
- "Download as CSV" (041) answers `text/csv; charset=utf-8` with `Content-Disposition: attachment;
  filename="resource-history-<period>.csv"`: a first line of 12 fixed column names, then one line per point of
  the chosen period, the moment as RFC 3339 and eleven numbers (the nine charts; memory and swap with their
  totals), an empty field for a gap. There is no text field in it, so nothing a spreadsheet could take for a
  formula.

### Who may do what

- An admin sees every page of this milestone and every account's figures, makes, changes, pauses and deletes
  checks of the Admin level, pauses and deletes a user's check (it cannot change one: a user's check stays under
  the user's rule), adds, changes, switches and deletes alert rules, acknowledges and mutes alerts, saves the
  heartbeat, stops a process of any panel account, stops a query of a database user the panel made, sends on
  and deletes queued mail, blocks and unblocks addresses (milestone 10's rules for a block by hand), and asks
  for certificate renewals (milestone 8's brakes). Any admin may do each of these; alerts and rules belong to
  the server, not to the admin who made them.
- A reseller (or an admin at Reseller level) sees Usage by user with the users it created and nobody else. It
  has no checks, no alerts and no processes page.
- A user (every account at User level, also through "Sign in as", which Activity then names) sees the figures
  and the processes of its own account, stops a process that runs as its own system user, and makes, changes,
  pauses and deletes checks for its own finished domains. It sees no alert.
- Nobody stops, through the panel, a process that is not a panel account's: not root's, not a service's. A
  service is stopped on System / services info, by its unit.
- A service is started by an admin there (milestone 10) and by the panel itself under Service uptime below;
  nobody else.
- The bell and its list are for admins. An account without Admin level has no bell.
- The account, the owner of a check and the domain come from the session and the route, never from a form
  field. A kept-out account sees nothing, as before; the checks of a domain that is served as suspended are not
  run and its owner gets no mail about them.

### Processes (042) and Resource usage (092)

- 042 lists every process of the last read: PID, User (the system user's name, or its number when the name is
  not 1 to 32 of a-z, 0-9, `_` and `-`), Command, Processor, Memory, Running for. Search is on the command
  (milestone 2's search), "Every user" offers the users that occur, the sorts are "Most processor first", "Most
  memory first" and "Longest running first", paging as every list. While its address carries
  `follow=1`, which the panel's own links to the page set and "Stop reading again" takes away, the page is
  loaded again every 5 seconds. So that this cannot close a confirm dialog under an admin's hand, it is done by
  a few lines of the panel's own `panel.js`: a page marked for it is loaded again after 5 seconds unless a
  dialog or a row menu is open. Without script the page stands still.
- When the read counted more processes than it lists (more than 5000), a yellow line above the table says so
  and names who runs the most: "The server runs 93310 processes. The 5000 that used the most processor time are
  listed. shopco runs 88012 of them." The name of a panel account leads to its account page: suspending the
  account ends all its processes (milestone 5's `end_account_processes`), which is the way to end a flood of
  them; "Stop" ends one.
- The command is the process's command line as the kernel has it, cut at 200 bytes, with every byte that is not
  printable ASCII written `?`. It is whatever the account started, so it is shown through html/template like
  every text. A command line can hold a password that somebody typed as an argument; an admin sees those of all
  accounts, as root does with `ps`, and a user only its own.
- 092 shows the same list for the session's account alone, taken from the same read by the account's uid, and
  three charts of the last 24 hours from `account_minutes`: Processor time (the figure is today's sum, the
  points are minutes of processor time per hour, "Peak 4 min an hour at 11:00"), Memory (now, and the highest),
  PHP workers ("1 of 5 busy" is the workers now of 5 times the account's finished domains, milestone 3's five
  per pool; the line under it is "Reached the limit: never" or "Reached the limit: 38 minutes today", see Web
  server status).
- Stop. The row menu of a panel account's process (042) and of every row of 092 has "Stop", behind a plain
  confirm dialog that names the pid and the command. The form carries the pid and the start; the handler takes
  the account from the row of the last read at Admin level and from the session at User level, and sends
  `stop_process`. The process gets SIGTERM and, when it is still there 5 seconds later, SIGKILL. It is an
  Activity entry "Stop process <pid> of <username>" with the one step. A process that is gone, or whose pid now
  belongs to another process, answers `missing` and the page says "This process is no longer running."
- What stopping means for a PHP worker: PHP-FPM starts another when the next request comes. For a cron job or a
  deployment: that run ends. The panel does not keep an account from starting the same thing again.
- A busy process (the constant under Names) is written to `events` once, with the look it began at, and its
  row is closed at the look that finds the process gone or calmer. The counting lives in memory, so a restart
  of the panel begins it anew.

### Usage by account (044) and Usage by user (078)

- 044, one row per finished account that has a system user: Account (to milestone 1's account page), Reseller
  (its creator), Processor time and Disk writes over the chosen time (Today, Yesterday, Last 7 days, Last 30
  days, from `account_days`), Memory now and Processes from the last look's row, Bandwidth as milestone 10
  counts it for the running month ("the bandwidth their package counts", as the description says; it does not
  follow the time choice). Filters: the time, "Every reseller" or one, and the sort (Most processor time first,
  Most memory first, Most disk writes first, Most bandwidth first, By name).
- 078, one row per user the reseller created: Bandwidth and Disk space with their limits as milestone 10
  writes them, for "This month" or "Last month" (the choice changes Bandwidth alone), "Processor time today",
  "Mail sent today", and State: "Suspended" for a kept-out user, "Near its limits" when bandwidth or disk space
  is at or above milestone 10's 75 % mark, otherwise "Fine". Sorts: "Closest to its limits first" (the higher of
  the two shares, a user without limits last), "Most processor time first", "Most mail first", "By name".
- Both are reads of stored rows; neither asks the root service.

### Disk usage (043)

- File systems: milestone 10's rows with their use, and "Files" as the share of inodes in use, rounded up (a
  file system that counts none shows a dash). "Grows a day" is the used bytes of today's row of
  `file_system_days` less those of the row 7 days back, by 7; with fewer days, of the oldest row, by the days
  between; with less than 2 days, or without growth, a dash. "Full in" is the bytes still free by that growth:
  below 60 days "11 days" (a yellow label below 14), below 365 "About 6 months" (days by 30, rounded), otherwise
  "More than a year"; a dash without growth.
- Disk health: one row per disk for which `read_disk_health` answered a health word, from the last hourly read:
  Disk, Model with its size, Health ("Good", or "Failing" in red), Temperature, Powered on (hours as years with
  one decimal from 8760 hours on, as days below), Bad sectors. Without such a disk the heading and the table are
  left out and the page says "This server's disks report no SMART figures.", as the drawing says of a virtual
  server.
- Largest accounts: the 20 accounts with the highest total of milestone 10's `disk_usage`: Files (home less
  mail), Mail, Databases, Total, "Of its limit" as milestone 10 writes it, yellow from the 75 % mark.
- Milestone 10's partition warning (Administrator settings' N %) stays as it is; the two disk rules below are
  beside it.

### Site checks (045, 046, 047, 093)

- A check has an owner (the admin level, or one account and one of its domains), a name, a kind, what it asks,
  how often, when it counts as down, and whether it is paused. Kinds at Admin level: Web page, Port, Ping, DNS
  record. A user's check is always a Web page.
- What each kind asks, and when a run fails:
  - Web page: one GET for an address `http://` or `https://`, a host, an optional port (Admin level, a host
    that is no site of this server) and a path. It sends `User-Agent: ServerPanel-Check`, no cookie and no
    other header of its own, follows no redirect (a 301 is the answer), uses no proxy, reads at most 65536
    bytes of headers and 1048576 bytes of the page, and checks a certificate against the system's authorities
    and the host. It fails with: no answer within the seconds, a status other than the expected one, the text
    missing from the bytes read, a certificate that is not valid.
  - Port: one TCP connection to a host and a port from 1 to 65535, closed at once. It fails when the
    connection is not made within the seconds.
  - Ping: one ICMP echo to the host's first IPv4 address. It fails without an answer within the seconds.
  - DNS record: one question to the server's own resolver (Go's resolver with `/etc/resolv.conf`) for a name
    and a type of A, AAAA, CNAME, MX, NS or TXT. It fails without an answer within the seconds, and when
    "Expected" (0 to 255 bytes, one line) is not empty and equals none of the answers as text (an address as
    `netip` writes it, a name without its last dot, an MX as the name, a TXT joined). For A, AAAA and CNAME
    that resolver answers as the server itself finds a name, `/etc/hosts` before DNS (tried with the project's
    Go, `PreferGo` and a `Dial` that always fails: `localhost` still came back as 127.0.0.1 and as its own
    CNAME, while its MX failed at the dial); MX, NS and TXT come from the resolvers alone. So such a check says
    what this server would connect to, which for a name in its own `/etc/hosts` is not what DNS says.
- The form (047) is drawn for a Web page. The other kinds, which the drawing names and does not draw, have
  their own fields in place of "Address": Port has "Host" and "Port", Ping has "Host", DNS record has "Name",
  "Type" and "Expected". "Expected status", "Page must contain" and the certificate tick are a Web page's
  alone. The form opens for the kind its address names (`?kind=` of `web`, `port`, `ping` or `dns`; `web`
  without it); choosing another in "Kind" loads the form for that kind, by the button beside the select where
  there is no script. A check keeps its kind. "Watches" (045) and 046's description read
  `https://shop.example.org/checkout`, "mail.example.com, port 25", "mail.example.com, ping" or "example.com,
  MX record". A user's form has "Address" with the same rule, and its host must be a name of the route's
  domain, without a port.
- The reach rule: which addresses a check may touch. It is the whole of what a check can be used for.
  1. A host is a hostname, never an address, and never the panel's own name. A user's host is one of the names
     milestone 3 says its domain answers on (the domain, `www.`, a subdomain, a pointer), taken from the route's
     domain; any other name refuses the form.
  2. A Web page check whose host is a name a site of this server answers on never looks the name up. It
     connects to the address the panel itself holds for that site (milestone 3), on port 80 for `http` and 443
     for `https` and no other, and names the host in the request and in TLS. Every user's check is this case.
     So a user's check reaches the user's own site through the web server's front door and nothing else, and
     it says whether the site answers, not whether the world's DNS points at it.
  3. Every other connection (Admin level only: a Web page elsewhere, a Port, a Ping) goes to an address that
     is public by milestone 2's fixed lists, and is refused otherwise ("<host> points to an address that is not
     public"). For Web page and Port the test is on the address actually dialled, in the dialer's
     `ControlContext` after `Unmap`, as the webhook's is, so a name that points inward at first or later
     reaches nothing. For Ping the panel looks the name up once, tests the address, and sends to that address.
     Loopback, the private ranges, link-local and the rest of the lists are never reached, whatever a name says.
  4. A DNS record check connects to nothing but the resolvers the server itself is set up with, and compares
     the answer; it connects to no answer.
  5. "Test now" runs the typed check once, without storing it, under the same rule.
- What the rule leaves, said plainly: an admin's Port check may name a host that points at this server's own
  public address, and then learns whether a port answers there from the server itself, where milestone 10's
  firewall lets everything through. An admin can know that anyway. A user cannot make such a check. The
  package `publicaddress` holds the lists for the webhook, the heartbeat and the checks alike.
- Running. A runner in `panel-web` starts every check that is due (its "Every" has passed since its last
  start), 20 at a time: the Admin level's first, then the users', the one longest due first. Users' checks hold
  at most 10 of the 20 at a moment and one account's at most 2, so checks of slow pages that users made (5 per
  domain, 30 seconds each) cannot keep the Admin level's from their turn. A check that is due again before its
  turn came is not run twice; the runner writes to the server's log how many it skipped. "Test now" runs inside
  its request and outside the 20, under the two numbers of Caps for the signed-in account, counted in memory;
  past them the form answers "Wait a moment before testing again." Nothing of a check runs in the root service:
  its unit has no network.
- Ping needs no rights. `panel-web` opens a datagram ICMP socket (`socket(AF_INET, SOCK_DGRAM, IPPROTO_ICMP)`
  through `syscall`, then `net.FilePacketConn`), which the kernel allows to groups inside
  `net.ipv4.ping_group_range`; Ubuntu's package `linux-sysctl-defaults` sets that to every group (seen in its
  `50-default.conf`). Tried with the project's Go on such a machine: an echo to 127.0.0.1 came back in 87
  microseconds and one to 192.0.2.1 ran into its deadline. Where the socket is refused, saving a Ping check
  answers "This server does not let the panel ping." and the other kinds work.
- Up and down. A run's result is a row of `check_runs` (the milliseconds, or a failure). A check counts as down
  when as many runs in a row failed as its own "Count it as down after" says (2 unless changed; the drawn
  sentence of the rule "A check fails 2 times in a row" names that default), and as up again at the first run
  that passes. Each time down is a row of `check_outages` from the moment it counted as down to the moment it
  passed again, with what went wrong, which is one of fixed phrases with numbers of the panel's own: "No answer
  within 10 seconds", "Status 502 instead of 200", "The page does not hold the text", "The certificate is not
  valid", "The name was not found", "The connection was refused", "<host> points to an address that is not
  public". No text a remote server sent is stored or shown.
- What the pages show: Status "Up", "Down" or "Paused"; "Answer time" of the last run, or "Timed out", or the
  failure; "Usually" the median of the last 24 hours' runs that passed; "Uptime" over the last 30 days, or since
  the check was made, as one less the seconds in outages by the seconds of that time, with two decimals below
  100 %; the 30 blocks by the constants under Names; the chart of 046 and 093 is the answer time of the last
  24 hours with a gap where a run failed. 046's third card and 093's show the end of the certificate the last
  `https` run was given ("12 days left") and, when the host is a domain of this server, milestone 8's line
  ("Renews by itself", "Its renewal failed on 7 December"); a check without `https` shows "No certificate".
- "Warn when the certificate has less than 14 days left": with the tick, an Admin-level check whose last run
  saw such a certificate is one more subject of the Certificate rule below; a user's check sends its owner one
  mail when it first sees it.
- A user's check opens no alert and wakes no admin. With 093's tick (stored per account, on when first asked)
  the owner gets one mail when a check goes down and one when it answers again, to the account's own address
  through milestone 7's `mail.Send`, at most 6 for one check in a day. Admin-level checks are the subjects of
  the rule "Site check fails".
- 045 lists every check, the Admin level's first, with milestone 2's paging. 046's "Edit" opens the form,
  "Pause" turns the pause around (a paused check is not run, counts as neither up nor down, and its open alert
  closes), and a "Delete" in the form's foot removes the check with its runs and outages. 093's row menu has
  Edit, Pause and Delete.
- Every change is an Activity entry ("Add check <name>", "Delete check <name>" and so on) without steps.

### Alerts, their rules and who hears (048, 049, 050, 051, 147, 037)

- A rule has a name, what it watches, a comparison and a value, "for at least", a severity (Warning or
  Critical), the channels it notifies through (Mail, Webhook, both or none), "Remind while open" (Never, Every
  hour, Every 6 hours, Every day), "Also tell when it is over", and whether it is on. The schema step adds the
  thirteen drawn rules with the drawn values and states; all of them remind every hour and tell when it is
  over. A seeded rule is changed and switched like any other and cannot be deleted.

| Rule | Opens an alert when | Severity | Notifies | State |
| --- | --- | --- | --- | --- |
| Load | Above the number of processors for 10 minutes | Warning | Mail | On |
| Memory | Above 90% for 10 minutes | Warning | Mail | On |
| Swap | Above 50% for 10 minutes ("More than half in use") | Warning | Mail | Off |
| Disk full | A file system is above 90% | Critical | Mail and webhook | On |
| Disk full soon | A file system is full within 14 days at the pace it grows | Warning | Mail | On |
| Disk health | A disk reports bad sectors | Critical | Mail and webhook | On |
| Service stops | A service is not running for 1 minute | Critical | Mail and webhook | On |
| Site check fails | A check fails 2 times in a row | Critical | Mail and webhook | On |
| Certificate | Less than 14 days left, or a renewal fails | Warning | Mail | On |
| Mail queue | More than 500 messages for 15 minutes | Warning | Mail | On |
| Failed sign-ins | More than 1000 in an hour | Warning | Mail | Off |
| Backup | A backup fails, or the last one is older than 26 hours | Critical | Mail and webhook | On |
| Updates | A security update has waited for more than 7 days | Warning | Mail | On |

- The sentence of the second column is put together from the rule's fields with fixed words; the five rules
  that only the seed has (Disk full soon, Disk health, Site check fails, Certificate, Updates) carry their drawn
  sentence, and their form shows it as text with severity, channels, reminder and the switch to change. Their
  numbers (14 days, 2 failures, 7 days) are the constants and the check's own setting, not fields.
- What the form (051) can watch, with the comparison and the value each takes:
  - Load (Above or Below; 0 to 1000, two decimals), Processor, Memory in use, Swap in use (Above or Below; a
    whole per cent from 1 to 100): the server's minute rows.
  - A file system (Above; 1 to 100 per cent): every file system of milestone 10's read is a subject of its own.
  - The mail queue (Above; 0 to 1000000 messages). Failed sign-ins (Above; 1 to 1000000 in the last 3600
    seconds, all services together).
  - A service (the comparison "Is not running", no value): every watched unit is a subject.
  - Backups (Above; 1 to 720 hours since the last complete nightly run of milestone 9; a failed run holds too).
  - "For at least" is At once, or 1, 5, 10, 15, 30 or 60 minutes. A combination the list above does not have
    refuses the form at its field. The value is typed as a number; the unit stands beside the field.
- What only seeded rules watch: "Disk full soon" (a file system whose "Full in" is below 14 days), "Disk
  health" (a disk whose health word is not good, or with bad sectors), "Site check fails" (an Admin-level check
  that is down), "Certificate" (a certificate of milestone 8's tables, or one an Admin-level check with the tick
  saw, with less than 14 days left, or a renewal whose last try failed), "Updates" (milestone 10's list has held
  a security update without a break for more than 7 days; the moment it first did is one stored setting).
- When an alert opens and closes. At every look, for every rule that is on and every subject, the condition
  has one of three answers: it holds, it is gone, or it is not known. For the four server figures and the queue
  it holds when every minute row of the "for at least" time passes the comparison and none is missing or
  empty; it is gone when the newest minute row is there with its figure and fails the comparison; everything
  else is not known. For the others it holds when the state is so at that look and has been at every look of
  that time (counted in memory, so after a restart of the panel the time begins anew); it is gone when the look
  read the state and it is not so; it is not known when the read behind it failed or answered `busy`. An alert
  opens when the condition holds and the rule and subject have no open alert. It closes, as "Resolved", at the
  first look that finds the condition gone, when its rule is switched off or its subject no longer exists. Not
  known changes nothing: a look that was skipped, a restart of the panel or a figure that could not be read
  neither opens nor closes an alert and sends no message. So a figure that swings around its value opens a new
  alert no sooner than "for at least" after the last one closed.
- An alert has a number, its rule, its subject, a title, the severity it opened with, start and end, and a
  state: Open, Acknowledged or Resolved. The title is a fixed phrase with the subject: "Load above 4", "/var is
  above 90%", "/var is full in 11 days", "proftpd is not running", "<check's name> is down", "Renewal failed for
  <domain>", "The certificate of <domain> has 12 days left", "Mail queue above 500", "Backup failed", "The last
  backup is 30 hours old", "Security updates have waited for 8 days", "/dev/sda reports bad sectors". A check's
  name and a rule's name are the only typed texts in a title; they passed the one-line rule and are shown
  through html/template.
- "Acknowledge" (048 for the ticked rows, 049) marks an open alert with the admin and the moment; it gets no
  more reminders and still closes by itself. "Mute for a day" (049) stops every notification of that alert,
  the one that it is over included, for 86400 seconds. Both are Activity entries.
- Who hears. When an alert opens, every finished admin that is not kept out is told through each channel for
  which all three hold: the rule names the channel, the admin switched it on (037), and the admin ticked the
  alert's severity ("Critical alerts", "Warning alerts"). When it closes, the same with the tick "An alert is
  over" in place of the severity, and only for a rule that tells when it is over. A reminder goes out like the
  opening, each time the rule's reminder time has passed since the last notification of that alert, while it
  is open, not acknowledged and not muted.
- What is sent: through the webhook milestone 2's POST, the title "<Severity>: <alert's title>" and one line
  "<hostname>, since <moment>" with the address of 049; by mail the same as subject `[<hostname>] <title>` and
  text, through `mail.Send` to the admin's own address. Both are put together from fixed phrases, the title
  and the hostname. They go through `notify`'s queue, so a look never waits for a receiver.
- The brake: two counts per admin and channel over the last 3600 seconds, kept in memory, each with its
  constant under Names: one for the openings of critical alerts, one for everything else (the openings of
  warnings, reminders, messages that an alert is over). So reminders and a rule that swings cannot use up what
  the opening of a critical alert needs. What is over its count is not sent; the alert's own page says so in
  one line and the server's log names the admin. A restart of the panel empties both counts, which lets more
  through and holds nothing back.
- Milestone 10's messages (a service that is down, a full partition, an account at a mark) and its notification
  about security updates stay as they are: they are settings of 023 and a tick of 037 with their own meaning.
  The two ticks of 037 below the alert ticks keep theirs.
- 048 lists alerts, open ones first, then by start; filters for state and severity; "About" is the rule's kind
  as one of Site check, Service, Certificate, Disk, Server, Backup, Mail, Sign-ins, Updates; "Lasted" has "so
  far" while open.
- 049 shows "What happened" from `alert_events`, each a fixed phrase and a moment: what the look saw, "the alert
  opened", "Mail sent to <address>", "Webhook of <admin> called, answered 200" or "did not answer", "Acknowledged
  by <admin>", "Muted for a day by <admin>", "the alert closed". Two lines are worked out when the page is shown
  and not stored: "Still down after 14 checks" (the looks or runs since) and "Next reminder". An alert keeps at
  most 200 events; after that only its closing is added.
- "Seen around the same time" (049) lists, for the 600 seconds before and after the alert opened: other alerts
  that opened or were open then, and the rows of `events`: "Process 48213 of shopco uses a whole core" (to
  Processes with that user chosen), "PHP pool shop.example.org had all its 5 workers busy" and "38 requests of
  api.shop.example.org were answered with an error" (both to Web server status). The look writes the second
  kind when a pool is at its limit and the third when a site had 10 or more errors in the minute; rows that
  follow each other within 120 seconds are one row with a beginning and an end.
- The "Rule" card names the rule (to its form), its sentence, severity, channels and reminder as they are now.
- The bell (147): for an admin, on every page, a button "Alerts, 3 open" that opens a list in the same native
  way as the user menu: the heading "3 alerts are open" (or "No alert is open"), the five newest alerts that are
  not resolved with severity and age, and "Show all alerts". The frame reads them with one query per page.
- The heartbeat (050's card): an address by milestone 2's rule for a webhook address, and "Every" of Minute, 5
  minutes or 15 minutes. While an address is stored, `panel-web` sends one GET with `User-Agent:
  ServerPanel-Heartbeat` to it at that pace, under the webhook's own conditions (public addresses by the
  dialled address, no redirect, no proxy, 10 seconds, 4 KiB of the answer read). The card shows "Last call 20
  seconds ago, answered 200." or why none got through; that is kept in memory. An empty address stops the calls.
  Saving is an Activity entry that does not name the address, since the address can be all that guards it. For
  the same reason why a call failed is one of fixed phrases ("did not answer within 10 seconds", "the name was
  not found", "the connection was refused", "the certificate is not valid", "points to an address that is not
  public", "answered 503"), on the card and in the server's log alike: the error Go returns for a failed request
  holds the whole address, and its text is never stored, shown or logged.
- Notifications (037): the page stays as built; its helper line "Alert rules decides what becomes an alert."
  is now a link.

### Monitoring (040) and the admin home (005)

- The banner: with an open critical alert it is the drawn red one, with open warnings only the same in yellow,
  with none it is left out. It names up to three open alerts by their titles, critical ones first, then "and N
  more", and leads to Alerts.
- The three charts are Processor, Memory (as a share) and Traffic (requests a second: the look's requests by
  60), over the chosen period.
- "Everything watched": thirteen lines in the drawn order, each a link, a state and one sentence put together
  from fixed phrases and figures. A line is "Trouble" with an open critical alert of its kind or its own red
  condition, "Look at it" with an open warning of its kind or its own yellow condition, and "Fine" otherwise:

| Line | Its own conditions (red, then yellow) | The sentence names |
| --- | --- | --- |
| Site checks | a check is down, a user's included; none | how many of the checks that are not paused answer, and the one longest down |
| Service uptime | a watched unit does not run; none | how many run, and the one that stopped |
| Certificates | one has run out; one has less than 14 days or a failed renewal | how many are fine, and the first to end |
| Disk usage | a file system at 90 % or above, or a failing disk; one full within 14 days | the share in use of all, and the one soonest full |
| Processes | none; a busy process | how many run, and the busy one's account and time |
| Resource history | none; none | load on the processors, memory, swap |
| Usage by account | none; none | the account with the most processor time today |
| Web server status | none; a PHP pool was at its limit today | requests a second, and that pool with its minutes |
| Database server status | none; connections at 90 % of the most allowed | connections, slow queries of the last hour |
| Mail queue | none; a message has waited more than an hour | how many wait, how long the oldest |
| Sign-in attempts | none; none | failed today, addresses blocked |
| Backups | the last nightly run failed; no run is planned | milestone 9's last run |
| Operating system updates | none; an update waits or a restart is needed | milestone 10's figures |

- The last two lines lead to milestone 9's and milestone 10's pages.
- 005: the group "Monitoring" with the fourteen drawn links, and the figure "Open alerts" (alerts that are not
  resolved). "Updates" is milestone 10's.

### Service uptime (052)

- Watched: every unit of milestone 10's list that systemd has loaded and enabled, but `ssh` (its socket starts
  it with the first connection, so "inactive" is its normal state). A watched unit runs while its state is
  active, reloading or activating.
- An outage is a row of `service_outages` from the look that first finds a watched unit not running to the look
  that finds it running again. A unit that an admin stopped on System / services info (milestone 10's
  `stopped_services`) has no outage, shows "Stopped" and "Off, stopped by hand", and is left alone.
- The panel starts it. At the look that finds a watched unit not running, and at each later look while it is
  still down, `services` sends milestone 10's `control_service` with `start`, unless it has started that unit 3
  times within the last 3600 seconds (rows of `service_starts`). Each start is milestone 10's Activity entry
  "Start <unit>", started by "Panel", with the unit's journal lines when it fails. After the third it leaves the
  unit down; the next start is possible when the oldest of the three is an hour old.
- Not right after a start. In the first 120 seconds after `panel-web` started (the constant under Names) the
  look starts no unit and begins no outage, and the state of a unit that does not run is "not known" to the
  rule "Service stops". When the server starts, the panel can be up before units that systemd is still about
  to start; those are systemd's to start and no outage.
- The alert: the rule "Service stops" holds for a unit that is not running at two looks in a row (its "for 1
  minute"), so a unit that the panel's start brought back within the minute opens none, and one that falls
  again after each start opens one at the second look.
- Milestone 10's message to the admins about a unit that is down stays as it is.
- The page: Status as milestone 10 words it; the 30 blocks, "Uptime" and "Last outage" from the outages as a
  check's are from its own; "Restarts" the rows of `service_starts` of the 30 days.
- Time in which the panel itself did not run is not seen and counts as up. Uptime is counted from the moment
  this milestone's schema step ran (one stored setting), when that is less than 30 days ago.

### Web server status (053)

- The three charts: Requests (a second), Busy workers, "Answered with an error" (the look's errors by its
  requests), over the chosen period. Requests and errors are the sums over the sites' logs, so the panel's own
  pages and requests no site took are not in them.
- Busy workers come from Apache's own status page, which milestone 3 switched off because Ubuntu's file opens
  it to every request from the server itself, with the request lines of every site. It comes back in another
  form: the install step loads the module without Ubuntu's file, with `ExtendedStatus Off`, on a listener of
  its own at 127.0.0.1 port 81, under a path of 32 random hexadecimal digits that only root and `panel` can
  read, and with no log. Tried on Apache 2.4.66: `?auto` answered `BusyWorkers: 1` and `IdleWorkers: 49` among
  its lines; with the switch off neither that page nor the one for people held a request line, a site's name or
  a visitor's address (a request `/?secret-of-a-visitor` to a site just before was not in it); any other path
  on that listener answered 403; the same path asked of a site answered 404, as did `/server-status`; the
  listener did not answer on the machine's own address. Port 81 is below 1024 so that no account's program can
  take it first and keep Apache from starting.
- "of 150": `panel-web` reads the line `MaxRequestWorkers <number>` of `/etc/apache2/mods-enabled/mpm_event.conf`
  (seen as shipped: 150). Without the file or the line the figure stands alone.
- Busiest sites: the 20 sites with the most requests today, from `site_days`: Site, Owner, "Requests today",
  Errors as a share (red from 1 %), "Answer time" (today's microseconds by today's requests that had a time),
  "Bandwidth today" (today's bytes). A subdomain counts with its domain.
- Why `site_days` holds bytes beside milestone 10's `bandwidth_days`: milestone 10 writes a day's rows once,
  after the day has ended, so today's figure can only come from the look, and its plan left "Bandwidth today"
  to this milestone. The two count the same field of the same lines for the same day with the same function;
  the look's figure is lower only by what it skipped past 16 MiB of one log in one look. It is shown as
  "Bandwidth today" on this page and nowhere else. The limits, 044 and every figure of a day that has ended
  are milestone 10's.
- PHP pools: one row per finished domain whose pool has a process now or was at its limit today: the domain
  and its account, PHP "8.5", Workers ("3 of 5": the processes of the last read whose command line is
  `php-fpm: pool panel-<domain>`, of milestone 3's 5), "At its limit" (the looks of today at which the pool had
  all 5, as minutes).
- Why minutes and no count of times: PHP-FPM writes "server reached max_children setting" to its log once for
  a pool and then no more until it is started again (tried on 8.5.4 with `pm = ondemand`: three rounds of
  requests over the limit, minutes apart in effect, left one line). And its own status page is answered by a
  worker of the pool, so asking every pool every minute would start a PHP process in each. With `ondemand` and
  10 idle seconds the processes that exist are the ones busy now or a moment ago, which is what the look counts.

### Database server status (054)

- `read_database_status` runs milestone 6's client once with fixed statements (see The root service). The
  charts: Connections ("14 of 151": `Threads_connected` of `max_connections`), Queries (the growth of
  `Questions` by the seconds between two looks), Slow queries (the growth of `Slow_queries`; the figure is the
  sum of the last 60 minutes, "2 this hour"). After a restart of the database server its counters begin at
  zero; the look sees `Uptime` fall and counts from zero.
- A slow query is one over MariaDB's `long_query_time`, which the install step sets to 2 in a file of its own.
  Tried on MariaDB 11.8.6: as shipped the value is 10 and the slow log is off; with the file it is 2 after a
  restart; a query of 3 seconds raised `Slow_queries` by one while the slow log was off.
- Running now: the statements that run at the moment the page is shown, read for the page and kept nowhere:
  ID, User, Database, For (seconds), and the first 200 bytes of the query. The query is text an account's
  program wrote and can hold what its visitors typed; it is shown through html/template, to admins only, and
  is written to no table, no Activity entry and no log.
- "Stop" in a row's menu sends `stop_database_query` with the ID after a plain confirm dialog. It ends the
  statement, not the connection, and only for a user by milestone 6's name rule, so never for MariaDB's own
  threads or root's. It is an Activity entry "Stop query <id> of <database user>".
- Largest databases: the 20 largest of the names that pass milestone 6's rule, with Owner (the account before
  the first `_`, when it exists), Size and Tables, from the same operation asked with `sizes`, kept for 60
  seconds.
- Without MariaDB (milestone 6's "not installed") the page says so and the look stores empty figures.

### Mail queue (055) and the daily limit

- The four cards: Waiting (Exim's own count, with the age of the oldest listed), Frozen (the listed ones marked
  frozen; "Given up on, kept for 7 days" is milestone 7's `timeout_frozen_after`), "Sent today" and "Bounced
  today" (below), with the busiest hour of today from the minute rows.
- The list: up to 2000 messages as `read_mail_queue` answers them: Message, From ("Mail system" for the empty
  sender), To (the first recipient and "and N more"), Size, Waiting, Why. Search looks in sender and
  recipients. Sender and recipients are what the sending side typed; they are cut at 256 bytes, cleaned of
  everything but printable ASCII, and shown through html/template.
- Why is one of: "Frozen: the bounce has nowhere to go", "Frozen", "Their server does not answer", "Their
  server asks to try later", "Waiting for the next try", "Not tried yet", "Not delivered yet", chosen by the
  root service from the last lines of the message's own log by fixed words (see `read_mail_queue`). No text of
  a remote server is shown.
- "Send now" sends `send_queued_mail` and "Delete selected" `remove_queued_mail` for the ticked messages, each
  as an Activity entry ("Send on 3 queued messages", "Delete 3 queued messages"); delete asks through a plain
  confirm dialog. A delete removes the message for good and tells nobody.
- What an account sent: an arrival line of Exim's log that names a mailbox that signed in or a script's uid
  (milestone 10's reading of the line, which this plan does not change) counts for that account with the
  number of its recipients (the addresses after `for`). It is added to the account's `mail_sent` of the day and
  the message's number is kept with the account in `mail_arrivals`. A line `**` (Exim gave an address up) with
  a number kept there adds one to that account's `mail_bounced`; so a bounce is the account's whose message it
  was, whatever the envelope says. Mail from outside, and the panel's own, counts for nobody.
- "Most mail sent today": the 20 accounts with the highest `mail_sent` of today, with Bounced and "Of its
  daily limit" ("912 of 1000", yellow from 750, red "1000 of 1000, held until midnight").
- The limit acts. At each look, the accounts whose `mail_sent` of today is at or above 1000 are the held
  accounts; when that list changed, and when `panel-web` starts, it sends the whole list with
  `write_mail_holds`. Exim then refuses mail from a held account's mailboxes and scripts with "This account has
  sent its mail for today." (three statements added to milestone 7's file, below). The first look of a new day
  finds nobody at the limit and sends the empty list. The account gets one message from "The server"
  (milestone 10's kind), "Your account has sent 1000 mails today. Sending starts again at midnight."
- Tried on Exim 4.99.1 with the three statements and milestone 7's `SIGNED_IN_USER`: with `uid1500` in the
  file, `sendmail` of uid 1500 exited 1 and its `sendmail -bs` got "550 This account has sent its mail for
  today." at RCPT; another account still sent; a mailbox of a held account that had signed in got the same 550
  and one of another account "250 Accepted"; with the file empty everybody sent.
- The limit is as exact as the look: an account passes it by what it sends until the next look sees it, and
  that is bounded by milestone 7's 200 recipients an hour for each mailbox and each script uid. An admin's
  account is limited like any other; the panel's own mail and the system's are not (uids below 1000).

### Sign-in attempts (056)

- Milestone 10's `sign_in_failures` gets three more services and a name. The services are `panel`, `ftp`
  (both milestone 10's), `ssh`, `mailboxes` (IMAP and POP3) and `smtp` (signing in to send). The look stores
  each failure the reads answer and blocks an address by milestone 10's rule for FTP, now for all five: the
  number of Administrator settings within 600 seconds on one service, for 3600 seconds, while the firewall is
  on. So the brake milestone 7 left open for mail passwords exists from here on.
- The count is per service; the block is of the address and for everything, as every block of milestone 10 is
  (a blocked address reaches nothing on the server). A block after failed sign-ins, for all five services, is
  never made for a loopback address or for an address the server carries (the list milestone 10 refuses a
  block by hand with): that is where a site of this server comes from when it signs in to the server's own
  mail with a wrong password, and since the firewall lets `lo` through before it looks at the blocks, the row
  would only stand in the list. Such failures are stored and counted, and the address shows "Watched". An
  address in a private range is blocked like any other.
- "Tried as". A failure carries the name that was typed only when the name passes the rule under Names in the
  root service and is, at that moment, a username, an FTP account or a mailbox of this server, which
  `panel-web` asks the packages that know. Every other name is stored as empty and shown as "and names that do
  not exist". A password typed into the name field by mistake is therefore not kept, and no text of an attacker
  reaches the table.
- The cards: "Failed today" with "A usual day has about N" (the median of the whole days in the table; left out
  with fewer than 7), "Blocked now" (milestone 10's rows made after failed sign-ins), "Signed in today" (the
  rows of `panel_sign_ins`, which `signin` writes through a function `cmd` hands it: a moment, the account,
  whether the second step was asked; "9 people, 4 of them with two-step sign-in").
- "By service": failures of today, different addresses, and addresses blocked now for that service.
- The read of the mailboxes' lines also answers the sign-ins that succeeded. `panel-web` writes the moment of
  the newest to the mailbox's row, which is 113's column "Last sign-in"; a name that is no mailbox is dropped.
- "Addresses with the most failures": the 50 addresses with the most failures of today, per service: Address,
  Service, "Tried as" (up to three kept names), Failures, "Last tried", and "Blocked until 14:00" or "Watched".
  "Block" blocks the ticked addresses for 3600 seconds and "Unblock" lets them go; both are milestone 10's two
  functions with all their refusals (the requester's own address, the server's, the firewall off).

### Certificates (057)

- The list milestone 8 described for this page, read through one function of `certificates`: every served
  certificate of a domain and the two of the panel, the first to end on top. State is "Expired", "Renewal
  failed" (the last try failed), "Renews today" (Let's Encrypt, 30 days or less left, no try in the last 24
  hours: the hourly look takes it next) or "Valid". Search on the name, a filter on the state, paging.
- "Renew selected" starts milestone 8's own job for each ticked Let's Encrypt certificate, one after the
  other in the background as milestone 9's long jobs run, with milestone 8's brakes; a refusal by a brake is
  that domain's Activity entry and stops the others not. A ticked certificate that somebody pasted refuses the
  whole request: "example.nl has a pasted certificate. Its owner replaces it on SSL certificates."

### The root service

Its request form, "a panel account", its way of running programs (an argument list, the empty environment with
`LANG=C` and the fixed `PATH`, a time limit), the copy that works as an account, the conversation of several
lines, the units it starts with `systemctl`, and the error codes are those of milestones 3 to 10. Every field is
checked again with the functions of `monitorrules` and of the earlier rule packages before anything is touched.

How it grows:

- What of a request reaches a command line: a message's number (as a whole argument of `exim4 -Mrm` after its
  rule, and as the instance of a unit's name), a query's ID as digits inside a fixed statement on the client's
  standard input, and a moment as digits (`--since=@<digits>`). Nothing else. No value of a request becomes a
  path but a message's number, as the one path element of the message's log, after its rule.
- What reaches a file the root service writes: usernames after their rule and uids it looked up itself (the
  `held` file). Nothing else.
- What it reads from outside (process command lines, log lines, the queue's senders and recipients, a disk's
  model) is text of strangers: it is cut, cleaned to printable ASCII where it is passed on, and never used to
  decide where to read or what to run.
- The six reads below hold the one-operation lock only while their fields are checked. One of each kind runs
  at a moment; a second is answered `busy`.
- "Installed" for each service is the earlier milestone's meaning; a read of a service that is not installed
  answers `unreachable`.

The operations it adds, each with its fields:

- `read_processes` (no fields). No program. For every entry of `/proc` whose name is digits: the real uid (the first
  number of the line `Uid:` of `status`; seen: `Uid:` and four times `1000`, tabs between), `stat` (the name between
  the first `(` and the last `)`, then the state, the parent of field 4, the ticks of fields 14 and 15, the start of
  field 22, the resident pages of field 24), `cmdline` (its NUL bytes as spaces; an empty one, which a kernel thread
  has, leaves the process out), and `io` (`write_bytes`; 0 when it cannot be read). A process that ends while it is
  read is left out.
  - All are counted, 5000 are listed. The read first goes over the whole of `/proc` with `status` and `stat`
    alone, without a cap on the number and for at most 10 seconds (about 30 microseconds a process, measured on
    this machine: 100000 processes in about 3 seconds), and counts the processes of each real uid. When it found
    more than 5000, the 5000 with the most ticks go on to `cmdline` and `io` and the others stay counted: `/proc`
    lists by pid, so a cut by place would drop the newest, which are the ones a flood of processes is made of.
    The kernel's threads are in root's count.
  - A process whose parent is the root service itself is left out before anything is counted, and
    `stop_process` answers `missing` for one. It is the copy at work for an account (a backup, a restore, a file
    operation); it is the panel's work and not the account's, and nobody means to end it from a list. The
    account can still end it with a signal of its own, which milestone 5 counts on.
  - Answers as a conversation: how many processes it counted and whether the 10 seconds ended the count; the
    count per real uid for at most 2000 uids, those with the most first; then lines of at most 200 processes,
    5000 at most: pid, start, uid, the user's name when it has one by the rule of 042, whether it is a panel
    account, ticks, resident bytes, written bytes, the command cut and cleaned as 042 says.
  - The real uid is the one that counts everywhere in this plan: it is the uid the kernel compares when a signal
    is sent, so every process shown as an account's is one that account's copy may signal. A server's process
    that only acts for an account (an FTP session, whose real uid stays root) is the server's.
- `stop_process` (`username`, `pid`, `start`). Checks: a panel account; the two numbers by their rule; the
  process's real uid is the account's, its start is `start` and its parent is not the root service (`missing`
  otherwise). Then the
  account-work copy, as the account: it takes the process with `os.FindProcess`, reads the start once more through
  `/proc`, sends SIGTERM, looks every 200 milliseconds for up to 5 seconds whether the process is gone, and sends
  SIGKILL when it is not. The signal is sent as the account, so the kernel itself refuses it for any process
  that is not the account's; the root unit has no `CAP_KILL` and gets none. A signal the kernel refuses
  answers `failed` ("This process could not be stopped."). Between the last look at the start and the signal a
  pid could in theory pass to another process; the kernel would take the signal only if that one were the
  account's own as well.
- `read_database_status` (`sizes`, true or false). Milestone 6's client with these statements and no variable
  part; names and the query come back as hexadecimal digits, as milestone 6's picture does:

```
SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected', 'Questions', 'Slow_queries', 'Uptime');
SHOW GLOBAL VARIABLES WHERE Variable_name IN ('max_connections', 'long_query_time');
SELECT 'query', ID, HEX(USER), HEX(COALESCE(DB, '')), TIME, HEX(LEFT(COALESCE(INFO, ''), 200))
  FROM information_schema.PROCESSLIST WHERE COMMAND <> 'Sleep' AND ID <> CONNECTION_ID();
SELECT 'size', HEX(s.SCHEMA_NAME), COUNT(t.TABLE_NAME), COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0)
  FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
  GROUP BY s.SCHEMA_NAME;
```

The last one only with `sizes`. A line that is not one of the six names with a number, or `query` or `size` with
fields of digits and 0-9 and A-F, fails the operation. Answers the six figures, at most 200 queries and at most 2000
sizes. Tried: the answers as written here, tabs between the fields (`Slow_queries 1`, `query 9 73686F70...
73686F70... 2 53454C45...`, `size 73686F70636F5F73686F70 1 16384`).
- `stop_database_query` (`id`, a whole number from 1 to 9223372036854775807). Runs the `query` statement
  above; the ID must be among its rows with a user that passes milestone 6's name rule (`missing` otherwise).
  Then `KILL QUERY <id>;` (tried: the statement ended with "Query execution was interrupted" and its
  connection stayed; an ID that is not there exits 1 with "Unknown thread id").
- `read_mail_queue` (no fields). Runs `/usr/sbin/exim4 -bpc` and `/usr/sbin/exim4 -bp` (20 seconds each;
  4194304 bytes read at most). A message is a line of an age (digits and `m`, `h` or `d`), a size (digits, an
  optional decimal and `K` or `M`), a number by its rule, a sender between `<` and `>` and optionally
  `*** frozen ***`, then one indented line per recipient, then an empty line (seen: ` 0m   288
  1xbrX5-0000000010w-0Xh5 <alice@panel.test>` and ` 0m  1.5K 1xbrX5-0000000011L-0lHE <> *** frozen ***`). For
  each listed message it reads the last 4096 bytes of `/var/spool/exim4/msglog/<number>` (a regular file, no
  link followed) and answers one code: `frozen_bounce` (frozen, and the log holds `*** Frozen (delivery error
  message)`), `frozen`, `no_answer` (the last line with ` defer (` holds `Connection refused`, `Connection timed
  out`, `Network is unreachable` or `No route to host`; seen: `anna@example.org R=out T=remote_smtp defer (111):
  Connection refused`), `try_later` (it holds `SMTP error from remote mail server`), `waiting` (`retry time not
  reached`), `not_tried` (no such line), `other`. Answers as a conversation: the count, then at most 2000
  messages with at most 5 recipients each and their number.
- `read_mail_log` (`inode`, `offset`, whole numbers from 0). Reads `/var/log/exim4/mainlog`, or first the rest of
  `mainlog.1` when that file has the inode, from the offset, whole lines, 4194304 bytes at most; with inode 0 it
  reads nothing and answers the file's end, and with an inode neither file has, or an offset past the file's end, it
  reads `mainlog` from its start. Answers the new inode and offset, whether more is left, and three lists of at most
  5000 each: arrivals of accounts (the message's number, the key milestone 10's reading gives the line, the number
  of fields after the last `for`, 1000 at most), bounces (the number of a line whose field after the number is `**`;
  seen: `1xbrX5-00000000118-0eD0 ** nobody@panel.test : Unrouteable address`), and failed sign-ins: a line that
  holds ` authenticator failed for ` and after it `: 535 Incorrect authentication data`; its address stands between
  the last `[` and the `]` directly before that colon; its name is what stands between ` (set_id=` after the colon
  and the `)` that ends the line, kept only by the rule under Names (seen: `plain authenticator failed for H=(x)
  [127.0.0.1]: 535 Incorrect authentication data (set_id=info@example.com)`, and with a typed name `x] A=y
  (set_id=z) [9.9.9.9` the address still read 127.0.0.1, because what a client types comes after the colon; the
  greeting name before it cannot hold a space or a colon, Exim refuses such a greeting: seen).
- `send_queued_mail` (`ids`, 1 to 20, none twice). Checks: each by its rule, and each among the numbers `exim4 -bp`
  lists at that moment (`missing` otherwise, and nothing is started). Runs `/usr/bin/systemctl start --no-block
  server-panel-mail-send@<id>.service` for each. The delivery runs in that unit and not in the root service, whose
  unit has no network: a try from there would fail and count against the receiver.
- `remove_queued_mail` (`ids`, the same). The same checks. Runs `/usr/sbin/exim4 -Mrm` with the ids as
  arguments (seen: "Message <id> has been removed", exit 0).
- `write_mail_holds` (`usernames`, at most 10000, none twice). Checks: each a panel account. Writes
  `/etc/exim4/server-panel/held` as milestone 7 writes its lookup files, with two lines per account, `<username>:
  held` and `uid<uid>: held`, the uid from the system. No reload: Exim reads the file at each message (tried).
- `read_sign_ins` (`service`, `ssh` or `mailboxes`; `since`, microseconds since 1970 as a whole number).
  Runs `/usr/bin/journalctl --unit=<ssh.service or dovecot.service> --since=@<the seconds of since>
  --output=json --output-fields=MESSAGE --no-pager --quiet --grep=<pattern>` (20 seconds, 4194304 bytes read at
  most), the pattern one fixed argument per service. Each line of the answer is one JSON object; the message is
  its `MESSAGE` when that is a string of at most 1000 bytes (anything else is skipped) and the moment its
  `__REALTIME_TIMESTAMP`, microseconds as digits (tried with systemd 259 on this machine's journal: both fields
  come as written here, and a pattern that begins with `^` matches from the message's first byte). Lines not
  later than `since` are dropped. Answers at most 2000 failures, oldest first, each a moment, an address, a
  number of tries and a name or none, whether there were more, and for `mailboxes` at most 2000 sign-ins that
  succeeded, each a moment and a name. An address is one `netip.ParseAddr` takes; a line whose address it does
  not take is skipped.
  - `ssh`, pattern `^(Failed password for |Connection closed by |Disconnected from )`. A failure is a message
    that ends in ` from <address> port <digits> ssh2` and begins `Failed password for `, the name between that
    (and `invalid user `, when it follows) and the last ` from `; or one that begins `Connection closed by` or
    `Disconnected from`, then ` authenticating user ` or ` invalid user `, and ends in ` <address> port <digits>
    [preauth]`, unless a `Failed password` line of the same answer has the same address and port. Both are read
    from the line's end, because the name is typed (seen on OpenSSH 10.2: `Failed password for invalid user no
    such from 9.9.9.9 port 1 from 127.0.0.1 port 48422 ssh2` and `Connection closed by authenticating user
    bobby 127.0.0.1 port 48424 [preauth]`, the second for a key that was refused).
  - `mailboxes`, pattern `(auth failed, |logged in: user=)`. A failure is a message that holds `imap-login: ` or
    `pop3-login: ` and `(auth failed, <digits> attempts in ` before its first `user=<`; the tries are the digits
    (100 at most); the address stands between the last `, rip=` and the next `,`; the name between the first
    `user=<` and the last `>, method=` (seen on Dovecot 2.4.2: `imap-login: Info: Login aborted: Logged out (auth
    failed, 2 attempts in 10 secs) (auth_failed): user=<no such, rip=9.9.9.9, x>, method=PLAIN, rip=127.0.0.1,
    lip=127.0.0.1, secured, session=<oaYWmFNisqJ/AAAB>`: the typed name comes before the server's own fields). A
    sign-in that succeeded is a message that holds `imap-login: ` or `pop3-login: ` and whose text before its first
    `user=<` ends in `Logged in: ` (what stands before the first `user=<` is the server's own, so a typed name
    cannot make a failure read as a sign-in), the name up to the last `>, method=`, kept only by the rule under
    Names (seen: `imap-login: Info: Logged in: user=<bobby>, method=PLAIN, rip=127.0.0.1, lip=127.0.0.1, mpid=2763,
    secured, session=<uNON0VNiNsV/AAAB>`). A name that signed in passed Dovecot's own lookup, so it is a mailbox's;
    `panel-web` still looks it up and drops one it does not know.
- `read_disk_health` (no fields). Lists the names in `/sys/block` that are `sd` and one or two of a-z, or
  `nvme`, one or two digits, `n` and one or two digits; 16 at most. For each: `/usr/bin/systemctl start
  server-panel-smart@<name>.service` (30 seconds), then reads `/var/lib/server-panel-smart/<name>.json` (a
  regular file, 1048576 bytes at most) as JSON. Answers per disk: the model (100 bytes, cleaned), the size, the
  health word (`smart_status.passed`; a file without it leaves the disk out), the temperature, the hours
  powered on, and the bad sectors (the raw value of the ATA attribute with id 5, or NVMe's `media_errors`).
- Changed operations: `read_ftp_sign_in_failures` also answers the name, which is what stands between the first
  `): USER ` and the last ` (Login failed): ` or `: no such user found from `, kept only by the rule under
  Names. `read_file_systems` adds `itotal,iused` to `df`'s `--output` (seen with GNU df 9.7: the columns
  "Inodes" and "IUsed"). `write_default_sites` puts one line before its first site, `LogFormat "%h %l %u %t
  \"%r\" %>s %O \"%{Referer}i\" \"%{User-Agent}i\" %D" panel`, and `write_site` names `panel` where it named
  `combined`. `write_mail_server` makes an empty `held` when there is none (a lookup in a file that is not there
  would put every message off) and its template gains the statements below. `delete_user` takes the account's
  two lines out of `held`.

The statements added to milestone 7's Exim file, each directly before the `ratelimit` statement of the same
sender (the first of `acl_check_rcpt`, its statement for signed-in senders, the one of `acl_check_not_smtp`):

```
  deny condition = ${if and{{eq{$sender_host_address}{}}{>={$originator_uid}{1000}}}}
       condition = ${lookup{uid$originator_uid}lsearch{PANEL/held}{yes}{no}}
       message = This account has sent its mail for today.
  deny authenticated = *
       condition = ${lookup{SIGNED_IN_USER}lsearch{PANEL/held}{yes}{no}}
       message = This account has sent its mail for today.
  deny condition = ${lookup{uid$originator_uid}lsearch{PANEL/held}{yes}{no}}
       message = This account has sent its mail for today.
```

The units:

- `server-panel-smart@.service`, new: `Type=oneshot`, `StandardOutput=truncate:/var/lib/server-panel-smart/%i.json`,
  `StandardError=null`, `ProtectSystem=strict`, `ReadWritePaths=/var/lib/server-panel-smart`, `ProtectHome=yes`,
  `PrivateNetwork=yes`, and `ExecStart=-/usr/sbin/smartctl --json=c --info --health --attributes /dev/%i`. The
  `-` is there because `smartctl`'s exit status is a set of bits that is not 0 for a disk with a past error
  (its man page: bit 3 "SMART status check returned DISK FAILING", bits 4 to 7 for attributes and logs); what
  it found is in the JSON. Why a unit: the root unit has `PrivateDevices=yes` and keeps it.
- `server-panel-mail-send@.service`, new: `Type=oneshot`, `ExecStart=/usr/sbin/exim4 -M %i`, no sandbox (it is
  Exim delivering, as its own queue runner does).
- `panel-root.service` and `panel-web.service` need no new line, by what milestones 3 to 10 tried under them;
  stage 1 runs every program of this plan from the real units, and reads `/proc/stat`, `/proc/diskstats` and
  `/sys/block` as `panel` under the web unit (milestone 10 took `ProcSubset=pid` away for `/proc/loadavg` and
  the like; these are files of the same kind).

### The install step

`deploy/install-monitoring.sh`, run once as root after milestone 10's; the try-out image runs it too.

- `apt-get install --yes --no-install-recommends smartmontools` (in 26.04's archive: 7.5-2), then `systemctl
  disable --now smartmontools.service`: the package brings the daemon `smartd` and enables it; the panel wants
  the reader `smartctl` only, and no monitoring software is to run. `linux-sysctl-defaults` is on a server
  already (priority important); the script does not touch sysctl.
- Makes `/var/lib/server-panel-smart` (root, 0700). Writes the two unit files and runs `systemctl daemon-reload`.
- Writes `/etc/server-panel/web-status-path` with `/` and 32 hexadecimal digits from `/dev/urandom`, unless it
  is there, and `/etc/apache2/conf-available/server-panel-status.conf` (0600), then `a2enconf
  server-panel-status`:

```
LoadModule status_module /usr/lib/apache2/modules/mod_status.so
ExtendedStatus Off
Listen 127.0.0.1:81
<VirtualHost 127.0.0.1:81>
    ServerName status.invalid
    CustomLog /dev/null common
    <Location "/">
        Require all denied
    </Location>
    <Location "<path>">
        SetHandler server-status
        Require local
    </Location>
</VirtualHost>
```

- Writes `/etc/mysql/mariadb.conf.d/90-server-panel.cnf` with the two lines `[mariadbd]` and `long_query_time =
  2`, and restarts MariaDB when it is installed.
- `apache2ctl configtest`, then `systemctl reload-or-restart apache2.service`, then `systemctl restart
  panel-root.service panel-web.service`. The start-up runs write the sites with the new log format, the mail
  file with its three statements and the empty `held`.
- The README says: the status listener answers on 127.0.0.1 only and holds numbers of workers, no request; the
  heartbeat needs a service outside that Chris or the admin chooses; and how to see whether the panel may ping
  (`sysctl net.ipv4.ping_group_range`).

### Code

- New packages: `internal/monitorrules` (the rules under Names as pure functions: a process's two numbers, a
  message's number, a kept sign-in name, the fields of a check and of a rule, the periods, the constants);
  `internal/publicaddress` (milestone 2's fixed lists and its test of a dialled address, moved out of `notify`
  unchanged, which uses it from here on); `internal/charts` (points to the numbers of an SVG, the 30 blocks, the
  CSV); `internal/figures` (the look, the server's, the accounts', the sites' and the file systems' rows, the
  log positions, the events, the hour rows, what is thrown away); `internal/processes` (the read kept 5 seconds,
  the stop, the busy process); `internal/checks` (checks, the reach rule, the runner, runs and outages, the
  user's mail); `internal/alerts` (rules, the seed, when an alert opens and closes, its events, who hears, the
  brake, the bell's list, the heartbeat); `internal/mailqueue` (the queue, its two actions, what accounts sent,
  the holds).
- Grown: `internal/logparse` (pure functions from text to values: the first line of `/proc/stat`, a line of
  `/proc/diskstats`, a process's `stat`, the last field of a site's log line, Apache's `?auto` answer, the database
  client's answer, a queue listing, a message log's code, a bounce and a failed sign-in of Exim's log, a message of
  the SSH server and of Dovecot, `smartctl`'s JSON, `df`'s two inode columns); `internal/rootapi` and
  `internal/rootservice` (the operations); `internal/services` (outages, the starts by the panel);
  `internal/firewall` (five services, the kept name, `panel_sign_ins`, the figures of 056); `internal/certificates`
  (the one list of 057, "Renew selected"); `internal/mail` (a mailbox's last sign-in); `internal/signin` (tells
  `cmd`'s function about a sign-in that succeeded); `internal/notify` (an alert's two forms through the existing
  queue); `internal/settings` (`heartbeat_address`, `heartbeat_every`, `monitoring_since`, `security_update_since`);
  `internal/web` (the pages, the bell in the frame, the home links and figures, the classes in `panel.css`, the
  reload of a marked page in `panel.js`; the charts need no script); `cmd/panel-web` (wiring, the looks, the runner,
  the heartbeat); `deploy/` (the script, the two units, the try-out image).
- Dependencies point one way. `web` uses the feature packages. `alerts` knows no other feature: for each thing
  a rule can watch, `cmd` hands it one function that answers the subjects and whether the condition holds for
  each, so it imports neither `figures` nor `checks` nor `services`. `figures`, `checks`, `mailqueue` and
  `processes` reach accounts, domains, a site's address and names, mail and messages through functions `cmd`
  hands them. `checks` uses `publicaddress`; `rootservice` uses `rootapi`, `monitorrules`, `logparse` and the
  earlier rule packages; `monitorrules`, `logparse`, `charts` and `publicaddress` use nothing of the panel.
  Each feature package reaches the root service through an interface of its own. The clock, `/proc`, `/sys`,
  the resolver, the dialer and the ICMP socket come in from `cmd`, so every rule above tests without a network.
- Database, schema number 11, one transaction from 10. Figures are whole numbers: a share in hundredths of a
  per cent, load in hundredths, time in milliseconds or microseconds as named. Tables, the figure tables
  `WITHOUT ROWID` on their keys:
  - `server_minutes` (moment; processor, disk wait, load, memory used, memory in all, swap used, swap in all,
    disk bytes read, disk bytes written, network bytes received, network bytes sent, requests, errors, answer
    microseconds, requests with a time, busy workers, idle workers, database connections, queries, slow queries,
    mail waiting, mail frozen, mail sent, mail bounced, processes: the 25 figures) and `server_hours` (moment;
    the average and the highest of each).
  - `account_minutes` (username, moment, processor milliseconds, memory, processes, bytes written, PHP workers);
    `account_days` (username, day, processor milliseconds, highest memory, bytes written, mail sent, mail
    bounced); `site_days` (domain, day, requests, errors, bytes, answer microseconds, requests with a time,
    minutes at the limit); `file_system_days` (mount point, day, used, size, inodes used, inodes);
    `disk_health` (disk, model, size, good, temperature, hours, bad sectors, read).
  - `log_positions` (log, inode, position: a site's log by its path, Exim's log, and for the two journal reads
    the moment of the last line taken); `mail_arrivals` (message, username, moment); `events` (number, kind,
    subject, username, value, began, ended).
  - `checks` (number with AUTOINCREMENT, username and domain or neither, name, kind, scheme, host, port, path,
    record type, expected answer, expected status, page text, seconds, every, failures for down, the
    certificate tick, paused, made; and what the runner keeps: last start, failures in a row, down since, last
    milliseconds, last failure, the certificate's end); `check_runs` (check, moment, milliseconds, failure);
    `check_outages` (check, began, ended, the reason's code and its two numbers); `check_mail_off` (username).
  - `alert_rules` (number, the seed's key or none, name, watch, comparison, value, minutes, severity, mail,
    webhook, remind seconds, tell when over, on); `alerts` (number, rule, subject, title, severity, began,
    ended, acknowledged by and at, muted until, last notified; a unique index on rule and subject where ended
    is empty, so two looks cannot open the same alert twice; the subject is never NULL, and a rule without a
    subject of its own, such as Load or Backup, stores the empty text, because SQLite's unique index takes two
    NULLs for different: tried with SQLite 3.46.1, two open rows with a NULL subject went in and the second
    with the empty text was refused); `alert_events` (alert, moment, kind, text).
  - `service_outages` (unit, began, ended); `service_starts` (unit, moment); `panel_sign_ins` (moment, username,
    second step).
  - Changed: `sign_in_failures` gains `name` (empty unless kept) and `tries` (1, or the number a Dovecot line
    names): one line of a log is one row. Every count of failures is the sum of `tries` where milestone 10
    counted rows: the number that blocks, 056's figures, the rule "Failed sign-ins" and milestone 10's reason
    "212 failed FTP sign-ins today". Milestone 10's cap of rows stands and is now a cap of 100000 lines, which
    one address with Dovecot's lines of 100 tries can no longer fill a hundred times as fast. `mailboxes` gains
    `last sign-in`.
  - Rows of an account go with the account (ON DELETE CASCADE on `accounts (username)`), a domain's with the
    domain, a check's with the check. An alert keeps its title when its rule's subject is gone.

### Tests

- Table tests for every rule in `monitorrules`, with the values that matter where each ends up: a pid of 0, 1,
  4194305, `12 34`, `-5`, `1e3`; a start beyond 63 bits; a message's number in the old form, with `/`, `..`, a
  space, a newline, 6-11-5; a sign-in name with a space, `<`, a newline, 65 bytes, and the names of the hostile
  lines below; a check's host that is `127.0.0.1`, `[::1]`, `localhost`, `2130706433`, `0x7f.1`, the panel's own
  name, a name with `_` or a trailing dot; a path with a space, `#`, a newline, CR LF and a second request line,
  2001 bytes; a status of 99 and 600; every "Every" and "for at least" outside its list; a rule's watch with a
  comparison it does not have.
- `logparse`, each function against lines taken from the real programs (golden files under `testdata`) and
  against the hostile ones tried for this plan: the SSH line with a user name `no such from 9.9.9.9 port 1`,
  the Dovecot line with a user name `no such, rip=9.9.9.9, x`, Exim's line with `set_id=x] A=y (set_id=z)
  [9.9.9.9`, an access-log line whose browser name is `x" 200 5 "a" "b" 999`; each must give the server's own
  address and figure, never the typed one. A `stat` whose process name is `a) R 1 (b`; a queue listing with a
  sender of 300 bytes and one with control bytes; `smartctl`'s JSON without `smart_status`, with a model of 500
  bytes, cut off in the middle.
- The reach rule, with a resolver and a dialer `cmd`'s tests hand in: a host that resolves to 127.0.0.1,
  10.0.0.5, 169.254.169.254, `::1`, `::ffff:127.0.0.1`, the server's own public address, a public address
  first and a private one at the second look-up (the dialled address is what counts), several addresses of
  which one is private; a web server that answers 302 to `http://127.0.0.1/` (not followed, the run sees 302);
  a user's check for another account's domain, for a name that is no site, with a port, with a host field in the
  form; a user's check that is dialled to the site's stored address although the name resolves elsewhere; Ping
  with a refused socket; a DNS check whose answer is a private address (compared, never dialled); "Test now"
  under each of these.
- The runner with a clock: due checks, 20 at a time, a check still running when it is due again, the skipped
  count, a paused check, a suspended domain; down after exactly the set number of failures and up at the first
  pass; the outage's two ends; uptime with and without outages; the 30 blocks at 299 and 300 seconds; a user's
  mail at down and up and the sixth and seventh of a day; no alert from a user's check.
- `charts`: golden SVG for a full series, an empty one, one with gaps, one point, all zero, a value at the
  floor; no number outside the view box; the label's sentence; the CSV's lines for each period with a gap.
- `figures` with a `/proc` and `/sys` of files: the first look (no growth yet), a counter that fell, a missing
  file (empty figures, the look goes on), a disk and its device-mapper name (counted once); the log reader over
  a rotation (the rest of `.1`, then the new file), a log that shrank, a log of more than 16 MiB, a line cut in
  the middle at the file's end (kept for the next look); the hour row from 60 and from 7 minute rows; what the
  count at 00:10 throws away at each age.
- `processes`: processor share between two reads, a process that started after the first, a pid given out
  again (another start), no read before; the busy process at 9 and at 10 looks; the 5 seconds of a kept read;
  the sums per account; the PHP workers by the command's beginning, with a process an account named `php-fpm:
  pool panel-other.example` itself (it counts for the account that runs it and for no pool but that account's
  own domains).
- `alerts` with a clock and handed-in conditions: opens after exactly "for at least", not with a missing
  minute row, not twice (the index), closes at the first look without the condition, when the rule is switched
  off and when the subject goes; each seeded rule's condition from rows; acknowledge and mute; reminders at
  each pace; who hears, as a table of rule channel, admin channel, severity tick and "over" tick; a kept-out
  admin hears nothing; the brake at 20 and 21; the 200th event; an alert's title with a check's name that holds
  `<script>` (escaped on every page and in the bell).
- `services`: a unit down at one look and back at the next (no alert), down at two (the alert), the third and
  the fourth start within an hour, the start after the hour, a unit stopped by hand, `ssh` left out, a unit that
  is not installed.
- `mailqueue`: what an account sent from arrival lines, a bounce of a kept number and of an unknown one, the
  list at 999, 1000 and 1001, the same list not sent twice, the empty list on a new day and at start; the
  phrases of Why from each code.
- `firewall`: a failure of each of the five services, the block at the number of Administrator settings on one
  service and not across two, a name that is a mailbox (kept), an unknown one and a password-like one (not
  kept), N tries of one Dovecot line; the median of 6 and of 7 days.
- The root service, each operation against a `/proc` tree, a spool and logs of files and programs that record
  their arguments: every field outside its rule answers `invalid` and starts nothing; `stop_process` for a pid
  of another account, of root, with another start, for an account that is no panel account; `stop_database_query`
  for an ID that is not listed and for one of user `root`; `send_queued_mail` and `remove_queued_mail` with an
  id that is not in the queue (nothing runs for the others either); `write_mail_holds` with a name that is no
  panel account; the argument lists and the statements as golden files; the `held` file's bytes; an answer of
  5001 processes, 2001 messages, 17 disks; a second read of one kind (`busy`).
- Added after the critic, by its numbers:
  - 1: five page reads between two looks (the look's processor time is the whole minute's, and the busy
    process still counts its 10 looks); a look that comes while a page's read runs (it waits and takes that
    answer; no `busy`, no empty figure).
  - 2: a `/proc` of 6000 processes of which 5500 are one account's with the highest pids and the fewest ticks
    (the count per uid is whole, the 5000 listed are those with the most ticks, 042 names the account); a count
    that the 10 seconds end.
  - 3: an open alert through a missing minute row, an empty figure, a skipped look, a read that answers `busy`
    and a restart of the panel (it stays open and nothing is sent), then a row that fails the comparison (it
    closes).
  - 4: two looks opening the alert of a rule without a subject (one row).
  - 5: 20 reminders in an hour, then the opening of a critical alert (sent) and of a warning (not sent); the
    21st critical opening.
  - 6: failures of each of the five services from 127.0.0.1, `::1` and an address the server carries (stored
    and counted, no block); the same number from another address (blocked for everything).
  - 7: users' checks at 10 of the 20 and one account's at 2, each holding 30 seconds, while an Admin-level
    check starts on time; a second "Test now" while one runs and the eleventh within 600 seconds.
  - 8: the root service's own child with an account's uid (not in the read, not counted, `missing` at
    `stop_process`).
  - 9: the "Address" rule as a table: `https://x@shop.example.org/`, `https://shop.example.org@127.0.0.1/`,
    `https://shop.example.org\@evil.example/`, `https://[::1]/`, `https://127.0.0.1/`, `https://2130706433/`,
    a port of `0`, `65536`, `80:81` and `08080x`, `HTTPS://`, `//shop.example.org/`, `https:/shop.example.org`,
    `https://shop.example.org?x`, a path with `#` and with `\`, a tab, 2049 bytes (each refused); for every
    accepted address `net/url` finds the same host and port; a Port, a Ping and a DNS form with a Web page's
    fields in the request (refused).
  - 10 and 11: the look's reader on the two request lines tried above and on one with a doubled backslash
    before a quote (the server's status and bytes); a line stamped 23:59:59 read by the look at 00:00 (it
    counts for the day before); the look's bytes of a day against `read_bandwidth`'s for the same log (equal).
  - 12: a heartbeat that fails in each way (the card and the log hold a fixed phrase, and no byte of the
    address's path).
  - 14: a unit that is `inactive` at the looks of the first 120 seconds after the start (no start, no outage,
    no alert) and still at the next (started, an outage).
  - 15: the panel down over the end of two hours (both hour rows written at the start, from the minutes
    there are).
  - 16: a Dovecot line of 100 tries (one row, 100 toward the block and the figures); 100000 rows of one try
    and one more (the oldest goes).
- Handlers, through `httptest`: every route of this plan at each level and without a session; a reseller asking 078
  sees its own users and no figure of another's; a user's 092 holds no process of another uid, and its stop with
  another account's pid is refused before the root service is asked; a user's check routes for a domain of another
  account; an admin's edit of a user's check (refused), pause and delete (done); "Sign in as" named in Activity;
  every POST from a foreign origin (milestone 1's refusal); `period`, `sort` and the filters with values outside
  their lists; the bell present for an admin and absent for the others; 037's ticks; the notices; each page against
  its drawing's texts, with the differences this plan names.
- In the try-out container, by hand and recorded in "As built": a load made with `stress`-like shell loops
  showing in 040 and 041; a PHP site with a slow page reaching its pool's limit; a stopped `proftpd` started
  again three times and then left; a check of each kind going down and up; a check for a name that points at
  127.0.0.1 and at the container's own address; an account sending past 1000; wrong passwords on SSH, IMAP and
  SMTP ending in a block; a webhook and a mail for an alert that opens and one that closes; the heartbeat
  against a listener outside the container.

### Build order

Each stage ends with `tools/go vet ./...` and `tools/go test -race ./...` passing: (1) the install script, the
two units and the try-out image, and in it by hand, from the real `panel-root` and `panel-web` under their real
units, every program and every read of this plan, with what the plan leaves to this stage (listed at the end of
"Checked for this plan"); (2) `monitorrules`, `logparse`, `charts`, `publicaddress`; (3) the root service's
operations with their golden files; (4) `figures` with the look, 040's charts, 041 and the CSV; (5) `processes`
with 042, 092, the accounts' rows, 044 and 078; (6) the sites' rows with the log format, the status listener, 053
and 054; (7) 043 with the disks; (8) `services` with 052 and the starts; (9) `mailqueue` with 055 and the daily
limit; (10) the three new sign-in readers, the blocks, 056 and 113's column; (11) `checks` with 045 to 047 and
093; (12) `alerts` with 048 to 051, the bell, 037, the heartbeat, 040's lines and 005; (13) 057; (14) the run in
the container.

### Rules of earlier milestones that change

- Milestone 2: the bell, left to this milestone, is built, for admins. 037's three alert ticks act. The fixed
  lists of addresses live in `publicaddress`; the webhook's behaviour does not change. The Activity phrases and
  the notices of this plan join its tables. Its API gets nothing of this milestone.
- Milestone 3: "the status module stays disabled" becomes: Ubuntu's `status.conf` stays disabled and no site
  can show a status page; the module is loaded for one listener on 127.0.0.1 port 81 under a secret path, with
  `ExtendedStatus Off`. A site's log gets one more field at its end; milestone 10's reader of those lines takes
  its values from the front and is not touched, which stage 1 confirms against its parser. Port 81 is bound to
  loopback only, so milestone 10's firewall needs no rule for it.
- Milestone 7: its Exim file gains three statements and the lookup file `held`; an account is limited to 1000
  recipients a day beside the 200 an hour of each sender. The brake on wrong mail passwords it left open is
  milestone 10's block, fed by the two new readers. 113 gets its column "Last sign-in": the moment of the
  mailbox's last sign-in that Dovecot logged ("Today 12:31", "3 December", "Never").
- Milestone 8: 057 is built as it described; "Renew selected" is its job, started from one more place.
- Milestone 9: the Backup rule reads `backup_runs`; nothing of it changes.
- Milestone 10: `sign_in_failures` holds five services and a name, and `read_ftp_sign_in_failures` answers the
  typed name under the rule of Names; a row has `tries` and every count of failures adds them up; the block
  after failed sign-ins holds for all five and, FTP's included, is not made for a loopback address or one the
  server carries; "a restart by the panel when one goes down" is built; `read_file_systems` answers inodes; the look
  every 60 seconds, the hourly look and the count at 00:10 do this plan's work after their own, and a failure in
  one part is logged and does not stop the next. Its messages and its settings stay as they are.

### Choices where the drawings are silent

All of these are Claude's, each the simplest thing found that makes the drawn page true; Chris can overrule any.

- Where figures come from: `panel-web` reads `/proc`, the sites' logs and Apache's worker count itself; the root
  service reads only what needs root (all processes, the queue, the mail log, the journal, MariaDB, the disks).
- A process is an account's by its real uid. Processor time per account is sampled once a minute from the process
  list, not accounted by the kernel, and so is low for short work.
- Kept per minute for 7 days and per hour for 400 days holds for the server's figures; accounts and checks keep
  their minutes for 24 hours and days for 400.
- Charts start at zero with a floor for the top value; five periods with fixed point lengths; gaps where nothing
  was measured.
- Stop: only processes of panel accounts, SIGTERM then SIGKILL after 5 seconds, by a copy running as the account.
  Admins stop any account's, users their own, resellers none.
- Checks run from this server only. A user's check is a web page of its own site, dialled to the site's stored
  address; an admin's other checks reach public addresses only. 100 admin checks, 5 per domain, 20 at a time.
  "Test now" stores nothing. A user's check mails the account's own address and opens no alert.
- A check's failure is shown as one of seven fixed phrases; no text of the asked server is kept.
- Alerts belong to the server and are for admins; a seeded rule cannot be deleted; an alert closes at the first
  look that sees its cause gone, and a look that could not see leaves it as it is; "Mute for a day" also
  silences the message that it is over; 20 notifications an hour per admin and channel, and 20 more for the
  openings of critical alerts.
- The Load rule is seeded with the number of processors where the drawing says 4.
- "Seen around the same time" means 10 minutes before and after, from other alerts and three kinds of event.
- The panel starts a stopped unit at the look that sees it, up to 3 times in an hour, never `ssh` and never one
  stopped by hand; "Restarted by panel" is a label, not a switch.
- Apache's busy workers come from its status module on a loopback listener behind a secret path; request
  figures come from the sites' logs with one more field.
- A PHP pool's row counts its processes and the minutes it had all five; "times" and "slow requests" are not
  counted.
- A slow query is counted by MariaDB's own counter with `long_query_time = 2`; "Running now" is read for the
  page and kept nowhere; only a panel database user's query can be stopped.
- The 1000 mails a day are recipients, counted from Exim's log each minute and enforced by a lookup file Exim
  reads; a bounce belongs to the account whose message it was.
- Sign-in failures of SSH, mailboxes and sending are counted and blocked like FTP's; a typed name is kept only
  when it is a name of this server; "Signed in today" is the panel's sign-ins; "A usual day" is a median.
- "Grows a day" is the change over the last 7 days; "Full in" follows from it; Disk health is shown only for
  disks that answer.
- 044's time choice applies to processor time and disk writes; 078's month choice to bandwidth; "Near its
  limits" is milestone 10's 75 % mark.
- The bell shows the five newest alerts that are not resolved; the heartbeat is a GET under the webhook's
  address rule.
- 113's "Last sign-in", which milestone 7 gave to this milestone, is read from Dovecot's own line.

### Left out

Every drawn element of round 6 that is not built, with its reason, then the limits of what is built.

- 042, the row menu on a process that is no panel account's. Stopping a process of the system from a web page
  is the one thing here that could take the server down, and it would need the root service to signal as root.
  A service is stopped by its unit on System / services info.
- 049, "38 lines in the web server error log". `panel-web` cannot read Apache's error logs and a count of lines
  says little; the errors the sites answered with, from their access logs, stand in its place.
- 052, the rows `php8.4-fpm` and `php8.2-fpm`: milestone 3 installs one PHP, 8.5. And "Restarted by panel" as a
  switch per service: the drawing shows a state, and the state already has a source (stopped by hand or not).
- 053, the column "Slow requests today": PHP-FPM counts them only with its slow log on, which writes a trace of
  the script for every slow request; milestone 3's pools do not set it. And "Reached its limit" as a number of
  times: PHP-FPM logs it once per start (tried), so the minutes at the limit are shown.
- 054, the column "Slow queries today" per database: MariaDB counts slow queries for the whole server; per
  database needs its slow log, which holds the query texts of every account in a file. See Needs Chris.
- 056, names in "Tried as" that are no account of this server: they are what attackers and mistyping people
  send, passwords among them; they are counted, not kept.
- 093, the text field for the mail address: milestone 7's rule is that the panel mails only addresses stored
  for an account, so that it cannot be made to send mail to strangers.
- 046 and 093 as drawn show no place the check runs from, and there is one: this server. A check says whether
  the site answers from here. Whether the outside world reaches it (its DNS, its route) is what the heartbeat's
  outside service and an admin's check of another kind can tell, not this.
- Limits of what is built: work of processes that live shorter than a minute is counted low or not at all
  (kernel accounting per account would need a cgroup per account, which milestone 3's one PHP-FPM service does
  not give); memory per account counts shared pages more than once; requests no site took and the panel's own
  are in no figure; time in which the panel did not run looks like time in which all was well, on every uptime
  figure; the daily mail limit is as exact as a minute; a flood of processes is counted and named with its
  account, not listed whole, and ended by suspending the account, not on Processes; people behind one shared
  address share its block, so one device that keeps trying a wrong mail password shuts that address out of
  everything, SSH and the panel included, for the hour; under failed sign-ins from very many addresses
  milestone 10's 100000 rows hold less than 30 days, and "A usual day" is then left out; a DNS record check of
  type A, AAAA or CNAME reads `/etc/hosts` before DNS; Ping is IPv4; a check does not follow redirects, sends
  no header or body of its own and cannot sign in anywhere; one rule covers all checks (no rule per check) and
  no rule watches a single account; alerts go to admins by mail and webhook only (no SMS, no chat product by
  name); resellers and users get no alerts and no bell; nothing of this milestone is in the API; charts have
  no hover, no zoom and no second line for comparison; only 041 has a CSV.

### Needs Chris

Nothing in this plan needs a Go dependency or a program from outside Ubuntu 26.04's archive. Three things are
Chris's to rule on, and the plan stands without them:

- smartmontools (7.5-2, in main). The task allowed it and the plan uses `smartctl` as a reader once an hour,
  with the package's daemon `smartd` switched off. If Chris would rather not have the package, Disk health on
  043 and the rule "Disk health" go, and nothing else changes. If Chris would rather have `smartd` run (it runs
  self-tests and mails root), that is one line less in the install step.
- The two slow logs. "Slow requests today" (053) needs PHP-FPM's `slowlog` and `request_slowlog_timeout` in
  every pool; "Slow queries today" per database (054) needs MariaDB's `slow_query_log`. Both are settings of
  installed programs, not new software, but both write what visitors' requests and accounts' queries contained
  into files on the server. Claude left them off.
- The heartbeat's receiver. The panel only calls an address; the service that notices a missing call (a
  dead-man's switch such as a self-hosted Uptime Kuma or Healthchecks on another machine) is outside this
  server by its nature and is Chris's or the admin's to choose.

### Checked for this plan (2026-12-11)

In six throw-away containers from `docker.io/library/ubuntu:26.04`, all removed afterwards, and by reading on
this machine (Ubuntu 26.04, kernel 7.0, systemd 259); nothing was installed here. Versions: Exim 4.99.1-1ubuntu1.7,
Dovecot 1:2.4.2+dfsg1-3ubuntu2.1, OpenSSH 1:10.2p1-2ubuntu3.8, smartmontools 7.5-2, Apache 2.4.66-2ubuntu2.10,
PHP-FPM 8.5.4-0ubuntu1.8, MariaDB 1:11.8.6-5ubuntu0.1, GNU coreutils 9.7, Go 1.27.5.

- Exim: `-bpc` prints the count; `-bp`'s lines and the frozen mark as quoted under `read_mail_queue`; a
  message's number has the form 6-11-4; the log lines for an arrival of a local user (`<= alice@panel.test
  U=alice P=local S=288 for anna@example.org carla@example.org`), a deferral (`== ... defer (111): Connection
  refused`), a given-up address (`**`) and the per-message log under `/var/spool/exim4/msglog` with its `***
  Frozen (delivery error message)`; `-M` exits 0, `-Mrm` prints "Message <id> has been removed" and an unknown
  number exits 1. The three `held` statements as written above, with a lookup file read at each message, for a
  script's uid, for `sendmail -bs`, for a signed-in mailbox of a held and of another account. The failed
  sign-in line, in `mainlog` and `rejectlog` alike, with a hostile typed name; a greeting with a space or a
  colon is refused by Exim before it can sign in.
- Dovecot 2.4.2 with `log_path` to a file: the line of failed sign-ins is written when the connection ends,
  once, with the number of tries and the last name tried, the client's text before the server's own `rip=`; the
  line of a sign-in that succeeded.
- OpenSSH 10.2 with `-E`: the lines for a wrong password, an unknown user, a refused key (only "Connection
  closed by authenticating user ... [preauth]") and a right password; a user name with spaces stands in the
  line as typed, before the server's own ` from <address> port <n>`.
- smartmontools: `smartctl --scan --json` and `--json=c --info --health --attributes` exist and answer JSON
  with `exit_status` also where no disk is; the man page's bits of the exit status; the package ships
  `smartmontools.service` running `smartd`, with `ConditionVirtualization=no`. systemd's `StandardOutput=truncate:`
  is in `systemd.exec(5)` here.
- Ping: `linux-sysctl-defaults` sets `net.ipv4.ping_group_range = 0 2147483647`; a program of the standard
  library alone (a datagram ICMP socket through `syscall`, `net.FilePacketConn`) got its echo from 127.0.0.1
  and ran into its deadline for 192.0.2.1. `os.FindProcess` and signal 0 for a pid that exists and one that
  does not.
- Apache: the log format with `%D` last, and a browser name with quotes written as `\"`; `MaxRequestWorkers
  150` in `mods-available/mpm_event.conf`; the status listener as written under The install step, with what it
  answered and refused.
- PHP-FPM: a worker's command line is `php-fpm: pool <pool's name>`; with `pm = ondemand` and a limit of 1,
  three requests of 3 seconds took 3, 6 and 9 seconds, and the line about `max_children` was written once.
- MariaDB: the statements of `read_database_status` and their answers; `max_connections` 151 and
  `long_query_time` 10 as shipped; the file with `long_query_time = 2` holds after a restart; `Slow_queries`
  counts with the slow log off; `KILL QUERY` ends the statement and an unknown ID exits 1.
- This machine: the first line of `/proc/stat` has ten figures; `/proc/diskstats`, `/sys/block` (only real disks
  have `device`), `/proc/<pid>/stat`, `status` and `io`, `getconf CLK_TCK` 100; `df --output=...,itotal,iused`;
  `journalctl --output=json --output-fields=MESSAGE --grep=` with its two fields, an anchored pattern and the man
  page's rule that an all-lowercase pattern ignores case; `systemctl start --no-block`.
- The cost of the tables, as written under "What the stored figures cost".
- Not checked, and stage 1's to do before anything is built on it: `smartctl`'s JSON for a real disk (no
  machine with one was at hand: the names `smart_status.passed`, `model_name`, `user_capacity`, `temperature`,
  `power_on_time`, `ata_smart_attributes` and `nvme_smart_health_information_log.media_errors` are in the
  program, their places in the answer were not seen); the SSH server's and Dovecot's lines as the journal
  carries them under their units, and that `--unit=dovecot.service` holds the login processes' lines; Exim's
  message-log words for an answer "try later" and for "retry time not reached"; the real uid of a PHP-FPM
  worker and of a Dovecot process; Ping, `/proc/stat`, `/proc/diskstats` and `/sys/block` as `panel` under
  `panel-web.service`; every process's `status`, `stat`, `cmdline` and `io` as root under `panel-root.service`;
  the two template units started from that unit; a signal sent by the account-work copy; the `held` statements
  inside milestone 7's whole file; the status listener beside milestone 3's and 8's site files; milestone 10's
  log reader on a line with the new last field.

### Changed after the critic (2026-12-10)

One critic went over this plan. Each of its sixteen findings was checked on 2026-12-11 against the plan, the
drawings' sources (`site_checks.py` for 047), the earlier plans and the code, and those about a program by
trying: Apache 2.4.66 in a throw-away container from `docker.io/library/ubuntu:26.04` (removed), SQLite 3.46.1
through Python, the project's Go 1.27.5 for the resolver, and `/proc` of this machine for what a read costs.
What was tried stands where the plan changed. Nothing here changes a decision of Chris's.

Changed:

- 1, page reads between looks: confirmed. The look and the pages each compare with their own earlier answer,
  so the accounts' processor time and the busy process count whole minutes; `processes` asks one read at a
  time, so the look does not meet `busy` through a page.
- 2, a flood of processes: confirmed by the plans' text (no order for the cut; no plan limits how many
  processes an account's cron jobs and scripts start). `read_processes` counts every process per uid, lists the
  5000 with the most ticks, and
  042 names who runs the most. The account's number of processes is the count. Not built: a button that ends
  all of an account's processes; suspending the account does that already.
- 3, a missing row closes alerts: confirmed. A condition holds, is gone or is not known; only "gone" closes.
- 4, two NULL subjects: confirmed by trying. The subject is never NULL.
- 5, the brake and severity: confirmed. The openings of critical alerts have a count of their own; that a
  restart empties the counts is written down.
- 6, blocks of own addresses: in part. The firewall lets `lo` through before the blocks (milestone 10's
  file), so such a block cuts nothing, but its row would stand: the block after failed sign-ins skips
  loopback and carried addresses. The count is per service, the block for everything. The shared address is
  listed as a limit.
- 7, users' checks before admins': confirmed. Admin-level checks first, users' at most 10 of the 20, one
  account's at most 2; "Test now" one at a moment and 10 in 600 seconds per account.
- 8, stopping the root service's copy: in part. Milestone 5 already counts on the account ending that copy
  itself, so no new harm; but it is not the account's work and not meant to be stopped from a list, so
  children of the root service are left out of the read and refused by `stop_process`.
- 9, 047's "Address": confirmed. The rule that takes it apart is under Names, the fields of the other kinds
  under Site checks, and the route has `?kind=`.
- 10, the same lines read twice: in part. One function reads a web visit for both, and the look counts a line
  for the day of its own moment, so the two figures agree.
- 11, a forged request line: tried, Apache writes a `"` of the request as `\"`; the lines seen are quoted and
  are tests. With 10's one function the status and the bytes are read by milestone 10's quote rule.
- 12, the heartbeat's address in errors: confirmed for Go's error text. Fixed phrases on the card and in the
  log.
- 13, `/etc/hosts` in DNS checks: confirmed by trying. The plan now says for which types it holds, and lists
  it as a limit.
- 14, no grace after a start: taken as reasoned. 120 seconds without starts, outages and the service alert.
- 15, hour rows: missed hours are made up from the minutes that are kept; the lag of up to 59 minutes is
  stated.
- 16, the cap of sign-in rows: confirmed. One row per line with `tries`; counts add them up.
- Tests: a point for each but 13.

Turned down:

- 6, skipping private ranges: a neighbour in a private network guesses passwords like anybody, and milestone
  10's blocks make no such exception.
- 10, one stored byte count: milestone 10 writes a day's `bandwidth_days` once, after the day ended, and its
  plan left "Bandwidth today" to this milestone. `site_days` keeps its bytes, shown as "Bandwidth today" on
  053 alone.
- 13, a resolver of the panel's own: the fix the critic names (`PreferGo` with an own `Dial`) still answers
  from `/etc/hosts` (tried). Asking the resolvers alone needs code that reads DNS messages: a new dependency
  (`golang.org/x/net/dns/dnsmessage`), or a hand-written reader of answers from strangers, for a check only
  admins make.
- 5, keeping the counts over a restart: a table for a brake that a restart can only loosen.

## Open

- Whether Import / manage skins is wanted (DirectAdmin has it; it clashes with the stock-theme decision). Not
  drawn, so not built.
- Milestone 1's root unit: keep it without netlink (no audit records from useradd) or allow AF_NETLINK and
  CAP_AUDIT_WRITE.

## Stack research, 2026-12-10 (four scrapers, quotes with URLs in the session)

- PatternFly: @patternfly/patternfly 6.7.0 holds patternfly.css, fonts and icon fonts and no JavaScript; the
  React packages (react-core 6.7.0) accept React 17 to 19; charts (react-charts 8.7.0) are React only; dark
  theme is the class pf-v6-theme-dark on the html tag. PatternFly Elements is at 5.0.0 with v5 prefixes.
- Go: stable 1.27.5 and 1.26.12; ServeMux method and wildcard patterns since 1.22; html/template escapes by
  context but not inside JavaScript; embed serves files from the binary; os/exec never invokes a shell;
  CrossOriginProtection since 1.25; modernc.org/sqlite needs no cgo. Not confirmed by the scraper: reading the
  peer's uid on a Unix socket, password hashing, cross-compiling.
- Laravel 13 needs PHP 8.3+, security fixes until Q1 2028. Node 24 is LTS until 2028-04-30; node:sqlite is a
  release candidate there. How PHP panels keep their own PHP apart from the sites': not found.
- Root boundary: HestiaCP's web user may sudo every script in one folder without password
  (CVE-2026-12196, and CVE-2021-30462 in its predecessor); CyberPanel CVE-2024-51567/51568 and Webmin
  CVE-2019-15107 were shell metacharacters in a request field; ISPConfig CVE-2017-17384 a crafted cron job.
  No primary source for the process model of DirectAdmin, cPanel, CloudPanel, CyberPanel or ISPConfig.
- Ubuntu 26.04's archive (apt-cache on the development machine): Apache 2.4.66, nginx 1.28.3, PHP 8.5.4,
  MariaDB 11.8.6, Exim 4.99.1, Postfix 3.10.6, Dovecot 2.4.2, ProFTPD 1.3.9, BIND 9.20.24, nftables 1.1.6.

## UI library candidates, checked 2026-12-10 against vendor docs and repositories

| Library | Version | Licence | Frameworks | Light and dark | Notes |
|---|---|---|---|---|---|
| PatternFly | v6.7.0 | MIT | React, plus a plain CSS package | yes | Sortable table, vertical nav, tabs, code editor. Typeface Red Hat Text, not installed in figcraft. |
| shadcn/ui | 4.24.1 | MIT | React (Next.js, Vite, Remix, Astro) | yes | Sortable data table, toast, tabs, code block. Stock typeface not confirmed. |
| Cloudscape | 3.0.1436 | Apache 2.0 | React only | yes | Multi-column sorting, side nav, modal, alert, tabs, code view. Typeface not confirmed. |
| daisyUI | v5.8.3 | MIT | Tailwind plugin, plain HTML classes | yes | Table, drawer, modal, toast, tabs. No sorting or code component found. |
| Ant Design | 6.7.3 | MIT | React only | yes | Sortable table, sider menu, tabs, modal. System font. |
| Mantine | 9.9.0 | MIT | React only | yes | System font. Table, modal, tabs not confirmed in the fetched pages. |
| Carbon | v11.122.1 | Apache 2.0 | React, web components | yes | Sortable DataTable, SideNav, modal. Typeface IBM Plex Sans, not installed in figcraft. |
| Flux UI | v2.22.0 (secondary) | proprietary, paid Pro | Livewire | yes | Table, tabs and editor are Pro only ($299 one-time). |

Fonts installed in figcraft: Inter, Open Sans, Roboto, Lato, Montserrat, Nunito Sans, Poppins, Liberation Sans/Mono.

## Research, 2026-12-10

First round (four scraper tabs) confirmed pricing, licences, release state and security history; architecture
of the commercial panels came back mostly "not found".

- Three architecture families (from Claude's memory, unchecked): on-box panel with a root helper (DirectAdmin,
  cPanel, Plesk, HestiaCP); controller elsewhere over SSH without an agent (Ploi, Forge, Coolify, Vito);
  controller plus agent (RunCloud, Enhance).
- Confirmed flaw patterns: user-supplied field reaching a root shell; low-privileged panel user becoming root;
  auth bypass in the panel's own login (cPanel CVE-2026-41940); supply chain.
- Confirmed gaps: no panel found managing rootless Podman, none documenting NetBird; HestiaCP and Ploi list no
  RHEL-family support.
- A second, narrower research round on architecture was held back for lack of memory on the machine.
