#!/bin/sh
# Runs via sudo with just the public recipient and bucket settings on stdin.
set -eu
umask 077
root=${1:-}
cfg=$root/etc/keyfold/backup
bin=$root/usr/local/bin
units=$root/etc/systemd/system
dropin=$units/keyfold-backup.service.d
work=$(mktemp -d "$root/run/keyfold-setup.XXXXXX")
trap 'rm -rf -- "$work"' EXIT
tar -xzf - --no-same-owner --no-same-permissions -C "$work"
[ "$(systemctl show -p User --value keyfold.service)" = keyfold ] || {
    echo 'backup: keyfold.service must use the packaged user' >&2
    exit 1
}
[ -s "$work/recipient.txt" ] && [ -s "$work/r2.json" ] || exit 1
if ! "$bin/keyfold-server" -help 2>&1 | grep -q -- '-backup-recipient-file'; then
    echo 'backup: update keyfold-server to a version with encrypted captures first' >&2
    exit 1
fi
python3 -IB "$work/keyfold_offsite.py" --config "$work/r2.json" probe
mkdir -p "$cfg" "$dropin"
chmod 0700 "$cfg"
chmod 0755 "$dropin"
publish() {
    install -m "$1" "$work/$2" "$3.new"
    mv -Tf "$3.new" "$3"
}
publish 0600 recipient.txt "$cfg/recipient.txt"
publish 0600 r2.json "$cfg/r2.json"
publish 0755 keyfold_offsite.py "$bin/keyfold-offsite"
publish 0755 keyfold-backup.sh "$bin/keyfold-backup"
publish 0644 keyfold-backup-offsite.conf "$dropin/offsite.conf"
for unit in keyfold-backup.service keyfold-backup-upload.service keyfold-backup.timer; do
    publish 0644 "$unit" "$units/$unit"
done
systemctl daemon-reload
systemctl enable --now keyfold-backup.timer
systemctl is-active --quiet keyfold-backup.timer
