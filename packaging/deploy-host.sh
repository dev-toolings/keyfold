#!/bin/sh
# Updates an existing keyfold.service installation over SSH.
set -eu

usage() {
    echo "usage: $0 <ssh destination> <vault URL> <version> <commit>" >&2
    echo "       $0 --recover <ssh destination> <vault URL>" >&2
    echo "       $0 --install-backup <ssh destination> <private recovery directory>" >&2
    exit 2
}

shell_quote() {
    printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"
}

script_dir=$(dirname "$0")
check_recovery() {
    # Never package the recovery directory itself or send the private identity.
    case $1 in /*) ;; *) echo 'backup: use an absolute private directory' >&2; exit 1 ;; esac
    if [ ! -f "$1/recipient.txt" ] || [ -L "$1/recipient.txt" ] ||
        ! awk 'NR != 1 || !/^age1[a-z0-9]+$/ {bad=1} END {exit bad || NR != 1}' "$1/recipient.txt"; then
        echo 'backup: expected a single public age recipient in recipient.txt' >&2
        exit 1
    fi
    [ -s "$1/r2.json" ] || { echo 'backup: missing bucket credentials in r2.json' >&2; exit 1; }
    python3 -IB "$script_dir/keyfold_offsite.py" --config "$1/r2.json" probe
}

install_backup() {
    installer=$(cat "$script_dir/install-backup-host.sh")
    tar -czf - -C "$script_dir" keyfold-backup.sh keyfold-backup.service keyfold-backup.timer \
        keyfold-backup-upload.service keyfold-backup-offsite.conf keyfold_offsite.py \
        -C "$2" recipient.txt r2.json |
        ssh -o BatchMode=yes -- "$1" "sudo -n sh -c $(shell_quote "$installer") keyfold-backup-install"
}

if [ "${1:-}" = --install-backup ]; then
    [ "$#" -eq 3 ] || usage
    check_recovery "$3"
    install_backup "$2" "$3"
    exit
fi
if [ "${1:-}" = --recover ]; then
    [ "$#" -eq 3 ] || usage
    mode=recover host=$2 url=${3%/} version='' commit=''
else
    [ "$#" -eq 4 ] || usage
    mode=apply host=$1 url=${2%/} version=$3 commit=$4
    case $version in dev | v?*) ;; *) usage ;; esac
    case $version in *[!A-Za-z0-9.+-]*) usage ;; esac
    case $commit in '' | *[!0-9a-f]*) usage ;; esac
fi

release_script=$(cat "$script_dir/deploy-host-release.sh")
remote="sudo -n sh -c $(shell_quote "$release_script") keyfold-deploy"
remote="$remote $(shell_quote "$mode") $(shell_quote "$url") $(shell_quote "$version") $(shell_quote "$commit")"
if [ "$mode" = recover ]; then
    ssh -o BatchMode=yes -- "$host" "$remote" </dev/null
    exit
fi
if [ -n "${KEYFOLD_RECOVERY_DIR:-}" ]; then
    check_recovery "$KEYFOLD_RECOVERY_DIR"
fi

case $(ssh -o BatchMode=yes -- "$host" uname -m) in
x86_64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) echo "deploy: unsupported architecture on $host" >&2; exit 1 ;;
esac

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
trap 'exit 130' INT TERM
ldflags="-X keyfold/internal/version.Version=$version -X keyfold/internal/version.Commit=$commit"
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$ldflags" -o "$out/kf" ./apps/cli
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$ldflags" -o "$out/keyfold-server" ./apps/server
(cd apps/web && bunx tsc --noEmit && bunx vite build --outDir "$out/web" --emptyOutDir --logLevel warn)

tar -C "$out" -czf "$out/release.tar.gz" keyfold-server kf web
ssh -o BatchMode=yes -- "$host" "$remote" < "$out/release.tar.gz"
if [ -n "${KEYFOLD_RECOVERY_DIR:-}" ]; then
    install_backup "$host" "$KEYFOLD_RECOVERY_DIR" || {
        echo 'deploy: release is live, backup setup failed. Retry --install-backup.' >&2
        exit 1
    }
fi
