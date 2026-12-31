# Security

This page describes the mechanisms. The [threat model](threat-model.md) lists
who can do what, and the [security policy](../SECURITY.md) says how to report a
vulnerability.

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
- By default the server reads its TOTP seed from `data/keyfold.db` (0600).
  To protect the seed separately from database copies, configure a
  [factor key](factor.md). Plan for recovery of both the key and the data.
- [Security keys](webauthn.md) and single-use recovery codes can satisfy the
  online second factor. Neither grants a decrypted session on its own.
  Keep recovery codes separately. When recovering from a lost phone, reserve
  one code to sign in and a second to disable the old factor. Enroll a new
  factor, replace the recovery codes and revoke the lost device's sessions.
- Phone lost: on the server machine, `keyfold-server -disable-totp -data ./data`.

Changing the master password re-wraps the same identity: items are not
re-encrypted, and an older copy of the data directory still opens with the old
password.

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
  the server only, the breach check API and explicitly enabled alias providers, inline
  styles allowed, inline scripts blocked), `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: no-referrer`. API responses also carry `Cache-Control: no-store`.
  Declared non-loopback hosts receive `Strict-Transport-Security`.
- The CLI agent receives the identity through a pipe, never argv or env, and
  serves it on a `0600` socket in a `0700` directory. It exits after its TTL or
  on `kf lock`.
- The web UI never sees its session token. A regular browser tab without
  offline access keeps the decrypted identity
  for 7 days in IndexedDB, encrypted with an AES-GCM key the browser made non
  extractable. An idle timer limits automatic restoration across tabs.
  Its default is 15 minutes. Locking the
  vault, a session-expired response or the end of the 7 days deletes both.
  The browser profile holds no identity in clear, but a script running on the
  vault origin can still use the key to decrypt it.
- The installed PWA automatically retains the password-wrapped identity and
  encrypted records after synchronization. A browser tab can opt in. This
  replaces seven-day automatic restoration with same-tab reloads during
  the current idle interval. The tab keeps the encrypted identity in
  sessionStorage, with the non-extractable AES-GCM key in IndexedDB. A
  script running in that tab can use both. A reload does not extend the
  idle interval. IndexedDB also holds item IDs, ETags, the
  public recipient, expiry metadata and any previously queued ciphertext.
  Locking clears the decrypted identity in memory and keeps the encrypted
  copy and server cookie. Logging out removes the copy and attempts to revoke
  the cookie. A rejected session suspends local unlock until online login.
  The default local copy has no time limit. A stolen copy allows password
  guessing even if a time limit was set. Install only on a trusted device.
- The optional item prompt requires the master password again in the web
  interface. The browser extension excludes marked entries from suggestions.
  This is a user interface safeguard. It adds no separate encryption layer
  and does not revoke CLI access, exported copies or existing agent grants.
- Device IDs group logins linked by a live browser session. They are not
  hardware identifiers. Revocation takes effect on the next authenticated
  request. It cannot erase a local copy while its device remains disconnected.

## Rebuilding a release binary

The Go binaries are built with `-trimpath` and without cgo, so the result does
not depend on the directory of the build. CI builds `kf` from two directories
on every push and fails when their SHA-256 differ.

To compare your own build with a release archive, build from a clean git clone
of the tag, with the Go version of `go.mod` and the flags of
`.github/workflows/release.yml`. Go writes the commit of the checkout into the
binary: a build from a source archive without `.git` gives another file. For
the same reason the binaries of the container image, which is built without
`.git`, differ from those of the release archives.

## Checking where a release was built

`checksums.txt` protects against a damaged download, not against a replaced
release. Each archive and the container image of a release also carry a signed
build provenance attestation, made by the release workflow with GitHub's
`actions/attest`: it states which repository, workflow and commit built the
file. Check it with a GitHub CLI that has the `attestation` command:

```sh
gh attestation verify keyfold_<tag>_linux_amd64.tar.gz --repo dev-toolings/keyfold
gh attestation verify oci://ghcr.io/dev-toolings/keyfold:<version> --repo dev-toolings/keyfold
```

The attestation proves that the file came out of this repository's release
workflow. It says nothing about the code itself, and a release made before
this step existed has none.
