#!/usr/bin/env bash
# Runs docgate locally with its own guide as docs and asks Claude Code, through docgate's MCP
# server, a question only the guide answers. Needs go, node, curl and a signed-in `claude`.
# Not part of CI: it uses a Claude account.
#
# With --private it serves the guide as public and as private part and keeps running, so you can
# sign in from an interactive Claude Code. That needs a GitHub OAuth App with the callback
# http://localhost:18080/_auth/callback and its values in GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET
# and ALLOWED_USERS.
#
# Usage: scripts/mcp-probe.sh [--private]
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
readonly ROOT
readonly PORT=${PORT:-18080}
readonly BASE_URL="http://localhost:$PORT"
readonly LOG_PREFIX=mcp-probe

log() { printf '%s: %s\n' "$LOG_PREFIX" "$*" >&2; }
fail() {
    log "FAIL: $*"
    exit 1
}

work_dir=$(mktemp -d)
server_pid=
cleanup() {
    if [ -n "$server_pid" ]; then
        kill "$server_pid" 2>/dev/null || true
    fi
    rm -rf "$work_dir"
}
trap cleanup EXIT

# build_docs builds the guide for each area given.
build_docs() {
    local area
    for area in "$@"; do
        log "building the guide with base /main/$area/"
        (cd "$ROOT/site" && npx vitepress build --base "/main/$area/" --outDir "$work_dir/site/$area" >/dev/null)
        test -f "$work_dir/site/$area/llms.txt" || fail "the build wrote no llms.txt; is vitepress-plugin-llms installed?"
    done
    COPYFILE_DISABLE=1 tar -czf "$work_dir/site.tar.gz" -C "$work_dir/site" .
}

start_docgate() {
    local token
    token=$(openssl rand -hex 32)
    log "starting docgate on $BASE_URL"
    (cd "$ROOT" && go build -o "$work_dir/docgate" ./cmd/docgate)
    PUBLIC_URL="$BASE_URL" GITHUB_CLIENT_ID=${GITHUB_CLIENT_ID:-probe} \
        GITHUB_CLIENT_SECRET=${GITHUB_CLIENT_SECRET:-probe} ALLOWED_USERS=${ALLOWED_USERS:-1} \
        SESSION_SECRET=$(openssl rand -hex 32) DEPLOY_TOKEN="$token" DATA_DIR="$work_dir/data" \
        LISTEN_ADDR="localhost:$PORT" "$work_dir/docgate" >"$work_dir/docgate.log" 2>&1 &
    server_pid=$!
    local _
    for _ in $(seq 1 50); do
        if curl -fsS "$BASE_URL/_health" >/dev/null 2>&1; then
            curl -fsS -X PUT -H "Authorization: Bearer $token" --data-binary "@$work_dir/site.tar.gz" \
                "$BASE_URL/_api/v1/sites/main" >/dev/null
            return
        fi
        sleep 0.2
    done
    fail "docgate did not start; log: $(cat "$work_dir/docgate.log")"
}

ask_claude() {
    printf '{"mcpServers":{"docgate":{"type":"http","url":"%s/_mcp"}}}' "$BASE_URL" >"$work_dir/mcp.json"
    log "asking Claude Code through the MCP server"
    (cd "$work_dir" && claude -p \
        "Use the docgate search_docs and read_page tools to find out on which port docgate serves plain HTTP. Reply with the port number only." \
        --mcp-config "$work_dir/mcp.json" --strict-mcp-config \
        --allowedTools "mcp__docgate__search_docs,mcp__docgate__read_page,mcp__docgate__list_pages" \
        --disallowedTools "Bash,Edit,Write,Read,Glob,Grep,WebFetch,WebSearch,Agent,NotebookEdit,Skill" \
        --output-format text)
}

serve_private() {
    local name
    for name in GITHUB_CLIENT_ID GITHUB_CLIENT_SECRET ALLOWED_USERS; do
        [ -n "${!name:-}" ] || fail "$name is not set; see the comment at the top of this script"
    done
    build_docs public private
    start_docgate
    cat >&2 <<HELP
$LOG_PREFIX: docgate runs on $BASE_URL with the guide as public and private part.
In another terminal:
  claude mcp add --transport http docgate-probe $BASE_URL/_mcp
  claude
Then ask: "Read the private page private/guide/getting-started of docgate-probe".
Claude Code reports that the server needs a sign-in; run /mcp, pick docgate-probe, choose
Authenticate, log in with GitHub, allow access, and ask again. Afterwards:
  claude mcp remove docgate-probe
Press Ctrl-C here to stop docgate. Its log: $work_dir/docgate.log
HELP
    wait "$server_pid"
}

main() {
    local tool
    for tool in go npx curl openssl claude; do
        command -v "$tool" >/dev/null || fail "$tool is missing"
    done
    if [ "${1:-}" = --private ]; then
        serve_private
        return
    fi
    build_docs public
    start_docgate
    local answer
    answer=$(ask_claude)
    log "Claude Code answered: $answer"
    grep -q 8080 <<<"$answer" || fail "the answer lacks 8080"
    grep -q '"tool":"search_docs"' "$work_dir/docgate.log" || fail "docgate logged no search_docs call"
    log "passed"
}

main "$@"
