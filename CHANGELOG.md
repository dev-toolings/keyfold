# Changelog

This changelog follows Keep a Changelog and uses Semantic Versioning.

## [Unreleased]

### Added

- `kf agent grant ITEM...` lets the agents of this user account use chosen
  items without `kf unlock`, also after a restart. The owner confirms once with
  the master password. Agents run `kf agent exec -env VAR=kf://item/field -- cmd`,
  which masks the values in the output. `kf agent grants` lists them and
  `kf agent ungrant ITEM` removes one. Linux with systemd 256 or later.
- The web UI installs as an app (PWA) and opens without a network. The browser
  keeps the UI files only, never vault data: the vault still needs its server.
- The installed app shows an Update button when a new version is ready, and
  reloads on it after confirmation. A browser tab does not show it.
- `make reset-password` sets a local demo vault's password back to the demo one
  and keeps its items.

### Fixed

- A project folder closed in the sidebar stays closed when another project is
  opened. It used to reopen on that click.
- `make reseed` accepts `y` or `reseed` at its confirmation, where it canceled
  unless `reset` was typed. It asks once, keeps the vault locked until the demo
  vault is written and says to run `make dev` again when it stopped it. `YES=1`
  answers for `make seed`, `make reset` and `make reseed` without a terminal.

## [0.1.1] - 2026-12-23

### Added

- `keyfold-server -probe` asks the server on the `-listen` address for the
  loopback alive probe and exits 0 or 1. It is the container health check.
- `keyfold-server -backup -` writes the archive to standard output and the log
  to standard error. It refuses a terminal.

### Changed

- The container image has no base system: it holds the two binaries, the CA
  bundle and the web UI. BusyBox and its `wget` are gone, and so is the shell,
  so `docker exec` runs only `keyfold-server` and `kf`. A Compose backup uses
  `-backup -` and no longer stages the archive in the `/data` volume.

## [0.1.0] - 2026-12-23

### Added

- Self-hosted Go vault server with a versioned HTTP API and manual backup and restore.
- React vault UI for logins, API tokens, notes, and SSH keys, with custom fields,
  attachments, restorable value history, live TOTP codes, and vault health checks.
- `kf` CLI for vault management, password and passphrase generation, secret references,
  environment injection, and config templating.
- Imports from Keyfold, Bitwarden JSON, 1Password 1pux, and CSV. Exports to Keyfold and
  Bitwarden JSON with optional passphrase encryption.
- `kf mcp` over standard input and output with two tools, `search` and `execute`:
  the agent's JavaScript lists items, generates secrets, imports declared env files
  and reports vault health without returning secret values or notes. Deposit mode
  serves the same two tools.
- Static product site in French and English.
- Loopback-only `GET /api/v1/alive` probe without a session or rate limit.
- Build version reporting through `keyfold-server -version`, `kf version`, MCP
  server metadata and `GET /api/v1/health`.
- Container image, Compose example with Caddy and a systemd unit.
- Tag-triggered release workflow for binary archives, checksums and container images.
- `kf move` files items under a project and an environment without touching
  their values, and creates a missing project as the web UI does.
- `kf ssh-agent` serves the SSH key items allowed for the agent to `ssh`, with
  no key file on disk. Keys are read on each request, so `kf lock` stops it.
  `-add`, `-remove` and `-list` choose which keys it serves.
  `kf set -kind ssh-key` stores a private key with its public key and
  fingerprint, so a key added from the command line can be served.
- `kf git-credential` is a git credential helper: `get` answers from the one
  login or token item whose address matches; `store` and `erase` change nothing.
- `kf proxy` forwards requests to the upstreams declared in `proxy.json` and
  adds the vault credential on the way out. The calling program holds a
  throwaway token only. `kf proxy -- cmd` runs a command with the local
  addresses and that token in its environment.
- The web UI is available in English and French. It follows the browser
  language (French when it comes first, else English) and Settings changes it
  without a reload.
