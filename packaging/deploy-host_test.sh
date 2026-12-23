#!/bin/sh
# Exercise the operator command and host transaction without SSH, a build or systemd.
set -eu
export LC_ALL=C
unset KEYFOLD_RECOVERY_DIR
cd "$(dirname "$0")/.."
fixture=$(mktemp -d "$PWD/packaging/.deploy-test.XXXXXX")
trap 'rm -rf "$fixture"' EXIT
trap 'exit 130' HUP INT TERM
export TMPDIR="$fixture"
export REAL_MV
REAL_MV=$(command -v mv)
mkdir "$fixture/stubs"
export PATH="$fixture/stubs:$PATH"

cat > "$fixture/stubs/ssh" <<'STUB'
#!/bin/sh
set -eu
[ "$1 $2 $3 $4" = '-o BatchMode=yes -- fixture' ] || exit 99
shift 4
if [ "$*" = 'uname -m' ]; then printf '%s\n' x86_64; exit; fi
exec sh -c "$1"
STUB
cat > "$fixture/stubs/sudo" <<'STUB'
#!/bin/sh
[ "$1" = -n ] || exit 99
shift
exec "$@" "$FAKE_ROOT"
STUB
cat > "$fixture/stubs/go" <<'STUB'
#!/bin/sh
set -eu
# A deployed binary must not depend on the directory it was built in.
[ "$2" = -trimpath ] || { echo 'go stub: expected go build -trimpath' >&2; exit 98; }
version=${4#*Version=}
commit=${version##*Commit=}
version=${version%% *}
case $6 in */kf) name=kf ;; *) name=keyfold-server ;; esac
if [ "${SCENARIO:-}" = staged-wrong ]; then commit=ccccccc; fi
printf '#!/bin/sh\nprintf "%%s\\n" "%s %s (commit %s)"\n' "$name" "$version" "$commit" > "$6"
chmod +x "$6"
STUB
cat > "$fixture/stubs/bunx" <<'STUB'
#!/bin/sh
set -eu
[ "$1" = vite ] || exit 0
while [ "$1" != --outDir ]; do shift; done
mkdir -p "$2/assets"
printf '%s\n' '<script type="module" crossorigin src="/assets/index-new.js"></script>' > "$2/index.html"
printf '%s\n' 'const release = "candidate";' > "$2/assets/index-new.js"
STUB
cat > "$fixture/stubs/sleep" <<'STUB'
#!/bin/sh
exit 0
STUB
cat > "$fixture/stubs/systemctl" <<'STUB'
#!/bin/sh
set -eu
bin=$FAKE_ROOT/usr/local/bin
share=$FAKE_ROOT/usr/local/share/keyfold
run=$FAKE_ROOT/proc/42/exe
scenario=${SCENARIO:-healthy}
case $1:${3:-} in
    show:User) echo keyfold ;;
    daemon-reload:* | enable:*) printf '%s\n' "$*" >> "$FAKE_ROOT/setup" ;;
    show:ExecStart)
        printf '{ path=%s ; argv[]=%s -listen 127.0.0.1:8717 -data %s -web %s ; ignore_errors=no ; }\n' \
            "$bin/keyfold-server" "$bin/keyfold-server" "$FAKE_ROOT/var/lib/keyfold" "$share/web"
        ;;
    show:MainPID)
        if [ -f "$run" ]; then
            if [ "$scenario" = slow ] && [ -f "$FAKE_ROOT/starts" ]; then
                remaining=$(cat "$FAKE_ROOT/starts")
                if [ "$remaining" -gt 0 ]; then
                    printf '%s\n' "$((remaining - 1))" > "$FAKE_ROOT/starts"
                    printf '%s\n' 0
                    exit
                fi
            fi
            printf '%s\n' 42
        else
            printf '%s\n' 0
        fi
        ;;
    is-active:*)
        if [ "${3:-}" = keyfold-backup.timer ]; then
            grep -q '^enable --now keyfold-backup.timer$' "$FAKE_ROOT/setup"
        else
            [ -f "$run" ]
        fi
        ;;
    stop:*) rm -f "$run" ;;
    reset-failed:*) rm -f "$FAKE_ROOT/start-limited" ;;
    start:*)
        [ ! -e "$FAKE_ROOT/start-limited" ] || exit 1
        identity=$("$bin/keyfold-server" -version)
        printf '%s\n' "$identity" >> "$FAKE_ROOT/restarts"
        case $identity in
            *aaaaaaa*)
                [ "$scenario" != rollback-fail ] || exit 1
                ln -L "$bin/keyfold-server" "$run"
                ;;
            *)
                case $scenario in
                    restart-fail | rollback-fail) touch "$FAKE_ROOT/start-limited"; exit 1 ;;
                    incompatible) printf '%s\n' 3 > "$FAKE_ROOT/var/lib/keyfold/version"; exit 1 ;;
                    wrong-running) ln "$share/releases/legacy/keyfold-server" "$run" ;;
                    *) ln -L "$bin/keyfold-server" "$run" ;;
                esac
                if [ "$scenario" = slow ]; then printf '%s\n' 2 > "$FAKE_ROOT/starts"; fi
                if [ "${CUT_AFTER:-}" = started ]; then
                    deploy_pid=$(ps -o ppid= -p "$PPID" | tr -d ' ')
                    kill -KILL "$deploy_pid"
                fi
                ;;
        esac
        ;;
    *) exit 99 ;;
