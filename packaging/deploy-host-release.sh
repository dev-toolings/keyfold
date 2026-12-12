#!/bin/sh
# Runs on the existing host with root permissions, with the release archive on stdin.
set -eu
umask 022
export LC_ALL=C

mode=$1 url=$2 version=$3 commit=$4
# The test harness provides a disposable installation root.
root=${5:-}
bin=$root/usr/local/bin
share=$root/usr/local/share/keyfold
data=$root/var/lib/keyfold
proc=$root/proc
releases=$share/releases
pending=$share/deploy-pending
unit=keyfold.service
local_url=http://127.0.0.1:8717
attempts=8

fail() {
    printf 'deploy: %s\n' "$1" >&2
    exit "${2:-1}"
}

pid() {
    timeout -k 2s 3s systemctl show -p MainPID --value "$unit"
}

stop_service() {
    timeout -k 2s 25s systemctl stop "$unit" && [ "$(pid)" = 0 ]
}

start_service() {
    timeout -k 2s 5s systemctl start --no-block "$unit"
}

vault_layout() {
    [ -d "$data" ] || return 1
    if [ ! -e "$data/version" ] && [ ! -L "$data/version" ]; then
        printf '1\n'
        return
    fi
    awk '
        { marker = marker $0 " " }
        END {
            if (marker !~ /^[[:space:]]*[1-9][0-9]*[[:space:]]*$/) exit 1
            gsub(/[[:space:]]/, "", marker)
            print marker
        }
    ' "$data/version"
}

asset_path() {
    sed -n 's|^.*<script type="module"[^>]* src="\(/assets/[A-Za-z0-9._-]*\.js\)"[^>]*>.*$|\1|p' "$1/index.html"
}

check_web_tree() {
    [ -s "$1/index.html" ] && asset=$(asset_path "$1") || return 1
    case $asset in /assets/*.js) ;; *) return 1 ;; esac
    [ -s "$1$asset" ]
}

fetch() {
    if response=$(curl -q -s --compressed --max-time 2 --output "$probe/body" \
        --write-out '%{http_code} %{content_type}' -- "$1"); then
        http_code=${response%% *}
        case $http_code in
            200) return 0 ;;
            3??) probe_failure="unexpected HTTP redirect ($http_code)" ;;
            *) probe_failure="unexpected HTTP status ($http_code)" ;;
        esac
    else
        case $? in
            28) probe_failure='request timed out' ;;
            *) probe_failure='request failed' ;;
        esac
    fi
    return 1
}

initialized() {
    fetch "$1/api/v1/status" || return 1
    probe_failure='response is not JSON'
    case $response in '200 application/json' | '200 application/json;'*) ;; *) return 1 ;; esac
    probe_failure='invalid status response or initialized is not true'
    # The status endpoint returns a JSON object of boolean values.
    awk '
        { document = document " " $0 }
        END {
            space = "[ \t\r]*"
            key = space "\"[[:alpha:]][[:alnum:]]*\"" space ":"
            field = key space "(true|false)" space
            if (document !~ ("^" space "[{]" field "(," field ")*[}]" space "$")) exit 1
            gsub(/[ \t\r{}"]/, "", document)
            count = split(document, fields, ",")
            for (i = 1; i <= count; i++) {
                split(fields[i], pair, ":")
                if (pair[1] in seen) exit 1
                seen[pair[1]] = pair[2]
            }
            exit seen["initialized"] != "true"
        }
    ' "$probe/body"
}

probe_ready() {
    readiness='keyfold.service has no running MainPID'
    running=$(pid) || return 1
    case $running in '' | 0 | *[!0-9]*) return 1 ;; esac
    readiness='running keyfold-server differs from the intended release'
    cmp -s "$proc/$running/exe" "$1" || return 1
    initialized "$local_url" || { readiness="local status: $probe_failure"; return 1; }
    initialized "$url" || { readiness="vault URL status: $probe_failure"; return 1; }
    fetch "$url/" || { readiness="web entry point: $probe_failure"; return 1; }
    readiness='web entry point differs from the intended release'
    case $response in '200 text/html' | '200 text/html;'*) ;; *) return 1 ;; esac
    cmp -s "$probe/body" "$2/index.html" || return 1
    fetch "$url$asset" || { readiness="referenced JavaScript: $probe_failure"; return 1; }
    readiness='referenced JavaScript differs from the intended release'
    case $response in '200 text/javascript' | '200 text/javascript;'* | \
        '200 application/javascript' | '200 application/javascript;'*) ;; *) return 1 ;; esac
    cmp -s "$probe/body" "$2$asset" || return 1
    readiness='keyfold.service did not remain active'
    timeout -k 2s 3s systemctl is-active --quiet "$unit" || return 1
    readiness='keyfold.service changed process during the readiness check'
    [ "$(pid)" = "$running" ]
}

wait_ready() {
    check_web_tree "$2" || { echo 'deploy: release has no usable web entry point and module' >&2; return 1; }
    attempt=1
    until probe_ready "$@"; do
        if [ "$attempt" -eq "$attempts" ]; then
            printf 'deploy: readiness failed after %s attempts: %s\n' "$attempts" "$readiness" >&2
            return 1
        fi
        attempt=$((attempt + 1))
        sleep 1
    done
}

valid_release() {
    case $1 in
        '' | *[!A-Za-z0-9.-]*) return 1 ;;
        legacy | release-*) ;;
        *) return 1 ;;
    esac
}

current_release() {
    if [ ! -L "$share/current" ]; then
        [ ! -e "$share/current" ]
        return
    fi
    link=$(readlink "$share/current") || return 1
    name=${link#releases/}
    [ "$link" = "releases/$name" ] && valid_release "$name" && [ -d "$releases/$name" ] || return 1
    printf '%s\n' "$name"
}

select_release() {
    rm -f "$share/.current" && ln -s "releases/$1" "$share/.current" &&
        mv -Tf "$share/.current" "$share/current"
}

relocate_legacy() {
    legacy_target=$releases/legacy/$2
    stable_target=$share/current/$2
    if [ -L "$1" ]; then
        [ "$(readlink "$1")" = "$stable_target" ] || return 1
        return
    fi
    if [ -e "$1" ]; then
        [ ! -e "$legacy_target" ] && mv -T "$1" "$legacy_target" || return 1
    fi
    [ "$2" = kf ] || [ -e "$legacy_target" ] || return 1
    ln -sT "$stable_target" "$1"
}

adopt_legacy() {
    mkdir -p "$releases/legacy" &&
        relocate_legacy "$bin/keyfold-server" keyfold-server &&
        relocate_legacy "$bin/kf" kf &&
        relocate_legacy "$share/web" web
}

activate_release() {
    active=$(current_release) || return 1
    if [ -z "$active" ]; then
        adopt_legacy || { echo 'deploy: could not move installed artifacts into the release directory' >&2; return 1; }
    fi
    select_release "$1" || { echo 'deploy: could not select the release' >&2; return 1; }
    start_service || { echo 'deploy: could not start keyfold.service' >&2; return 1; }
    wait_ready "$releases/$1/keyfold-server" "$releases/$1/web"
}

finish_update() {
    rm -f "$pending" || return 1
    for obsolete in "$releases/legacy" "$releases"/release-*; do
        [ -d "$obsolete" ] || continue
        case ${obsolete##*/} in "$previous" | "$target") continue ;; esac
        rm -rf -- "$obsolete" || echo 'deploy: could not remove an obsolete release' >&2
    done
}

