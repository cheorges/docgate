#!/usr/bin/env bash
# Renders overview.html into site/public/overview.gif. Needs node with the playwright package
# (NODE_PATH may point to a node_modules that has it) and ffmpeg; CHROMIUM may name the browser.
#
# Usage: scripts/overview/render.sh
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly DIR
readonly OUT="$DIR/../../site/public/overview.gif"
readonly FPS=15
readonly WIDTH=960

frames=$(mktemp -d)
trap 'rm -rf "$frames"' EXIT

node "$DIR/render.cjs" "$frames" "$FPS"
ffmpeg -loglevel error -y -framerate "$FPS" -i "$frames/f%04d.png" \
    -vf "scale=$WIDTH:-1:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=none" \
    -loop 0 "$OUT"
echo "wrote $OUT ($(du -h "$OUT" | cut -f1))"
