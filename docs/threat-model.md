# Threat model

This page says what Keyfold protects, from whom, and where the protection
stops. The mechanisms are described in [Security](security.md). To report a
flaw, see the [security policy](../SECURITY.md).

Keyfold is a vault for one person. It was written by one maintainer and has had
no outside audit. Each statement below comes from the code or from the
documents it links to, so you can check it.

`kf ssh-agent`, `kf git-credential` and `kf proxy` are covered by Go tests
with test clients and test upstreams. On 23 December 2026 they were also tried
with OpenSSH 10.2, the git client and two public HTTPS services, a WebSocket
upgrade included. Other OpenSSH versions are not tried.

## What Keyfold protects

- Item values: passwords, tokens, notes, TOTP secrets of items, custom
  fields, SSH private keys and the 20 previous values of each item.
- Item names and the other fields of an item (identifier, addresses,
  project, environment, tags). The name is inside the encrypted file.
- Attachments, encrypted in the client like items.
- The vault identity: the age key that decrypts every item. It is a hybrid
  post-quantum key (ML-KEM-768 + X25519).
- The master password, which wraps the identity (age scrypt recipient).

The server never sees the master password, the identity, a value or a name.

What is not encrypted, and is known to the server and to anyone who reads its
data directory: how many items and attachments exist, their sizes, the TOTP
secret of the vault's second factor, the public key of the vault, the name,
the public key, the token hash and the creation date of each deposit key, the
date of each waiting deposit, and the SHA-256 of each session token with its
last use. The access log holds the client address and the path of each
request.

## The server and whoever reads its disk

This actor runs the server or reads and writes its data directory.

It can:

- Read every encrypted file and the facts listed above.
- Copy the encrypted identity and try master passwords offline. A new vault
  needs a master password of at least 16 characters. Offline guessing of a weak
  master password is outside the security policy's scope.
- Read the TOTP secret, stored in clear in `data/keyfold.db` (0600), and turn
  TOTP off with `keyfold-server -disable-totp`. TOTP does not protect a stolen
  disk or a copy of the data directory.
- Refuse to answer, delete items or attachments, or put back an older copy of
  the data.
- Add an item it encrypted itself, or replace an item by one it made. Items are
  encrypted to the vault's public key, which the server stores, and age does
  not sign. Keyfold does not detect this.
