# Use one restricted session for API, CLI and MCP tools

The owner runs a broker outside the agent runtime. It checks each request
against a local profile, resolves the vault reference and returns only the
configured fields or an operation status. No remote Keyfold server change is
needed. The owner process and any programs it invokes must be trusted.

## Let agents work without you

On Linux with systemd 256 or later, the owner can allow chosen vault items
once, in a trusted terminal:

```sh
kf agent grant "panel prod" github.token
```

The command always asks for the master password (and the TOTP code if
enabled), even when the vault is already unlocked. An agent with a terminal
cannot extend its own access. From then on, any agent of this user account
runs commands with these items, without `kf unlock`, also after a restart:

```sh
kf agent grants
kf agent exec -env "PASSWORD=kf://panel prod/value" -env "CODE=kf://panel prod/totp" -- ./login.sh
```

`exec` accepts only granted items and returns the exit code of the command.
It replaces the values in the output by `[keyfold]`, so they do not end up in
a transcript by accident. Remove an access with `kf agent ungrant ITEM`.
`kf lock` does not remove it. After you change an item in the vault, grant it
again: a grant is a copy of the item, without its former values.

**What this does not protect.** A grant trusts every program of your user
account. A command chosen by an agent can send the value elsewhere or encode
it in a way the masking does not know. An agent misled by a web page or an
issue can do it too. Grant the items your agents need, never the whole vault,
and prefer credentials you can revoke. The copy is encrypted for this user on
this machine: a backup or another machine cannot read it. For an agent you do
not trust with a value, use a restricted session below.

## Connect a local project

With an existing vault, configure `KEYFOLD_SERVER` once for the CLI and
your MCP client. Open the directory containing an existing private
`.env` or `.env.*` file in the trusted owner terminal and run

```sh
kf init
```