restore_previous() {
    stop_service || { echo 'deploy: recovery could not stop keyfold.service' >&2; return 1; }
    observed_layout=$(vault_layout) || { echo 'deploy: recovery could not read the vault layout marker' >&2; return 1; }
    if [ "$observed_layout" != "$original_layout" ]; then
        echo 'deploy: recovery refused because the vault layout changed. Keep the newer release selected, resolve its startup problem, start keyfold.service and rerun --recover.' >&2
        return 1
    fi
    timeout -k 2s 5s systemctl reset-failed "$unit" || {
        echo 'deploy: recovery could not reset the systemd start-rate limit' >&2
        return 1
    }
    activate_release "$previous" && rm -f "$pending" || return 1
    rm -rf -- "${releases:?}/${target:?}" || echo 'deploy: could not remove the failed release' >&2
}

recover_pending() {
    IFS=' ' read -r previous target original_layout extra < "$pending" || fail 'cannot read pending update' 3
    if ! valid_release "$previous" || ! valid_release "$target" || [ "$target" = legacy ] ||
        [ "$previous" = "$target" ] || [ ! -d "$releases/$target" ] || [ -n "$extra" ]; then
        fail 'invalid pending update; inspect deploy-pending before restarting the service' 3
    fi
    active=$(current_release) || fail 'cannot determine which release is selected' 3
    case $active in
        "$target")
            if wait_ready "$releases/$target/keyfold-server" "$releases/$target/web"; then
                finish_update || fail 'could not finalize the recovered update' 3
                printf 'deploy: finalized interrupted update (%s)\n' "$target"
                return
            fi
            ;;
        '' | "$previous") ;;
        *) fail 'selected release differs from the pending update; inspect deploy-pending' 3 ;;
    esac
    restore_previous || fail 'interrupted update could not be recovered; inspect journalctl -u keyfold.service and rerun --recover' 3
    printf 'deploy: recovered previous release (%s)\n' "$previous"
}

