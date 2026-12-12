<p align="center">
  <img src="apps/web/public/brand/logo-tile.png" alt="Keyfold logo" width="96" height="96">
</p>

<h1 align="center">Keyfold</h1>

<p align="center">
  <strong>A self-hosted secrets vault for one person: passwords, API tokens and SSH keys,<br>
  encrypted with <a href="https://age-encryption.org">age</a> before they leave your machine.</strong>
</p>

<p align="center">
  <a href="https://keyfold.pulseview.app">Website</a> ·
  <a href="#cli">CLI</a> ·
  <a href="#mcp-server-for-ai-agents">MCP for AI agents</a> ·
  <a href="#security-model">Security model</a>
</p>

<p align="center">
  <img src="docs/screenshots/landing.png" alt="Keyfold product page" width="860">
</p>

A Go server stores encrypted vault items and attachments, a Go CLI (`kf`) passes
stored values to scripts, and a React web UI manages logins, API tokens, notes and
SSH keys. MCP tools for AI agents list items, generate secrets and store local files
without returning their values. All clients share one vault. The server speaks plain HTTP on loopback
by default. Other devices connect through a TLS reverse proxy on the same machine.

## Screenshots

| Dashboard | Vault |
|---|---|
| ![Dashboard: items to renew, reused and short passwords](docs/screenshots/dashboard.png) | ![Vault list with kinds, dates and health badges](docs/screenshots/vault.png) |
| **Item sheet** | **System health** |
| ![Login item with a live TOTP code](docs/screenshots/item.png) | ![Server, storage and vault indicators](docs/screenshots/health.png) |

The screenshots use a demo vault filled with fake items.

## Features

- **Client-side encryption:** every item is an age file encrypted to a hybrid
  post-quantum identity (ML-KEM-768 + X25519), itself wrapped with your master
  password (scrypt). The server never
  sees a value, a name or the master password.
- **CLI for scripts:** `kf read kf://name/field`, `kf run -env VAR=kf://... -- cmd`,
  `kf inject` for config templates, `kf generate`, `kf totp`.
- **Web UI:** full item sheets (identifier, addresses, live TOTP code, custom
  fields, attachments, history), a generator, a health dashboard.
- **AI agents:** `kf mcp` lets an agent list items, generate secrets, store local
  files (logins, notes, identities, SSH keys and passphrases), write values into
  declared env files for Shuttle and report vault health from a script, never returning a value. With a deposit key, `kf mcp -deposit` works
  without unlocking the vault and cannot read a value at all.
- **Import:** Bitwarden JSON, 1Password 1pux, CSV. **Export:** Keyfold JSON, Bitwarden JSON.
- **Second factor:** TOTP is required for encrypted identity downloads from other devices.
  Direct loopback access can use the vault with TOTP off. With TOTP on, downloads
  require a valid code or a live session.

## Layout

```text
apps/server/     vault HTTP server
apps/cli/        kf CLI (commands)
apps/web/        React web UI
apps/site/       public product site (Next.js static export, French and English)
packages/vault-core/  TypeScript crypto, API client, statistics, generator,
                      TOTP and breach check, shared by the TypeScript clients
internal/        shared Go packages: vault, store, api, logger, agent,
                 client (the Go clients' API client), mcp (the kf mcp
                 server), transfer (import and export formats), wordlist,
                 kftest (test helpers)
internal/hosts/  host validation helpers, local requests and client addresses
internal/version/ build version and commit
packaging/       container, Compose example with Caddy, systemd units and backup timer
tools/interop/   Go helper for the Go/browser encryption interop test
```

One Go module (`go.mod`) and one Bun workspace (`package.json`, `bun.lock`)
at the root. `make help` lists every command.

`make deploy-site-dry-run` and `make deploy-site` publish the public site and require `deploy/prod`, an
operator-local directory excluded from Git. `make deploy-prod` updates a host installation of the vault over
ssh (`packaging/deploy-host.sh`) to the pushed HEAD, and reads `VAULT_HOST` and `VAULT_URL` from
`deploy/vault.mk`.

