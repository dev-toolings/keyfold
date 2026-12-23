# Deploying Keyfold

For a container deployment on a private network, `Dockerfile` builds the web UI
and both Go binaries into an image with no base system: no shell, and a health
check that runs `keyfold-server -probe`. `compose.yml` runs the vault with
Caddy, and `Caddyfile` configures HTTPS. Set `KEYFOLD_HOST` to a name of a DNS zone you control that
resolves to the host from your devices. Restrict access to TCP port 443 to the
private network.

Run from the repository root. If `make image` prints a tag other than `dev`, set
`VERSION` to that tag's version for Compose.

```sh
make image
KEYFOLD_HOST=vault.example.com docker compose -f packaging/compose.yml up -d
```

A name that points at a private address cannot pass Let's Encrypt's usual
challenges: Caddy proves it with the ACME DNS challenge instead. The stock
Caddy image has no DNS provider module, so build one, uncomment the `tls`
block of `Caddyfile`, and give Caddy an API token limited to DNS edits on the
zone. With Cloudflare, save this as `caddy-dns.Dockerfile`:

```dockerfile
FROM caddy:2.11.9-builder AS build
RUN xcaddy build --with github.com/caddy-dns/cloudflare
FROM caddy:2.11.9-alpine
COPY --from=build /usr/bin/caddy /usr/bin/caddy
```

```sh
docker build -t keyfold-caddy:dns -f caddy-dns.Dockerfile .
CADDY_IMAGE=keyfold-caddy:dns CF_API_TOKEN=... KEYFOLD_HOST=vault.example.com \
  docker compose -f packaging/compose.yml up -d
```

Keep the token out of the repository, for example in the shell environment or
a root-only env file. On a host installation, put the same module in Caddy and
the token in an `EnvironmentFile` of `caddy.service`.