case $url in http://?* | https://?*) ;; *) fail 'vault URL must use HTTP or HTTPS' 2 ;; esac
case $url in *[[:space:]\?#@]*) fail 'vault URL must not include credentials, whitespace, query or fragment' 2 ;; esac
if [ ! -d "$share" ] || [ ! -d "$bin" ]; then
    fail 'standard Keyfold host installation is missing'
fi
exec 9> "$share/.deploy.lock"
flock -n 9 || fail 'another deployment or recovery is running'

# Refuse custom data and artifact paths before interpreting the vault marker.
exec_start=$(timeout -k 2s 3s systemctl show -p ExecStart --value "$unit") || fail 'cannot inspect keyfold.service'
case $exec_start in
    *"argv[]=$bin/keyfold-server -listen 127.0.0.1:8717 -data $data -web $share/web ; "*) ;;
    *) fail 'keyfold.service must use the packaged ExecStart paths and listener' ;;
esac

mkdir -p "$releases"
for abandoned in "$share"/.probe.* "$releases"/.incoming.*; do
    [ -d "$abandoned" ] && rm -rf -- "$abandoned"
done
probe=$(mktemp -d "$share/.probe.XXXXXX")
incoming=
trap 'rm -rf -- "$probe"; if [ -n "$incoming" ]; then rm -rf -- "$incoming"; fi' EXIT
trap 'exit 130' HUP INT TERM

if [ -f "$pending" ]; then
    recover_pending
elif [ "$mode" = recover ]; then
    echo 'deploy: no interrupted update to recover'
fi
[ "$mode" = apply ] || exit 0

incoming=$(mktemp -d "$releases/.incoming.XXXXXX")
tar -xzf - --no-same-owner --no-same-permissions -C "$incoming" || fail 'could not extract complete release'
chmod -R u=rwX,go=rX "$incoming"
check_web_tree "$incoming/web" || fail 'staged release has no usable web entry point and module'
[ "$(timeout -k 2s 3s "$incoming/keyfold-server" -version)" = "keyfold-server $version (commit $commit)" ] ||
    fail 'staged server reports the wrong revision'
[ "$(timeout -k 2s 3s "$incoming/kf" version)" = "kf $version (commit $commit)" ] ||
    fail 'staged CLI reports the wrong revision'

previous=$(current_release) || fail 'cannot determine which release is selected'
if [ -z "$previous" ]; then
    release_device=$(stat -c %d "$releases")
    if [ "$(stat -c %d "$bin")" != "$release_device" ] || [ "$(stat -c %d "$share")" != "$release_device" ]; then
        fail 'legacy artifacts and release directory must be on the same filesystem for atomic adoption'
    fi
    if [ -L "$bin/keyfold-server" ] || [ -L "$bin/kf" ] || [ -L "$share/web" ] || [ -d "$releases/legacy" ]; then
        fail 'legacy paths are already linked or partially migrated; inspect the installation'
    fi
    if [ ! -e "$share/web" ] && [ -d "$share/web.old" ] && [ ! -L "$share/web.old" ]; then
        mv -T "$share/web.old" "$share/web"
    fi
    old_server=$bin/keyfold-server old_web=$share/web previous=legacy
    if [ -e "$bin/kf" ]; then
        cli_version=$(timeout -k 2s 3s "$bin/kf" version) || fail 'cannot read the installed CLI revision'
        server_version=$(timeout -k 2s 3s "$old_server" -version) || fail 'cannot read the installed server revision'
        [ "${cli_version#kf }" = "${server_version#keyfold-server }" ] ||
            fail 'legacy CLI and server revisions differ; reconcile the old installation before updating'
    fi
else
    for installed in "$bin/keyfold-server" "$bin/kf" "$share/web"; do
        if [ ! -L "$installed" ] || [ "$(readlink "$installed")" != "$share/current/${installed##*/}" ]; then
            fail 'installed paths do not point to the selected release'
        fi
    done
    old_server=$releases/$previous/keyfold-server old_web=$releases/$previous/web
fi
wait_ready "$old_server" "$old_web" || fail 'existing vault must be ready before starting an update'
original_layout=$(vault_layout) || fail 'cannot determine the existing vault layout'

target=release-$commit-${incoming##*.}
mv -T "$incoming" "$releases/$target"
incoming=
printf '%s %s %s\n' "$previous" "$target" "$original_layout" > "$share/.deploy-pending"
mv -Tf "$share/.deploy-pending" "$pending"
if stop_service; then
    if activate_release "$target"; then
        finish_update || fail 'could not finalize the update; rerun --recover' 3
        printf 'deploy: verified release %s (%s)\n' "$version" "$commit"
        exit 0
    fi
else
    echo 'deploy: could not stop keyfold.service before switching releases' >&2
fi

echo 'deploy: update failed; recovering the previous release' >&2
restore_previous || fail 'update failed and recovery failed; inspect journalctl -u keyfold.service and rerun --recover' 3
fail 'update failed; previous release restored and verified'
