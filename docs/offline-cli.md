# Read a vault offline with kf

Run `kf offline sync` on a trusted device while the server is available.
Use the same `-server` URL for every command. Enrollment asks for the master
password and the second factor when enabled. Each successful sync replaces
the snapshot for this server and OS user. If sync fails, the command reports
the failure and leaves the previous snapshot unchanged.

- `kf offline list` lists item names.
- `kf offline search example` filters names without regard to case.
- `kf offline read kf://example/password` accepts the same references as
  `kf read`. Redirect stdout to a trusted consumer. Terminal output is refused.
- `kf offline remove` removes the local snapshot without contacting the server.

Each read requires the master password used during the last sync and reports
the snapshot age on stderr. No unlock session survives the command. Regular
commands, grants and agents do not use the snapshot. Offline reads never
contact the server and never change the vault or the PWA queue.

The CLI stores an age passphrase-encrypted file under the user configuration
directory in `keyfold/offline`. It includes fields needed by `kf read`,
including TOTP seeds. It excludes archived items, attachments, history,
passkeys, SSH key material, the vault identity and session tokens.
The CLI refuses snapshots at 30 days or when the local clock predates sync.
This time limit is enforced by the CLI. A copied file can still be decrypted
with its password. Server-side revocation, password changes and item deletion
cannot erase an offline copy. Remove the file before giving up the device.
