# Web UI

The self-hosted web UI serves the vault. `/` and `/en` redirect to
`/personal/dashboard`. If the vault is locked, it opens `/personal/unlock`
first and returns to the dashboard after unlock. The other vault pages are
`/personal/vault`, `/personal/health` and `/personal/settings`. Legacy paths
such as `/vault` still open under `/personal`.

The UI is available in English and French. It follows the browser language by
default (French when the browser's first language is French, English
otherwise), and the language can be changed in Settings.

The installable web app (PWA) needs HTTPS or a loopback host. The service
worker serves the cached interface immediately and excludes every API route.
The Update button in the sidebar and on the unlock page offers new versions
without interrupting an open form.

### Access without the server

Install Keyfold only on a trusted device. Open the installed app and sign in
while the server is available. The first successful sync automatically saves
an encrypted copy in IndexedDB. Check Settings > Offline access before leaving
the network. A regular browser tab requires explicit activation there. This
requires an active service worker, IndexedDB and Web Locks.

Reloading the same unlocked window resumes the vault within the inactivity
limit, including without a network connection. A reload does not reset
that limit. Opening a new window, locking the vault or reaching the offline
copy's expiry requires unlocking again. If the browser blocks storage, the
current window can still work but reloading may require another unlock.

The offline card shows the local time of the last complete sync and the
readable item count. Zero is a valid count. A copy older than 24 hours or
dated in the future gets a warning, independently of its expiry. A partial
refresh or a failed local write does not advance this timestamp. A copy
made before this indicator was added needs a fresh sync to establish its age.

New copies have no time limit by default. Existing time limits still apply.
Choose No limit, 1 hour, 24 hours or 7 days in Settings and confirm the change
with the master password. Each authenticated refresh renews a finite limit.

Lock keeps the encrypted copy. Unlock with the master password to read the
last synchronized secrets and generate TOTP codes, even when the phone has
mobile data but the home server is unreachable. The app displays local data
before checking the server. Offline access is read-only. Attachments require
a connection.

The unlocked app refreshes on reconnection, on return to the foreground and
periodically while visible. Use Sync now to refresh manually. A rejected
session requires a fresh online login. If the password changed elsewhere,
choose Log in to the server on the unlock screen.

Pending changes from the previous offline editor stay encrypted until sync.
When a conflict occurs, the server keeps its version. While online, save the
local change under another name without attachments or confirm its removal.
Log out under Settings > Offline access removes the device copy and requires
all pending changes to be settled first. Clearing browser data also removes
unsent changes.

`/personal/health` is the health check: what the server stores (item and
attachment counts, sizes, free disk space, TOTP, open sessions, from the
authenticated `GET /api/v1/health`, which sees ciphertext only), attachment
files no item lists, and the dashboard indicators of the vault.
The endpoint also reports the server's build version in `version`.

A new vault needs a master password of at least 16 characters in the web UI
and in `kf init`. Anyone with a copy of the encrypted identity can try master
passwords offline.
The creation form asks for the install token on a non-loopback host or when
the server rejects creation because the token is missing or incorrect. With
email setup on, it asks for the owner's email and the emailed code instead,
then creates the vault and turns TOTP on from the same device.

The API is versioned: every route lives under `/api/v1`. `GET /api/v1/items`
returns an `etag` per item; `PUT /api/v1/items/{id}` with `If-Match: <etag>`
answers 412 when the item changed since, so two clients never overwrite each
other in silence. With `If-None-Match: *` it answers 412 when the id is taken:
the web UI writes an accepted deposit that way, so a second client or a retry
never overwrites it.

An item sheet holds an identifier, the secret, web addresses, a TOTP secret
(the current code shows with its countdown), custom fields (hidden or not),
a note, a folder, a project, a specialty, languages, tags, a favorite flag,
attachments and the 20 previous values,
each one restorable. The generator makes 24 character passwords or 6 word EFF
passphrases. The default clipboard timeout is 30 seconds. Clearing is
best-effort and requires focus, permission and unchanged clipboard contents.

Cards and identities use named encrypted fields. Update every client before
editing these records. Clients must understand v6 to edit these records. Archived items remain recoverable in the Archived view.
Use `domain=example.org username:demo` to combine an exact hostname with
a username substring. Searches also accept `kind`, `name`, `folder`,
`environment`, `project` and `tag`. Quote terms containing spaces.

Attachments are encrypted in the browser with age, like items, and stored apart
in `data/blobs/` through `PUT /api/v1/blobs/{id}` (raw age file, streamed, up to
`keyfold-server -max-blob`, 100 MiB by default; other bodies stay under 1 MiB).
Deleting an item moves its encrypted record into Trash for 30 days.
Settings and `kf trash` can restore it or permanently remove the record.
Upgrade the server first. An older host will refuse the new trash route.
Expiry is enforced on access. Removing a record does not securely erase
encrypted blobs, backups or copies on disconnected devices.
When a save response is lost, the form keeps uploaded files and lets you
check the original write before trying again. The health page compares
attachment IDs and reports missing and unreferenced files separately.
An interrupted project rename can resume in the same tab after a reload.
If another project has taken the name, check the two projects before
reassigning any items.

The dashboard has three tabs. Health: items to renew, reused values, short
passwords. Security: weak passwords (estimated entropy under 60 bits), websites
without a TOTP secret, and known breaches through the Have I Been Pwned range
API. The check is off by default. After enabling manual checks in Settings,
the owner can separately opt in to a scan on unlock and daily while active.
Only the first 5 characters of each password's SHA-1 go to the range API.
Dismissed alerts and scan results are held in memory until lock.

The Security tab also checks HTTP addresses locally. For passkey suggestions,
load a dated JSON file with a `date` in YYYY-MM-DD format and a `domains`
array of verified hostnames. Replace it with a newer file to refresh the
list. Matching is exact and local. No account data is sent to a directory.

Cards, archived entries and entries that require a password prompt use v6.
Older clients report these records as unreadable and may disable edits until
updated. Other records keep their original format rules. The encrypted item
JSON uses v5 for items with an environment (`prod`,
`preprod`, or `local`). These items need a v5-capable client. Items without an
environment use v3 when they have a project, specialty, languages, or tags, and
v2 otherwise. The vault's filters and search use the v3 fields after decryption
in the browser. Native Keyfold exports preserve the classification fields.
Clients still read v1 items and show them upgraded in memory. The web UI shows
how many `kf migrate -apply` can rewrite.

The web sidebar can create a project before it contains any items. Projects
store names and classification in separate encrypted v4 records, and each item
can be left unassigned. Native Keyfold exports include projects. Use a project-
capable client or CLI for a vault that contains them.

The data directory holds a SQLite database, `keyfold.db` (identity, recipient,
TOTP, items, deposit keys, deposits, catalogs and sessions), and one file per
attachment in `blobs/`. Its layout version is in `version` (2 today, written by
the first server that serves it): a server refuses a directory written by a
newer layout. Layout 1 kept one file per record (`identity.age`, `items/`,
`deposits/`...): the first start of a layout 2 server imports them into the
database in one transaction and leaves the files in place, unread. A layout 1
server then refuses the directory, so going back means restoring a layout 1
backup. One server serves a directory at
a time: a second one on the same directory exits, and a starting server removes
the temp files a killed one left behind.
