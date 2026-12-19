#!/usr/bin/env bash
# Starts a built docgate image with a fresh volume, uploads a site and checks what a reader
# and an anonymous visitor of the private area get back.
#
# Usage: scripts/smoke-test.sh <image>
set -euo pipefail

readonly IMAGE=${1:?usage: smoke-test.sh <image>}
readonly NAME="docgate-smoke-$$"
readonly LOG_PREFIX=smoke
# shellcheck source=scripts/lib/container.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/container.sh"

build_archive() {
    local site="$work_dir/site"
    mkdir -p "$site/public/assets" "$site/private/assets"
    printf 'smoke public' >"$site/public/index.html"
    printf 'console.log(1)' >"$site/public/assets/app.Ab12Cd34.js"
    printf 'smoke private' >"$site/private/index.html"
    printf 'secret script' >"$site/private/assets/app.Ef56Gh78.js"
    printf '# Smoke\n\nsmoke markdown for MCP\n' >"$site/public/smoke.md"
    printf '# Secret\n\nsecret markdown for MCP\n' >"$site/private/secret.md"
    # macOS tar adds AppleDouble entries (._*) for extended attributes unless told not to;
    # docgate rejects them as files outside public/ and private/.
    COPYFILE_DISABLE=1 tar -czf "$work_dir/site.tar.gz" -C "$site" .
}

# mcp posts one JSON-RPC message to the MCP endpoint and prints the answer.
mcp() {
    curl -fsS -H 'Content-Type: application/json' --data "$1" "$base_url/_mcp"
}

main() {
    require docker curl openssl tar
    start_container

    check "healthcheck command in the image" "0" "$(docker exec "$NAME" /docgate healthcheck >/dev/null 2>&1; echo $?)"
    check "runs as UID 65532" "65532:65532" "$(docker inspect -f '{{.Config.User}}' "$IMAGE")"
    check "info page" "200" "$(status_of "$base_url/_info")"

    build_archive
    check "upload without token" "401" \
        "$(status_of -X PUT --data-binary "@$work_dir/site.tar.gz" "$base_url/_api/v1/sites/main")"
    check "upload" "201" \
        "$(status_of -X PUT -H "Authorization: Bearer $deploy_token" --data-binary "@$work_dir/site.tar.gz" "$base_url/_api/v1/sites/main")"

    check "start page redirects" "/main/public/" "$(header_of Location "$base_url/")"
    check "public page" "smoke public" "$(curl -fsS "$base_url/main/public/")"
    check "hashed asset cached for a year" "public, max-age=31536000, immutable" \
        "$(header_of Cache-Control "$base_url/main/public/assets/app.Ab12Cd34.js")"
    check "security header" "DENY" "$(header_of X-Frame-Options "$base_url/main/public/")"

    local path
    for path in /main/private/ /main/private/assets/app.Ef56Gh78.js /unknown/private/; do
        check "private $path without login" "302" "$(status_of "$base_url$path")"
        check "private $path goes to login" "/_auth/login?next=$(printf '%s' "$path" | sed 's#/#%2F#g')" \
            "$(header_of Location "$base_url$path")"
        if grep -q -e 'smoke private' -e 'secret script' <<<"$(curl -sS "$base_url$path")"; then
            fail "private $path: body shows private content"
        fi
    done

    check "MCP initialize" '"protocolVersion":"2025-11-25"' \
        "$(mcp '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}' | grep -o '"protocolVersion":"[^"]*"')"
    local found
    found=$(mcp '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_docs","arguments":{"query":"markdown","area":"all"}}}')
    check "MCP search finds the public page" "public/smoke" "$(grep -o 'public/smoke' <<<"$found" | head -n 1)"
    if grep -q 'secret markdown' <<<"$found"; then
        fail "MCP search without sign-in shows private content"
    fi

    check "login sends to GitHub" "https://github.com/login/oauth/authorize" \
        "$(header_of Location "$base_url/_auth/login?next=/main/private/" | sed 's/?.*//')"

    local logs
    logs=$(docker logs "$NAME" 2>&1)
    if grep -q -F -e "$deploy_token" <<<"$logs"; then
        fail "the log holds the deploy token"
    fi
    if grep -v -q '^{' <<<"$logs"; then
        fail "the log has lines that are not JSON"
    fi
    log "ok: log is JSON without the deploy token"
    log "passed"
}

main "$@"