- Change the web UI files it serves (`-web`). The browser then runs its script
  on the vault origin: see [A script running on the web UI origin](#a-script-running-on-the-web-ui-origin).
  The `kf` CLI does not load code from the server.

It cannot:

- Decrypt an item, a name, an attachment or the identity without the master
  password.
- Make a deposit key encrypt for another vault key: the `KEYFOLD_DEPOSIT_KEY`
  value pins the vault's public key.
- Read a session token from the database: only its SHA-256 is kept.

Limits:

- Changing the master password wraps the same identity again. Items are not
  encrypted again, and an older copy of the data directory still opens with
  the old password. A copy taken before the change gives, with the old
  password, the key of the items written after it.
- A vault made with an X25519 key has no post-quantum protection until
  `kf rekey` converts it. After the conversion a file stays secret as long as
  one of the two algorithms holds. The conversion revokes the deposit keys and
  refuses to start while deposits wait for review.
- `kf verify` checks records and attachments against the vault's own inventory.
  A record absent from both the archive and its inventory can only be detected
  by comparison with an independent reference.
- An internal error is logged with its text, which can include file paths or
  operating system errors. Access logs leave out headers, bodies and query
  strings.

## A thief of a backup or of the data directory

A backup archive holds every file of the vault. Its thief can do what a reader
of the disk can do, without writing to the live vault.

It can:

- Try master passwords offline against the encrypted identity.
- Read the TOTP secret: the plain tar holds it in `keyfold.db` when TOTP is
  enabled. Protect the archive like the vault.
- See the name, the public key and the token hash of each deposit key, and
  hold the waiting deposits and the catalogs, still encrypted.

It cannot:

- Read items, attachments, deposits or catalogs: they remain encrypted in the
  archive.
- Read an archive written with `-backup-recipient-file` without the recovery
  identity. That option encrypts the whole archive as it is written, TOTP
  settings included.

Limits:

- A stolen copy stays openable with the master password it was made under,
  even after you change the password.
- The recovery identity must stay off the vault host. On the host it would let
  a reader of the disk open the offsite archives too.
- `kf export -plaintext` writes every value in clear, and an encrypted export
  is only as strong as its passphrase (16 characters at least). An export is
  not a backup: it leaves attachments out.

## A network attacker

This actor can reach the server's address or sit between a client and the
server. It has no session.

It can:

- Call the routes that need no session: status, init, identity retrieval,
  challenge and session. Each remote address has one budget of 60 calls per
  minute across them.
- Try TOTP codes when TOTP is on. The server rejects a time step already used,
  for all clients. Five wrong or replayed codes in a row lock TOTP checks for
  that client for 15 minutes, and failures expire 15 minutes after the last
  counted one.
- With a valid TOTP code, download the encrypted identity and try master
  passwords offline.
- Fill the table of rate-limited clients. The server tracks up to 1,024 remote
  clients and answers HTTP 429 with `Retry-After` to new remote clients while
  all slots have active limits. Direct loopback requests are exempt from the
  call limit and have a separate TOTP failure count and lockout.
- Create the vault before you do, on a server that is reachable and not yet
  initialized, if it has the install token from the server log or, with email
  setup, the code sent to the owner's mailbox. That code has 6 digits, is valid
  10 minutes, is used once and is dropped after 5 wrong tries.

It cannot:

- Download the encrypted identity while TOTP is off: the route answers only
  over a loopback connection to a loopback host without forwarding headers,
  and gives HTTP 403 to any other request, even with a live session.
- Open a session without the identity: a session token is obtained by
  decrypting a random challenge, which expires after 60 seconds.
- Reach the API or the web UI through a host name you did not declare: a
  `Host` that is neither loopback nor in `-allowed-hosts` gets HTTP 403.
- Make the browser act for it from another site: the session cookie is
  `HttpOnly` and `SameSite=Strict`, and a request that changes something must
  also carry `X-Keyfold-CSRF: 1`.
- Get `kf` to send a session token in clear over a network: `kf` refuses a URL
  that is neither loopback nor `https://`, and never follows a redirect.
- Learn the owner's email address from email setup: every request gets the
  same immediate empty answer, and any other address gets no email.

Limits:

- The server has no TLS of its own. It speaks plain HTTP on loopback, and a
  reverse proxy on the same machine provides HTTPS. Traffic between other
  devices and the proxy is protected by the proxy's TLS setup, not by Keyfold.
- A reverse proxy that sends a loopback `Host` with no forwarding headers
  makes Keyfold treat remote clients as local. They can then create the vault
  without an install token, bypass the per-client rate limits and retrieve the
  encrypted identity without TOTP. The proxy must keep the original `Host` and
  append the client address to `X-Forwarded-For`. Keyfold uses the last
  address of that header only when the proxy connects over loopback.
- TOTP is optional for direct local access: a loopback client can use the
  vault with TOTP off.
- The last accepted TOTP step is kept in memory. After a restart, a code can be
  accepted again if it is still within the accepted window. Challenges are
  kept in memory too and are lost on restart.
- A client that already holds the decrypted identity (the `kf` agent, an
  unlocked browser tab) can answer a challenge and start a new session without
  a code. An unlocked remote client can turn TOTP off with a valid code.
- The web UI's session lives 7 days with no idle limit. A `kf` token expires
  after 15 minutes of inactivity or 12 hours. Sessions survive a server
  restart.
- The breach check is off by default. Once allowed in Settings, it sends the
  first 5 characters of each password's SHA-1 to the Have I Been Pwned range
  API. It is the only external connection the web UI's policy allows.

## Another local process or user on the client machine

The client machine is where you run `kf` or the browser.

Another user of the machine cannot:

- Reach the `kf` agent: it serves the identity on a `0600` socket in a `0700`
  directory. The identity reaches the agent through a pipe, never through
  argv or the environment.
- Read what `kf` writes: `kf inject -o` and `kf export -o` files are `0600`,
  and `kf run` passes secrets in the environment of the command, never in argv
  or on disk.
- Choose what `kf` reads or calls: `sources.json` and `proxy.json` are refused
  when group or others can write them. The rule is written in two places,
  `internal/mcp/import.go` and `internal/proxy`.

A process of your own user, or root, can:

- Ask the `kf` agent for the identity while the vault is unlocked, and then
  read every item. The agent exits after its TTL or on `kf lock`.
- Run `kf get`, `kf read`, `kf run`, `kf export` or `kf rm` while the vault is
  unlocked.
- Read the clipboard. The web UI tries to clear a copied secret after 30 s.
- Edit `sources.json` and `proxy.json`: the permission rule only stops other
  users.
- Read the deposit key that an agent tool keeps in clear in its config file
  (see [where each tool stores it](agents.md#deposit-mode)).

Limits:

- An already compromised machine, or an attacker with access to an unlocked
  session, is outside the security policy's scope. Keyfold does not protect an
  unlocked vault from the user's own processes.
- `kf get` and `kf read` refuse to print on a terminal. They do print to a
  pipe, for any caller of your user.
- `kf git-credential get` gives the username and the value to the program that
  calls it, as `kf get` does. It refuses a terminal, and it answers nothing
  while the vault is locked.

## An AI agent holding a deposit key

This agent runs `kf mcp -deposit` with `KEYFOLD_SERVER` and
`KEYFOLD_DEPOSIT_KEY`. The vault is not unlocked for it. The same holds for
anyone who steals the key.

It can:

- Deposit new items: a generated secret, variables of an env file you declared
  in `sources.json`, or a local file it names. A deposit is 64 KiB at most, and
  a key holds 500 waiting deposits at most.
- Deposit a new version of an existing item with `replace: true`. You accept,
  keep both or refuse on the AI page.
- Read the catalog: names, kinds, projects and environments. Never a value, a
  note or a date.

It cannot:

- Decrypt an item or its own deposits: the deposit key opens the catalog only.
- Change or delete an item. A deposit waits outside the vault, and `kf get`,
  `kf run`, `kf inject` and every listing ignore it.
- Use `kf.pushEnv` or `kf.vaultHealth`: they are not offered with a deposit
  key.
- Reach files, the network or processes from its script: the interpreter sees
  `kf` and `console.log` only, stops a script after 30 seconds and caps its
  result and logs at 64 KiB.
- Point `kf.importEnv` at another host or file than the sources you declared.

Limits:

- A deposit with a new name becomes an item when you open the vault in the web
  UI, without a question. The holder of a key can so add items whose values it
  chose. The AI page names the key that made each deposit, as the server
  recorded it.
- The catalog names enter the model's conversation and its transcripts, like
  whatever a script returns.
- `kf.importFile` reads any local file your user can read (512 KiB at most)
  and deposits it. The result holds the name and kind only.
- The key is stored in clear by the agent tool. Revoking it on the AI page
  deletes its waiting deposits and its catalog. Backups hold the deposit keys,
  the waiting deposits and the catalogs.
- `kf rekey` revokes the deposit keys: they pin the old vault key.

## An isolated client with one restricted session

The [owner's broker](agent-access.md) for a profile uses the owner's vault
privileges. For `kf init` on an existing vault, the owner approves one
attempt per selected variable. The detached folder process receives the
approved values and their history through a private pipe. It holds them
in memory for up to 20 minutes and has no vault identity or login token.
Rotating or deleting an item does not invalidate this snapshot. Use
`kf agent revoke` in that directory or `kf lock` for the whole server.
Folder discovery selects a session and provides no process isolation.
The isolated runtime must have only the session socket. Keep the owner
socket, unlock socket, host processes, host configuration, local credentials,
approved executables and downstream secret files outside its reach. A
same-user process on the host still has the access described below.

Local delivery stores a plaintext value in the owner's `.env`. Mode `0600`
still permits the same user to read it. Isolate the whole agent, including
its shell, from that directory and the application consuming the file.
An agent that can change and run that application can make it disclose the
value. Revocation cannot withdraw a value already delivered. Rotate it at
the provider if access to the application or file was compromised.

Anyone with the mounted socket can exercise its full profile until revoked,
expired or exhausted. Approval authorizes one matching invocation in that
session. A second holder of the socket could consume it. Revocation stops
new calls. A dispatched operation or remote side effect may finish.
Only trust providers and selected response fields that are safe to disclose.
Filtering rejects a literal reflected credential but cannot detect a service
that encodes, splits or otherwise transforms it. Treat returned data as
untrusted input. The broker does not validate the intent of model output.

## An AI agent on a machine where the vault is unlocked

This agent runs as your user on a machine where `kf unlock` was run. Through
`kf mcp` it gets functions that return no value. Through a shell it is a
process of your user: the section on local processes applies in full.

Through `kf mcp` it can:

- List names, kinds, projects, environments and dates, and get the health
  indicators as item names. These enter the model's conversation.
- Create items, and import declared env files and local files.
- Write vault values into the env file of a source you declared with
  `"push": true`. With `overwrite`, the replaced file value goes to the item's
  history.

Through `kf mcp` it cannot read a value or a note, and cannot delete: no
function does it. A value written in a script would enter the conversation,
which is why the functions take names and paths only.

With a shell it can:

- Run `kf get` or `kf export`, and read any value.
- Use `kf run`: the secret is in the environment of the command, and an agent
  that starts the command can print it.
- Use `kf ssh-agent` when it serves: sign with every key you allowed, as many
  times as it wants.
- Use `kf proxy` when it runs and the agent holds the throwaway token: call
  the declared upstreams with the real credential.

Limits of `kf ssh-agent`:

- While the vault is unlocked, it signs for any process of the same user and
  offers no prompt before a signature. The agent flag of the item is the only
  consent.
- Agent forwarding (`ssh -A`) extends that to the remote host: whoever controls
  that host can ask for signatures while the connection lasts.
- It serves only the items you allowed, holds no private key between two
  requests, and refuses to add or remove a key. After `kf lock` or the end of
  the unlock time, it lists no key and signs nothing.
- A signature request does not give the private key. A process that can run
  `kf get` gets it another way.

Limits of `kf proxy`:

- It holds the resolved values in memory while it runs. It erases them within
  10 seconds after the `kf` agent stops, then answers 503 until it is
  restarted. The erasure is best effort: the proxy wipes its own copies, but
  Go offers no way to wipe the items decrypted at start or the buffers of a
  request in flight, and a request accepted before the lock runs to its end.
- Whoever holds the token can call any method and path under the declared
  base path of the upstream. If that API can show, create or rotate keys, the
  client can do it too.
- A caller without the token learns which aliases are declared: an unknown
  alias answers 404, a declared one 401.
- The client talks to the proxy in plain HTTP on loopback. The proxy follows
  the `HTTPS_PROXY` settings of its environment to reach an upstream, inside a
  TLS tunnel.
- Any process that holds the throwaway token can use the credential through
  the proxy until it stops. The token is in the environment of the command
  started with `kf proxy -- cmd`, or printed on stdout without a command.
- An upstream that sends request headers back in its answer reveals the
  credential to the client. The proxy does not read or mask answers. Declare
  only upstreams that do not echo headers.
- It needs the vault unlocked on the machine, so it does not stop a process of
  your user from running `kf get`. It keeps the credential out of the
  command's environment and out of the proxy's own output: its log line holds
  the method, the alias, the status and the duration only.
- It reaches only the declared upstream of the alias, over HTTPS or on
  loopback, never follows a redirect, and refuses a path that leaves the
  upstream. It listens on loopback only.
- `proxy.json`, like `sources.json`, is refused when group or others can write
  it. A process of your user can still edit both.

## A script running on the web UI origin

This is a script that runs in your browser as part of the vault's pages: a flaw
in the UI, or web files changed on the server.

It can:

- Decrypt the identity while the browser is unlocked. A browser tab without offline
  access keeps the decrypted identity for 7 days in IndexedDB, encrypted with an AES-GCM key
  the browser made non extractable. The script cannot export that key, but it
  can use it.
- Read every item with that identity, and send requests with the session
  cookie and the `X-Keyfold-CSRF` header.

It cannot:

- Read the session token: the cookie is `HttpOnly`, and the web UI never sees
  it.
- Recover the default auto-unlock key from IndexedDB after locking, a
  session-expired response or cleanup of an expired session.

What makes such a script harder to run: the Content-Security-Policy allows
files from the server only and blocks inline scripts, with the breach check
API as the sole external connection. Responses also carry
`X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` and
`Referrer-Policy: no-referrer`. API responses carry `Cache-Control: no-store`,
and declared non-loopback hosts receive `Strict-Transport-Security`.

Limits:

- The policy allows inline styles.
- The browser profile holds no identity in clear, but other tabs and later
  browser runs can stay unlocked for 7 days without offline access.
- The installed app stores an encrypted copy automatically. Offline access
  removes the auto-unlock key. A script can still copy the
  password-wrapped identity, encrypted records and pending edits from
  IndexedDB. A local attacker can try passwords without a TOTP code. The
  default copy has no time limit. Optional time limits depend on the device clock.
  Remote revocation cannot reach a disconnected device or erase a stolen copy.
  Browser storage eviction can destroy changes that have yet to sync.

## Outside this model

- Multiple users and vault sharing: Keyfold has one user.
- Content on the public product site.
- The security of the model provider and of the agent tool that hold the
  conversation.
