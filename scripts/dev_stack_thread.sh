#!/usr/bin/env bash
# Register one isolated demo stack for this worktree. T3 calls settle in the owning worktree.
set -euo pipefail
umask 077

fail() { printf 'dev-stack-thread: %s\n' "$*" >&2; exit 1; }
[[ $# == 1 || ( $# == 2 && $1 == logs ) ]] ||
    fail 'Usage: dev_stack_thread.sh up|status|logs|seed|down|settle [app|postgres|mailpit]'
action=$1
case $action in up|status|logs|seed|down|settle) ;; *) fail 'Unknown operation' ;; esac
launcher=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/dev_stack.sh
worktree=$(git rev-parse --show-toplevel)
worktree=$(CDPATH= cd -- "$worktree" && pwd -P)
export DEV_STACK_OWNER_WORKTREE=$worktree
if [[ -n ${T3CODE_WORKTREE_PATH:-} ]]; then
    expected=$(CDPATH= cd -- "$T3CODE_WORKTREE_PATH" && pwd -P)
    [[ $expected == "$worktree" ]] || fail 'T3 worktree does not match the current checkout'
fi
registry=$worktree/.local/dev-stack.json
[[ ! -L $worktree/.local && ! -L $registry && ! -L $registry.lock ]] ||
    fail 'Refusing a linked registration path'
mkdir -p -- "$worktree/.local"
exec 8>"$registry.lock"
flock -n 8 || fail 'Another stack operation is active; retry after it finishes'

parent=$(realpath -m -- "${XDG_STATE_HOME:-$HOME/.local/state}/durfuel/worktree-stacks")
[[ $parent != "$worktree" && $parent != "$worktree/"* ]] ||
    fail 'Keep stack state outside the source worktree'

if [[ $action == up ]]; then
    [[ ! -e $registry ]] || fail 'A stack is registered; run down before starting another'
    mkdir -p -- "$parent"
    state=$(mktemp -d "$parent/thread.XXXXXXXXXXXX")/stack
    tmp_registry=$(mktemp "$worktree/.local/dev-stack.json.XXXXXX")
    if ! jq -n --arg source "$worktree" --arg state "$state" \
        '{schema:1,source_dir:$source,state_dir:$state}' >"$tmp_registry"; then
        rm -f -- "$tmp_registry"
        fail 'Failed to write stack registration'
    fi
    mv -- "$tmp_registry" "$registry"
    # Register before startup so an interrupted launch can be cleaned up later.
    if DEV_STACK_SOURCE=$worktree bash "$launcher" up "$state"; then
        exit 0
    else
        result=$?
        # A failed prerequisite check happens before the launcher creates state.
        if [[ ! -e $state ]]; then rm -- "$registry"; fi
        exit "$result"
    fi
fi

if [[ ! -e $registry ]]; then
    [[ $action == settle || $action == down ]] && exit 0
    fail 'No stack is registered for this worktree'
fi
jq -se --arg source "$worktree" --arg parent "$parent/" '
    length == 1 and (.[0] | type == "object") and
    .[0].schema == 1 and .[0].source_dir == $source and
    (.[0].state_dir | type == "string" and startswith($parent))
' "$registry" >/dev/null || fail 'Invalid or copied stack registration'
state=$(jq -ser '.[0].state_dir' "$registry")
canonical_state=$(realpath -m -- "$state")
[[ $canonical_state == "$state" && $canonical_state == "$parent/"* ]] ||
    fail 'Invalid stack state directory'
[[ -d $state && ! -L $state && ! -L $state/operation.lock && -f $state/connection.json && ! -L $state/connection.json ]] ||
    fail 'Missing or linked connection record; registration retained'
jq -se --arg source "$worktree" '
    length == 1 and (.[0] | type == "object") and .[0].source_dir == $source
' "$state/connection.json" >/dev/null || fail 'Stack belongs to another worktree'
case $action in
    down|settle)
        bash "$launcher" down "$state"
        rm -- "$registry"
        ;;
    logs) bash "$launcher" logs "$state" "${2:-app}" ;;
    seed) bash "$launcher" seed "$state" ;;
    status) bash "$launcher" status "$state" ;;
    *) fail 'Unknown operation' ;;
esac
