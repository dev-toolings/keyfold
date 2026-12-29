# Connect an AI agent

`kf mcp` is an MCP server on stdin/stdout. It gives an agent two tools,
`search` and `execute`, described in [MCP server for AI agents](mcp.md). This
page shows how to register it in Claude Code, Codex and Grok Build (the
editor named Cursor until 30 November 2026).

For a local `.env` file, the owner runs [`kf init`](agent-access.md#connect-a-local-project)
in the target directory. A restricted MCP client started there with
`kf mcp -agent` can use `kf.deliver({name: "env.STRIPE_SECRET_KEY"})` once
the owner approves that variable. Keep the agent's other tools and shell
isolated from the file and application.

For access to other services, use [restricted sessions](agent-access.md).
An isolated client runs `kf mcp -agent` with only its session socket.
The owner configures the providers once and approves sensitive operations.

For vault maintenance there are two other modes. Start with deposit mode
when the client only needs to add items.

## What the agent can do in each vault maintenance mode

| | Deposit mode: `kf mcp -deposit` | Unlocked mode: `kf mcp` |
|---|---|---|
| What it needs | `KEYFOLD_SERVER` and `KEYFOLD_DEPOSIT_KEY`. No `kf unlock`. | `kf unlock` on the same machine, for the same server URL. |
| List items | Names, kinds, projects and environments, from a catalog the web UI encrypts for the key. Never a value, a note or a date. | Name, kind, project, environment, creation and last modification dates. |
| Add an item | `kf.generateItem`, `kf.importEnv` and `kf.importFile` deposit it. It waits outside the vault until you open the web UI. | The same three functions create the item in the vault. `kf.generateItem` and `kf.importFile` refuse a name that already exists, and `kf.importEnv` leaves it alone (`conflict`). |
| Change an item | No. `kf.importFile` with `replace: true` deposits a new version that you accept or refuse on the AI page. | Only `kf.pushEnv` with `overwrite`: it adds the replaced file value to the item's history. |
| Write an env file | No: `kf.pushEnv` is not offered. | `kf.pushEnv`, to a source you declared with `"push": true`. |
| Vault health | No: `kf.vaultHealth` does not exist. | `kf.vaultHealth`, as item names. |
| Read a value or a note | No. The deposit key cannot decrypt any item. | No function returns one. See the limit below. |
| Delete | No. | No function deletes. |

Limit of unlocked mode: the MCP functions return no value, but the vault is
unlocked on that machine. An agent that can run shell commands as you can run
`kf get` or `kf run` there, like any process of your user. In deposit mode you
can leave the vault locked on that machine, and the key the agent holds opens
nothing.

A leaked deposit key lets its holder deposit items, which only enter the vault
through the review rules of [deposit mode](mcp.md#deposit-mode-no-unlock-no-read),
and read the names of the catalog. It never gives a value. Revoking the key on
the AI page deletes its waiting deposits and its catalog.

## Deposit mode

Create a deposit key first: open the web UI, go to the AI page and create a
key. The page shows the `KEYFOLD_DEPOSIT_KEY` value once (it starts with
`kfdep1`), with the Claude Code command. `KEYFOLD_SERVER` is the address of
your vault. An address that is not loopback must start with `https://`.

Every tool below starts `kf` itself. If it does not find `kf`, give the full
path of the binary in place of `kf`.

The key is stored in clear by each tool, in the file named below. A command
line that holds the key also stays in your shell history unless your shell is
set not to keep it.

### Claude Code

```sh
claude mcp add keyfold -s user -e KEYFOLD_SERVER=https://vault.example.com \
  -e KEYFOLD_DEPOSIT_KEY=kfdep1... -- kf mcp -deposit
```

Where the key is stored: with `-s user`, in `~/.claude.json`. Without `-s`
(local scope), in `~/.claude.json` too, under the path of the current project.
Do not use `-s project` for a deposit key: it writes `.mcp.json` at the root of
the project, a file meant to be committed.

Source: <https://code.claude.com/docs/en/mcp> ("Add a local stdio server" and
"MCP installation scopes"), read on 2026-12-23, and `claude mcp add --help`.

### Codex

```sh
codex mcp add keyfold --env KEYFOLD_SERVER=https://vault.example.com \
  --env KEYFOLD_DEPOSIT_KEY=kfdep1... -- kf mcp -deposit
```

Or edit `~/.codex/config.toml`:

```toml
[mcp_servers.keyfold]
command = "kf"
args = ["mcp", "-deposit"]

[mcp_servers.keyfold.env]
KEYFOLD_SERVER = "https://vault.example.com"
KEYFOLD_DEPOSIT_KEY = "kfdep1..."
```

Where the key is stored: in `~/.codex/config.toml`, where Codex keeps its MCP
configuration. A project can carry its own `.codex/config.toml` (trusted
projects only): do not put the key in a file you commit. To keep the key out
of `config.toml`, replace the `env` line of the key with
`env_vars = ["KEYFOLD_DEPOSIT_KEY"]` in the server table. Codex then forwards
the variable from its own environment, and the key lives where you set that
variable.

Source: <https://developers.openai.com/codex/mcp> ("Configure with the CLI"
and "Configure with config.toml"), read on 2026-12-23.