- `docs/agents.md` shows how to register `kf mcp` in Claude Code, Codex and
  Grok Build (formerly Cursor), and `docs/threat-model.md` says what each actor
  can and cannot do.
- Fuzz targets for the four import formats, the `kf://` reference parser and
  the env file parser, run by `make fuzz`.

### Changed

- The server stores the vault in a SQLite database, `keyfold.db` (data layout 2);
  attachments stay one file each. Sessions live in it, keyed by the SHA-256 of
  their token, so a restart or a deployment no longer logs the web UI out. The
  first start imports a layout 1 directory in one transaction, and `-restore`
  still takes a layout 1 archive. A layout 1 server refuses the upgraded directory.
- The web UI stays unlocked for 7 days, across tabs and browser restarts: its
  session lives in an `HttpOnly`, `SameSite=Strict` cookie, state-changing
  requests carry `X-Keyfold-CSRF`, and the identity is kept in IndexedDB,
  encrypted with a non-extractable browser key. `kf` keeps its bearer token
  (15 minutes idle, 12 hours at most).
- The web login asks the owner's email (on a server with email setup) and the
  master password, then the TOTP code on a second screen.
- TOTP codes are typed in six boxes (shadcn InputOTP); a pasted or suggested
  code fills them all.
- `make reseed` replaces the local vault with the demo vault and prints its
  login; `make dev` gives the local server an owner email and keeps the UI on
  it even when `KEYFOLD_SERVER` points elsewhere.
- The server source moved from `apps/keyfold-server` to `apps/server`, and the
  CLI from `apps/kf` to `apps/cli`; the binaries keep their names,
  `keyfold-server` and `kf`. The API client of the Go clients is in
  `internal/client`, the MCP server `kf mcp` runs in `internal/mcp`.
- Daily systemd backup timer with local rotation, keeping up to 14 archives by default.
- The README is one screen of pitch, quickstart and install. The reference
  moved to one file per topic under `docs/`, which release archives now carry.
- The Go binaries are built with `-trimpath`, so a build no longer depends on
  its directory, and CI builds `kf` from two directories and compares them.

### Security

- Client-side age encryption for items and attachments using a hybrid
  post-quantum vault identity (ML-KEM-768 + X25519) wrapped with the master
  password using scrypt. Vaults and deposit keys made with an X25519 identity
  keep working, and `kf rekey` converts such a vault, resuming after an
  interruption.
- Private HTTPS access through a same-machine reverse proxy and declared hosts.
- Content Security Policy, frame and MIME-sniffing protections, no referrer,
  no API caching and HSTS on declared non-loopback hosts.
- Single-use install token for vault creation outside direct loopback access.
- Email setup: with `KEYFOLD_OWNER_EMAIL` and SMTP settings, a code emailed to
  the owner lets another device create the vault and turn TOTP on, without the
  install token or an SSH tunnel.
- Deposit mode for AI agents: `kf mcp -deposit` with a deposit key made in the
  web UI adds secrets and lists names without unlocking the vault, and cannot
  read a value. Deposits enter the vault when the owner opens it; a name that
  already holds another value waits for the owner's choice.
- One `kf` agent per server URL: a local and a remote vault can be unlocked at
  the same time, for example by two MCP servers.
- In-memory challenges expire after 60 seconds. Sessions expire after 15 minutes
  of inactivity or 12 hours from creation.
- Encrypted identity downloads outside direct loopback access require TOTP to be
  enabled. With TOTP on, a valid code or live session is required to download it.
- In-memory TOTP replay protection, per-client TOTP lockouts and per-IP limits
  on remote calls to session-free vault routes.
- Opt-in breach checks that send only the first five characters of each password's
  SHA-1 hash to the Have I Been Pwned range API.
- Each release archive and the container image carry a signed build provenance
  attestation, checked with `gh attestation verify`.
