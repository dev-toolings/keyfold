# Backup and restore

```sh
keyfold-server -data ./data -backup vault.tar     # every file of the vault, attachments included
keyfold-server -data ./new -restore vault.tar     # recreates the directory
```

`-backup` works while the server runs with read access to the data directory.
Use matching versions on a local filesystem that supports `flock`. The backup
holds a shared directory lock from the SQLite snapshot through the attachment
copy. Keyfold waits to publish, replace or delete attachment files until the
copy finishes. Record writes and transfers into temporary files can continue.
This cannot recover an already missing file or coordinate external writers.
Only a completed archive gets the requested name and mode `0600`. A killed
capture may leave a `.partial` file. Retry with an unused name.

`-backup -` writes the archive to standard output and the log to standard
error, for a caller that cannot reach the server's file system. The container
image has no shell, so a Compose backup stages nothing in the volume:

```sh
docker compose -f packaging/compose.yml exec -T vault \
    keyfold-server -data /data -backup - > vault.tar.partial &&
    chmod 600 vault.tar.partial && mv vault.tar.partial vault.tar
```

A failed backup leaves `vault.tar.partial` cut short: delete it. Keyfold
refuses to write the archive to a terminal, so keep `-T`.

`-restore` needs a missing or empty directory: it never writes over a vault. It
refuses an archive cut short, and a failed restore leaves nothing behind. It
also takes a layout 1 archive, which the next server start imports.

Items, attachments, deposits and catalogs remain encrypted. The plain tar
contains the TOTP secret in `keyfold.db` if enabled. Protect it like the vault.
For offsite storage, encrypt the entire archive as it is written. Keep the
independent recovery identity off the vault host.

```sh
keyfold-server -data ./data -backup vault.tar.age -backup-recipient-file recipient.txt
keyfold-server -data ./new -restore vault.tar.age -restore-identity-file identity.agekey
```

`kf export` is not a backup: it leaves attachments out.

## Scheduled backup

The [local systemd timer](../packaging/README.md#scheduled-backup) keeps 14 daily
archives by default. [Encrypted offsite recovery](../packaging/README.md#encrypted-offsite-recovery)
adds a private Cloudflare R2 destination, readback verification and a separate
freshness check on the recovery workstation. Enable it explicitly. An empty
bucket or a local timer alone provides no evidence of an offsite copy.

## Restore drill

Use a separate machine with `keyfold-server`, `kf`, and the built web UI
installed. For R2, follow the [encrypted restore instructions](../packaging/README.md#restore-from-r2)
instead of step 1. Unlock with the original master password and authenticator.

1. In a new shell, create a private working directory. For a timer backup,
   choose an archive in `/var/lib/private/keyfold-backups` and copy it as root.
   Replace the example filename with the archive you chose.

   ```sh
   umask 077
   drill=$(mktemp -d)
   archive="$drill/vault.tar"
   sudo install -m 600 -o "$USER" \
       /var/lib/private/keyfold-backups/keyfold-YYYYMMDDTHHMMSSZ.tar "$archive"
   ```

   If using a copy made off the machine, set `archive` to its path instead of
   running `sudo install`. Restore into the working directory.

   ```sh
   keyfold-server -data "$drill/vault" -restore "$archive"
   ```

2. If you no longer have the authenticator, disable TOTP on the restored copy
   before starting it.

   ```sh
   keyfold-server -data "$drill/vault" -disable-totp
   ```

3. Start the restored vault on loopback port 8718. Wait for the listening log.
   Use the path to your built web UI if it differs from the host install path.

   ```sh
   keyfold-server -listen 127.0.0.1:8718 -data "$drill/vault" -web /usr/local/share/keyfold/web &
   drill_pid=$!
   ```

4. Unlock the isolated copy. Keep the restored vault idle during verification.
   Use a separate CLI agent socket and compare the record count with an
   independent count for that generation.

   ```sh
   export XDG_RUNTIME_DIR="$drill"
   export KEYFOLD_SERVER=http://127.0.0.1:8718
   kf unlock
   kf verify
   ```

   `verify` reads each record, including projects, then decrypts each referenced
   attachment once and compares its size and SHA-256. It prints aggregate
   counts. Unreferenced files are reported separately. An incomplete inventory
   or a missing, damaged or conflicting reference gives exit 3. Exit 0 means
   all checks passed, 1 means the session or output failed, and 2 means invalid
   arguments. A record absent from both the archive and its inventory can only
   be detected by comparison with an independent reference.

5. Open `http://127.0.0.1:8718` in a private browser window and unlock. If TOTP
   is enabled, wait for a fresh code after the CLI unlock. Open an item with
   an attachment, download one from the item sheet, and open the downloaded
   file to check its contents. Delete that downloaded copy and close the window.

6. Lock the CLI agent, stop the drill server, and remove the restored copy.

   ```sh
   kf lock
   kill "$drill_pid"
   wait "$drill_pid"
   rm -rf "$drill"
   exit
   ```