### Grok Build (formerly Cursor)

Edit `~/.cursor/mcp.json` (every project) or `.cursor/mcp.json` in one project:

```json
{
  "mcpServers": {
    "keyfold": {
      "type": "stdio",
      "command": "kf",
      "args": ["mcp", "-deposit"],
      "env": {
        "KEYFOLD_SERVER": "https://vault.example.com",
        "KEYFOLD_DEPOSIT_KEY": "kfdep1..."
      }
    }
  }
}
```

Where the key is stored: in that `mcp.json` file. Prefer `~/.cursor/mcp.json`,
because `.cursor/mcp.json` sits in the project and can be committed by
mistake. To keep the key out of the file, write
`"KEYFOLD_DEPOSIT_KEY": "${env:KEYFOLD_DEPOSIT_KEY}"`: the value then comes
from the environment the editor was started with.

Source: <https://cursor.com/docs/mcp>, read on 2026-12-23. On that day the
address redirected to <https://docs.grok.com/build/agents-window/mcp>, a page
that names the product "Grok Build" and keeps the `.cursor/mcp.json` and
`~/.cursor/mcp.json` file names. Its field table lists `type` as required for
a stdio server, while its own example leaves `type` out. The block above sets
it.

## Unlocked mode

Run `kf unlock` first, on the machine where the agent runs. `kf mcp` uses the
local `kf` agent of that server URL, so `KEYFOLD_SERVER` must be the address
you unlocked. Leave it out for a local vault on `http://127.0.0.1:8717`.
When the unlock time ends or after `kf lock`, the functions fail until you
unlock again. No secret is stored by the tool in this mode: the registration
holds the server address only.

### Claude Code

From the repository, after `make build`:

```sh
claude mcp add keyfold -- "$PWD/bin/kf" mcp
```

For a remote vault, with `kf` on your `PATH`:

```sh
claude mcp add keyfold -s user -e KEYFOLD_SERVER=https://vault.example.com -- kf mcp
```

### Codex

```sh
codex mcp add keyfold --env KEYFOLD_SERVER=https://vault.example.com -- kf mcp
```

```toml
[mcp_servers.keyfold]
command = "kf"
args = ["mcp"]

[mcp_servers.keyfold.env]
KEYFOLD_SERVER = "https://vault.example.com"
```

### Grok Build (formerly Cursor)

```json
{
  "mcpServers": {
    "keyfold": {
      "type": "stdio",
      "command": "kf",
      "args": ["mcp"],
      "env": {
        "KEYFOLD_SERVER": "https://vault.example.com"
      }
    }
  }
}
```

The sources and the read date are the same as in deposit mode.

## Let the agent call an API without the credential

`kf proxy -- <agent command>` starts the agent with a local address per
declared upstream and one throwaway token in its environment, and no vault
value:

```sh
kf proxy -- claude
```

A program the agent runs then calls the API at `$KF_PROXY_<ALIAS>` and sends
`$KF_PROXY_TOKEN` where the API key would go. The proxy puts the real
credential in its place on the way out. You declare the upstreams in
`proxy.json`: see [Credential proxy](cli.md#credential-proxy).

Limits: the proxy needs the vault unlocked on that machine while it runs, so
the limit of unlocked mode above applies. The proxy keeps the credential out of
the agent's environment and out of what its programs print. It does not stop a
process of your user from running `kf get`. Any process that holds the
throwaway token can use the credential through the proxy until it stops. An
upstream that sends request headers back in its answers shows the credential
to the agent. The [threat model](threat-model.md) lists these limits with the
others.
