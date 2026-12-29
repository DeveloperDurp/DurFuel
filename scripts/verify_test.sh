#!/usr/bin/env bash
# Check verification boundaries without a running database or browser.
set -euo pipefail
root=$(pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cd "$tmp"
mkdir -p internal/store/gen
touch manual.go view_templ.go api.gen.go internal/store/gen/query.go
cat >go <<'STUB'
#!/bin/sh
case "$1" in
    tool) echo "$@" >>tools ;;
    list) printf '%s\n' app/unit app/tests/integration app/tests/contract ;;
    test) echo "$@" >packages ;;
    *) exit 1 ;;
esac
STUB
printf '#!/bin/sh\nprintf "%%s\\n" "$@"\n' >wget
chmod +x go wget
export PATH="$tmp:$PATH"

bash "$root/scripts/go_fmt_check.sh"
[[ $(grep -c 'manual.go' tools) == 2 ]]
! grep -Eq 'view_templ|api.gen|query.go' tools || exit 1
bash "$root/scripts/go_unit.sh"
grep -q 'app/unit app/tests/contract$' packages

for endpoint in live ready; do
    APP_BASE_URL=https://demo.example:9443/ PORT=1234 "$root/scripts/healthcheck.sh" "$endpoint" >probe
    grep -Fxq -- '--header=Host: demo.example:9443' probe
    grep -Fxq "http://127.0.0.1:1234/health/$endpoint" probe
done
echo 'Formatting scope, unit selection and health probes: PASS'