## Server

The server is Unix-only and tested on Linux. `kf` builds for Linux and macOS.

Follow the [self-hosting guide](https://keyfold.pulseview.app/en/self-hosting)
to install Keyfold, set up private or public HTTPS access, create the vault,
back it up and update it. [packaging/](packaging/) contains the Compose and
Caddy setup, the systemd service and the backup timer. See the
[restore drill](#restore-drill) to check an archive before you need it.

These commands start the server for direct local use.

```sh
go run ./apps/server                      # listens on 127.0.0.1:8717, data in ./data
go run ./apps/server -listen 127.0.0.1:8717 -data ./data -web ./apps/web/dist
```

`-web` serves the built UI as static files when the directory exists.
`-version` prints the build version and commit (if available) and exits.
`-allowed-hosts` (or `KEYFOLD_ALLOWED_HOSTS`) lists the host names accepted
besides loopback ones, comma separated: the names a TLS reverse proxy in front
of the server answers to. Any other `Host` gets 403, for the API and the web UI
alike. The reverse proxy must keep the original `Host` and append the connecting
client's IP address to `X-Forwarded-For`. Keyfold uses the last address in that
header only when the proxy connects over loopback. If a same-machine proxy sends
a loopback `Host` with no forwarding headers, Keyfold treats remote clients as
local, letting them create the vault without an install token, bypass per-client
rate limits, and retrieve the encrypted identity without enabling TOTP.

`GET /api/v1/alive` gets HTTP 403 from the host guard if `Host` is neither
loopback nor declared. With an allowed `Host`, the probe returns HTTP 404 if
the host or client is not loopback or if the request has a forwarding header.
A direct loopback request to a loopback host with no forwarding headers gets
HTTP 200 with `{"alive":true}`, without a session or a rate limit. The probe
reports only that the server responds and is suitable for a container health
check or a local watchdog.

`make site-build` builds the public product site (`apps/site`: landing pages,
`llms.txt` and `llms-full.txt`, no vault) as static files into `apps/site/out`;
`make site-dev` starts its dev server. That is what keyfold.pulseview.app
serves. For UI
development, `apps/web/vite.config.ts` proxies `/api` to `127.0.0.1:8717`.

`make dev` starts the local server and the UI dev server on it, whatever
`KEYFOLD_SERVER` says (`make web-dev` alone follows it). The local server's
owner email is `DEV_EMAIL` (`demo@example.test` by default), so the web login
asks it. `make seed` fills an empty `DATA` directory with a demo vault and
prints its login: that email and the demo password. `make` alone lists every
target.

Access logs go to stdout in JSON by default. Each access line includes the method,
path, status, duration, client IP, request ID (`requestId`, also returned as
`X-Request-Id`) and matched route pattern when available. Access logs omit raw
headers, request bodies and query strings. An internal error also logs the error
text, which can include file paths or operating system errors, with the same request ID.
`KEYFOLD_ENV=development` (set by `make dev`) prints colored lines and includes
successful liveness probes at debug level. `NO_COLOR=1` removes the colors.

Each time it starts before the vault is initialized, the server logs a single-use install token as `installToken`.
Vault creation requires `X-Install-Token` if the connection or host is non-loopback or the request carries a forwarding header.
Direct loopback creation with a loopback host and no forwarding headers needs no token.
Creating the vault clears the token, and restarting before creation logs a new one.

Email setup replaces the install token when `KEYFOLD_OWNER_EMAIL` is set. The
server then emails a 6 digit code to that address (`POST /api/v1/setup/email`):
valid 10 minutes, used once, dropped after 5 wrong tries, one email per minute
at most. Every request gets the same immediate empty answer: any other address
gets no email, and a failed send is only logged (`setup email not sent`). A valid code
(`POST /api/v1/setup/verify`) returns a setup token, sent as `X-Setup-Token`,
that lets another device create the vault and fetch the encrypted identity to
turn TOTP on, for 30 minutes or until TOTP is on. The server sends the email
through `KEYFOLD_SMTP_ADDR` (`host:port`: implicit TLS on 465, STARTTLS
required on any other port), `KEYFOLD_SMTP_USER`, `KEYFOLD_SMTP_PASSWORD` and
`KEYFOLD_SMTP_FROM` (default: the user). The server refuses to start when
`KEYFOLD_OWNER_EMAIL` is set without a valid SMTP address and sender.

## CLI

```sh
go build -o bin/kf ./apps/cli
```

The server URL comes from `-server`, then `KEYFOLD_SERVER`, then
`http://127.0.0.1:8717`. A URL that is not a loopback address must start with
`https://`: `kf` refuses to send a session token in clear over a network, and
never follows a redirect.

For remote `kf init`, set `KEYFOLD_INSTALL_TOKEN` to the install token from
the server log.

| Command | What it does |
|---|---|
| `kf version` | Prints the build version and commit (if available) without a server or agent. |
| `kf init` | Asks the master password twice (no echo) and creates the vault. |
| `kf unlock [-ttl 1h]` | Asks for the master password and a code if TOTP is enabled, decrypts the identity and starts a background agent for this server on `$XDG_RUNTIME_DIR/keyfold/agent-<key>.sock` (if unset, `keyfold-<uid>/agent-<key>.sock` in the temp directory), where `<key>` comes from the server URL. Each server has its own agent, so a local and a remote vault can be unlocked at the same time. |
| `kf lock` | Stops the agent for this server. |
| `kf get <name>` | Prints the value and a newline to stdout. Refused (exit 1) when stdout is a terminal. |
| `kf set <name> [-kind K] [-note N]` | Reads the value from stdin (no echo on a terminal; one trailing newline is dropped). Kinds: `login` (default), `token`, `note`, `identity`, `ssh-key`, `ssh-passphrase`. An existing item gets the new value and keeps every field no flag sets; the old value goes to its history (20 values kept). |
| `kf read kf://<name>/<field>` | Prints one field, refused on a terminal like `get`. Fields: `value` (or `password`), `username`, `note`, `url` (the first), `totp` (the current code), or a custom field name. Without `/<field>`, the value. |
| `kf run -env VAR=kf://<name>/<field> [-env ...] -- cmd [args]` | Runs `cmd` with the secrets in its environment, never in argv or on disk. Exits with the command's code. |
| `kf inject -i template [-o out]` | Replaces every `{{ kf://name/field }}` of the template. `out` is written `0600`; without `-o`, stdout, refused on a terminal. An unknown reference writes nothing. |
| `kf generate [-len 24] [-symbols=false] [-words N]` | Prints a random password (letters, digits and symbols), or a passphrase of `N` words from the EFF large wordlist. Stores nothing: pipe it into `kf set`. |
| `kf totp <name>` | Prints the item's current TOTP code. |
| `kf export [-format keyfold\|bitwarden-json] [-o file] (-encrypt \| -plaintext)` | Exports every item. `-encrypt` asks a passphrase (16 characters at least) and writes an age file; `-plaintext` must be explicit. Never written to a terminal; `-o` files are `0600`. Attachments are left out (a warning counts them). |
| `kf import -format keyfold\|bitwarden-json\|1password-1pux\|csv <file>` | Adds the items of an export (an `export -encrypt` file asks its passphrase). An item already present is skipped; another one with a taken name gets ` (2)`. Payment cards are skipped and listed. CSV reads the Chrome, Firefox, Bitwarden and 1Password headers. |
| `kf list` | Prints name, kind, project and environment in four tab-separated columns. Unset fields leave empty columns. Values are never printed. |
| `kf verify` | Checks every record and referenced attachment after a restore. Prints counts only. Exit 3 means the check is incomplete. See the [restore drill](#restore-drill). |
| `kf move [-project P] [-env prod\|preprod\|local] <name>...` | Changes the project or environment without changing values. `""` clears a field. A new project is created as in the web UI. Every name is checked first and each item is moved once. On error, the CLI reports the failed item and how many writes were confirmed. |
| `kf rm <name>` | Deletes an item and its attachments. |
| `kf migrate [-apply]` | Lists the items stored in an older format; `-apply` rewrites them in the current one. |
| `kf rekey` | Converts a vault made with an X25519 key to a hybrid post-quantum key; run it again to resume after an interruption, then `kf unlock` on every device. |

An item that cannot be decrypted (a damaged file, or a format this `kf` does
not know) is skipped: a warning on stderr gives its id, and every other item
can still be read, changed and deleted. `list` and `migrate` then exit with
code 3, since they worked on a part of the vault only. Its name is unknown, so
what needs the whole vault is refused until the item can be read again or is
gone: creating an item (`set` on a new name, `import`, the MCP `kf.generateItem`, `kf.importFile`)
and `export`. The web UI lists the readable items, gives the ids on its system
health page and is read-only meanwhile.

Example: start a program with its database password, without a `.env` file:

```sh
kf run -env DB_PASSWORD=kf://prod-db/password -- ./server
```

Example: feed an SSH key passphrase to `ssh-add` through `SSH_ASKPASS`
(`askpass.sh` contains `exec kf get github-key`):

```sh
SSH_ASKPASS=./askpass.sh SSH_ASKPASS_REQUIRE=force ssh-add ~/path/to/key
```

## Web UI

The self-hosted web UI serves the vault. `/` and `/en` redirect to
`/personal/dashboard`. If the vault is locked, it opens `/personal/unlock`
first and returns to the dashboard after unlock. The other vault pages are
`/personal/vault`, `/personal/health` and `/personal/settings`. Legacy paths
such as `/vault` still open under `/personal`.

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
passphrases. The web UI tries to clear a copied secret from the clipboard after 30 s.

Attachments are encrypted in the browser with age, like items, and stored apart
in `data/blobs/` through `PUT /api/v1/blobs/{id}` (raw age file, streamed, up to
`keyfold-server -max-blob`, 100 MiB by default; other bodies stay under 1 MiB).
Deleting an item deletes its attachments.
When a save response is lost, the form keeps uploaded files and lets you
check the original write before trying again. The health page compares
attachment IDs and reports missing and unreferenced files separately.
An interrupted project rename can resume in the same tab after a reload.
If another project has taken the name, check the two projects before
reassigning any items.

The dashboard has three tabs. Santé: items to renew, reused values, short
passwords. Sécurité: weak passwords (estimated entropy under 60 bits), websites
without a TOTP secret, and known breaches through the Have I Been Pwned range
API. That last check is off by default; once allowed in Settings, it runs on
request and sends only the first 5 characters of each password's SHA-1.

The encrypted item JSON uses v5 for items with an environment (`prod`,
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

## Second factor (TOTP)

The server refuses remote downloads of the encrypted vault identity while TOTP
is off. When TOTP is on, downloads require a valid code or a live session. A copy
of the encrypted identity lets someone try master passwords offline. A client
that already holds the decrypted identity, such as the `kf` agent or an unlocked
browser tab, can answer a challenge and start a new session without a code. An
unlocked remote client can turn TOTP off with a valid code.

Open Keyfold directly on the server machine to enable TOTP after creating the
vault or in Settings (`/personal/settings`, bottom of the sidebar), where the
master password can also be changed. TOTP is optional for direct local access.

- With TOTP on, retrieving the encrypted identity requires a valid code or a
  live session. The browser asks for a code when it needs to download the identity,
  and `kf unlock` asks for one. `kf get`, `kf set` and `kf mcp` use the unlocked agent.
- The server rejects reused TOTP time steps across all clients and keeps the
  last accepted step in memory. After a restart, a code can be accepted again
  if it is still within the accepted window. Five wrong or replayed codes in
  a row lock TOTP checks for that client for 15 minutes.
- Each remote IP has one budget of 60 calls per minute across status,
  init, identity retrieval, challenge and session. Direct requests to a loopback
  host from a loopback connection without forwarding headers are exempt from
  this call limit and have a separate TOTP failure count and lockout. TOTP
  failures expire 15 minutes after the last counted failure. The server tracks
  up to 1,024 remote clients and returns HTTP 429 with `Retry-After` to new
  remote clients while all slots have active limits.
- The secret is stored in clear in the database, `data/keyfold.db` (0600): the server must read
  it alone. TOTP does not protect a stolen disk.
- Phone lost: on the server machine, `keyfold-server -disable-totp -data ./data`.

Changing the master password re-wraps the same identity: items are not
re-encrypted, and an older copy of the data directory still opens with the old
password.

## MCP server for AI agents

`kf mcp` serves two tools on stdin/stdout, with or without `-deposit`:
`search` describes the functions of a `kf` object, and `execute` runs
JavaScript that calls them and returns what the script returns, so one call can
chain several operations and keep only what the agent needs:

```js
const r = kf.importEnv({source: "core-pve"});
return r.keys.filter(k => k.status !== "unchanged");
```

The interpreter ([goja](https://github.com/dop251/goja), in process) sees `kf`
and `console.log` only: no file, network or process access. A script stops
after 30 seconds, and its result and logs are capped at 64 KiB. An operation
that fails throws an Error the script can catch.

Without `-deposit`, `kf mcp` uses the local agent, so run `kf unlock` first.
The functions are:

- `kf.listItems()`: name, kind, optional project and environment, and creation and
  last modification dates.
- `kf.generateItem({name, kind})`: creates an item holding a random secret generated and
  encrypted locally. It refuses a name that already exists.
- `kf.importEnv({source, keys})`: copies variables of a remote env file into token items named
  `<source>.<KEY>`. `source` is an alias you declare in
  `~/.config/keyfold/sources.json` (mode 600), so the model cannot point kf at
  another host or file. Set optional `project` and `environment` fields on the
  source to apply them to each new item. Allowed environments are `prod`,
  `preprod`, and `local`.

  ```json
  {"core-pve": {"host": "core-pve", "path": "/opt/core/.env", "sudo": true, "project": "Core", "environment": "preprod"}}
  ```

  kf reads the file with `ssh -o BatchMode=yes` (`sudo -n cat` when `sudo` is
  set) and encrypts the values itself. The result holds a status per key only:
  `imported`, `unchanged`, `conflict` (the item exists with another value and
  is left alone) or `missing`. Empty `keys` imports the whole file. The file is
  read as dotenv: quoted values may span lines, and an unterminated quote ends
  the parse. A failed ssh names a known reason only, never the remote stderr.
- `kf.importFile({path, name, kind, username, urls, fields, project, environment, replace})`: creates one
  item from a local file (an absolute path or one starting with `~/`, 512 KiB at
  most). kf reads and encrypts the file itself; the result holds the name and
  kind only. By kind: `login`, `token` and `ssh-passphrase` store the file as the
  secret (a final newline dropped), `note` as the note text, `identity` reads
  `KEY=value` lines (dotenv syntax) as custom fields, and `ssh-key` reads an
  OpenSSH or PEM private key, encrypted or not, and adds its public key and
  SHA256 fingerprint. `urls` and `fields` are stored as given, such as the
  servers an SSH key opens. It refuses a name that already exists; with a
  deposit key, `replace: true` deposits a new version of it for the owner's review.

  ```js
  return ["vps2_ops", "vps2_deploy"].map(n => kf.importFile({path: `~/.ssh/${n}`, name: `ssh.${n}`, kind: "ssh-key", urls: ["ssh://ops@203.0.113.7:22"], project: "VPS2"}));
  ```
- `kf.pushEnv({target, keys, items, apply, overwrite})`: writes vault values into
  the env file of a source you declare with `"push": true`, the file Shuttle's
  host backend reads. Reading a source and writing it are two separate consents.
  Each key takes the value of `<target>.<KEY>`, or of the item `items` names.
  Without `apply` nothing is written; the result gives a status per key:
  `added`, `unchanged`, `updated` (the file holds an older value of the item),
  `conflict` (a value the vault does not know: left alone unless `overwrite`,
  which first keeps it in the item's history), `missing`, or `refused` with a
  reason (`environment`: the item's environment differs from the source's;
  `kind`: only token, login and ssh-passphrase; `multiline`; `encoding`; `key`).
  So no value of the file is ever lost. Only the lines of the keys change, read
  and written as Shuttle reads them (one line, no escapes): a value is written
  bare, in single or in double quotes, whichever Shuttle and `kf.importEnv` both
  read back unchanged. The new file goes through ssh's stdin, never a command
  line, and replaces the old one in one rename with its owner and mode, refused
  if it changed since it was read. Run `shuttle deploy` afterwards. Not offered
  with a deposit key.

  ```json
  {"core-prod": {"host": "core-pve", "path": "/opt/core/.env", "sudo": true, "environment": "prod", "push": true}}
  ```
- `kf.vaultHealth()`: the server facts of `/personal/health` and the dashboard
  indicators (stale, reused, short, weak, website without TOTP) as item names.
  `unreadable` lists the ids of the items that could not be decrypted, as
  `kf.listItems` does.
  The rules are in `internal/vault/health.go`, the same as the web
  (`packages/vault-core/src/stats.ts`): `internal/vault/testdata/health.json`
  holds cases both test suites check.

No function returns a value or a note, and none deletes: whatever a script
returns enters the model's conversation and its transcripts. A value written
in a script would enter them too, which is why `kf.importEnv`, `kf.importFile`
and `kf.pushEnv` take names and paths only. Only `kf.pushEnv` changes an
existing item: with `overwrite`, it adds the replaced file value to the history.

Register it in Claude Code, from this directory, after `make build`:

```sh
claude mcp add keyfold -- "$PWD/bin/kf" mcp
```

### Deposit mode: no unlock, no read

`kf mcp -deposit` holds a deposit key instead of the unlocked identity. Create
one in the web UI (AI page): the browser makes a random token and an age key
pair, the server keeps the token's SHA-256 and the public key, and the page
shows once the `KEYFOLD_DEPOSIT_KEY` value with the `claude mcp add` command.
The value also pins the vault's public key, so a server cannot swap in its own.

`search` and `execute` are the same; the functions change:

- `kf.generateItem`, `kf.importEnv` and `kf.importFile` encrypt the new items locally for the vault's
  public key and deposit them (`POST /api/v1/inbox`). The deposit key cannot
  decrypt them, nor any item. A deposit waits outside the vault: `kf get`,
  `kf run`, `kf inject` and every listing ignore it. A retry, or a second
  import of the same value, finds the first deposit instead of making a copy.
- When the owner opens the vault in the web UI, a deposit with a new name
  becomes an item, one the stored item already holds (same value, and each
  note, username, project, environment, address, custom field or SSH key it
  sets already there) or unreadable is dropped, and any other waits on the AI
  page: replace (its value, the old one kept in the history, and each field it
  sets; its addresses are added), keep both, or refuse. The page names the
  key that made each deposit, as the server recorded it.
- `kf.listItems` reads a catalog the web UI encrypts for the deposit key when the
  key is created, when the vault opens and after each change made there: names,
  kinds, projects and environments, never a value, a note or a date.
  `catalog_updated_at` says when. `kf.vaultHealth` does not exist.
- A deposit is 64 KiB at most, and a key holds 500 waiting deposits at most.
  Revoking a key on the AI page deletes its waiting deposits and catalog.

```sh
claude mcp add keyfold -s user -e KEYFOLD_SERVER=https://vault.example.com \
  -e KEYFOLD_DEPOSIT_KEY=kfdep1... -- kf mcp -deposit
```

A leaked deposit key lets its holder deposit items, which only enter the vault
through the rules above, and read the names of the catalog. It never gives a
value. Backups hold the deposit keys, the waiting deposits and the catalogs.

## Security model

- Encryption is client side only, with [age](https://age-encryption.org). The
  vault identity is a hybrid post-quantum key (ML-KEM-768 + X25519, recipient
  `age1pq1...`): a file stays secret as long as either algorithm holds. It is
  encrypted with the master password (age scrypt recipient). Each item, name
  included, is an age file encrypted to that identity. Deposit keys are hybrid
  too. A vault made with an X25519 key still works until `kf rekey` converts
  it. The server never sees the master password, the identity or a value.
- `kf rekey` converts an X25519 vault. It stores the new identity, wrapped
  with the master password, on the server first, so an interrupted run
  resumes where it stopped. It re-encrypts every item and attachment, then the
  server swaps the key once no item or attachment is left on X25519 (it reads each age
  header) and closes every session. Deposit keys pin the old recipient: the
  conversion revokes them, and refuses to start while deposits wait for
  review. During and after the conversion, the server refuses item and
  attachment files encrypted to X25519, and a master password change waits
  for the conversion to end.
- With TOTP off, `GET /api/v1/identity` is available only over a loopback
  connection to a loopback host without forwarding headers. Other requests
  receive HTTP 403, even with a live session. With TOTP on, downloading the
  encrypted identity requires a valid code (header `X-TOTP-Code`) or a live
  session. The download lets someone try master passwords offline. A client
  that already holds the decrypted identity can answer a challenge and start a
  new session without a code. An unlocked remote client can turn TOTP off with a
  valid code.
- To access protected API routes, decrypt a random challenge with the vault
  identity to obtain a session token. A challenge expires after 60 seconds.
  The web UI's session lives 7 days with no idle limit, in an `HttpOnly`,
  `SameSite=Strict` cookie (`Secure` except over direct loopback); a request
  that changes something and comes with this cookie must also carry
  `X-Keyfold-CSRF: 1`. Other clients (`kf`) get a bearer token that expires
  after 15 minutes of inactivity or 12 hours from creation, whichever comes
  first. The server keeps challenges in memory and loses them on restart. It
  keeps sessions in its database, by the SHA-256 of their token, so a restart
  (a deployment) leaves unlocked clients unlocked.
- Responses that pass the host check carry a Content-Security-Policy (files from
  the server only, the breach check API as the sole external connection, inline
  styles allowed, inline scripts blocked), `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: no-referrer`. API responses also carry `Cache-Control: no-store`.
  Declared non-loopback hosts receive `Strict-Transport-Security`.
- The CLI agent receives the identity through a pipe, never argv or env, and
  serves it on a `0600` socket in a `0700` directory. It exits after its TTL or
  on `kf lock`.
- The web UI never sees its session token. It keeps the decrypted identity
  for 7 days in IndexedDB, encrypted with an AES-GCM key the browser made non
  extractable, so other tabs and later browser runs stay unlocked. Locking the
  vault, a session-expired response or the end of the 7 days deletes both.
  The browser profile holds no identity in clear, but a script running on the
  vault origin can still use the key to decrypt it.

## Not done

- Multiple users and vault sharing.
- A browser extension and a mobile app.
- TLS in the server itself. HTTPS is handled by the reverse proxy.

## Backup and restore

```sh
keyfold-server -data ./data -backup vault.tar     # every file of the vault, attachments included
keyfold-server -data ./new -restore vault.tar     # recreates the directory
```

`-backup` works while the server runs with read access to the data directory.
Use matching versions on a local filesystem that supports `flock`. The backup
holds a shared directory lock from the SQLite snapshot through the attachment
copy. Keyfold waits to publish, replace or delete attachment files until the
copy finishes. Record writes and transfers into temporary files can continue.
This cannot recover an already missing file or coordinate external writers.
Only a completed archive gets the requested name and mode `0600`. A killed
capture may leave a `.partial` file. Retry with an unused name.

`-restore` needs a missing or empty directory: it never writes over a vault. It
refuses an archive cut short, and a failed restore leaves nothing behind. It
also takes a layout 1 archive, which the next server start imports.

Items, attachments, deposits and catalogs remain encrypted. The plain tar
contains the TOTP secret in `keyfold.db` if enabled. Protect it like the vault.
For offsite storage, encrypt the entire archive as it is written. Keep the
independent recovery identity off the vault host.

```sh
keyfold-server -data ./data -backup vault.tar.age -backup-recipient-file recipient.txt
keyfold-server -data ./new -restore vault.tar.age -restore-identity-file identity.agekey
```

`kf export` is not a backup: it leaves attachments out.

### Scheduled backup

The [local systemd timer](packaging/README.md#scheduled-backup) keeps 14 daily
archives by default. [Encrypted offsite recovery](packaging/README.md#encrypted-offsite-recovery)
adds a private Cloudflare R2 destination, readback verification and a separate
freshness check on the recovery workstation. Enable it explicitly. An empty
bucket or a local timer alone provides no evidence of an offsite copy.

### Restore drill

Use a separate machine with `keyfold-server`, `kf`, and the built web UI
installed. For R2, follow the [encrypted restore instructions](packaging/README.md#restore-from-r2)
instead of step 1. Unlock with the original master password and authenticator.

1. In a new shell, create a private working directory. For a timer backup,
   choose an archive in `/var/lib/private/keyfold-backups` and copy it as root.
   Replace the example filename with the archive you chose.

   ```sh
   umask 077
   drill=$(mktemp -d)
   archive="$drill/vault.tar"
   sudo install -m 600 -o "$USER" \
       /var/lib/private/keyfold-backups/keyfold-YYYYMMDDTHHMMSSZ.tar "$archive"
   ```

   If using a copy made off the machine, set `archive` to its path instead of
   running `sudo install`. Restore into the working directory.

   ```sh
   keyfold-server -data "$drill/vault" -restore "$archive"
   ```

2. If you no longer have the authenticator, disable TOTP on the restored copy
   before starting it.

   ```sh
   keyfold-server -data "$drill/vault" -disable-totp
   ```

3. Start the restored vault on loopback port 8718. Wait for the listening log.
   Use the path to your built web UI if it differs from the host install path.

   ```sh
   keyfold-server -listen 127.0.0.1:8718 -data "$drill/vault" -web /usr/local/share/keyfold/web &
   drill_pid=$!
   ```

4. Unlock the isolated copy. Keep the restored vault idle during verification.
   Use a separate CLI agent socket and compare the record count with an
   independent count for that generation.

   ```sh
   export XDG_RUNTIME_DIR="$drill"
   export KEYFOLD_SERVER=http://127.0.0.1:8718
   kf unlock
   kf verify
   ```

   `verify` reads each record, including projects, then decrypts each referenced
   attachment once and compares its size and SHA-256. It prints aggregate
   counts. Unreferenced files are reported separately. An incomplete inventory
   or a missing, damaged or conflicting reference gives exit 3. Exit 0 means
   all checks passed, 1 means the session or output failed, and 2 means invalid
   arguments. A record absent from both the archive and its inventory can only
   be detected by comparison with an independent reference.

5. Open `http://127.0.0.1:8718` in a private browser window and unlock. If TOTP
   is enabled, wait for a fresh code after the CLI unlock. Open an item with
   an attachment, download one from the item sheet, and open the downloaded
   file to check its contents. Delete that downloaded copy and close the window.

6. Lock the CLI agent, stop the drill server, and remove the restored copy.

   ```sh
   kf lock
   kill "$drill_pid"
   wait "$drill_pid"
   rm -rf "$drill"
   exit
   ```

## License

Keyfold is licensed under [AGPL-3.0](LICENSE). If you run a modified Keyfold as
a network service, you must prominently offer the corresponding source code
of your modified version to its users.

See the [security policy](SECURITY.md) and [changelog](CHANGELOG.md).

## Credits

`kf generate -words` and the web generator use the EFF large wordlist by the
Electronic Frontier Foundation (<https://www.eff.org/dice>), under CC BY 3.0 US
(`internal/wordlist/eff_large_wordlist.txt`, copied in
`packages/vault-core/src/wordlist.ts`).

## Tests

```sh
go test ./...
cd packages/vault-core && bun test   # statistics, generator, TOTP, breach check, Go <-> TypeScript age interop
```

The web UI has no browser test suite: it is checked by hand in a browser driven
with Ghostchrome, against a local server on a throwaway data directory.
