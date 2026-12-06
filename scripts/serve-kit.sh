#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OPEN=0

for arg in "$@"; do
  case "$arg" in
    --open)
      OPEN=1
      ;;
    --no-open)
      OPEN=0
      ;;
    -h|--help)
      cat <<'EOF'
Usage: scripts/serve-kit.sh [--open]

Ensures the single-host stddoc daemon is running on 127.0.0.1:33333 and mounts
all 5 connected std-doc suite kits onto STDDOC_HOST_URL=http://127.0.0.1:33333:
  - self-doc              (self-doc/published)
  - meet-std-doc          (style-interview/demo/published)
  - codraw-demo           (examples/canvas/published)
  - visual-dictionary     (examples/visual-dictionary/published)
  - multiplayer-quickstart (examples/multiplayer-quickstart/published)

Options:
  --open     Open the Top Entrance (http://127.0.0.1:33333/d/self-doc/) in your browser
  --no-open  Print URLs without opening a browser (default)
EOF
      exit 0
      ;;
    *)
      echo "serve-kit.sh: unknown option: $arg" >&2
      exit 2
      ;;
  esac
done

BIN="${STDDOC_BIN:-}"
if [ -z "$BIN" ] || [ ! -x "$BIN" ]; then
  if [ -x "$ROOT/go/stddoc" ]; then
    BIN="$ROOT/go/stddoc"
  else
    echo "[serve-kit] building $ROOT/go/stddoc..."
    (cd "$ROOT/go" && go build -o stddoc ./cmd/stddoc)
    BIN="$ROOT/go/stddoc"
  fi
fi

export STDDOC_LIB="$ROOT/go/stddoc-lib"
export STDDOC_HOST_URL="${STDDOC_HOST_URL:-http://127.0.0.1:33333}"
HOST_BASE="${STDDOC_HOST_URL%/}"

is_healthy() {
  if command -v curl >/dev/null 2>&1; then
    curl -sf "${HOST_BASE}/health" >/dev/null 2>&1
  else
    "$BIN" daemon status >/dev/null 2>&1
  fi
}

if ! is_healthy; then
  "$BIN" daemon start --port 33333 --plugins "$ROOT/go/stddoc-lib"
fi

mount_kit() {
  local slug="$1"
  local rel_dir="$2"
  local note="$3"
  local abs_dir="$ROOT/$rel_dir"
  if [ ! -d "$abs_dir" ]; then
    echo "[serve-kit] warn: skipping $slug ($abs_dir not found)" >&2
    return 0
  fi
  "$BIN" serve "$abs_dir" --slug "$slug" --note "$note" --plugins "$ROOT/go/stddoc-lib"
}

mount_kit "self-doc" "self-doc/published" "Top Entrance & Engine Reference"
mount_kit "meet-std-doc" "style-interview/demo/published" "First-Run / Intro Pack"
mount_kit "codraw-demo" "examples/canvas/published" "Co-Draw Live Studio"
mount_kit "visual-dictionary" "examples/visual-dictionary/published" "Visual Dictionary & 98/98 Example Library"
mount_kit "multiplayer-quickstart" "examples/multiplayer-quickstart/published" "Full Multiplayer Docs & Examples"

TOP_URL="${HOST_BASE}/d/self-doc/"
echo ""
echo "Top Entrance: ${TOP_URL}"
echo "Host Hub:     ${HOST_BASE}/"

if [ "$OPEN" -eq 1 ]; then
  if command -v open >/dev/null 2>&1; then
    open "$TOP_URL"
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$TOP_URL"
  fi
fi
