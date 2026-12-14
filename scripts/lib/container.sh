# shellcheck shell=bash disable=SC2153
# The sourcing script sets these.
: "${IMAGE:?}" "${NAME:?}" "${LOG_PREFIX:?}"
# Helpers for scripts that run a docgate image in a throwaway container. Source it after
# setting IMAGE, NAME and LOG_PREFIX; it sets deploy_token, session_secret, base_url and
# work_dir, and removes container, volume and work_dir on exit.

deploy_token=""
session_secret=""
base_url=""
work_dir=""

log() { echo "$LOG_PREFIX: $*" >&2; }

fail() {
    log "FAIL: $*"
    log "container log:"
    docker logs "$NAME" >&2 2>&1 || true
    exit 1
}

cleanup() {
    docker rm -f "$NAME" >/dev/null 2>&1 || true
    docker volume rm "$NAME" >/dev/null 2>&1 || true
    if [[ -n "$work_dir" ]]; then
        rm -rf "$work_dir"
    fi
}
trap cleanup EXIT
# A cancelled CI run sends TERM; leave through EXIT so the container and volume go too.
trap 'exit 130' INT TERM

require() {
    local tool
    for tool in "$@"; do
        command -v "$tool" >/dev/null || { log "$tool is missing"; exit 1; }
    done
}

# start_container starts the image with a fresh named volume, as on a new server: the image
# must make /data writable for UID 65532. It waits until docgate answers.
start_container() {
    work_dir=$(mktemp -d)
    deploy_token="test-deploy-token-$(openssl rand -hex 16)"
    session_secret=$(openssl rand -hex 32)
    docker volume create "$NAME" >/dev/null
    docker run -d --name "$NAME" \
        --mount "type=volume,src=$NAME,dst=/data" \
        -p 127.0.0.1::8080 \
        -e PUBLIC_URL=https://docs.example.org \
        -e GITHUB_CLIENT_ID=test-client \
        -e GITHUB_CLIENT_SECRET=test-secret \
        -e ALLOWED_USERS=1001:tester \
        -e SESSION_SECRET="$session_secret" \
        -e DEPLOY_TOKEN="$deploy_token" \
        "$IMAGE" >/dev/null
    local port _
    port=$(docker port "$NAME" 8080/tcp | head -n 1 | sed 's/.*://')
    base_url="http://127.0.0.1:$port"
    for _ in $(seq 1 50); do
        if curl -fsS "$base_url/_healthz" >/dev/null 2>&1; then
            log "running $IMAGE at $base_url"
            return 0
        fi
        if [[ "$(docker inspect -f '{{.State.Running}}' "$NAME")" != "true" ]]; then
            fail "container stopped"
        fi
        sleep 0.2
    done
    fail "no answer on /_healthz after 10 seconds"
}

# check <what> <want> <got>
check() {
    if [[ "$3" != "$2" ]]; then
        fail "$1: got '$3', want '$2'"
    fi
    log "ok: $1"
}

# status_of <curl args...> prints the status code of a request.
status_of() {
    curl -sS -o /dev/null -w '%{http_code}' "$@"
}

# header_of <name> <url> [curl args...] prints one response header of a GET.
header_of() {
    local name=$1 url=$2
    shift 2
    curl -sS -o /dev/null -D - "$@" "$url" | tr -d '\r' |
        awk -v name="$name" 'tolower($1) == tolower(name ":") { sub(/^[^:]*: /, ""); print }'
}
