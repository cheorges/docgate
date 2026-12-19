#!/usr/bin/env bash
# Sets up docgate on a server: fetches the Compose file, writes .env with fresh secrets, starts
# docgate and waits until it answers.
#
#   curl -fsSLO https://raw.githubusercontent.com/cheorges/docgate/main/scripts/install.sh
#   bash install.sh [folder]          (default folder: ./docgate)
#
# It asks for what it cannot know. Values already in the environment are used without asking:
# PUBLIC_URL, GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET, and either ALLOWED_USERS (as docgate
# takes it) or ALLOWED_GITHUB_NAMES (user names, comma separated, looked up on GitHub).
# DOCGATE_PORT sets the port on 127.0.0.1, 8080 by default. An existing .env is kept as it is.
set -euo pipefail

readonly SOURCE=${DOCGATE_SOURCE:-https://raw.githubusercontent.com/cheorges/docgate/main}
readonly TARGET=${1:-docgate}
readonly PORT=${DOCGATE_PORT:-8080}

log() { printf 'docgate: %s\n' "$*" >&2; }
die() { log "$*"; exit 1; }

require() {
    command -v docker >/dev/null || die "Docker is missing; install it first."
    docker compose version >/dev/null 2>&1 || die "docker compose is missing; install the Compose plugin first."
    command -v curl >/dev/null || die "curl is missing."
}

# ask <variable> <question> [secret] sets the variable from the environment or from the terminal.
ask() {
    local var=$1 question=$2 secret=${3:-} value
    value=${!var:-}
    while [[ -z "$value" ]]; do
        { : </dev/tty; } 2>/dev/null || die "$var is not set and there is no terminal to ask."
        if [[ -n "$secret" ]]; then
            read -r -s -p "$question: " value </dev/tty
            echo >&2
        else
            read -r -p "$question: " value </dev/tty
        fi
    done
    printf -v "$var" '%s' "$value"
}

# public_url_ok <url> holds what docgate accepts: https, or http on the machine itself. The login
# cookie is secure, so over plain HTTP elsewhere the browser drops it.
public_url_ok() {
    local https='^https://[^/]+' loopback='^http://(localhost|127\.0\.0\.1|\[::1\])(:[0-9]+)?(/|$)'
    [[ $1 =~ $https || $1 =~ $loopback ]]
}

random_secret() {
    if command -v openssl >/dev/null; then
        openssl rand -hex 32
    else
        head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n'
    fi
}

# github_user <name> prints <account number>:<name>, looked up on GitHub.
github_user() {
    local name=$1 body id
    [[ "$name" =~ ^[A-Za-z0-9-]+$ ]] || die "'$name' is not a GitHub user name."
    body=$(curl -fsS "https://api.github.com/users/$name") || die "GitHub knows no user '$name'."
    id=$(sed -n 's/^  "id": \([0-9][0-9]*\),$/\1/p' <<<"$body" | head -n 1)
    [[ -n "$id" ]] || die "GitHub gave no account number for '$name'."
    printf '%s:%s' "$id" "$name"
}

allowed_users() {
    if [[ -n "${ALLOWED_USERS:-}" ]]; then
        printf '%s' "$ALLOWED_USERS"
        return
    fi
    ask ALLOWED_GITHUB_NAMES "GitHub user names allowed into the private part, comma separated"
    local name user list=""
    IFS=',' read -r -a names <<<"$ALLOWED_GITHUB_NAMES"
    for name in "${names[@]}"; do
        name=$(tr -d '[:space:]' <<<"$name")
        [[ -n "$name" ]] || continue
        # set -e does not reach into command substitutions, so a failed lookup stops here.
        user=$(github_user "$name") || exit 1
        list+="${list:+,}$user"
    done
    [[ -n "$list" ]] || die "No GitHub user names given."
    printf '%s' "$list"
}

write_env() {
    log "the OAuth App is the one you created at https://github.com/settings/applications/new"
    while :; do
        ask PUBLIC_URL "Address of the docs, e.g. https://docs.example.org"
        PUBLIC_URL=${PUBLIC_URL%/}
        public_url_ok "$PUBLIC_URL" && break
        log "PUBLIC_URL '$PUBLIC_URL' must start with https:// (http:// only for localhost);"
        log "docgate expects a reverse proxy with HTTPS in front of it"
        PUBLIC_URL=
    done
    log "its callback URL must be $PUBLIC_URL/_auth/callback"
    ask GITHUB_CLIENT_ID "Client ID of the OAuth App"
    ask GITHUB_CLIENT_SECRET "Client secret of the OAuth App" secret
    local users
    users=$(allowed_users) || exit 1

    (
        umask 077
        {
            printf 'PUBLIC_URL=%s\n' "$PUBLIC_URL"
            printf 'GITHUB_CLIENT_ID=%s\n' "$GITHUB_CLIENT_ID"
            printf 'GITHUB_CLIENT_SECRET=%s\n' "$GITHUB_CLIENT_SECRET"
            printf 'ALLOWED_USERS=%s\n' "$users"
            printf 'SESSION_SECRET=%s\n' "$(random_secret)"
            printf 'DEPLOY_TOKEN=%s\n' "$(random_secret)"
            printf 'DOCGATE_PORT=%s\n' "$PORT"
        } >.env
    )
    log "wrote $(pwd)/.env, readable only by you"
}

wait_until_up() {
    local _
    for _ in $(seq 1 60); do
        if curl -fsS -o /dev/null "http://127.0.0.1:$PORT/_health" 2>/dev/null; then
            return 0
        fi
        sleep 0.5
    done
    docker compose logs docs >&2 || true
    die "docgate does not answer on 127.0.0.1:$PORT; its log is above."
}

main() {
    require
    mkdir -p "$TARGET"
    cd "$TARGET"

    curl -fsSL -o compose.yaml "$SOURCE/examples/compose.yaml"
    if [[ -f .env ]]; then
        log "keeping the existing .env"
    else
        write_env
    fi

    docker compose up -d
    wait_until_up

    local url token
    url=$(sed -n 's/^PUBLIC_URL=//p' .env)
    token=$(sed -n 's/^DEPLOY_TOKEN=//p' .env)
    cat <<EOF

docgate is running on 127.0.0.1:$PORT, in $(pwd).
Point your reverse proxy for $url at it.

In each repository whose docs it serves, run:
  gh variable set DOCS_HOST_URL --body "$url"
  gh secret set DOCS_DEPLOY_TOKEN --body "$token"
EOF
}

main "$@"
