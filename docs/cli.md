# CLI

```sh
go build -o bin/kf ./apps/cli
```

The server URL comes from `-server`, then `KEYFOLD_SERVER`, then
`http://127.0.0.1:8717`. A URL that is not a loopback address must start with
`https://`: `kf` refuses to send a session token in clear over a network, and
never follows a redirect.

For first-time creation on an empty remote server, set
`KEYFOLD_INSTALL_TOKEN` to the install token from the server log.

| Command | What it does |
|---|---|
| `kf version` | Prints the build version and commit (if available) without a server or agent. |
| `kf init` | With an existing vault, [authorize local deliveries](agent-access.md#connect-a-local-project) to an existing private `.env` or `.env.*` file. On an empty server, asks for the new master password twice and creates the vault. |
| `kf unlock [-ttl 1h]` | Asks for the master password and a code if TOTP is enabled, decrypts the identity and starts a background agent for this server on `$XDG_RUNTIME_DIR/keyfold/agent-<key>.sock` (if unset, `keyfold-<uid>/agent-<key>.sock` in the temp directory), where `<key>` comes from the server URL. Each server has its own agent, so a local and a remote vault can be unlocked at the same time. |
| `kf lock` | Stops the unlock agent and revokes folder sessions for this server. |
| `kf get <name>` | Prints the value and a newline to stdout. Refused (exit 1) when stdout is a terminal. |
| `kf set <name> [-kind K] [-note N]` | Reads the value from stdin (no echo on a terminal; one trailing newline is dropped). Kinds: `login` (default), `token`, `note`, `card`, `identity`, `ssh-key`, `ssh-passphrase`. An existing item gets the new value and keeps every field no flag sets; the old value goes to its history (20 values kept). |
| `kf read kf://<name>/<field>` | Prints one field, refused on a terminal like `get`. Fields: `value` (or `password`), `username`, `note`, `url` (the first), `totp` (the current code), or a custom field name. Without `/<field>`, the value. |
| `kf run -env VAR=kf://<name>/<field> [-env ...] -- cmd [args]` | Runs `cmd` with the secrets in its environment, never in argv or on disk. Exits with the command's code. |
| `kf inject -i template [-o out]` | Replaces every `{{ kf://name/field }}` of the template. `out` is written `0600`; without `-o`, stdout, refused on a terminal. An unknown reference writes nothing. |
| `kf generate [-len 24] [-symbols=false] [-words N]` | Prints a random password (letters, digits and symbols), or a passphrase of `N` words from the EFF large wordlist. Stores nothing: pipe it into `kf set`. |
| `kf totp <name>` | Prints the item's current TOTP code. |
| `kf export [-format keyfold\|bitwarden-json\|portable] [-o file] (-encrypt \| -plaintext)` | Exports every item. `-encrypt` asks a passphrase (16 characters at least) and writes an age file; `-plaintext` must be explicit. Never written to a terminal; `-o` files are `0600`. Only `portable` includes attachments and it requires encryption. |
| `kf import [-preview \| -confirm RECEIPT] -format FORMAT <file>` | [Preview and import records](#migrations). Existing copies are skipped. A different record with a taken name gets ` (2)`. |
| `kf list` | Prints name, kind, project and environment in four tab-separated columns. Unset fields leave empty columns. Values are never printed. |
| `kf verify` | Checks every record and referenced attachment after a restore. Prints counts only. Exit 3 means the check is incomplete. See the [restore drill](backup.md#restore-drill). |
| `kf move [-project P] [-env prod\|preprod\|local] <name>...` | Changes the project or environment without changing values. `""` clears a field. A new project is created as in the web UI. Every name is checked first and each item is moved once. On error, the CLI reports the failed item and how many writes were confirmed. |
| `kf rm <name>` | Deletes an item and its attachments. |
| `kf migrate [-apply]` | Lists the items stored in an older format; `-apply` rewrites them in the current one. |
| `kf rekey` | Converts a vault made with an X25519 key to a hybrid post-quantum key; run it again to resume after an interruption, then `kf unlock` on every device. |
| `kf mcp [-deposit\|-agent]` | Serves the `search` and `execute` tools on stdin/stdout for AI agents. See the [MCP server](mcp.md) and [how to connect an agent](agents.md). |
| `kf mcp list\|validate\|status\|diff\|sync -profile FILE` | [Inspect monitored integrations](agent-access.md#review-the-catalog) as the owner. Only `sync -approve REVISION` replaces a catalog approval. |
| `kf project init` | Detects variable names and prints a private [project link](agent-access.md#connect-a-local-project) for the AI page. Works with a locked vault. |
| `kf project link ITEM KEY` | Links a local vault item by name to a detected variable. The browser can prepare a batch using record IDs and a scan revision. No delivery occurs. |
| `kf project status`, `kf project unlink KEY` | Shows this checkout's bindings or removes one. Delivered values remain in place. |
| `kf project serve` | Opens the owner approval console and serves the project's restricted session until quit or expiry. |
| `kf project run -- PROGRAM [ARGS]` | Runs a headless client with the project's restricted session under Linux Bubblewrap. |
| `kf agent deliver KEY` | Uses this folder's approval for `env.KEY` once. The result contains only the status. |
| `kf agent revoke` | Revokes the current folder's remaining grants. |
| `kf agent run -- PROGRAM [ARGS]` | Runs a headless client with only the current folder's session in Linux Bubblewrap. |
| `kf agent serve -profile FILE` | Starts a [restricted session](agent-access.md) for a separately isolated client. |
| `kf agent run -profile FILE -- PROGRAM [ARGS]` | Starts a headless command in a Linux Bubblewrap sandbox for the session. |
| `kf agent sessions`, `kf agent logs ID`, `kf agent console ID` | Lists sessions, shows the owner report or opens the interactive terminal. |
| `kf agent approve ID REQUEST`, `kf agent deny ID REQUEST`, `kf agent revoke ID\|--all` | Decides one pending request or revokes sessions on this server. |
| `kf agent session\|permissions\|services` | Uses the mounted `KF_AGENT_SOCKET` when set, otherwise the exact folder and server. |
| `kf agent invoke\|deliver\|requestAccess NAME` | Calls a fixed operation, requests [delivery to a local or remote env file](agent-access.md#deliver-one-local-variable) or asks for approval. |
| `kf api SERVICE METHOD PATH` | Calls an exact API binding through the same session socket. |
| `kf ssh-agent [-socket PATH]` | Serves the SSH keys allowed for the agent on a Unix socket and prints the `SSH_AUTH_SOCK` line. Keys are read on each request, so `kf lock` stops it. See [SSH agent](#ssh-agent). |
| `kf ssh-agent -add <name> \| -remove <name> \| -list` | Allows or refuses an SSH key item for the agent, or lists the allowed ones with their fingerprint. |
| `kf git-credential get\|store\|erase` | Git credential helper. `get` answers from the one login or token item whose address matches; `store` and `erase` change nothing. See [Git credential helper](#git-credential-helper). |
| `kf proxy [-listen 127.0.0.1:0] [-- cmd args]` | Forwards requests to the upstreams declared in `proxy.json` and adds the vault credential on the way out. The client holds a throwaway token only. See [Credential proxy](#credential-proxy). |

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

## SSH agent

`kf ssh-agent` lets `ssh` sign with SSH key items of the vault, without a key
file on disk. It serves only the items you allowed.

```sh
kf set ssh.deploy -kind ssh-key < ~/.ssh/id_ed25519   # store the private key
kf ssh-agent -add ssh.deploy     # allow this SSH key item for the agent
kf ssh-agent -list               # one line per allowed key: name, fingerprint
kf ssh-agent                     # serves until SIGINT or SIGTERM
```

`kf set -kind ssh-key` reads a private key and stores it with its public key
and fingerprint, the form the agent serves. An agent can do the same with
`kf.importFile` ([MCP server](mcp.md)). A value that is not a private key is
stored as a plain value, and `-add` then answers that the item has no SSH key.

`kf ssh-agent` stays in the foreground: run it in its own terminal or as a user
service. Its first line on stdout is `SSH_AUTH_SOCK=<path>; export SSH_AUTH_SOCK;`.
Run that line in the shell where you use `ssh`. `ssh-add -l` then lists each
allowed key with the item name as its comment.

- The default socket is `ssh-<key>.sock` in the directory of the `kf` agent
  socket (the one `kf unlock` describes above), in a `0700` directory with mode
  `0600`. `-socket PATH` sets another path: its directory must already belong
  to you with mode `0700`. `kf` checks it and never creates or changes it.
- Each list or sign request reads the vault through the unlocked `kf` agent.
  The SSH agent holds no private key between two requests. After `kf lock`, or
  when the unlock time ends, listing returns no key and signing fails, with no
  restart. Serving starts whether the vault is unlocked or not.
- `-add <name>` and `-remove <name>` set and clear the agent flag of one SSH
  key item (`ssh_key.agent`) and change nothing else, not even its update
  date. `-list` prints `<name>` and `<fingerprint>` separated by a tab, sorted
  by name, never a private key.

What it refuses:

- A request from an SSH client to add a key, remove a key, remove all keys,
  lock or unlock. The vault is the only source of keys, so `ssh-add <file>`
  fails.
- A key stored with a passphrase. `-add` sets the flag and warns on stderr that
  the key is not served, `-list` shows a third column `encrypted, not served`,
  and serving warns once on stderr with the item name. A stored key that
  cannot be parsed is treated the same way, with `unusable key, not served`.
- A second `kf ssh-agent` on a socket where a live one answers. The stale
  socket of a dead one is replaced.

Exit codes: 0 after SIGINT or SIGTERM (the socket is removed), and 0 for
`-add`, `-remove` and `-list`. Exit 1 with `kf: ...` on stderr when no item has
that name, the item holds no SSH key, the vault is locked on `-add`, `-remove`
or `-list` (`no running agent: run kf unlock`), a live agent already answers
on the socket, or more than one of `-add`, `-remove`, `-list` is given, alone
or with `-socket`.

Limits: while the vault is unlocked, the agent signs for any process of the
same user and asks nothing before a signature. The agent flag of the item is
your consent. With agent forwarding (`ssh -A`), the remote host can ask for
signatures too. Each request lists and decrypts the items again, twice per SSH
connection. While the vault is locked, the SSH library writes one log line on
stderr per refused request; it holds no secret. This agent was tried with
OpenSSH 10.2 on 23 December 2026 (`ssh-add -l`, `ssh-keygen -Y sign`, and an
`ssh` login with an Ed25519 key and with an RSA key); other versions are not
tried. The [threat model](threat-model.md) says more.

## Git credential helper

`kf git-credential` gives git over HTTPS its username and token from the
vault, so no `~/.git-credentials` file holds them in clear. Set it once:

```sh
git config --global credential.helper '!kf git-credential'
```

Git then calls `kf git-credential get|store|erase` and writes `key=value`
lines on its stdin, up to an empty line or the end.

- `get` reads `protocol`, `host` (with its port when present) and `username`.
  An item matches when its kind is `login` or `token`, its value is not empty
  and one of its addresses has the scheme and host git asks for, compared in
  lower case. The host must be the same text, port included: an address
  `https://host:443` does not match `host`, and an address without a scheme
  never matches. When git gives a username, only items with that username
  match. A request without a protocol or a host prints nothing, exit 0.
- One match: prints `username=<u>` when the item has one, then
  `password=<value>`, exit 0.
- No match: prints nothing, exit 0. Git asks the next helper or the user.
- Several matches: nothing on stdout,
  `kf: several items match <protocol>://<host>: <names>` on stderr, exit 1.
- `store` and `erase` read stdin, drop it, and exit 0, even when the vault is
  locked. The vault is unchanged.

What it refuses: `get` when stdout is a terminal, like `kf get` (exit 1); an
unknown action (exit 2, with one usage line); `get` on a locked vault (exit 1,
nothing on stdout); a username or value that holds a line break, which git
cannot take (exit 1, nothing on stdout).

Limits: the helper only reads. A credential git got from elsewhere is never
saved in the vault. The match uses the scheme and the host, not the repository
path, so two tokens for one host need two usernames.

## Credential proxy

`kf proxy` lets a program call an API with a vault credential it never holds.
The program sends its requests to a local address with a throwaway token.
The proxy checks the token, puts the real credential in its place and forwards
the request to the upstream you declared.

### `proxy.json`

The upstreams are declared in `proxy.json`, next to `sources.json` in the
Keyfold config directory (`~/.config/keyfold/proxy.json` on Linux). The file
is refused when group or others can write it: `chmod 600` it.

```json
{"openai": {"upstream": "https://api.openai.com", "header": "Authorization", "value": "Bearer {{ kf://openai-key/value }}"}}
```

- The alias (`openai` here) holds lower case letters, digits and `-`, 1 to 32
  characters. The alias `token` is refused: its variable would be
  `KF_PROXY_TOKEN`, the name of the token.
- `upstream` is `https://host[:port][/base]`, or `http://` on a loopback host.
  It takes no query, no fragment and no user info, and its base path is plain
  text (no escaped character, no `.` or `..` segment).
- `header` is one HTTP header name. Headers that describe the connection
  (`Host`, `Connection`, `Content-Length`, `Transfer-Encoding` and the like)
  are refused. `value` is text with exactly one `{{ kf://name/field }}`
  reference, the syntax of `kf inject`, with no space at either end.
- The file must declare at least one upstream. An error names the entry and
  the reason, never the upstream or the value typed there.
- A reference is resolved once, at start. A `totp` field would give a code
  that stops working after 30 seconds: use a field that does not change.

### Running it

```sh
kf proxy                     # prints the addresses and the token, then serves
kf proxy -- cmd [args]       # runs cmd with them in its environment
```

At start, `kf proxy` reads `proxy.json`, opens the vault, resolves every
reference and makes one random token for this run: `kfp_` followed by 43
base64url characters (32 random bytes). It listens on a loopback address
(`-listen`, default `127.0.0.1:0`, a free port).

- Without a command, it prints `KF_PROXY_<ALIAS>=http://<addr>/<alias>` for
  each alias (alias in upper case, `-` as `_`), then `KF_PROXY_TOKEN=<token>`,
  and serves until SIGINT or SIGTERM (exit 0).
- With `-- cmd`, it prints nothing, runs `cmd` with those variables added to
  its environment, stops serving when `cmd` ends and exits with its code.
  `cmd` finds the local addresses and the throwaway token in its environment,
  and no vault value. No request line is logged in this mode: `cmd` owns the
  terminal. As with `kf run`, the `--` is optional and `kf` handles no signal
  while `cmd` runs.

With the file above, a client sends the token where the API key would go:

```sh
kf proxy -- sh -c 'curl -H "Authorization: Bearer $KF_PROXY_TOKEN" "$KF_PROXY_OPENAI/v1/models"'
```

A request to `/<alias>/<rest>` must carry, in the declared header, the declared
value with the token in place of the reference. The header then takes the real
value, `Host` becomes the upstream's, and the request goes to the upstream
address followed by `/<rest>` with its query. Method, body and the other
end-to-end headers are unchanged. The declared header must hold exactly one
value. Hop-by-hop headers are dropped, `Forwarded` and `X-Forwarded-*` headers
sent by the client are removed, and none is added. The answer is copied as it
arrives, a streamed one (server-sent events) included, with no decompression.

| Status | When |
|---|---|
| 503 | The `kf` agent stopped (`kf lock` or the end of the unlock time). Body: `vault locked: run kf unlock, then restart kf proxy`. Final for this run, even after a new `kf unlock`. |
| 400 | The path does not stay under the alias: `//host`, an absolute URL, or a `.` or `..` segment, plain or percent-encoded. The upstream is not called. |
| 404 | The alias is unknown. |
| 401 | The token is missing or wrong. The upstream is not called. |
| 502 | The upstream cannot be reached. |

The checks run in that order, so a caller without the token can tell a
declared alias (401) from an unknown one (404).

A redirect answered by the upstream goes back to the client as it is: the
proxy never follows one, and only reaches the declared upstream of the alias.

Within 10 seconds after the `kf` agent stops, the proxy erases the values it
holds and answers 503: it asks the agent on each request that carries the
token, and every 5 seconds. A request accepted before the lock runs to its
end. Run `kf unlock`, then start `kf proxy` again.

Without a command, the proxy logs one line per request on stderr:
`<method> <alias> <status> <duration>`, with `-` as the alias when the path
names none and after the lock. It never writes a vault value, a
header, a query string or a body. The throwaway token is not a vault value: it
may be printed, and it is useless once the proxy stops.

What it refuses at start (exit 1, before anything listens): no `proxy.json`;
an invalid entry, named by its alias with the reason; a `-listen` address that
is not loopback; an upstream that is neither HTTPS nor loopback; a locked
vault; a reference to a missing item or field, or to an empty value or one
with a line break (the alias is named, never a value); a `cmd` that cannot be
started.

Limits: the proxy holds the values in memory while it runs. Any process that
holds the throwaway token can use the credential through the proxy until it
stops. The proxy does not read the answers: an upstream that sends a request
header back in its answer shows the credential to the client, so declare only
upstreams that do not echo headers. Whoever holds the token can call any
method and path under the upstream's base path: if that API can show or
rotate keys, so can the client. The client talks to the proxy in plain HTTP on
loopback. It speaks HTTP to declared upstreams only and does not intercept TLS
to other hosts. It was tried on 23 December 2026 against two public HTTPS
services, with a streamed answer and a WebSocket upgrade; the log line of an
upgraded connection shows status 0. The [threat model](threat-model.md)
says more.

## Items this client cannot read

The SSH agent, the credential helper and the proxy work on the readable items
and warn about an unreadable one as the other commands do (see the paragraph
under the command table).

## Migrations

Use synthetic data first. Keep the source until the destination has been verified.

```sh
kf import -preview -format bitwarden-json source.json
kf import -confirm RECEIPT -format bitwarden-json source.json
kf export -format portable -encrypt -o vault.age
kf import -preview -format portable vault.age
```

Replace RECEIPT with the confirmation printed on stderr. A preview authenticates
and reads the whole vault without writing items or files. It lists source
positions, conversion status, loss codes and attachment counts. If the file
or destination changes before confirmation, preview again. A direct import
without either flag still applies immediately. A partial write can leave
unreferenced encrypted files. Retry the same import to reuse verified files
and skip matching records. Concurrent imports are not a transaction.

- `keyfold` keeps native projects and item metadata. Ordinary JSON omits files.
- `portable` is an age-encrypted v1 JSON manifest of active items, projects
  and attachment bytes. Each reference is checked for size and SHA-256.
  It is a migration format, not a server snapshot.
- `bitwarden-json` accepts individual plaintext and password-protected
  exports. Enter the export passphrase at the terminal. Account-bound exports
  require the original Bitwarden account. PBKDF2 accepts 5,000 to 2,000,000
  rounds. Argon2id accepts 2 to 10 rounds, 16 to 256 MiB and 1 to 16 lanes.
  Login, note, SSH key, card, identity, folder, favorite, hidden field, TOTP
  and up to 20 history entries are supported. URI match numbers are stored as
  indexed custom fields. Only portable ES256 PKCS#8 credentials are mapped.
  Display names, unsupported credentials and truncated histories are reported.
  Keep native exports for complete classification and projects.
- `bitwarden-zip` expects individual `data.json` and
  `attachments/<sanitized item name>/<filename>`. Ambiguous associations
  and missing declared files fail before writes. Without file metadata only
  the names and files present in the ZIP can be verified.
- `1password-1pux` reads vault names, tags, logins, notes, supported cards,
  identities, tokens, SSH keys, password history and referenced documents
  in `files/<documentId>__<fileName>`. Trashed and unsupported entries are
  skipped separately. Missing documents or unsupported section fields
  produce partial records.
- `keepass-xml` reads KeePass 2 XML up to 32 MiB with nested groups, notes,
  passwords, usernames, URLs, otp and custom fields. History and binaries
  are reported as omitted. Encrypted KDBX and protected XML values are refused.
- `csv` reads Chrome, Firefox, Bitwarden and 1Password column aliases.

ZIP and portable imports operate in memory. Allow at most 96 MiB per file
and 128 MiB of file data in total. Cards, archived records and records requiring a new password prompt
use item format v6. Upgrade older clients before editing or exporting
these records. Other items keep their original supported formats.

## Household commands

`kf family status` shows the current account ID, membership, invitations,
available collections, access, account IDs and item IDs. Verify the IDs
privately. A change without confirmation previews the household state.
Repeat the command with `--confirm REVISION` after checking the recipients.
A concurrent household change invalidates that revision.

| Command after `kf family` | Effect when confirmed |
|---|---|
| `invite ACCOUNT`, `revoke ACCOUNT`, `accept` | Invite an enrolled account, revoke a pending invitation, or join. |
| `remove ACCOUNT`, `leave` | Remove membership or leave the household. |
| `transfer ACCOUNT`, `accept-transfer` | Propose ownership transfer and accept it from the named account. |
| `role ACCOUNT admin`, `role ACCOUNT member` | Change a member's role. |
| `group-add GROUP ACCOUNT`, `group-remove GROUP ACCOUNT` | Use a 32-character lowercase hexadecimal group ID. |
| `create` | Create a collection and print its ID. |
| `grant COLLECTION TARGET ACCESS` | Set view, edit, deny or inherit for a member or group. |
| `put COLLECTION ITEM LOCAL_NAME` | Copy the current private item to a new 32-character lowercase hexadecimal item ID or replace that shared ID. |
| `delete COLLECTION ITEM` | Permanently remove a shared copy without touching the personal record. |

`kf family read COLLECTION ITEM` prints the decrypted shared record as JSON
to a pipe or redirected file only. It needs no confirmation. A shared copy
includes current secrets, custom fields and notes. Local classification,
SSH agent permission and password history stay private. Items with files,
passkeys, archive or password reprompt flags cannot be shared. Re-share
after membership changes to encrypt a copy for newly authorized members.
Removing access cannot erase copies a recipient kept. Private exports and
trash operate independently of household collections.
