#!/usr/bin/env bash
# Exercise failure paths without starting containers or exposing any real credentials.
set -euo pipefail
umask 077
root=$(pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export PATH="$tmp:$PATH" DEV_STACK_RUNTIME=docker DEV_STACK_IMAGE=fixture
socket=${DOCKER_HOST:-unix:///var/run/docker.sock}
export DEV_STACK_SOCKET=${DEV_STACK_SOCKET:-${socket#unix://}}
if [[ ! -S $DEV_STACK_SOCKET ]]; then
    DEV_STACK_SOCKET=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock
fi
export DEV_STACK_SOURCE=$root DEV_STACK_SEED=1
unset DEV_STACK_OWNER_WORKTREE
launcher=$root/scripts/dev_stack.sh
fail() { echo "FAIL: $*" >&2; exit 1; }
reject() {
    if "$@" >"$tmp/out" 2>"$tmp/error"; then fail "unexpected success: $*"; fi
}

# Simulate Docker labels, identities and loopback bindings. No request reaches a real daemon.
cat >"$tmp/docker" <<'STUB'
#!/usr/bin/env bash
set -eu
shift
case "$1 ${2:-}" in
    *" inspect")
        jq -c '[{Id:"fixture", Labels:{
            "io.durfuel.dev-stack":.stack_id, "io.durfuel.dev-run":.run_id,
            "io.durfuel.dev-state":.state_dir, "io.durfuel.dev-volume-id":"fixture"
        }}]' "$state/connection.json" ;;
    "start --attach") echo 'migration complete' ;;
    "start "*-app) [[ $fault != bind ]] ;;
    "rm --force") exit 1 ;;
    "port "*) echo 127.0.0.1:8765 ;;
    "logs "*-migrate) echo 'missing container' ;;
    "create "*)
        if [[ $* == *'-app '* ]]; then
            [[ $* == *'APP_BASE_URL=http://localhost:'* ]] || exit 1
        fi ;;
esac
STUB
cat >"$tmp/curl" <<'STUB'
#!/usr/bin/env bash
set -eu
case "${!#}" in
    */signup)
        [[ $fault != signup ]] || { echo 'signup failed' >&2; exit 22; }
        while [[ $1 != --cookie-jar ]]; do shift; done
        printf 'localhost FALSE / FALSE 0 csrf_token fake\n' >"$2" ;;
    */messages) echo '{"messages":[{"ID":"one","To":[{"Address":"demo@fueltracker.local"}]}]}' ;;
    */message/one) echo '{"Text":"no link"}' ;;
esac
STUB
chmod +x "$tmp/docker" "$tmp/curl"

export state=$tmp/locked fault=none
mkdir "$state"
exec 8>"$state/operation.lock"
flock 8
reject "$launcher" status "$state"
grep -q 'Another operation' "$tmp/error" || fail 'read before lock'
exec 8>&-
reject env DEV_STACK_IMAGE='invalid image' "$launcher" up "$tmp/bad"
reject env DEV_STACK_OWNER_WORKTREE="$tmp" "$launcher" up "$tmp/bad"
[[ ! -e $tmp/bad ]] || fail 'invalid launch created state'

# Only use a disposable worktree registration.
git init -q "$tmp/tree"
(cd "$tmp/tree" && reject env T3CODE_WORKTREE_PATH="$tmp/tree" XDG_STATE_HOME="$tmp/xdg" \
    DEV_STACK_RUNTIME=invalid bash "$root/scripts/dev_stack_thread.sh" up)
[[ ! -e $tmp/tree/.local/dev-stack.json ]] || fail 'stale registration'
! compgen -G "$tmp/xdg/durfuel/worktree-stacks/thread.*" >/dev/null || fail 'stale thread directory'

for fault in bind signup link; do
    state=$tmp/$fault
    reject env DEV_STACK_PUBLIC_URL=https://invalid.example "$launcher" up "$state"
    jq -e --arg root "$root" '.source_dir == $root and .status == "down"' "$state/connection.json" >/dev/null
    grep -q 'migration complete' "$state/migrate.log" || fail 'lost migration log'
    ! compgen -G "$state/seed-*" >/dev/null || fail 'seed secret leaked'
    case $fault in
        bind) jq -e '.ids[.stack_id+"-app"] == "fixture"' "$state/connection.json" >/dev/null ;;
        signup) grep -q 'signup failed' "$tmp/error" || fail 'seed did not reach signup' ;;
        link) grep -q 'Verification URL' "$tmp/error" || fail 'missing verification diagnostic' ;;
    esac
done
# Interrupt the runner with a child still active. Its cleanup deadline must not keep Node alive.
cat >"$tmp/git" <<'STUB'
#!/usr/bin/env bash
kill -TERM "$PPID"
exec sleep 30
STUB
chmod +x "$tmp/git"
result=0
DEV_STACK_TEST_PARENT=$tmp timeout -k 2s 12s node --trace-exit "$root/scripts/dev_stack_test.mjs" \
    >"$tmp/runner.log" 2>&1 || result=$?
[[ $result == 143 ]] && grep -q 'interrupted by SIGTERM' "$tmp/runner.log" || fail "runner exit $result"
! grep -q 'Exited the environment' "$tmp/runner.log" || fail 'runner forced exit before timers drained'
echo 'Stack failure regressions: PASS'