esac
STUB
cat > "$fixture/stubs/curl" <<'STUB'
#!/bin/sh
set -eu
while [ "$1" != --output ]; do shift; done
body=$2
while [ "$1" != -- ]; do shift; done
url=$2
share=$FAKE_ROOT/usr/local/share/keyfold
server=$FAKE_ROOT/proc/42/exe
[ -x "$server" ] || exit 7
identity=$("$server" -version)
scenario=${SCENARIO:-healthy}
case $identity in *aaaaaaa*) [ "$scenario" = empty-legacy ] || scenario=healthy ;; esac
case $url in
    */api/v1/status)
        case $scenario in
            empty | empty-legacy) printf '%s\n' '{"initialized":false}' > "$body" ;;
            empty-local | empty-public)
                case $scenario:$url in
                    empty-local:http://127.0.0.1:* | empty-public:https://*) echo '{"initialized":false}' > "$body" ;;
                    *) echo '{"initialized":true}' > "$body" ;;
                esac
                ;;
            invalid) printf '%s\n' '{"initialized":true}' 'unrelated' > "$body" ;;
            invalid-whitespace) printf '{"initialized":\vtrue}\n' > "$body" ;;
            duplicate) printf '%s\n' '{"initialized":true,"initialized":false}' > "$body" ;;
            redirect) printf '%s' '302 application/json'; exit 0 ;;
            timeout) exit 28 ;;
            *) printf '%s\n' '{"emailSetup":false,"initialized":true,"totp":true}' > "$body" ;;
        esac
        printf '%s' '200 application/json'
        ;;
    https://fixture.invalid/)
        case $scenario in
            api-only) printf '%s' '404 text/plain'; exit 0 ;;
            wrong-index) printf '%s\n' '<html>another release</html>' > "$body" ;;
            *) cat "$share/web/index.html" > "$body" ;;
        esac
        printf '%s' '200 text/html; charset=utf-8'
        ;;
    https://fixture.invalid/assets/*.js)
        case $scenario in
            spa-fallback)
                cat "$share/web/index.html" > "$body"
                printf '%s' '200 text/html; charset=utf-8'
                ;;
            wrong-js)
                printf 'other JavaScript\n' > "$body"
                printf '%s' '200 text/javascript'
                ;;
            *)
                cat "$share/web/assets/${url##*/}" > "$body"
                printf '%s' '200 text/javascript; charset=utf-8'
                ;;
        esac
        ;;
    *) exit 99 ;;
esac
STUB
cat > "$fixture/stubs/mv" <<'STUB'
#!/bin/sh
set -eu
"$REAL_MV" "$@"
for target do :; done
case $target in
    */releases/release-*) point=staged ;;
    */deploy-pending) point=pending ;;
    */legacy/keyfold-server) point=legacy-server ;;
    */legacy/kf) point=legacy-cli ;;
    */legacy/web) point=legacy-web ;;
    */current) point=current ;;
    *) exit 0 ;;
esac
if [ "${CUT_AFTER:-}" = "$point" ]; then kill -KILL "$PPID"; fi
STUB
chmod +x "$fixture/stubs/"*

fail() {
    printf 'FAIL: %s\n' "$1" >&2
    if [ "${output+x}" ]; then printf '%s\n' "$output" >&2; fi
    exit 1
}

fresh_install() {
    export FAKE_ROOT="$fixture/$1"
    bin=$FAKE_ROOT/usr/local/bin
    share=$FAKE_ROOT/usr/local/share/keyfold
    data=$FAKE_ROOT/var/lib/keyfold
    mkdir -p "$bin" "$share/web/assets" "$data" "$FAKE_ROOT/proc/42"
    printf '#!/bin/sh\nprintf "%%s\\n" "keyfold-server dev (commit aaaaaaa)"\n' > "$bin/keyfold-server"
    printf '#!/bin/sh\nprintf "%%s\\n" "kf dev (commit aaaaaaa)"\n' > "$bin/kf"
    chmod +x "$bin/keyfold-server" "$bin/kf"
    ln "$bin/keyfold-server" "$FAKE_ROOT/proc/42/exe"
    printf '%s\n' '<script type="module" src="/assets/index-old.js"></script>' > "$share/web/index.html"
    printf '%s\n' 'const release = "old";' > "$share/web/assets/index-old.js"
    printf '%s\n' 2 > "$data/version"
    printf '%s\n' 'untouched' > "$data/sentinel"
}

