# Server

The server is Unix-only and tested on Linux. `kf` builds for Linux and macOS.

Follow the [self-hosting guide](https://keyfold.pulseview.app/en/self-hosting)
to install Keyfold, set up private or public HTTPS access, create the vault,
back it up and update it. [packaging/](../packaging/) contains the Compose and
Caddy setup, the systemd service and the backup timer. See the
[restore drill](backup.md#restore-drill) to check an archive before you need it.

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
check or a local watchdog. `keyfold-server -probe` sends that request to the
`-listen` address (through `127.0.0.1` when the address is on every interface)
and exits 0 on HTTP 200, 1 otherwise. The container image has no shell and no
HTTP client, so its health check runs that command on the default port 8717.

`make site-build` builds the public product site (`apps/site`: landing pages,
`llms.txt` and `llms-full.txt`, no vault) as static files into `apps/site/out`;
`make site-dev` starts its dev server. That is what keyfold.pulseview.app
serves. For UI
development, `apps/web/vite.config.ts` proxies `/api` to `127.0.0.1:8717`.

`make dev` starts the local server and the UI dev server on it, whatever
`KEYFOLD_SERVER` says (`make web-dev` alone follows it). The local server's
owner email is `DEV_EMAIL` (`demo@example.test` by default), so the web login
asks it. `make seed` fills an empty `DATA` directory with a demo vault and
prints its login: that email and the demo password. `make reseed` replaces an
existing local vault with that demo vault, and `make reset` only empties it.
Both ask first (`y` to continue, or `YES=1` without a terminal). If `make dev`
is using the vault, they stop it: run `make dev` again afterwards.
`make reset-password` sets the local vault's password back to the demo one and
keeps the items, while `make dev` runs. It needs the vault's key, which these
targets keep in clear beside the vault (`data.dev-key`, ignored by Git) while the
vault has the demo password: never put real secrets in it. `make` alone lists
every target.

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
                 server), sshagent (the SSH agent of kf ssh-agent), proxy
                 (the reverse proxy of kf proxy), transfer (import and
                 export formats), wordlist, kftest (test helpers)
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

## Active sessions

Settings groups browser logins when the browser presents a still-active cookie.
A new browser profile, a login after expiry and each bearer login appear
separately. These groups identify related sessions, not physical hardware.
Expired sessions are omitted. Older sessions keep their unknown login time.
Their idle policy distinguishes web sessions from CLI or API access. The optional
`browser` and `platform` fields show names reported at sign-in or on a later
authenticated request. These are display hints, not verified identities.
Session records store no raw User-Agent, IP address or device model. The labels
are removed with the session. Revoking a group or all other sessions
requires a fresh challenge bound to the calling session and selection. Settings
asks for the master password locally. The current session stays signed in.
Revocation denies the next server request but cannot erase disconnected copies.

## Chrome and Firefox extensions

By default no extension origin is trusted. For a trusted installation set
`KEYFOLD_EXTENSION_ORIGIN` or `-extension-origin` to `chrome-extension://` followed
by the exact 32-character ID shown in Chrome's extension manager, without a
trailing slash. For Firefox use the exact `moz-extension://` origin and its
profile-specific UUID instead. Restart the server after changing the value. Only one ID is
accepted. Remove the setting and restart to remove the exception. Also revoke
the extension session in Settings to invalidate an outstanding bearer token.

The extension must omit cookies and use the standard bearer login. Its browser
origin may read status, identity and items, request a challenge and a session,
save an item and lock. Authorization and second-factor requirements still apply.
Older servers may reject preflight or login. Upgrade and check the configured ID
before retrying. Never disable cross-origin protection. This browser policy does
not restrict what an independent non-browser bearer client can request.

See [private accounts](tenants.md) for the opt-in `-tenant` host mapping.

## Login recovery

With TOTP enabled, Settings accepts a fresh authenticator code to issue ten
single-use recovery codes. Record them privately when displayed. Generating
a new set replaces every earlier code. Enter one instead of the authenticator
code at login and another to disable the lost factor. A code is consumed when
the server returns the encrypted identity, even if the subsequent password
check fails. It never replaces the master password. Re-enroll immediately.
Active sessions stay open until revoked or expired. For operator recovery
and optional protection of the login factor at rest, see [factor keys](factor.md).

For optional email aliases, `KEYFOLD_ALIAS_PROVIDERS` accepts `simplelogin`,
`addy` or both separated by a comma. This allows connections only to the
corresponding application API origins. Unknown entries have no effect.
For Safari extensions use the exact `safari-web-extension://` origin and
lowercase UUID. No browser origin is enabled by default.
