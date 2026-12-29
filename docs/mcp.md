# MCP server for AI agents

`kf mcp` serves two tools on stdin/stdout across all three modes.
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

With `-agent`, the server connects only to the mounted `KF_AGENT_SOCKET`
or, when unset, the [folder session](agent-access.md#connect-a-local-project)
for the exact working directory and server. It can start before `kf init`.
It stays restricted when a session ends or the owner revokes access.
It exposes `kf.services`, `kf.permissions`, `kf.session`, `kf.invoke`,
`kf.request`, `kf.call`, `kf.requestAccess` and `kf.deliver`.
Use [`kf.deliver({name})`](agent-access.md#deliver-one-local-variable)
to request a single approved variable in a local or remote env file.
The owner binds the item, variable and destination. The vault operations
and the import example above are unavailable in this mode.
Each agent search reads the current permissions. It lists callable
`kf.invoke` examples using owner-defined operation names. Changes in an
[upstream catalog](agent-access.md#review-the-catalog) keep the two
outer protocol tools stable.

Without either flag, `kf mcp` starts in restricted mode when it finds a
mounted socket or a folder session at startup. Otherwise it uses the local
unlock agent. Use `kf mcp -agent` for a client that must always stay restricted.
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

[Connect an AI agent](agents.md) gives the registration for Codex and Grok Build (formerly Cursor)
too, in both modes.

## Deposit mode: no unlock, no read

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