run_update() {
    sh packaging/deploy-host.sh fixture https://fixture.invalid "${1:-dev}" "${2:-bbbbbbb}"
}

run_recovery() {
    sh packaging/deploy-host.sh --recover fixture https://fixture.invalid
}

assert_running() {
    expected=$1
    [ "$("$bin/keyfold-server" -version)" = "keyfold-server dev (commit $expected)" ] || fail 'wrong installed server'
    [ "$("$bin/kf" version)" = "kf dev (commit $expected)" ] || fail 'wrong installed CLI'
    cmp -s "$bin/keyfold-server" "$FAKE_ROOT/proc/42/exe" || fail 'wrong running server'
    if [ "$expected" = aaaaaaa ]; then
        site=old
    else
        site=new
    fi
    [ -s "$share/web/assets/index-$site.js" ] || fail 'wrong installed web asset'
    [ "$(cat "$data/sentinel")" = untouched ] || fail 'vault data was modified'
    [ ! -e "$share/deploy-pending" ] || fail 'completed transaction left pending marker'
}

fresh_install success
output=$(SCENARIO=slow run_update 2>&1) || fail 'valid slow startup could not deploy'
assert_running bbbbbbb
[ -f "$share/releases/legacy/keyfold-server" ] || fail 'previous installed release was lost'
[ "$(cat "$data/version")" = 2 ] || fail 'update changed layout marker'
output=$(run_update dev ddddddd 2>&1) || fail 'managed installation could not update again'
assert_running ddddddd
[ ! -e "$share/releases/legacy" ] || fail 'third release was retained'
set -- "$share"/releases/release-*
[ "$#" -eq 2 ] || fail 'active and previous releases were not both retained'
printf '%s\n' 'PASS: existing, slow-starting and managed installations'

for scenario in empty empty-local empty-public invalid invalid-whitespace duplicate redirect timeout api-only wrong-index spa-fallback wrong-js wrong-running restart-fail; do
    fresh_install "$scenario"
    if output=$(SCENARIO=$scenario run_update 2>&1); then fail "$scenario reported success"; else rc=$?; fi
    [ "$rc" -eq 1 ] || fail "$scenario did not use the rollback success code"
    case $scenario in
        redirect) expected_diagnostic='unexpected HTTP redirect (302)' ;;
        timeout) expected_diagnostic='request timed out' ;;
        wrong-running) expected_diagnostic='running keyfold-server differs' ;;
        api-only) expected_diagnostic='web entry point: unexpected HTTP status (404)' ;;
        wrong-index) expected_diagnostic='web entry point differs' ;;
        empty-public) expected_diagnostic='vault URL status: invalid status response' ;;
        spa-fallback | wrong-js) expected_diagnostic='referenced JavaScript differs' ;;
        restart-fail) expected_diagnostic='could not start keyfold.service' ;;
        *) expected_diagnostic='invalid status response or initialized is not true' ;;
    esac
    case $output in *"$expected_diagnostic"*) ;; *) fail "$scenario omitted its failure diagnostic" ;; esac
    case $output in *'previous release restored and verified'*) ;; *) fail "$scenario did not restore the old release" ;; esac
    case $output in *'verified release dev'* ) fail "$scenario printed an update success" ;; esac
    assert_running aaaaaaa
    for discarded in "$share"/releases/release-*; do
        [ ! -e "$discarded" ] || fail 'verified rollback left the failed release installed'
    done
done
printf '%s\n' 'PASS: rejected empty, invalid, redirecting, timed-out, API-only, stale-asset, wrong-process and failed-start releases'

fresh_install incompatible
if output=$(SCENARIO=incompatible run_update 2>&1); then fail 'incompatible update reported success'; else rc=$?; fi
[ "$rc" -eq 3 ] || fail 'incompatible layout did not report separate recovery failure'
case $output in *'refused because the vault layout changed'*) ;; *) fail 'missing incompatible layout diagnostic' ;; esac
if [ "$(cat "$data/version")" != 3 ] || [ "$(cat "$data/sentinel")" != untouched ]; then
    fail 'rollback modified vault data'
