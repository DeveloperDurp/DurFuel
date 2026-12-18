#!/usr/bin/env bash
# Private per-stack demo environments for Durfuel. State is data, never executable shell input.
set -euo pipefail
umask 077

root=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
fail() { printf 'dev-stack: %s\n' "$*" >&2; exit 1; }
[[ $# == 2 || ( $# == 3 && $1 == logs ) ]] ||
    fail 'Usage: dev_stack.sh up|status|logs|seed|down STATE_DIRECTORY [app|postgres|mailpit]'
action=$1
case $action in up|status|logs|seed|down) ;; *) fail 'Unknown operation' ;; esac
for tool in jq openssl curl timeout flock realpath; do
    command -v "$tool" >/dev/null || fail "Missing prerequisite: $tool"
done
[[ $2 != *$'\n'* && $2 != *','* && $2 != *':'* ]] || fail 'Unsupported state path'
IFS= read -r -d '' lexical_state < <(realpath -msz -- "$2")
IFS= read -r -d '' state < <(realpath -mz -- "$2")
[[ $state != *$'\n'* && $state != *','* && $state != *':'* ]] || fail 'Unsupported state path'
if [[ $action != up && ( $lexical_state != "$state" || -L $lexical_state ) ]]; then
    fail 'Invalid or linked state directory'
fi

seed_enabled=${DEV_STACK_SEED:-1}
case $seed_enabled in 0|1) ;; *) fail 'DEV_STACK_SEED must be 0 or 1' ;; esac

