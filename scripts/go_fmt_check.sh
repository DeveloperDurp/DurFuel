#!/usr/bin/env bash
set -euo pipefail

# The generators own formatting of their outputs.
check() {
    local changes
    changes=$(find . \( -path './.git' -o -path './node_modules' \) -prune -o \
        -name '*.go' ! -name '*_templ.go' ! -name '*.gen.go' ! -path './internal/store/gen/*' -print0 |
        xargs -0 -r go tool "$@")
    if [[ -n $changes ]]; then
        printf '%s check failed:\n%s\n' "$1" "$changes" >&2
        exit 1
    fi
}
check gofumpt -l
check goimports -l -local gitlab.com/fueltracker/fueltracker