fi
[ "$(cat "$FAKE_ROOT/restarts")" = 'keyfold-server dev (commit bbbbbbb)' ] || fail 'incompatible old server was started'
[ -e "$share/deploy-pending" ] || fail 'incompatible update lost its recovery marker'
systemctl start --no-block keyfold.service
output=$(run_recovery 2>&1) || fail 'could not finalize the healthy release using the new data layout'
assert_running bbbbbbb
[ "$(cat "$data/version")" = 3 ] || fail 'recovery touched the upgraded layout'

fresh_install failed-recovery
if output=$(SCENARIO=rollback-fail run_update 2>&1); then fail 'failed recovery reported success'; else rc=$?; fi
[ "$rc" -eq 3 ] || fail 'failed recovery did not use a distinct exit code'
case $output in *'could not start keyfold.service'*'update failed and recovery failed'*) ;; *) fail 'original failure was lost' ;; esac
output=$(run_recovery 2>&1) || fail 'retry could not recover restored release after service problem cleared'
assert_running aaaaaaa
printf '%s\n' 'PASS: incompatible downgrade refused and failed recovery can be retried'

for point in staged pending legacy-server legacy-cli legacy-web current started; do
    fresh_install "cut-$point"
    if output=$(CUT_AFTER=$point run_update 2>&1); then fail "interruption after $point did not stop update"; fi
    output=$(run_recovery 2>&1) || fail "could not recover after $point"
    if [ "$point" = started ]; then expected=bbbbbbb; else expected=aaaaaaa; fi
    assert_running "$expected"
    output=$(run_recovery 2>&1) || fail 'recovery was not repeatable'
    assert_running "$expected"
    output=$(run_update 2>&1) || fail 'same update could not be rerun'
    assert_running bbbbbbb
done
printf '%s\n' 'PASS: recovery after each activation rename and after starting the new service'

fresh_install legacy-web-old
mv "$share/web" "$share/web.old"
output=$(run_update 2>&1) || fail 'legacy web.old recovery did not run'
assert_running bbbbbbb
fresh_install no-legacy-cli
rm "$bin/kf"
output=$(run_update 2>&1) || fail 'legacy installation without CLI could not update'
assert_running bbbbbbb
for scenario in empty-legacy staged-wrong; do
    fresh_install "$scenario"
    if output=$(SCENARIO=$scenario run_update 2>&1); then fail "$scenario reported success"; fi
    [ ! -e "$FAKE_ROOT/restarts" ] || fail "$scenario restarted the service"
    assert_running aaaaaaa
done
printf '%s\n' 'PASS: legacy web.old and missing CLI supported, empty baseline and invalid staged revision refused'

# The separate installation path takes a private recovery directory, but
# sends only the public recipient and bucket settings to the remote host.
fresh_install offsite
mkdir -p "$FAKE_ROOT/run" "$fixture/recovery"
cfg=$fixture/recovery
printf '%s\n' age1fixture > "$cfg/recipient.txt"
printf '%s\n' local-only > "$cfg/identity.agekey"
if output=$(KEYFOLD_RECOVERY_DIR="$cfg" run_update 2>&1); then fail 'missing R2 access accepted'; fi
[ ! -e "$FAKE_ROOT/restarts" ] || fail 'failed backup preflight restarted the vault'
printf '%s\n' fixture > "$cfg/r2.json"
chmod 600 "$cfg/r2.json"
cat > "$fixture/stubs/python3" <<'STUB'
#!/bin/sh
set -eu
[ "$1" = -IB ] && [ "$3" = --config ] && [ "$5" = probe ] || exit 99
[ -f "$4" ] || exit 99
case "$4" in
    "$FAKE_ROOT"/*) [ ! -e "$(dirname "$4")/identity.agekey" ] || exit 99 ;;
esac
STUB
chmod +x "$fixture/stubs/python3"
printf '%s\n' '#!/bin/sh' 'echo "  -backup-recipient-file"' > "$bin/keyfold-server"
for round in 1 2; do
    sh packaging/deploy-host.sh --install-backup fixture "$cfg"
    [ "$(stat -c %a "$FAKE_ROOT/etc/keyfold/backup/r2.json")" = 600 ] || fail 'bucket access mode'
    [ -s "$FAKE_ROOT/etc/systemd/system/keyfold-backup.service.d/offsite.conf" ] || fail 'missing encrypted mode'
    [ -x "$bin/keyfold-offsite" ] || fail "offsite command missing in round $round"
    [ -x "$bin/keyfold-backup" ] || fail "backup command missing in round $round"
    [ -s "$FAKE_ROOT/etc/systemd/system/keyfold-backup-upload.service" ] || fail 'upload unit missing'
done
printf '%s\n' 'PASS: backup preflight, private settings and repeatable timer installation'
