#!/bin/sh
# Install this on the recovery workstation, independently of the vault host.
set -eu
cd "$(dirname "$0")"
units=$HOME/.config/systemd/user
programs=$HOME/.local/lib/keyfold
mkdir -p "$units" "$programs"
install -m 0700 keyfold_offsite.py "$programs/keyfold-offsite"
install -m 0644 keyfold-backup-check.service keyfold-backup-check.timer "$units/"
systemctl --user daemon-reload
systemctl --user enable --now keyfold-backup-check.timer
systemctl --user start keyfold-backup-check.service