For a host deployment, `keyfold.service` runs the server under systemd. Install
the binary at `/usr/local/bin/keyfold-server`, the built UI at
`/usr/local/share/keyfold/web`, and the unit at `/etc/systemd/system/keyfold.service`.
Replace `vault.example.com` in the unit with your HTTPS proxy's host name.
Point that proxy at `127.0.0.1:8717` and follow the
[reverse proxy requirements](#reverse-proxy-requirements).

```sh
sudo systemctl enable --now keyfold.service
```

On first start the server logs the install token you need to create the vault
from another device.

## Update a host installation

From a clone with `deploy/vault.mk` (excluded from Git) holding the ssh
destination and the address of the vault host, `make deploy-prod` builds `kf`,
`keyfold-server` and the web UI for the host's architecture, installs them and
restarts `keyfold.service`. It never touches the vault data. It refuses a tree
with uncommitted or untracked files and a HEAD not pushed to its upstream branch.
The ssh account needs passwordless `sudo`.

```make
VAULT_HOST := ops@vault-host
VAULT_URL  := https://vault.example.com
```

The script stages the server, CLI and web UI together. The first update moves
the installed artifacts into a release directory on the same filesystem.
Keep the packaged `ExecStart` paths and listener. The host needs GNU coreutils,
`flock`, `curl` and access to its own public vault URL. A single `current`
link selects the release. The script checks the running executable, the
initialized state on loopback and at the vault URL, the HTML and a referenced
JavaScript asset before accepting the switch.

After an interruption, export the SSH destination and vault URL from your
local deployment settings and run the following from the repository root.

```sh
sh packaging/deploy-host.sh --recover "$VAULT_HOST" "$VAULT_URL"
```

Recovery needs no build. It finalizes a healthy pending release or returns
to the previous one when the data layout still matches. A failed update exits
1 even if the previous release was restored. Exit 3 means recovery itself
failed. Inspect `journalctl -u keyfold.service` and the layout marker. Keep
`deploy-pending` in place and retry recovery after resolving the failure.
Never downgrade a vault with a changed layout. The next update also handles
pending recovery before selecting a candidate.

## Email setup

To create the vault and turn TOTP on from another device without the install
token or an SSH tunnel, give the server the owner's email and an SMTP account.
The web UI then asks for that email and a 6 digit code sent to it. Put the
settings in `/etc/keyfold/keyfold.env`, readable by root only: systemd reads it
before the service drops its privileges.

```sh
sudo install -d -m 0700 /etc/keyfold
sudo test -e /etc/keyfold/keyfold.env || sudo install -m 0600 /dev/null /etc/keyfold/keyfold.env
sudoedit /etc/keyfold/keyfold.env
sudo systemctl restart keyfold.service
```

```sh
KEYFOLD_OWNER_EMAIL=owner@example.com
KEYFOLD_SMTP_ADDR=smtp.gmail.com:587
KEYFOLD_SMTP_USER=owner@example.com
KEYFOLD_SMTP_PASSWORD=app-password
```

With Gmail, `KEYFOLD_SMTP_PASSWORD` is an app password, not the account
password. Any SMTP service works: port 465 uses implicit TLS, any other port
must offer STARTTLS. Set `KEYFOLD_SMTP_FROM` when the sender differs from the
user. A malformed owner email, or a missing SMTP address or sender, stops the server at
start, with its reason in `journalctl -u keyfold.service`. The server tries the
SMTP connection and login only when someone asks for a code: the web page then
says a code was sent whatever happens, and a failed send appears in the journal
as `setup email not sent`.

## Scheduled backup

Use the updated `keyfold.service` for new installations. On an existing host,
add `User=keyfold` below `DynamicUser=yes` in
`/etc/systemd/system/keyfold.service` so both services use the same dynamic user.
From the repository root, install the backup script and units.

```sh
sudo install -m 0755 packaging/keyfold-backup.sh /usr/local/bin/keyfold-backup
sudo install -m 0644 packaging/keyfold-backup.service packaging/keyfold-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now keyfold-backup.timer
```

The timer runs daily with a randomized delay of up to 30 minutes and catches
up after downtime. Systemd stores archives in `/var/lib/private/keyfold-backups`
with mode `0700` and links `/var/lib/keyfold-backups` to it. For a restore drill,
copy the chosen archive as root into a private directory with
`sudo install -m 600 -o "$USER" <archive> <destination>`, or use an off-machine copy.
Each successful run keeps the new archive and up to 13 of the newest previous
archives, named `keyfold-YYYYMMDDTHHMMSSZ.tar` in UTC. Copy archives off the
machine regularly to a separate storage location with restricted access.

For a manual run, use `keyfold-backup` with an account that can read the vault
and write into the backup directory. `KEYFOLD_DATA_DIR`, `KEYFOLD_BACKUP_DIR`,
and `KEYFOLD_BACKUP_KEEP` override the default vault directory (`/var/lib/keyfold`),
backup directory, and retention count.

## Encrypted offsite recovery

Use the same Keyfold version for the live writer and the capture. The default
timer above produces local tar files. The following opt-in setup encrypts the
whole archive with age before any data reaches disk, including the TOTP
settings. A separate service sends only the encrypted file to Cloudflare R2.
The capture service keeps its private network namespace.

The workstation and host need Python 3.11 or later and curl with
`--aws-sigv4`. Use a private, default-jurisdiction R2 bucket. Create an
[R2 Object Read & Write token](https://developers.cloudflare.com/r2/api/tokens/)
restricted to that bucket. Keep the S3 access pair and the recovery identity
available without the primary host or the vault. Do not send account-wide
credentials to the server.

Run the following on the recovery workstation, from the repository root.
Generate the pair only once. If it already exists, keep it and skip both
`age-keygen` commands. The configuration prompt reads the account ID, bucket
name and S3 credentials from the terminal and checks access before saving.

```sh
umask 077
recovery="$HOME/.config/keyfold/recovery"
mkdir -p "$recovery"
go run filippo.io/age/cmd/age-keygen -pq -o "$recovery/identity.agekey" 2>/dev/null
go run filippo.io/age/cmd/age-keygen -y -o "$recovery/recipient.txt" "$recovery/identity.agekey"
python3 -IB packaging/keyfold_offsite.py --config "$recovery/r2.json" configure
```

For ongoing updates, set `export KEYFOLD_RECOVERY_DIR := $(HOME)/.config/keyfold/recovery`
in the ignored `deploy/vault.mk`. With that setting, `make deploy-prod`
checks access before switching releases and installs the timer after the new
release is ready. Without it, the update leaves backup settings alone.
To provision an already updated host or retry setup without rebuilding, set
`VAULT_HOST` to the same SSH destination and run

```sh
sh packaging/deploy-host.sh --install-backup "$VAULT_HOST" "$recovery"
```

Only `recipient.txt` and `r2.json` go to `/etc/keyfold/backup/` on the host.
The host never receives `identity.agekey`. The timer runs daily with up to
30 minutes of jitter. For an initial capture and to inspect the separate
upload, run on the host

```sh
sudo systemctl start keyfold-backup.service
systemctl list-timers keyfold-backup.timer
sudo journalctl -u keyfold-backup.service -u keyfold-backup-upload.service -n 25
```

The transfer checks the uploaded bytes by reading them back and comparing
SHA-256 before writing a `.verified` receipt. Wait for the upload success
message. A failed transfer preserves the local archive. Fix the destination
and retry `sudo systemctl start keyfold-backup-upload.service`. The latest
completed capture is selected by `.last-capture`. There are up to 14 local
encrypted generations and 14 remote archives with their receipts after
successful rotation. Only `backup/keyfold-YYYYMMDDTHHMMSSZ.tar.age` and its
receipt are managed remotely. Existing plain tar files have separate retention.
Each upload uses one S3 PUT. Allow temporary space for the encrypted readback.

### Monitor from a separate workstation

Use the recovery account on a different machine with a running systemd user
manager. The following installs the check and writes state changes to its
local journal. It does not send notifications to another service.

```sh
sh packaging/install-backup-check.sh
systemctl --user list-timers keyfold-backup-check.timer
journalctl --user -u keyfold-backup-check.service -n 20
```

The check runs hourly. Both the capture and its confirmed remote upload must
be at most 26 hours old. This allows for the daily schedule, 30 minutes of
jitter, transfer time and clock differences. A stopped host is detected within
about 27 hours of the last success while the monitor stays online. A powered
off workstation catches up when its user manager starts. Missing data, stale
data, inaccessible storage and recovery each produce a journal transition.
The check compares R2 size and ETag with the receipt. Download verifies the
full digest. No message goes out when the same state persists.

### Restore from R2

From the recovery workstation in a new shell, download to a new path and
restore into an empty working directory. To select a previous confirmed
generation, append `--generation keyfold-YYYYMMDDTHHMMSSZ.tar.age` to the
download command using its actual UTC name.

```sh
umask 077
recovery="$HOME/.config/keyfold/recovery"
drill=$(mktemp -d)
python3 -IB packaging/keyfold_offsite.py --config "$recovery/r2.json" download "$drill/vault.tar.age" &&
keyfold-server -data "$drill/vault" -restore "$drill/vault.tar.age" -restore-identity-file "$recovery/identity.agekey"
```

Continue at step 2 of the [restore drill](../docs/backup.md#restore-drill). Run
`kf verify` on the isolated copy. Record the revision, generation age, elapsed
recovery time and aggregate counts. Compare those counts to a reference for
the chosen generation. Repeat with a different generation after a simulated
transfer outage before claiming repeated recovery.

## Reverse proxy requirements

The proxy must pass the original `Host`, whose name must be listed in
`KEYFOLD_ALLOWED_HOSTS`. It must append the connecting client's IP address to
`X-Forwarded-For`.

If a proxy on the same machine replaces `Host` with the loopback upstream and
sends no forwarding headers, Keyfold treats remote requests as local. Remote
clients can then create the vault without the install token, bypass per-client
rate limits, and retrieve the encrypted identity without enabling TOTP.

Caddy's `reverse_proxy`, used in this kit, does both by default. For nginx, set
these directives in the proxy location.

```nginx
proxy_set_header Host $host;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
```

Once Keyfold is running, check both from another device through the proxy before
you create the vault.

1. Send `GET /api/v1/alive`. HTTP 404 confirms that Keyfold treats the request
   as remote.
2. Send `GET /api/v1/status` because the alive probe is logged at debug level.
   Read the server access log with `docker compose -f packaging/compose.yml logs vault`
   for Compose or `journalctl -u keyfold` for systemd. The request's `client`
   field must show the device's IP address, confirming Keyfold uses the
   forwarded address. `127.0.0.1` or `::1` indicates the proxy's loopback address.
