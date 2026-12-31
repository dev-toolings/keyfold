# Protecting the server login factor

The server must verify authenticator codes before a remote client has a vault
key. The optional factor key protects the login TOTP seed against disclosure
of the SQLite database or an archive alone. It does not protect a compromised
server process, a host administrator, a rollback, database modifications or
an attacker who also obtains the key. Item TOTP seeds remain in encrypted
items and do not use this key.

## Provisioning and recovery

Provision 32 random binary bytes through the operating system's credential
manager. Mount the private, regular file read-only for the service account,
outside all vault, export and web roots. Give the service the absolute path
via `-factor-key-file` or `KEYFOLD_FACTOR_KEY_FILE`. Never pass the key as an
argument, environment value or log field. Arrange independent recovery of the
credential and make it available before every unattended startup. In a shared
installation the same operator credential protects each independent record.

The first configured start wraps the current factor state with AES-256-GCM
using Go's random nonce AEAD. A disabled or unenrolled factor also carries a
protected marker. Missing, damaged or wrong key material prevents normal
startup. Hosts without a configured key still support existing unprotected
installations. Once protection is enabled, use a server version that supports
it. Older clients need no changes.

Prior database copies, filesystem snapshots and old SQLite pages may contain a
previous seed. Re-enroll after enabling protection and replace recovery codes.
Keep archives encrypted. Restore data into an isolated empty directory as in
[the recovery guide](backup.md). Supply the key corresponding to that archive
before startup. To rotate, mount the new key at the configured path and pass
the old path as `-previous-factor-key-file` for one start. Remove that option
after every account starts. A restart can resume a partial rotation. Retain
access to earlier keys only for the lifetime of corresponding archives.

Losing the credential requires local administrative recovery. The existing
offline `-disable-totp` command removes login factors, WebAuthn enrollment and
recovery codes. Keep the listener isolated, provision a new key and re-enroll
before exposing the vault. This procedure does not recover the master password
or revoke active sessions. Revoke other sessions after any recovery.
