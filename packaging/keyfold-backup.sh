#!/bin/sh
set -eu
umask 077
export LC_ALL=C

data_dir=${KEYFOLD_DATA_DIR:-/var/lib/keyfold}
backup_dir=${KEYFOLD_BACKUP_DIR:-/var/lib/keyfold-backups}
keep=${KEYFOLD_BACKUP_KEEP:-14}
suffix=.tar
if [ "${KEYFOLD_BACKUP_RECIPIENT_FILE+x}" = x ]; then
    if [ ! -s "$KEYFOLD_BACKUP_RECIPIENT_FILE" ]; then
        printf '%s\n' 'The configured backup recipient file is missing or empty' >&2
        exit 1
    fi
    suffix=.tar.age
fi

case $keep in
    *[!0-9]*) keep=0 ;;
esac
if ! [ "$keep" -gt 0 ] 2>/dev/null; then
    printf '%s\n' 'KEYFOLD_BACKUP_KEEP must be a positive integer' >&2
    exit 1
fi

case $backup_dir in
    /*) ;;
    *) backup_dir=./$backup_dir ;;
esac
mkdir -p "$backup_dir"

lock=$backup_dir/.keyfold.lock
# An active marker keeps a delayed stale-lock cleanup from removing a new lock.
if ! {
    mkdir "$lock" || {
        # A lock older than one day may be left by a killed run.
        # Check its age and remove its marker from inside the same directory.
        ( [ ! -L "$lock" ] && cd "$lock" &&
            [ -n "$(find . -prune -mtime +0 -print)" ] &&
            { [ ! -d active ] || rmdir active; } ) &&
            rmdir "$lock" && mkdir "$lock"
    }
} 2>/dev/null || ! mkdir "$lock/active" 2>/dev/null; then
    printf 'Cannot acquire backup lock %s (another backup may be running)\n' "$lock" >&2
    exit 1
fi
trap 'rmdir "$lock/active" "$lock"' 0
trap 'exit 1' HUP INT TERM

# A completed run in the same UTC second may already have used this name.
while :; do
    stamp=$(date -u '+%Y%m%dT%H%M%SZ')
    archive=$backup_dir/keyfold-$stamp$suffix
    [ ! -e "$archive" ] && [ ! -L "$archive" ] && break
    sleep 1
done

set -- -data "$data_dir" -backup "$archive"
if [ "$suffix" = .tar.age ]; then
    set -- "$@" -backup-recipient-file "$KEYFOLD_BACKUP_RECIPIENT_FILE"
fi
keyfold-server "$@"
if [ ! -f "$archive" ] || [ ! -s "$archive" ]; then
    printf 'Backup archive is missing or empty: %s\n' "$archive" >&2
    exit 1
fi
if [ "$suffix" = .tar.age ]; then
    # The transfer runs separately. Hand it the exact successful capture,
    # even when the clock went back or a failed attempt left a partial file.
    printf '%s\n' "${archive##*/}" > "$backup_dir/.last-capture.new"
    mv -f "$backup_dir/.last-capture.new" "$backup_dir/.last-capture"
fi

# In the C locale the fixed-width timestamps sort from oldest to newest.
digits='[0-9][0-9]'
archive_name=keyfold-$digits$digits$digits${digits}T$digits$digits${digits}Z$suffix
set --
for file in "$backup_dir"/keyfold-*"$suffix"; do
    [ "$file" = "$archive" ] && continue
    # The variable is deliberately matched as a glob.
    # shellcheck disable=SC2254
    case ${file##*/} in
        $archive_name)
            if [ -f "$file" ] && [ ! -L "$file" ] && [ -s "$file" ]; then
                set -- "$@" "$file"
            fi
            ;;
    esac
done
# Count the archive from this run toward the retention limit.
while [ "$#" -ge "$keep" ]; do
    rm -f "$1"
    shift
done

# Go writes unfinished archives alongside the final name with a numeric suffix.
find "$backup_dir/." ! -name . -prune -type f \
    -name "$archive_name.partial-[0-9]*" ! -name '*.partial-*[!0-9]*' \
    -mtime +0 -exec rm -f {} +
