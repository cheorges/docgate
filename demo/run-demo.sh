#!/usr/bin/env bash
# Runs docgate locally with the demo docs in demo/site and a GitHub mock for the login.
# Needs Docker with Compose. The output of every step goes to demo/demo.log.
#
# Usage: demo/run-demo.sh [start] [v1|v2]  build, start, upload the docs, built with VitePress 1
#                                          (v1, the default) or VitePress 2 (v2)
#        demo/run-demo.sh stop             stop and remove containers and data
set -euo pipefail

DEMO_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
readonly DEMO_DIR
readonly BASE_URL=http://localhost:8080
readonly LOG_FILE=$DEMO_DIR/demo.log

compose() { docker compose --project-directory "$DEMO_DIR" -f "$DEMO_DIR/compose.yaml" "$@"; }

# step <title> <command...>: runs the command with its output in the log file and prints one
# line for it. On failure it shows the end of the log and stops.
step() {
    local title=$1 start=$SECONDS
    shift
    printf '  %-34s' "$title"
    printf '\n== %s\n' "$title" >>"$LOG_FILE"
    if "$@" >>"$LOG_FILE" 2>&1; then
        printf 'done (%ss)\n' "$((SECONDS - start))"
        return
    fi
    printf 'failed\n\n'
    tail -n 25 "$LOG_FILE" >&2
    printf '\nThe whole output is in %s\n' "$LOG_FILE" >&2
    exit 1
}

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

random_hex() { od -An -N32 -tx1 /dev/urandom | tr -d ' \n'; }

# write_secrets creates .env with new secrets for this demo; an existing one is kept until stop.
write_secrets() {
    local env_file=$DEMO_DIR/.env
    [[ -f "$env_file" ]] && return
    umask 077
    cat >"$env_file" <<ENV
SESSION_SECRET=$(random_hex)
DEPLOY_TOKEN=$(random_hex)
GITHUB_CLIENT_ID=docgate-demo
GITHUB_CLIENT_SECRET=$(random_hex)
ENV
}

wait_for_docgate() {
    local _
    for _ in $(seq 1 60); do
        curl -fsS "$BASE_URL/_health" && return
        sleep 1
    done
    compose logs docgate
    return 1
}

start() {
    local vitepress=$1 label other
    case "$vitepress" in
        v1) label="VitePress 1" other=v2 ;;
        v2) label="VitePress 2" other=v1 ;;
        *) fail "usage: demo/run-demo.sh [start] [v1|v2] | stop" ;;
    esac
    : >"$LOG_FILE"
    printf '\ndocgate demo, docs built with %s\n\n' "$label"
    step "Creating demo secrets" write_secrets
    step "Building images" compose build
    step "Starting docgate" compose up -d docgate
    step "Starting GitHub mock" compose up -d github-mock
    step "Waiting for docgate" wait_for_docgate
    step "Building demo docs ($vitepress)" compose run --rm -e VITEPRESS="$vitepress" publisher node /publish.mjs build
    step "Uploading docs as branch main" compose run --rm publisher node /publish.mjs upload
    cat <<INFO

Demo is ready: $BASE_URL/

  Private part   $BASE_URL/main/private/
  Other version  demo/run-demo.sh start $other
  Accounts       demo-reader   gets into the private part
                 demo-visitor  is refused
  Claude Code    claude mcp add --transport http docgate-demo $BASE_URL/_mcp
  Stop           demo/run-demo.sh stop
  Log            $LOG_FILE

INFO
}

stop() {
    : >"$LOG_FILE"
    printf '\ndocgate demo\n\n'
    step "Stopping and removing" compose --profile publish down --volumes --remove-orphans
    rm -f "$DEMO_DIR/.env"
    printf '\nDemo removed.\n\n'
}

main() {
    command -v docker >/dev/null || fail "docker is missing"
    command -v curl >/dev/null || fail "curl is missing"
    case "${1:-start}" in
        start) start "${2:-v1}" ;;
        v1 | v2) start "$1" ;;
        stop) stop ;;
        *) fail "usage: demo/run-demo.sh [start] [v1|v2] | stop" ;;
    esac
}

main "$@"
