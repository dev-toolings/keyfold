<p align="center">
  <img src="apps/web/public/brand/logo-tile.png" alt="Keyfold logo" width="96" height="96">
</p>

<h1 align="center">Keyfold</h1>

<p align="center">
  <strong>The developer's vault that an AI agent can fill but cannot read.</strong>
</p>

<p align="center">
  <a href="https://keyfold.pulseview.app">Website</a> ·
  <a href="docs/agents.md">Connect an agent</a> ·
  <a href="docs/cli.md">CLI</a> ·
  <a href="docs/threat-model.md">Threat model</a>
</p>

Keyfold is a self-hosted secrets vault for one person. It keeps passwords, API
tokens and SSH keys on your own server, encrypted with
[age](https://age-encryption.org) before they leave your machine.

An AI agent can add secrets to the vault and cannot read one back. With a
deposit key, `kf mcp -deposit` deposits new items, which enter the vault when
you open it. That key cannot decrypt any item: the agent sees item names, never a value.

The installed web app can read synchronized credentials when the server is
unreachable. This checkout also includes browser and desktop previews, mobile
client sources and opt-in support for separate accounts. These clients still
need testing on their target platforms before a release.

## Screenshots

| Dashboard | Vault |
|---|---|
| ![Dashboard: items to renew, reused and short passwords](docs/screenshots/dashboard.png) | ![Vault list with kinds, dates and health badges](docs/screenshots/vault.png) |
| **Item sheet** | **System health** |
| ![Login item with a live TOTP code](docs/screenshots/item.png) | ![Server, storage and vault indicators](docs/screenshots/health.png) |

The screenshots use a demo vault filled with fake items.

## What it does

A Go server stores encrypted vault items and attachments, a Go CLI (`kf`) passes
stored values to scripts, and a React web UI manages logins, API tokens, notes and
SSH keys. Each owner has a separate vault. The server speaks plain HTTP on loopback
by default. Other devices connect through a TLS reverse proxy on the same machine.

- Client-side encryption: every item is an age file encrypted to a hybrid
  post-quantum identity (ML-KEM-768 + X25519), itself wrapped with your master
  password (scrypt). The server never sees a value, a name or the master password.
- AI agents: `kf mcp` lets an agent list items, generate secrets, store local
  files (logins, notes, identities, SSH keys and passphrases), write values into
  declared env files for Shuttle and report vault health from a script, never
  returning a value. With a deposit key, `kf mcp -deposit` works without
  unlocking the vault and cannot read a value at all.
- [Restricted agent access](docs/agent-access.md) lets an isolated client
  use approved API routes, MCP tools and fixed commands through one
  `kf mcp -agent` registration. The owner controls the session in a separate
  terminal. Linux users can run a headless client with optional Bubblewrap.
- CLI for scripts: `kf read kf://name/field`, `kf run -env VAR=kf://... -- cmd`,
  `kf inject` for config templates, `kf generate`, `kf totp`.
- SSH, git and API calls: `kf ssh-agent` signs with SSH keys kept in the vault,
  `kf git-credential` answers git over HTTPS, and `kf proxy` adds a credential to
  the API calls of a program that never holds it.
- Web UI: full item sheets (identifier, addresses, live TOTP code, custom
  fields, attachments, history), a generator, a health dashboard. English and French.
- Preview imports from Bitwarden, 1Password, KeePass XML and CSV. The encrypted
  portable format also carries attachments.
- Remote login requires an enrolled second factor. A verified security key
  or a single-use recovery code can replace the authenticator code.

## Quickstart: let an agent deposit a secret

You need a running server with a vault ([docs/server.md](docs/server.md)) and
`kf` on your `PATH` (see [Install](#install)).

1. In the web UI, open the AI page and create a deposit key. The page shows the
   `KEYFOLD_DEPOSIT_KEY` value once.
2. Register `kf mcp -deposit` in your agent. This is the Claude Code command;
   [docs/agents.md](docs/agents.md) has Codex and Grok Build (formerly Cursor), and says where each
   tool keeps the key.

   ```sh
   claude mcp add keyfold -s user -e KEYFOLD_SERVER=https://vault.example.com \
     -e KEYFOLD_DEPOSIT_KEY=kfdep1... -- kf mcp -deposit
   ```

3. Ask the agent to store a secret, for example an SSH key file. Its script
   calls `kf.importFile({path: "~/.ssh/vps2_deploy", name: "ssh.vps2_deploy", kind: "ssh-key"})`.
4. Open the vault in the web UI. A deposit with a new name becomes an item. One
   that would change an existing item waits on the AI page for your choice.

## Install

Build from source with Go 1.27.5 or later (`go.mod`):

```sh
git clone https://github.com/dev-toolings/keyfold.git && cd keyfold
go build -o bin/kf ./apps/cli
```

`make build` builds `bin/kf` and `bin/keyfold-server`. `make help` lists every command.

Each release on the [Releases page](https://github.com/dev-toolings/keyfold/releases)
carries one archive per platform, `keyfold_<tag>_<os>_<arch>.tar.gz` (Linux and
macOS, amd64 and arm64), and a `checksums.txt` file. If the page lists no
release, build from source. Download the archive and `checksums.txt` into one
directory, then check the archive before you open it:

```sh
sha256sum -c --ignore-missing checksums.txt
gh attestation verify keyfold_<tag>_linux_amd64.tar.gz --repo dev-toolings/keyfold
tar -xzf keyfold_<tag>_linux_amd64.tar.gz
```

The Linux archives hold `kf`, `keyfold-server`, the built web UI and `packaging/`.
The macOS archives hold `kf` without the server, which is Unix-only and tested on Linux.
To run the server, follow the [self-hosting guide](https://keyfold.pulseview.app/en/self-hosting).

## Documentation

- [Server](docs/server.md): flags, allowed hosts, logs, install token, email setup, repository layout.
- [CLI](docs/cli.md): every `kf` command, with the SSH agent, the git credential helper and the proxy.
- [Web UI](docs/web-ui.md): pages, item sheets, attachments, dashboard, item formats, data directory.
- [MCP server](docs/mcp.md): the `kf` functions an agent can call, and deposit mode.
- [Connect an AI agent](docs/agents.md): Claude Code, Codex and Grok Build (formerly Cursor).
- [Security](docs/security.md): second factor (TOTP) and security model.
- [Threat model](docs/threat-model.md): what each actor can and cannot do, and the known limits.
- [Backup and restore](docs/backup.md): archives, scheduled backup, restore drill.
- [packaging/](packaging/README.md): container, Compose example with Caddy, systemd units, offsite backup.
- [Tailscale setup](CONFIG-TAILSCALE.md), [security policy](SECURITY.md), [changelog](CHANGELOG.md).

## Not done

- Signed desktop and mobile distributions and verified browser store releases.
- TLS in the server itself. HTTPS is handled by the reverse proxy.

## Tests

`make check` runs every check. `go test ./...` runs the Go tests, and
`cd packages/vault-core && bun test` the TypeScript ones: statistics, generator, TOTP,
breach check, Go <-> TypeScript age interop. The web UI has no browser test suite: it is checked
by hand in a browser driven with Ghostchrome, against a local server on a throwaway data directory.

## License

Keyfold is licensed under [AGPL-3.0](LICENSE). If you run a modified Keyfold as
a network service, you must prominently offer the corresponding source code
of your modified version to its users.

## Credits

`kf generate -words` and the web generator use the EFF large wordlist by the
Electronic Frontier Foundation (<https://www.eff.org/dice>), under CC BY 3.0 US
(`internal/wordlist/eff_large_wordlist.txt`, copied in
`packages/vault-core/src/wordlist.ts`).
