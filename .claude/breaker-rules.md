# Breaker rules

Rules the finished code must obey. Each was approved by Chris on the date shown, as written here.

## 2026-12-10, from the request "start buildign" (milestone 1: accounts, end to end)

Entry points: the Unix socket `/run/server-panel/root.sock` (one line of JSON); the web pages on port 2222; the
command `panel-web set-password <username>`; the file `/var/lib/server-panel/setup-code`.

1. The root socket answers only callers with the uid of panel, and only to one JSON line of at most 4 KiB naming
   create_user or delete_user with exactly the field username; anything else gets {"ok":false,...} or a closed
   connection and changes nothing.
2. create_user makes a system user only for a name that follows the username rule (4 to 8 characters, a
   lower-case letter first, then lower-case letters or digits), is not reserved, has no user or group yet and has
   no /home/<name>. It answers ok only when that user exists with home /home/<name>, shell /usr/sbin/nologin, its
   own group, membership of panel-accounts and no usable password.
3. delete_user removes only system users in panel-accounts, answers ok for a name the system doesn't have, and
   stays ok when repeated.
4. Sign-in fails for an unknown name, a wrong password, a suspended account, a user whose creator is suspended,
   and a 'not finished' account. The unknown-name and wrong-password failures look the same and take as long.
5. After 10 failed sign-ins from one address within 10 minutes, that address is refused for an hour, even with
   the right password, whatever forwarding headers say.
6. A session cookie is HttpOnly, SameSite=Lax, Path=/, new at every sign-in, and stops working at the next
   request after any of these: sign-out, 60 idle minutes, its password being set (by the account itself, a
   superior or panel-web set-password), the suspension of that account or of the creator of that user, or its
   deletion.
7. /first-run creates exactly one admin, only with the correct setup code and only while no account exists. After
   that, GET and POST /first-run answer 404 and the setup-code file is gone. While the file exists, only root and
   panel can read it.
8. Every route except /first-run, /sign-in, /signed-out, /static/... and / needs a session of a level the account
   has. A user reaches only /user and /user/password, and that page changes the password only when given the
   right current password.
9. At Reseller level, an admin or reseller may see, modify, suspend, delete or set the password of only the users
   it created. A request that names any other account is refused as a whole and changes nothing.
10. An admin cannot suspend, delete or set the password of itself through /admin routes. At least one admin that
    is not suspended always remains. An admin that still has accounts under it cannot be deleted. Deleting a
    reseller first deletes its users and their system users. Unsuspending a reseller leaves users that were
    suspended on their own locked out.
11. Role, creator and owner come from the session, never from the form. Only a package of the right kind owned by
    the giver can be given. A package that an account still names cannot be deleted, nor can another owner's.
12. Web forms refuse, without storing anything or making a system user: a username outside the rule, reserved or
    already a system user or group; a password under 12 Unicode characters or over 1024 bytes; a package name
    outside 1 to 32 ASCII letters, digits, _ or -, or one already used by that owner and kind; a limit that is
    not empty or a whole number from 0 to 2147483647. Nothing is trimmed or lower-cased.
13. State changes happen only by POST. Cross-site POSTs and bodies over 64 KiB are refused without change. By
    default the panel is reachable only on 127.0.0.1:2222.
14. After any web requests, including parallel creates of the same name and deletes, finished accounts match
    panel-accounts members one for one, and a failed create leaves no account row.