Choose up to 20 variable names or numbers. When multiple files qualify,
select the destination for new bindings in each directory. A saved binding
keeps its exact file. If you remove it, delivery fails without creating
a replacement or switching to a sibling file. Use `kf project unlink KEY`
before selecting a different file for that variable. Compose variables stay
in the directory of their declaration. If the vault is locked, enter
your password and, if enabled, your TOTP code at the terminal prompts.
This authentication stays in the foreground process. Enter a vault item
name or accept a unique suggestion. Check every mapping before confirming.
The [local file requirements](#deliver-one-local-variable) still apply.

Only the private bindings persist, in the same profile as the optional
browser flow. The terminal returns immediately after setup. Nothing has
been written to the project. Each confirmed variable gets one attempt
within 20 minutes, shared between the CLI and MCP. A failed write consumes
that variable's approval. Repeat `kf init` to authorize another delivery.

```sh
kf agent permissions
kf agent deliver STRIPE_SECRET_KEY
```

An MCP client configured to run `kf mcp -agent` in the same directory
can already be connected. Use `search` after approval, then `execute`:

```js
return kf.deliver({name: "env.STRIPE_SECRET_KEY"})
```

The CLI and MCP resolve the same folder and server. A mounted
`KF_AGENT_SOCKET` always takes priority. Neither client searches parent
directories. Run `kf agent revoke` here to end this session or `kf lock`
to revoke all folder sessions for this server. The helper holds the
selected values and their rotation history in memory. A vault edit does
not update this snapshot. Revoke and run `kf init` again after rotation.

**Isolate the agent.** Keep its shell and tools away from the destination,
the vault and the application loading the file. A Git ignore rule alone
does not prevent reads. On Linux with Bubblewrap, the owner can start
an isolated headless client using `kf agent run -- PROGRAM`, for example
`kf agent run -- kf mcp -agent` after setup. This isolates only that
process. Other tools of the coding agent need their own isolation.

### Optional browser setup

For approval at the time of each request, use the browser flow instead.

```sh
export KEYFOLD_SERVER=https://vault.example.com
kf project init
```

Replace the example origin with your own. The AI page also shows the
command for its origin. Open the link printed by the CLI in your browser.
It carries the project label, variable names, relative destinations and a
revision in the URL fragment. Keep the link private. The CLI does not open
the real `.env` files, execute project code or contact the vault during detection.

The browser flow walks up to an existing folder profile or a project marker
(`.git`, `composer.json`, `package.json`, `go.mod` or `.env.example`).
It suggests credential names from `.env.example`, Symfony `%env(...)%`
references in `config/services.yaml` and direct Compose substitutions in
root `compose.yaml`, `compose.yml`, `docker-compose.yaml`, `docker-compose.yml`
or `@docker/local/compose.dev.yaml`. For example, a Compose assignment
`TOOLBOX_API_KEY: ${CORE_TOOLBOX_API_KEY}` in that last file selects
`CORE_TOOLBOX_API_KEY` in `@docker/local/.env`. These are suggestions from
simple declarations. Inspect the destination and check the application's
actual environment precedence. Use a [manual rule](#deliver-one-local-variable)
for an unsupported layout.

The browser shows the first eligible file in name order in each directory.
Use `kf init` in your terminal to choose a different file.
In the AI page, select a variable and a local vault item. Add each binding
you want, review the list and copy the link command. In the same project,
run `kf unlock` if needed and execute that command. The CLI checks the
current project, server and detected variables again. You can also link
an item by name from the owner terminal.

```sh
kf project link stripe.dev STRIPE_SECRET_KEY
kf project status
kf project serve
```

The profile is private to this checkout and server, under
`keyfold/projects` in the user's configuration directory. It contains
names and paths only. Linking grants no write by itself. Each session
lasts up to 20 minutes or 20 calls. The [local file requirements](#deliver-one-local-variable)
apply at delivery.

Follow the [socket isolation instructions](#2-connect-an-existing-agent-runtime)
using the session socket printed by `kf project serve`. The console runs
in the same owner terminal. The agent can request
`kf agent deliver env.STRIPE_SECRET_KEY` or
`kf.deliver({name: "env.STRIPE_SECRET_KEY"})` through MCP.
Type `refresh`, inspect the item, absolute path and variable, then enter
`approve ID` or `deny ID`. The agent repeats the call after approval.
Use `quit` to end the session. For an isolated headless command, use
`kf project run -- PROGRAM` and approve in `kf agent console ID` separately.

Use `kf project unlink STRIPE_SECRET_KEY` to remove a binding before
reassigning it. Profile changes invalidate an active session on its next
check. Removing a binding leaves an already delivered value in place.

## 1. Prepare an owner profile

On the AI page, create a restricted profile for exact HTTPS GET requests or
fixed MCP calls. For catalog-enabled rules, [review the catalog](#review-the-catalog)
after unlocking and before starting a session.
Enter vault item names only. Download the JSON into an owner-only directory.
For other operations, start from the [three-service example](agent-profile.example.json)
and replace all demonstration hosts, references and targets before use.
The example selects a GitHub pull request, the status of an OpenTrack issue
and the number of nonempty lines in one Encephalon recall response. A count
does not establish that the text contains useful results.

Keep the profile in a directory your agent cannot read or modify. Check its
origins, commands and field names, then run in the owner's terminal:

```sh
chmod 600 agent-profile.json
kf unlock
kf agent run -profile agent-profile.json -- kf agent permissions
```

This last command creates a single-use environment for the duration of the
command. It prints the public operations and exits. On Linux it requires
`/usr/bin/bwrap` with working user namespaces. It starts with an empty
`/work`, system binaries and libraries, `kf`, a private network namespace
and the session socket. Host home, repository, host network and interactive
terminal input are unavailable. Use a command in the system path or an
absolute path to a standalone executable. Piped stdin is supported. Never
pipe a secret into a client. Failure to isolate stops the launch.

### Review the catalog

The private profile is the integration registry. Give each service a distinct
name and use the same origin and authentication for all its monitored rules.
From the owner terminal, with the same server URL as the broker, run:

```sh
kf mcp validate -profile agent-profile.json
kf mcp list -profile agent-profile.json
kf mcp diff -profile agent-profile.json > report.json
```

Validation checks local bindings. List prints the names of monitored services.
Diff, status and sync fetch the current definitions. Inspect the JSON locally
or open it in Integrations on the AI page. Check the provider's changes against
your trusted profile before approving. The report lists names and changes,
not the provider's full schemas or descriptions. Treat names as untrusted.
Replace REVISION with the exact digest from the reviewed report:

```sh
kf mcp sync -profile agent-profile.json -approve REVISION
kf mcp status -profile agent-profile.json
```

Approval performs a fresh lookup and refuses a stale revision or unavailable
service. It stores names and definition digests in a private file under
`keyfold/catalogs` in the user's configuration directory, keyed by server
and profile name. The limit is 1 MiB per approved catalog. Use unique profile
names. A later approval replaces that profile's baseline. Sync without
`-approve` makes no permission change. No discovered tool can run without a
local rule. One-time approvals remain separate.

Choose a discovery mode in each monitored rule:

| Catalog | Binding |
|---|---|
| `"catalog":"mcp"` | Select a declared MCP tool with fixed arguments. The web form sets this for new MCP rules. |
| `"catalog":"opentrack"` | Set `tool` to `execute` and `member` to the exact operation, for example `get_issue`. |
| `"catalog":"encephalon"` | Set `tool` to `execute` and `member` to a name such as `brain.recall`. |
| `"catalog":"openapi"` | Use an API rule and a same-origin `specPath` such as `/openapi.json`. Set `member` to the matching path template for parameterized routes. |

Code Mode discovery calls only the configured provider's search tool.
Review the entire fixed script yourself. The declared member is a monitored
dependency, not a parser or a sandbox for arbitrary code. OpenAPI accepts
JSON 3.0 and 3.1 and never follows external references. A shared definition
change can suspend every binding for the API. Omit `catalog` to keep the
original fixed rules without live discovery. A profile containing only
explicit `"public":true` API or MCP rules needs no vault unlock. Those rules
reject credential references, headers, prefixes and GitHub App settings.
Use session revocation to stop public access.

The broker monitors MCP notifications when supported and refreshes once
per minute as a fallback. Before a monitored dispatch it checks the live
contract again. Missing, changed or unavailable definitions suspend the
operation. The owner can approve a changed definition for an existing rule
without restarting the agent. Editing the profile itself requires a new
session. The provider remains trusted to implement the declared behavior.

## 2. Connect an existing agent runtime

For a coding agent that needs its own project files or model connection,
provide those in a separate trusted sandbox configuration. In the owner
terminal start one session per agent, leaving this process running:

```sh
kf agent serve -profile agent-profile.json
```

The first JSON line contains `id` and `socket`. Mount **only that socket**
at `/run/session.sock` inside the isolated runtime, with a matching UID for
the 0600 socket. Never mount its parent directory. Do not share the owner's
environment, home, process namespace, privileged container controls, CLI
configuration, unlock socket or owner socket. The agent must have no access
to a program or target that can reveal the provider credential. A same-user
shell on the owner host defeats isolation.

Install a matching version of `kf` inside the runtime. Register one stdio
MCP server there, for example in a Codex TOML configuration:

```toml
[mcp_servers.keyfold]
command = "kf"
args = ["mcp", "-agent"]

[mcp_servers.keyfold.env]
KF_AGENT_SOCKET = "/run/session.sock"
```

Other clients can use the same command, arguments and environment. Remove
direct provider credentials and separate registrations from the isolated
client once their required operations are available. An upstream MCP server
must still exist for a rule of kind `mcp`. Direct HTTP rules need only an API.
Keep deposit mode for depositing data. The unrestricted CLI and proxy retain
their existing behavior and must stay outside the isolated client.

## 3. Discover and use operations

For a shell inside that runtime:

```sh
export KF_AGENT_SOCKET=/run/session.sock
kf agent services
kf agent permissions
kf api github GET /repos/example/project/pulls/42
kf agent invoke opentrack.issue
```

MCP exposes `search` for function signatures and `execute` for scripts.
For example, the following script uses the three-service profile:

```js
return {
  pull: kf.request({service: "github", method: "GET", path: "/repos/example/project/pulls/42"}),
  issue: kf.invoke({name: "opentrack.issue"}),
  memory: kf.invoke({name: "encephalon.recall"})
};
```

`kf.session()` and `kf.permissions()` show the session and its public
operations. `kf.services()` lists services. `kf.call({service, tool, arguments})`
must match the exact MCP binding. Use `kf.invoke({name})` to avoid repeating
a fixed script. `kf.requestAccess({name})` requests a decision on an existing
approval rule. `kf.deliver({name})` accepts only a delivery rule. No function
can grant a new permission. Missing sockets, refused operations and upstream
failures produce an error. CLI failures exit nonzero.

### Deliver one local variable

The owner can allow an isolated agent to set one variable in a trusted
application's local `.env`. Keep that directory outside the agent's mounts.
The application and its launch scripts must also be outside the agent's
control while they use the secret. See the [isolation limits](threat-model.md#an-isolated-client-with-one-restricted-session).

Save a private profile on the owner host. Replace the example item and
absolute path with the ones for your application.

```json
{
  "name": "local-app",
  "ttlSeconds": 1200,
  "maxCalls": 20,
  "rules": [{
    "name": "configure-api",
    "service": "app",
    "kind": "deliver",
    "approval": true,
    "item": "app.dev",
    "key": "API_KEY",
    "localEnv": "/srv/private/app/.env"
  }]
}
```

Use an existing directory you own, with no group or other write access.
Use the real path without symbolic links. An existing file such as `.env`,
`.env.local` or `.env.development.local` must be a regular file you own
with mode `0600` and no other hard links. It can be empty. Each suffix
component may contain ASCII letters, digits, underscores and hyphens.
Keyfold excludes `example`, `sample`, `template`, `dist` and `bak` components.
The filesystem must support atomic file exchange so a removed file cannot
be recreated during a write. The input and result are limited to
1 MiB. Choose a single-line token, login or SSH passphrase with environment
`local` or no environment. No SSH or `sources.json` entry is needed.

Validate with `kf mcp validate -profile agent-profile.json` before opening
the [restricted session](#2-connect-an-existing-agent-runtime). An older
owner CLI rejects the unknown field. Upgrade it before using this profile.
The isolated client can use `kf agent deliver configure-api` on the CLI.
In an MCP session, it sends the following script to `execute`.

```js
return kf.deliver({name: "configure-api"});
```

On `pending`, the owner checks the item, path and variable in
`kf agent console ID` and [approves once](#4-approve-once-or-revoke).
The agent repeats the call in the same session. Only this call writes.
The result contains just `status`, either `added`, `updated` or `unchanged`.
Keyfold fills an empty variable or adds a missing one, and replaces a
nonempty value only if the item's history contains it. An unknown value,
duplicate target, ambiguous syntax or unsupported encoding stops the write.
Keep other writers away during delivery. Revocation leaves the file in place.

## 4. Approve once or revoke

An operation that needs confirmation returns `{"status":"pending","id":"..."}`.
Nothing has run yet. Use a separate owner terminal with the same server URL:

```sh
kf agent sessions
kf agent console ID
kf agent logs ID
kf agent approve ID REQUEST
kf agent deny ID REQUEST
kf agent revoke ID
kf agent revoke --all
```

Replace ID with the session ID and REQUEST with the pending ID. These are
alternatives. Inspect the destination in the console or report first. After
approval, retry the same operation once. Denial clears the request. A later
attempt needs a new decision. Operations already dispatched may finish.
The last 128 activity events live in memory until the process exits.
A changed or unreadable profile invalidates the session on the next check.
Start a new session after edits. Changing the vault server, locking the
vault or ending the owner process requires a fresh setup for that session.

## Profile reference

- `name`, positive `ttlSeconds`, positive `maxCalls` and a nonempty `rules`
  array are required. The optional integer `budget` is measured in units
  assigned by the operator to each rule's `cost`. Zero budget disables cost
  accounting. This does not measure a provider's bill. Failed dispatched
  operations consume the allowance and any approval.
- Each rule has a unique `name`, a `service`, a `kind` and optional `approval`
  and `cost`. Names use ASCII letters, digits, dot, underscore and hyphen,
  start with a letter or digit and are at most 128 characters. Separate
  projects and environments with explicit bindings in distinct profiles.
  Never put secrets in metadata, scripts or arguments.
- For `api`, set `origin` without a path and an exact `method` and `path`.
  No query, fragment, encoded path, arbitrary header or request body is
  accepted from the agent. POST, PUT, PATCH and DELETE require approval.
- For `mcp`, set the full Streamable HTTP URL in `origin`, the exact `tool`
  and fixed public `arguments`. Require approval for sensitive tools.
  Verify that the server supports this transport and authentication method.
- Both remote kinds require a `kf://item/field` reference in `ref` and
  `fields` listing public top-level scalar results. HTTPS is required except
  on loopback IPs. The default is an Authorization bearer credential.
  A custom `header` defaults to no prefix. Set `prefix` for a literal prefix.
  The broker discards headers, refuses redirects and caps responses at 1 MiB.
  MCP accepts structured results or a single JSON object in one text block.
  Free text and nested selected fields fail. Keyfold's MCP script output
  limit remains 64 KiB.
- A delivery rule requires exactly one destination. Use
  [`localEnv`](#deliver-one-local-variable) locally. For SSH delivery use
  `{"name":"deliver-staging","service":"shuttle","kind":"deliver","approval":true,"target":"staging","key":"APP_TOKEN","item":"staging.app"}`.
  Declare the target with `push: true` in [sources.json](mcp.md). The existing
  push rules handle known previous values. Conflicts fail without overwrite.
  A successful result is added, updated or unchanged. Delivery does not deploy.
- See [owner-side adapters](agent-adapters.md) for trusted commands, GitHub
  App tokens, Shuttle, SSH and PostgreSQL. Read the [trust limits](threat-model.md#an-isolated-client-with-one-restricted-session)
  before allowing writes.

## Local checks

`go test -count=1 ./apps/cli ./internal/...` uses test vaults, local services
and fixtures. `go test -v ./internal/sandbox -run TestSessionOnly` reports a
skip when the host cannot isolate the process. These checks do not contact
your providers or prove that a particular deployment is isolated.

For an explicit public network check, run
`KEYFOLD_TEST_PUBLIC_MCP=1 go test -count=1 -run '^TestPublicCatalogLive$' -v ./apps/cli`.
It contacts DeepWiki for the public MCP Go SDK repository using a temporary
profile and configuration directory.