detect_runtime_and_socket() {
    local requested_runtime=${DEV_STACK_RUNTIME:-}
    local requested_socket=${DEV_STACK_SOCKET:-}
    local env_docker_socket=''
    if [[ ${DOCKER_HOST:-} == unix://* ]]; then
        env_docker_socket=${DOCKER_HOST#unix://}
    fi
    local podman_default=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock

    if [[ -n $requested_runtime ]]; then
        runtime=$requested_runtime
        case $runtime in podman|docker) ;; *) fail 'Use podman or docker' ;; esac
        if [[ -n $requested_socket ]]; then
            socket=$requested_socket
        elif [[ $runtime == podman ]]; then
            socket=$podman_default
        elif [[ -n $env_docker_socket ]]; then
            socket=$env_docker_socket
        else
            socket=/var/run/docker.sock
        fi
        return 0
    fi

    if [[ -n $requested_socket ]]; then
        fail 'Set DEV_STACK_RUNTIME when overriding DEV_STACK_SOCKET'
    fi
    if [[ -n $env_docker_socket && -S $env_docker_socket ]] && command -v docker >/dev/null; then
        runtime=docker
        socket=$env_docker_socket
    elif command -v podman >/dev/null && [[ -S $podman_default ]]; then
        runtime=podman
        socket=$podman_default
    elif command -v docker >/dev/null && [[ -S /var/run/docker.sock ]]; then
        runtime=docker
        socket=/var/run/docker.sock
    else
        fail 'No local Docker or rootless Podman Unix socket found'
    fi
}

if [[ $action == up ]]; then
    detect_runtime_and_socket
else
    [[ -d $state && ! -L $state && ! -L $state/operation.lock ]] || fail 'Invalid or linked state directory'
    [[ -f $state/connection.json && ! -L $state/connection.json ]] || fail 'Missing connection record'
    jq -se 'length == 1 and (.[0] | type == "object")' "$state/connection.json" >/dev/null ||
        fail 'Invalid connection record'
    runtime=$(jq -ser '.[0].runtime' "$state/connection.json")
    socket=$(jq -ser '.[0].socket' "$state/connection.json")
fi
case $runtime in podman|docker) ;; *) fail 'Use podman or docker' ;; esac
command -v "$runtime" >/dev/null || fail "Missing runtime: $runtime"
# Use only a local Unix socket. Do not inherit a remote engine or context accidentally.
[[ $socket == /* && -S $socket ]] || fail 'Start the selected local runtime socket first'
unset DOCKER_HOST DOCKER_CONTEXT CONTAINER_HOST CONTAINER_CONNECTION
engine_cmd=("$runtime")
if [[ $runtime == podman ]]; then
    engine_cmd+=(--remote "--url=unix://$socket")
else
    engine_cmd+=("--host=unix://$socket")
fi
engine() {
    local budget=60
    local -a fg=(--foreground)
    if [[ -n ${cleanup_deadline:-} ]]; then
        budget=$((cleanup_deadline - SECONDS))
        ((budget > 0)) || return 124
        ((budget <= 60)) || budget=60
        fg=()
    fi
    timeout "${fg[@]}" --signal=TERM --kill-after=5s "${budget}s" "${engine_cmd[@]}" "$@"
}
engine info >/dev/null
if [[ $runtime == podman ]]; then
    [[ $(engine info --format '{{.Host.Security.Rootless}}') == true ]] || fail 'Podman must be rootless'
fi

record() {
    local tmp
    tmp=$(mktemp "$state/connection.json.XXXXXX")
    if ! jq "$@" "$state/connection.json" >"$tmp"; then
        rm -f -- "$tmp"
        return 1
    fi
    mv -- "$tmp" "$state/connection.json"
}

resource_identity() {
    local kind=$1 info=$2
    if [[ $kind == volume ]]; then
        jq -er '.[0] | (.Labels // .labels) | .["io.durfuel.dev-volume-id"] // empty' <<<"$info"
    else
        jq -er '.[0] | .Id // .ID // .id // empty' <<<"$info"
    fi
}

# Check ownership labels (including exact worktree match) and recorded immutable ID.
# Mode: "require-id" (default) requires a recorded ID; "allow-unrecorded" is used only
# during initial registration or mid-startup rollback before remember() runs.
inspect_owned() {
    local kind=$1 name=$2 mode=${3:-require-id} info id expected
    info=$(engine "$kind" inspect "$name") || return 1
    jq -e --arg stack "$stack" --arg run "$run" --arg state "$state" \
        --arg owner "${DEV_STACK_OWNER_WORKTREE:-}" '
        .[0] | (.Config.Labels // .Labels // .labels) |
        .["io.durfuel.dev-stack"] == $stack and
        .["io.durfuel.dev-run"] == $run and
        .["io.durfuel.dev-state"] == $state and
        ((.["io.durfuel.dev-worktree"] // "") == $owner)
    ' <<<"$info" >/dev/null || { printf 'Refusing foreign resource: %s\n' "$name" >&2; return 1; }
    id=$(resource_identity "$kind" "$info") || { printf 'Missing resource identity: %s\n' "$name" >&2; return 1; }
    expected=$(jq -sr --arg name "$name" '.[0].ids[$name] // empty' "$state/connection.json")
    if [[ $mode == require-id && -z $expected ]]; then
        printf 'Missing recorded resource ID: %s\n' "$name" >&2
        return 1
    fi
    [[ -z $expected || $id == "$expected" ]] || { printf 'Resource ID changed: %s\n' "$name" >&2; return 1; }
    printf '%s\n' "$info"
}

remember() {
    local kind=$1 name=$2 info id
    info=$(inspect_owned "$kind" "$name" allow-unrecorded)
    id=$(resource_identity "$kind" "$info")
    record --arg name "$name" --arg id "$id" '.ids[$name] = $id'
}

# Return empty output only when a complete successful listing confirms absence.
inspect_present() {
    local kind=$1 name=$2 info names
    if info=$(engine "$kind" inspect "$name" 2>/dev/null); then
        printf '%s\n' "$info"
        return 0
    fi
    case $kind in
        container) names=$(engine container ls --all --format '{{.Names}}') || return 1 ;;
        volume) names=$(engine volume ls --format '{{.Name}}') || return 1 ;;
        network) names=$(engine network ls --format '{{.Name}}') || return 1 ;;
        image) names=$(engine image ls --all --format '{{.Repository}}:{{.Tag}}') || return 1 ;;
        *) return 1 ;;
    esac
    if [[ $'\n'$names$'\n' == *$'\n'"$name"$'\n'* ]]; then
        printf 'Inspection failed for existing resource: %s\n' "$name" >&2
        return 1
    fi
}

cleanup_resources() {
    local mode=${1:-require-id} kind name info id entry
    local -a fixed_resources=(
        "container:$postgres"
        "container:$mailpit"
        "container:$migrate"
        "container:$app"
        "volume:$stack-postgres-data"
        "volume:$stack-runtime"
        "network:$stack"
        "image:$image"
    )
    cleanup_deadline=$((SECONDS + 180))
    # Verify every surviving fixed resource before the first mutation.
    for entry in "${fixed_resources[@]}"; do
        kind=${entry%%:*}
        name=${entry#*:}
        info=$(inspect_present "$kind" "$name") || return 1
        if [[ -n $info ]]; then
            inspect_owned "$kind" "$name" "$mode" >/dev/null || return 1
        fi
    done
    for name in "$app" "$migrate" "$mailpit" "$postgres"; do
        info=$(inspect_present container "$name") || return 1
        if [[ -n $info ]]; then
            info=$(inspect_owned container "$name" "$mode") || return 1
            id=$(jq -er '.[0] | .Id // .ID' <<<"$info")
            engine stop --time=20 "$id" >/dev/null || return 1
            engine rm "$id" >/dev/null || return 1
        fi
    done
    for name in "$stack-postgres-data" "$stack-runtime"; do
        info=$(inspect_present volume "$name") || return 1
        if [[ -n $info ]]; then
            inspect_owned volume "$name" "$mode" >/dev/null || return 1
            engine volume rm "$name" >/dev/null || return 1
        fi
    done
    info=$(inspect_present network "$stack") || return 1
    if [[ -n $info ]]; then
        info=$(inspect_owned network "$stack" "$mode") || return 1
        id=$(jq -er '.[0] | .Id // .ID // .id' <<<"$info")
        engine network rm "$id" >/dev/null || return 1
    fi
    info=$(inspect_present image "$image") || return 1
    if [[ -n $info ]]; then
        inspect_owned image "$image" "$mode" >/dev/null || return 1
        engine image rm --no-prune "$image" >/dev/null || return 1
    fi
    record '.status = "down"'
}

seed_demo_data() {
    local app_binding app_port mailpit_binding mailpit_port app_url mailpit_url
    local email password cookie_jar pw_file csrf msg_id msg_text verify_url
    local vehicles_html vehicle_id outback_id maverick_id tmp_login
    local -a app_curl mailpit_curl

    # Always derive seed endpoints from live verified container loopback bindings, never editable JSON.
    app_binding=$(engine port "$app" 8080/tcp)
    [[ $app_binding =~ ^127\.0\.0\.1:([0-9]+)$ ]] || fail "Unexpected app binding during seed: $app_binding"
    app_port=${BASH_REMATCH[1]}
    app_url=http://localhost:$app_port

    mailpit_binding=$(engine port "$mailpit" 8025/tcp)
    [[ $mailpit_binding =~ ^127\.0\.0\.1:([0-9]+)$ ]] || fail "Unexpected Mailpit binding during seed: $mailpit_binding"
    mailpit_port=${BASH_REMATCH[1]}
    mailpit_url=http://127.0.0.1:$mailpit_port

    app_curl=(curl --noproxy '*' --globoff --silent --fail --resolve "localhost:${app_port}:127.0.0.1")
    mailpit_curl=(curl --noproxy '*' --globoff --silent --fail)

    email=${DEV_STACK_DEMO_EMAIL:-demo@fueltracker.local}
    password="Demo-$(openssl rand -hex 12)"
    cookie_jar=$(mktemp "$state/seed-cookies.XXXXXX")
    pw_file=$(mktemp "$state/seed-password.XXXXXX")
    trap 'rm -f -- "$cookie_jar" "$pw_file"' RETURN
    printf '%s' "$password" >"$pw_file"

    extract_csrf() {
        awk '$6 == "csrf_token" { print $7 }' "$cookie_jar" | tail -n 1
    }

    "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
        -- "$app_url/signup" >/dev/null
    csrf=$(extract_csrf)
    [[ -n $csrf ]] || fail 'Missing CSRF cookie during demo seed'

    "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
        -H "Origin: $app_url" \
        --data-urlencode "csrf_token=$csrf" \
        --data-urlencode "email=$email" \
        --data-urlencode "password@$pw_file" \
        -- "$app_url/signup" >/dev/null

    # Poll Mailpit for the verification email and follow the verification link.
    msg_id=''
    local mail_deadline=$((SECONDS + 30))
    while ((SECONDS < mail_deadline)); do
        msg_id=$("${mailpit_curl[@]}" -- "$mailpit_url/api/v1/messages" | \
            jq -r --arg email "$email" '.messages[] | select(.To[]?.Address == $email) | .ID' | head -n 1)
        [[ -n $msg_id ]] && break
        sleep 0.25
    done
    [[ $msg_id =~ ^[A-Za-z0-9_-]+$ ]] || fail 'Verification email did not arrive in Mailpit'

    msg_text=$("${mailpit_curl[@]}" -- "$mailpit_url/api/v1/message/$msg_id" | jq -r '.Text // .HTML // ""')
    verify_url=$(printf '%s\n' "$msg_text" | grep -oE 'https?://[^[:space:]"<>]+/verify\?token=[^[:space:]"<>]+' | head -n 1)
    [[ $verify_url == "$app_url/verify?token="* && $verify_url =~ ^http://localhost:[0-9]+/verify\?token=[A-Za-z0-9._~%+-]+$ ]] ||
        fail 'Verification URL did not match expected stack origin'

    "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
        -- "$verify_url" >/dev/null

    # Sign in with the verified demo user.
    "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
        -- "$app_url/login" >/dev/null
    csrf=$(extract_csrf)
    "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
        -H "Origin: $app_url" \
        --data-urlencode "csrf_token=$csrf" \
        --data-urlencode "email=$email" \
        --data-urlencode "password@$pw_file" \
        -- "$app_url/login" >/dev/null

    # Create two sample vehicles.
    create_vehicle() {
        local nickname=$1 make=$2 model=$3 year=$4 mode=$5
        csrf=$(extract_csrf)
        "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
            -H "Origin: $app_url" \
            --data-urlencode "csrf_token=$csrf" \
            --data-urlencode "nickname=$nickname" \
            --data-urlencode "make=$make" \
            --data-urlencode "model=$model" \
            --data-urlencode "year=$year" \
            --data-urlencode "mode=$mode" \
            --data-urlencode "distance_unit=mi" \
            --data-urlencode "volume_unit=gal_us" \
            --data-urlencode "currency=USD" \
            -- "$app_url/vehicles" >/dev/null
        vehicles_html=$("${app_curl[@]}" --cookie "$cookie_jar" -- "$app_url/vehicles")
        vehicle_id=$(printf '%s\n' "$vehicles_html" | \
            grep -oE '/vehicles/[0-9a-f-]{36}/edit' | \
            sed -E 's|^/vehicles/([^/]+)/edit$|\1|' | head -n 1)
    }

    create_vehicle 'Daily Commuter' 'Subaru' 'Outback' '2022' 'odometer'
    outback_id=$vehicle_id
    [[ -n $outback_id ]] || fail 'Could not determine seeded Outback vehicle ID'

    create_vehicle 'Weekend Truck' 'Ford' 'Maverick' '2024' 'odometer'
    maverick_id=$(printf '%s\n' "$vehicles_html" | \
        grep -oE '/vehicles/[0-9a-f-]{36}/edit' | \
        sed -E 's|^/vehicles/([^/]+)/edit$|\1|' | grep -vxF "$outback_id" | head -n 1)
    [[ -n $maverick_id ]] || fail 'Could not determine seeded Maverick vehicle ID'

    days_ago() {
        local days=$1 time_of_day=$2
        if date -u -d "${days} days ago" "+%Y-%m-%dT${time_of_day}" 2>/dev/null; then
            return 0
        fi
        date -u -v-"${days}"d "+%Y-%m-%dT${time_of_day}"
    }

    add_entry() {
        local vid=$1 occurred_at=$2 distance=$3 volume=$4 unit_price=$5 fill_status=$6 mode=$7 notes=$8
        csrf=$(extract_csrf)
        "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
            -H "Origin: $app_url" \
            --data-urlencode "csrf_token=$csrf" \
            --data-urlencode "occurred_at=$occurred_at" \
            --data-urlencode "distance=$distance" \
            --data-urlencode "distance_unit=mi" \
            --data-urlencode "volume=$volume" \
            --data-urlencode "volume_unit=gal_us" \
            --data-urlencode "unit_price=$unit_price" \
            --data-urlencode "currency=USD" \
            --data-urlencode "fill_status=$fill_status" \
            --data-urlencode "vehicle_mode=$mode" \
            --data-urlencode "notes=$notes" \
            -- "$app_url/vehicles/$vid/fuel-entries" >/dev/null
    }

    # Seed realistic fill-up history across recent weeks relative to today.
    local d1 d2 d3 d4 d5 d6
    d1=$(days_ago 42 '08:15')
    d2=$(days_ago 34 '17:40')
    d3=$(days_ago 25 '09:10')
    d4=$(days_ago 17 '18:05')
    d5=$(days_ago 9 '07:50')
    d6=$(days_ago 2 '16:30')

    add_entry "$outback_id" "$d1" '28420' '13.20' '3.49' 'full'    'odometer' 'Baseline full tank'
    add_entry "$outback_id" "$d2" '28792' '12.65' '3.55' 'full'    'odometer' 'Highway commute week'
    add_entry "$outback_id" "$d3" '29148' '12.40' '3.62' 'full'    'odometer' 'Mixed city and highway'
    add_entry "$outback_id" "$d4" '29360' '7.80'  '3.59' 'partial' 'odometer' 'Quick top-off before trip'
    add_entry "$outback_id" "$d5" '29724' '12.10' '3.45' 'full'    'odometer' 'Mountain road trip'
    add_entry "$outback_id" "$d6" '30110' '12.85' '3.39' 'full'    'odometer' 'Regular 87 unleaded'

    add_entry "$maverick_id" "$d2" '11420' '10.40' '3.55' 'full' 'odometer' 'Hardware store run'
    add_entry "$maverick_id" "$d4" '11810' '11.15' '3.59' 'full' 'odometer' 'Weekend camping gear'
    add_entry "$maverick_id" "$d6" '12158' '9.85'  '3.39' 'full' 'odometer' 'City errands'

    # Sign out the seeding session so /sessions stays tidy for the user.
    csrf=$(extract_csrf)
    "${app_curl[@]}" --cookie-jar "$cookie_jar" --cookie "$cookie_jar" \
        -H "Origin: $app_url" \
        --data-urlencode "csrf_token=$csrf" \
        -- "$app_url/logout" >/dev/null || true

    # Keep generated demo credentials private in the state dir, never in connection.json or argv.
    tmp_login=$(mktemp "$state/demo-login.json.XXXXXX")
    if ! jq -Rs --arg email "$email" '{email:$email,password:.}' <"$pw_file" >"$tmp_login"; then
        rm -f -- "$tmp_login"
        fail 'Failed to write demo login file'
    fi
    mv -- "$tmp_login" "$state/demo-login.json"
    record --arg login_file "$state/demo-login.json" '.seeded = true | .demo_login_file = $login_file'
}

if [[ $action != up ]]; then
    exec 9>"$state/operation.lock"
    flock -n 9 || fail 'Another operation owns this stack'
    jq -se --arg state "$state" '
        length == 1 and (.[0] | type == "object") and
        .[0].state_dir == $state and .[0].schema == 1 and
        (.[0].stack_id | type == "string" and test("^durfuel-dev-[0-9a-f]{24}$")) and
        (.[0].run_id | type == "string" and test("^[0-9a-f]{32}$"))
    ' "$state/connection.json" >/dev/null || fail 'Invalid or copied connection record'
    stack=$(jq -ser '.[0].stack_id' "$state/connection.json")
    run=$(jq -ser '.[0].run_id' "$state/connection.json")
    postgres=$stack-postgres
    mailpit=$stack-mailpit
    migrate=$stack-migrate
    app=$stack-app
    image=localhost/$stack:dev
    # Resource names always come from our generated ID, never from editable metadata.
    jq -se --arg stack "$stack" --arg image "$image" '
        length == 1 and .[0].resources == [
            {kind:"container",name:($stack+"-postgres")},
            {kind:"container",name:($stack+"-mailpit")},
            {kind:"container",name:($stack+"-migrate")},
            {kind:"container",name:($stack+"-app")},
            {kind:"volume",name:($stack+"-postgres-data")},
            {kind:"volume",name:($stack+"-runtime")},
            {kind:"network",name:$stack},
            {kind:"image",name:$image}
        ]
    ' "$state/connection.json" >/dev/null || fail 'Invalid resource manifest'
    case $action in
        down)
            cleanup_resources require-id || fail 'Cleanup unconfirmed; state retained'
            cat "$state/connection.json"
            ;;
        logs)
            service=${3:-app}
            case $service in
                app) name=$app ;;
                postgres) name=$postgres ;;
                mailpit) name=$mailpit ;;
                *) fail 'Use app, postgres, or mailpit' ;;
            esac
            inspect_owned container "$name" require-id >/dev/null
            engine logs --tail=200 "$name"
            ;;
        seed)
            inspect_owned container "$app" require-id >/dev/null
            inspect_owned container "$mailpit" require-id >/dev/null
            seed_demo_data
            cat "$state/connection.json"
            ;;
        status)
            status=down
            if [[ $(jq -sr '.[0].status' "$state/connection.json") != down ]]; then
                status=unavailable
                present=$(inspect_present container "$app") || fail 'Failed to inspect app container'
                if [[ -n $present ]]; then
                    info=$(inspect_owned container "$app" require-id) || fail 'App container ownership check failed'
                    status=$(jq -r '.[0].State.Status' <<<"$info")
                fi
                for dep in "$postgres" "$mailpit"; do
                    present=$(inspect_present container "$dep") || fail "Failed to inspect $dep"
                    if [[ -n $present ]]; then
                        inspect_owned container "$dep" require-id >/dev/null || fail "Container ownership check failed: $dep"
                    fi
                done
            fi
            jq --arg status "$status" '. + {container_state:$status}' "$state/connection.json"
            ;;
        *) fail 'Unknown operation' ;;
    esac
    exit
fi

# An existing directory is never replaced, even after a failed launch.
mkdir -p -- "$(dirname -- "$state")"
mkdir -- "$state" || fail 'State directory exists; use a new directory'
exec 9>"$state/operation.lock"
flock -n 9 || fail 'Another operation owns this stack'
stack=durfuel-dev-$(openssl rand -hex 12)
run=$(openssl rand -hex 16)
postgres=$stack-postgres
mailpit=$stack-mailpit
migrate=$stack-migrate
app=$stack-app
image=localhost/$stack:dev
postgres_image=${DEV_STACK_POSTGRES_IMAGE:-postgres:18.0-alpine}
mailpit_image=${DEV_STACK_MAILPIT_IMAGE:-axllent/mailpit:v1.35.1}
labels=(
    --label "io.durfuel.dev-stack=$stack"
    --label "io.durfuel.dev-run=$run"
    --label "io.durfuel.dev-state=$state"
)
if [[ -n ${DEV_STACK_OWNER_WORKTREE:-} ]]; then
    labels+=(--label "io.durfuel.dev-worktree=$DEV_STACK_OWNER_WORKTREE")
fi
jq -n --arg stack "$stack" --arg run "$run" --arg state "$state" \
    --arg runtime "$runtime" --arg socket "$socket" --arg image "$image" '
    {
        schema: 1,
        stack_id: $stack,
        run_id: $run,
        state_dir: $state,
        runtime: $runtime,
        socket: $socket,
        status: "starting",
        seeded: false,
        ids: {},
        url: null,
        mailpit_url: null,
        demo_login_file: null,
        resources: [
            {kind:"container",name:($stack+"-postgres")},
            {kind:"container",name:($stack+"-mailpit")},
            {kind:"container",name:($stack+"-migrate")},
            {kind:"container",name:($stack+"-app")},
            {kind:"volume",name:($stack+"-postgres-data")},
            {kind:"volume",name:($stack+"-runtime")},
            {kind:"network",name:$stack},
            {kind:"image",name:$image}
        ]
    }
' >"$state/connection.json"

startup_cleanup() {
    local result=$?
    trap - EXIT
    trap '' INT TERM HUP
    if ((result != 0)); then
        engine logs "$postgres" >"$state/postgres.log" 2>&1 || true
        engine logs "$mailpit" >"$state/mailpit.log" 2>&1 || true
        engine logs "$migrate" >"$state/migrate.log" 2>&1 || true
        engine logs "$app" >"$state/app.log" 2>&1 || true
        if ! cleanup_resources allow-unrecorded >>"$state/cleanup.log" 2>&1; then
            printf 'Cleanup unconfirmed. Retry down with %s\n' "$state" >&2
        fi
    fi
    exit "$result"
}
trap startup_cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

source_dir=$(realpath -- "${DEV_STACK_SOURCE:-$root}")
[[ $state != "$source_dir" && $state != "$source_dir/"* ]] || fail 'Keep stack state outside the source worktree'
record --arg source "$source_dir" '.source_dir = $source'
[[ -z ${DEV_STACK_OWNER_WORKTREE:-} || $DEV_STACK_OWNER_WORKTREE == "$source_dir" ]] ||
    fail 'Owner worktree must match the source worktree'

if [[ -n ${DEV_STACK_IMAGE:-} ]]; then
    [[ $DEV_STACK_IMAGE =~ ^[a-zA-Z0-9][a-zA-Z0-9._/:@-]*$ ]] || fail 'Invalid app image reference'
    # Add ownership labels to a private image layer when reusing a prebuilt image.
    printf 'FROM %s\n' "$DEV_STACK_IMAGE" >"$state/Dockerfile"
    timeout --foreground --signal=TERM --kill-after=5s 20m "${engine_cmd[@]}" build \
        --force-rm "${labels[@]}" -t "$image" -f "$state/Dockerfile" "$state" >"$state/build.log" 2>&1 ||
        fail "Image build failed; inspect $state/build.log"
else
    commit=$(git -C "$source_dir" rev-parse --short HEAD 2>/dev/null || printf 'unknown')
    build_date=$(date -u '+%Y-%m-%dT%H:%M:%SZ')
    timeout --foreground --signal=TERM --kill-after=5s 20m "${engine_cmd[@]}" build \
        --force-rm "${labels[@]}" \
        --build-arg "VERSION=dev" \
        --build-arg "COMMIT=$commit" \
        --build-arg "BUILD_DATE=$build_date" \
        -t "$image" "$source_dir" >"$state/build.log" 2>&1 ||
        fail "Image build failed; inspect $state/build.log"
fi
remember image "$image"

engine network create "${labels[@]}" "$stack" >/dev/null
remember network "$stack"

for name in "$stack-postgres-data" "$stack-runtime"; do
    volume_id=$(openssl rand -hex 16)
    engine volume create "${labels[@]}" --label "io.durfuel.dev-volume-id=$volume_id" "$name" >/dev/null
    remember volume "$name"
done

# Initialize the runtime config volume so UID 65532 owns it with mode 0700.
engine run --rm --user=0 --network=none --cap-drop=ALL --cap-add=CHOWN \
    --security-opt=no-new-privileges --memory=64m --cpus=0.25 --pids-limit=32 \
    --volume "$stack-runtime:/run/durfuel" \
    --entrypoint /bin/sh "$image" \
    -c 'chmod 0700 /run/durfuel && chown 65532:65532 /run/durfuel' >/dev/null

# Generate per-stack secrets privately under $state and populate the runtime volume via stdin.
pg_password=$(openssl rand -hex 24)
session_secret=$(openssl rand -hex 32)
csrf_secret=$(openssl rand -hex 32)
printf '%s\n' "$pg_password" >"$state/postgres-password"
printf '%s\n' "$session_secret" >"$state/session-secret"
printf '%s\n' "$csrf_secret" >"$state/csrf-secret"
database_url="postgres://fueltracker:${pg_password}@${postgres}:5432/fueltracker?sslmode=disable"

engine run --rm --user=65532:65532 --network=none --read-only \
    --cap-drop=ALL --security-opt=no-new-privileges \
    --memory=64m --cpus=0.25 --pids-limit=32 \
    --volume "$stack-runtime:/run/durfuel" \
    --entrypoint /bin/sh --interactive "$image" -c '
        umask 077
        IFS= read -r pg_pw
        IFS= read -r db_url
        IFS= read -r sess
        IFS= read -r csrf
        printf "%s\n" "$pg_pw" > /run/durfuel/postgres-password
        printf "%s\n" "$db_url" > /run/durfuel/database-url
        printf "%s\n" "$sess" > /run/durfuel/session-secret
        printf "%s\n" "$csrf" > /run/durfuel/csrf-secret
    ' <<EOF
$pg_password
$database_url
$session_secret
$csrf_secret
EOF

# Start isolated PostgreSQL (private to stack network, password read from file, never in argv/env).
engine create --name "$postgres" "${labels[@]}" --network "$stack" \
    --memory=512m --cpus=1 --pids-limit=256 \
    --volume "$stack-postgres-data:/var/lib/postgresql" \
    --volume "$stack-runtime:/run/durfuel:ro" \
    --env POSTGRES_DB=fueltracker \
    --env POSTGRES_USER=fueltracker \
    --env POSTGRES_PASSWORD_FILE=/run/durfuel/postgres-password \
    "$postgres_image" >/dev/null
remember container "$postgres"
engine start "$postgres" >/dev/null

pg_deadline=$((SECONDS + 60))
while ((SECONDS < pg_deadline)); do
    if engine exec "$postgres" pg_isready -h 127.0.0.1 -p 5432 -U fueltracker -d fueltracker >/dev/null 2>&1; then
        break
    fi
    [[ $(engine container inspect "$postgres" | jq -r '.[0].State.Running') == true ]] ||
        fail 'PostgreSQL exited; inspect postgres.log'
    sleep 0.5
done
engine exec "$postgres" pg_isready -h 127.0.0.1 -p 5432 -U fueltracker -d fueltracker >/dev/null 2>&1 ||
    fail 'PostgreSQL readiness deadline exceeded'

# Start isolated Mailpit (loopback-only web UI/API for email verification & resets).
engine create --name "$mailpit" "${labels[@]}" --network "$stack" \
    --publish 127.0.0.1::8025 \
    --read-only --cap-drop=ALL --security-opt=no-new-privileges \
    --memory=128m --cpus=0.5 --pids-limit=128 \
    --tmpfs /tmp:rw,noexec,nosuid,size=32m \
    "$mailpit_image" >/dev/null
remember container "$mailpit"
engine start "$mailpit" >/dev/null

mailpit_binding=$(engine port "$mailpit" 8025/tcp)
[[ $mailpit_binding =~ ^127\.0\.0\.1:([0-9]+)$ ]] || fail "Unexpected Mailpit binding: $mailpit_binding"
mailpit_port=${BASH_REMATCH[1]}
mailpit_url=http://127.0.0.1:$mailpit_port
record --arg mailpit_url "$mailpit_url" '.mailpit_url = $mailpit_url'

mailpit_deadline=$((SECONDS + 30))
while ((SECONDS < mailpit_deadline)); do
    if curl --noproxy '*' --globoff --silent --fail --max-time 2 -- "$mailpit_url/api/v1/info" >/dev/null; then
        break
    fi
    [[ $(engine container inspect "$mailpit" | jq -r '.[0].State.Running') == true ]] ||
        fail 'Mailpit exited; inspect mailpit.log'
    sleep 0.25
done
curl --noproxy '*' --globoff --silent --fail --max-time 2 -- "$mailpit_url/api/v1/info" >/dev/null ||
    fail 'Mailpit readiness deadline exceeded'

# Run one-shot forward migrations using the stack's own image.
engine create --name "$migrate" "${labels[@]}" --network "$stack" \
    --read-only --cap-drop=ALL --security-opt=no-new-privileges \
    --memory=256m --cpus=1 --pids-limit=128 \
    --tmpfs /tmp:rw,noexec,nosuid,size=32m \
    --volume "$stack-runtime:/run/durfuel:ro" \
    --entrypoint /bin/sh "$image" -c '
        DATABASE_URL=$(cat /run/durfuel/database-url)
        export DATABASE_URL
        exec /usr/local/bin/fueltracker migrate
    ' >/dev/null
remember container "$migrate"

engine start --attach "$migrate" >"$state/migrate.log" 2>&1 || fail 'Database migration failed; inspect migrate.log'
engine rm "$migrate" >/dev/null

pick_loopback_port() {
    if command -v python3 >/dev/null; then
        python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()'
    elif command -v node >/dev/null; then
        node -e 'const s=require("node:net").createServer(); s.listen(0,"127.0.0.1",()=>{console.log(s.address().port); s.close();});'
    else
        printf '%d\n' $((20000 + (0x$(openssl rand -hex 2) % 40000)))
    fi
}

# Start the hardened app container on a dedicated loopback port that persists across container restarts.
app_port=''
for _ in 1 2 3 4 5; do
    candidate_port=$(pick_loopback_port)
    url=${DEV_STACK_PUBLIC_URL:-http://localhost:$candidate_port}
    trusted_host=${url#http://}
    trusted_host=${trusted_host#https://}
    trusted_host=${trusted_host%%/*}
    [[ -n $trusted_host ]] || fail "Invalid public URL: $url"

    engine run --rm --user=65532:65532 --network=none --read-only \
        --cap-drop=ALL --security-opt=no-new-privileges \
        --memory=64m --cpus=0.25 --pids-limit=32 \
        --volume "$stack-runtime:/run/durfuel" \
        --entrypoint /bin/sh --interactive "$image" -c '
            umask 077
            IFS= read -r base_url
            IFS= read -r host
            printf "%s\n" "$host" > /run/durfuel/trusted-host
            printf "%s\n" "$base_url" > /run/durfuel/app-base-url
        ' <<EOF
$url
$trusted_host
EOF

    engine create --name "$app" "${labels[@]}" --network "$stack" \
        --publish "127.0.0.1:${candidate_port}:8080" \
        --read-only --user=65532:65532 \
        --cap-drop=ALL --security-opt=no-new-privileges \
        --memory=512m --cpus=1 --pids-limit=256 \
        --tmpfs /tmp:rw,noexec,nosuid,size=64m \
        --volume "$stack-runtime:/run/durfuel:ro" \
        --health-cmd 'host=$(cat /run/durfuel/trusted-host 2>/dev/null) && test -n "$host" && wget -qO- --header="Host: $host" http://127.0.0.1:8080/health/ready >/dev/null' \
        --health-interval=10s --health-timeout=3s --health-start-period=10s --health-retries=6 \
        --env HOST=0.0.0.0 \
        --env PORT=8080 \
        --env ENVIRONMENT=development \
        --env "SMTP_URL=smtp://${mailpit}:1025" \
        --env OTEL_SERVICE_NAME=fueltracker \
        --entrypoint /bin/sh "$image" -c '
            APP_BASE_URL=$(cat /run/durfuel/app-base-url)
            DATABASE_URL=$(cat /run/durfuel/database-url)
            SESSION_SECRET=$(cat /run/durfuel/session-secret)
            CSRF_SECRET=$(cat /run/durfuel/csrf-secret)
            export APP_BASE_URL DATABASE_URL SESSION_SECRET CSRF_SECRET
            exec /usr/local/bin/fueltracker serve
        ' >/dev/null
    remember container "$app"
    if engine start "$app" >/dev/null 2>"$state/app-start.log"; then
        app_port=$candidate_port
        break
    fi
    engine rm --force "$app" >/dev/null 2>&1 || true
    record --arg name "$app" 'del(.ids[$name])'
done
[[ -n $app_port ]] || fail 'Could not bind an available loopback port for app; inspect app-start.log'
record --arg url "$url" --argjson port "$app_port" '.url = $url | .port = $port'

deadline=$((SECONDS + 60))
while ((SECONDS < deadline)); do
    if curl --noproxy '*' --globoff --silent --fail --max-time 2 \
        -H "Host: $trusted_host" -- "http://127.0.0.1:$app_port/health/ready" >/dev/null; then
        break
    fi
    [[ $(engine container inspect "$app" | jq -r '.[0].State.Running') == true ]] ||
        fail 'App exited; inspect app.log'
    sleep 0.5
done
curl --noproxy '*' --globoff --silent --fail --max-time 2 \
    -H "Host: $trusted_host" -- "http://127.0.0.1:$app_port/health/ready" >/dev/null ||
    fail 'Application readiness deadline exceeded'

if [[ $seed_enabled == 1 && -z ${DEV_STACK_PUBLIC_URL:-} ]]; then
    seed_demo_data
fi

record '.status = "ready"'
cat "$state/connection.json"
