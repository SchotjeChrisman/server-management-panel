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

## Open

- Which of round 6's monitoring pages Chris wants, and at which levels.
- How monitoring figures are collected and kept: a collector of the panel's own or an existing tool, and for how
  long.

- Whether Import / manage skins is wanted (DirectAdmin has it; it clashes with the stock-theme decision).
- What kinds of site (WordPress, generic PHP, static, other runtimes).
- Which web server, mail, FTP and DNS software the panel installs (drawn with Apache, Exim, Dovecot, ProFTPD,
  BIND as mock data only).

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
