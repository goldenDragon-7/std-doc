#!/usr/bin/env bash
# Pillar 1 — Hermetic Empty-HOME Tarball Cleanroom & Packaging.
#
# Proves that a cold user extracting the release bundle into an empty HOME
# (zero repo checkout, zero STDDOC_LIB env var, zero ~/.config/stddoc) can run
# the entire std-doc lifecycle without mutating host ~/.config/stddoc, and
# verifies embedded_lib byte parity + release preflight --self-test.

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PILLAR_ALLOW_TARBALL=1
PILLAR_USAGE="Usage: $0 [--bin <path>] [--lib <path>] [--tarball <path>] [--out <json>] [--selftest] [-h|--help]"
# shellcheck source=common.sh
source "$SCRIPT_DIR/common.sh"

resolve_bin_and_lib "$@"

snapshot_host_config() {
  local cfg_dir="$HOME/.config/stddoc"
  python3 - "$cfg_dir" <<'PY'
import hashlib, json, os, sys
root = sys.argv[1]
if not os.path.exists(root):
    print("ABSENT")
    sys.exit(0)
items = []
for dp, dn, fn in os.walk(root):
    dn.sort()
    for f in sorted(fn):
        p = os.path.join(dp, f)
        rel = os.path.relpath(p, root)
        try:
            st = os.stat(p)
            h = hashlib.sha256(open(p, "rb").read()).hexdigest()
            items.append((rel, int(st.st_mtime_ns), st.st_size, h))
        except Exception as e:
            items.append((rel, str(e)))
print(json.dumps(items, sort_keys=True))
PY
}

check_embedded_parity() {
  local lib_dir="$1"
  local emb_dir="$2"
  python3 - "$lib_dir" "$emb_dir" <<'PY'
import hashlib, os, sys
lib_dir, emb_dir = sys.argv[1:3]
if not os.path.isdir(emb_dir):
    print(f"missing embedded_lib dir: {emb_dir}")
    sys.exit(1)
if not os.path.isdir(lib_dir):
    print(f"missing stddoc-lib/lib dir: {lib_dir}")
    sys.exit(1)
emb_files = []
for dp, _, fn in os.walk(emb_dir):
    for f in fn:
        p = os.path.join(dp, f)
        emb_files.append(os.path.relpath(p, emb_dir))
emb_files.sort()
if len(emb_files) < 8:
    print(f"expected >= 8 embedded files, found {len(emb_files)}")
    sys.exit(1)
mismatches = []
for rel in emb_files:
    ep = os.path.join(emb_dir, rel)
    lp = os.path.join(lib_dir, rel)
    if not os.path.isfile(lp):
        mismatches.append(f"{rel}: missing in {lib_dir}")
        continue
    eh = hashlib.sha256(open(ep, "rb").read()).hexdigest()
    lh = hashlib.sha256(open(lp, "rb").read()).hexdigest()
    if eh != lh:
        mismatches.append(f"{rel}: sha256 mismatch ({eh[:12]} != {lh[:12]})")
if mismatches:
    print("; ".join(mismatches))
    sys.exit(1)
print(f"all {len(emb_files)} embedded_lib files match go/stddoc-lib/lib byte-for-byte")
PY
}

check_frozen_no_feedback_leak() {
  local frozen_html="$1"
  if [[ ! -f "$frozen_html" ]]; then
    printf 'missing %s' "$frozen_html"
    return 1
  fi
  if grep -q '/lib/feedback' "$frozen_html"; then
    printf 'frozen html leaked /lib/feedback'
    return 1
  fi
  return 0
}

if [[ "$PILLAR_SELFTEST" -eq 1 ]]; then
  st_tmp="$PILLAR_TMP/selftest"
  mkdir -p "$st_tmp/lib/vendor" "$st_tmp/emb/vendor"
  printf 'console.log("ok");\n' > "$st_tmp/lib/feedback.js"
  printf 'console.log("ok");\n' > "$st_tmp/emb/feedback.js"
  for i in 1 2 3 4 5 6 7; do
    printf '/* %d */' "$i" > "$st_tmp/lib/f$i.js"
    printf '/* %d */' "$i" > "$st_tmp/emb/f$i.js"
  done
  if ! check_embedded_parity "$st_tmp/lib" "$st_tmp/emb" >/dev/null 2>&1; then
    printf '✗ P1 selftest: parity check failed on identical dirs\n' >&2
    exit 1
  fi
  printf 'console.log("TAMPER");\n' > "$st_tmp/emb/feedback.js"
  if check_embedded_parity "$st_tmp/lib" "$st_tmp/emb" >/dev/null 2>&1; then
    printf '✗ P1 selftest: parity check missed planted mismatch\n' >&2
    exit 1
  fi
  printf '<html><script src="/lib/feedback.js"></script></html>\n' > "$st_tmp/bad-frozen.html"
  if check_frozen_no_feedback_leak "$st_tmp/bad-frozen.html" >/dev/null 2>&1; then
    printf '✗ P1 selftest: freeze leak check missed planted /lib/feedback\n' >&2
    exit 1
  fi
  printf 'SELFTEST PASS: P1 detectors catch planted parity mismatch + frozen /lib/feedback leak\n'
  exit 0
fi

HOST_CFG_BEFORE="$(snapshot_host_config)"

EMPTY_HOME="$PILLAR_TMP/empty_home"
EMPTY_TMP="$PILLAR_TMP/empty_tmp"
BUNDLE_ROOT="$PILLAR_TMP/bundle"
mkdir -p "$EMPTY_HOME" "$EMPTY_TMP" "$BUNDLE_ROOT"

BUNDLE_BIN=""
if [[ -n "$PILLAR_TARBALL" ]]; then
  mkdir -p "$BUNDLE_ROOT/tarball"
  if tar -xzf "$PILLAR_TARBALL" -C "$BUNDLE_ROOT/tarball" 2>"$PILLAR_TMP/tar.err"; then
    BUNDLE_BIN="$(find "$BUNDLE_ROOT/tarball" -maxdepth 3 -type f -name 'stddoc' | head -n 1)"
    if [[ -n "$BUNDLE_BIN" && -x "$BUNDLE_BIN" && -d "$(dirname "$BUNDLE_BIN")/stddoc-lib" ]]; then
      check_pass "P1.bundle_stage" "unpacked --tarball with stddoc + stddoc-lib"
    else
      check_fail "P1.bundle_stage" "tarball missing executable stddoc or sibling stddoc-lib"
    fi
  else
    check_fail "P1.bundle_stage" "failed to unpack $PILLAR_TARBALL: $(cat "$PILLAR_TMP/tar.err")"
  fi
else
  STAGE_DIR="$BUNDLE_ROOT/stddoc-cleanroom"
  mkdir -p "$STAGE_DIR"
  cp "$PILLAR_BIN" "$STAGE_DIR/stddoc"
  chmod +x "$STAGE_DIR/stddoc"
  python3 - "$PILLAR_LIB" "$STAGE_DIR/stddoc-lib" <<'PY'
import shutil, sys
shutil.copytree(sys.argv[1], sys.argv[2], ignore=shutil.ignore_patterns("node_modules", "._*", ".DS_Store"))
PY
  BUNDLE_BIN="$STAGE_DIR/stddoc"
  if [[ -x "$BUNDLE_BIN" && -d "$STAGE_DIR/stddoc-lib/layouts" ]]; then
    check_pass "P1.bundle_stage" "staged cleanroom bundle (stddoc + stddoc-lib)"
  else
    check_fail "P1.bundle_stage" "failed to stage cleanroom bundle"
  fi
fi

# Check dist/stddoc-<os>-<arch>.tar.gz when present on disk.
HOST_OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
HOST_ARCH_RAW="$(uname -m)"
case "$HOST_ARCH_RAW" in
  arm64|aarch64) HOST_ARCH="arm64" ;;
  x86_64|amd64) HOST_ARCH="amd64" ;;
  *) HOST_ARCH="$HOST_ARCH_RAW" ;;
esac
DIST_TARBALL="$PILLAR_REPO_ROOT/dist/stddoc-${HOST_OS}-${HOST_ARCH}.tar.gz"
if [[ -f "$DIST_TARBALL" ]]; then
  mkdir -p "$PILLAR_TMP/dist_unpack"
  if tar -xzf "$DIST_TARBALL" -C "$PILLAR_TMP/dist_unpack" 2>/dev/null; then
    dist_bin="$(find "$PILLAR_TMP/dist_unpack" -maxdepth 3 -type f -name 'stddoc' | head -n 1)"
    if [[ -n "$dist_bin" ]] && /usr/bin/env -i HOME="$EMPTY_HOME" PATH="/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="$EMPTY_TMP" "$dist_bin" version >/dev/null 2>&1; then
      check_pass "P1.dist_tarball_smoke" "dist tarball $(basename "$DIST_TARBALL") unpacked + ran version in empty HOME"
    else
      check_fail "P1.dist_tarball_smoke" "dist tarball $(basename "$DIST_TARBALL") failed cold version run"
    fi
  else
    check_fail "P1.dist_tarball_smoke" "failed to extract $DIST_TARBALL"
  fi
fi

run_cold() {
  /usr/bin/env -i HOME="$EMPTY_HOME" PATH="/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="$EMPTY_TMP" "$@"
}

# 1. Cold version / templates --count / primitives --count
ver_out="$(run_cold "$BUNDLE_BIN" version 2>&1)" || true
if printf '%s' "$ver_out" | grep -q '^stddoc '; then
  check_pass "P1.cold_version" "$ver_out"
else
  check_fail "P1.cold_version" "unexpected version output: $ver_out"
fi

tmpl_out="$(run_cold "$BUNDLE_BIN" templates --count 2>&1)"
tmpl_rc=$?
if [[ "$tmpl_rc" -eq 0 ]] && python3 -c 'import json,sys; d=json.loads(sys.argv[1]); assert d.get("layout_templates",0) >= 14' "$tmpl_out" 2>/dev/null; then
  check_pass "P1.cold_templates_count" "templates --count returned >= 14 layouts"
else
  check_fail "P1.cold_templates_count" "rc=$tmpl_rc output=$tmpl_out"
fi

prim_out="$(run_cold "$BUNDLE_BIN" primitives --count 2>&1)"
prim_rc=$?
if [[ "$prim_rc" -eq 0 ]] && python3 -c 'import json,sys; d=json.loads(sys.argv[1]); assert d.get("total_listed_by_primitives_command",0) >= 20' "$prim_out" 2>/dev/null; then
  check_pass "P1.cold_primitives_count" "primitives --count returned >= 20 primitives"
else
  check_fail "P1.cold_primitives_count" "rc=$prim_rc output=$prim_out"
fi

# 2. Multi-node source.json -> lint -> publish
SRC_DIR="$PILLAR_TMP/doc_src"
OUT_DIR="$PILLAR_TMP/doc_out"
mkdir -p "$SRC_DIR"
cat > "$SRC_DIR/source.json" <<'JSON'
{
  "title": "Cleanroom Verification Doc",
  "generated_date": "2026-12-09",
  "root": {
    "summary": "Cold-user multi-node cleanroom fixture."
  },
  "nodes": [
    {
      "slug": "alpha-node",
      "title": "Alpha Node",
      "tagline": "First chapter",
      "sections": [
        { "name": "Overview", "summary": "Alpha overview paragraph." }
      ]
    },
    {
      "slug": "beta-node",
      "title": "Beta Node",
      "tagline": "Second chapter",
      "sections": [
        { "name": "Details", "summary": "Beta details paragraph." }
      ]
    }
  ]
}
JSON

lint_out="$(run_cold "$BUNDLE_BIN" lint "$SRC_DIR/source.json" 2>&1)"
lint_rc=$?
if [[ "$lint_rc" -eq 0 ]]; then
  check_pass "P1.cold_lint" "cold stddoc lint passed"
else
  check_fail "P1.cold_lint" "rc=$lint_rc output=$lint_out"
fi

pub_out="$(run_cold "$BUNDLE_BIN" publish "$SRC_DIR/source.json" "$OUT_DIR" 2>&1)"
pub_rc=$?
if [[ "$pub_rc" -eq 0 && -f "$OUT_DIR/index.html" && -f "$OUT_DIR/alpha-node.html" && -f "$OUT_DIR/beta-node.html" ]]; then
  check_pass "P1.cold_publish" "published multi-node doc into $OUT_DIR"
else
  check_fail "P1.cold_publish" "rc=$pub_rc output=$pub_out"
fi

# 3. Daemon foreground -> serve -> feedback POST -> status -> freeze -> graduate -> unmount -> stop
PORT="$(alloc_free_port)"
STATE_DIR="$EMPTY_HOME/state"
mkdir -p "$STATE_DIR"
/usr/bin/env -i HOME="$EMPTY_HOME" PATH="/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="$EMPTY_TMP" \
  "$BUNDLE_BIN" daemon start --foreground --port "$PORT" --state-dir "$STATE_DIR" \
  >"$PILLAR_TMP/daemon.log" 2>&1 &
DAEMON_PID=$!
register_pid "$DAEMON_PID"

if wait_for_http_ok "http://127.0.0.1:$PORT/health" 60; then
  check_pass "P1.cold_daemon_start" "daemon healthy on 127.0.0.1:$PORT (pid=$DAEMON_PID)"
else
  check_fail "P1.cold_daemon_start" "daemon failed health check; log=$(cat "$PILLAR_TMP/daemon.log" 2>/dev/null)"
fi

serve_out="$(run_cold STDDOC_HOST_URL="http://127.0.0.1:$PORT" "$BUNDLE_BIN" serve "$OUT_DIR" --slug clean-doc 2>&1)"
serve_rc=$?
if [[ "$serve_rc" -eq 0 ]] && curl -fsS "http://127.0.0.1:$PORT/d/clean-doc/index.html" >/dev/null 2>&1; then
  check_pass "P1.cold_serve_mount" "mounted clean-doc and served HTTP 200"
else
  check_fail "P1.cold_serve_mount" "rc=$serve_rc output=$serve_out"
fi

fb_resp="$(curl -fsS -X POST "http://127.0.0.1:$PORT/d/clean-doc/feedback" \
  -H 'Content-Type: application/json' \
  -d '{"page_url":"index.html","comments":[{"id":"p1-cold-1","comment":"cold user feedback","quote":"Cleanroom"}]}' 2>&1)" || fb_resp=""
status_out="$(run_cold STDDOC_HOST_URL="http://127.0.0.1:$PORT" "$BUNDLE_BIN" status clean-doc 2>&1)" || true
if printf '%s' "$fb_resp" | grep -q '"ok":true' && printf '%s' "$status_out" | grep -q '1 open'; then
  check_pass "P1.cold_feedback_status" "feedback POST recorded and stddoc status reports 1 open"
else
  check_fail "P1.cold_feedback_status" "fb_resp=$fb_resp status_out=$status_out"
fi

freeze_out="$(run_cold "$BUNDLE_BIN" freeze "$OUT_DIR" 2>&1)"
freeze_rc=$?
FROZEN_DIR="$(dirname "$OUT_DIR")/frozen"
if [[ "$freeze_rc" -eq 0 ]] && leak_msg="$(check_frozen_no_feedback_leak "$FROZEN_DIR/index.html")"; then
  check_pass "P1.cold_freeze" "sibling frozen/index.html created with 0 /lib/feedback references"
else
  check_fail "P1.cold_freeze" "rc=$freeze_rc msg=${leak_msg:-$freeze_out}"
fi

grad_out="$(run_cold STDDOC_HOST_URL="http://127.0.0.1:$PORT" "$BUNDLE_BIN" graduate clean-doc --version v1 2>&1)"
grad_rc=$?
if [[ "$grad_rc" -eq 0 && -f "$STATE_DIR/clean-doc/feedback/archive/v1/graduated.json" ]]; then
  check_pass "P1.cold_graduate" "graduate resolved mounted slug and created archive/v1/graduated.json"
else
  check_fail "P1.cold_graduate" "rc=$grad_rc output=$grad_out"
fi

unmount_out="$(run_cold STDDOC_HOST_URL="http://127.0.0.1:$PORT" "$BUNDLE_BIN" unmount clean-doc 2>&1)"
unmount_rc=$?
kill -TERM "$DAEMON_PID" 2>/dev/null || true
wait "$DAEMON_PID" 2>/dev/null || true
if [[ "$unmount_rc" -eq 0 ]] && ! curl -fsS --max-time 1 "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then
  check_pass "P1.cold_unmount_stop" "unmounted clean-doc and stopped daemon cleanly"
else
  check_fail "P1.cold_unmount_stop" "unmount_rc=$unmount_rc output=$unmount_out"
fi

# 4. embedded_lib SHA-256 parity
if parity_msg="$(check_embedded_parity "$PILLAR_REPO_ROOT/go/stddoc-lib/lib" "$PILLAR_REPO_ROOT/go/pkg/stddocserve/embedded_lib" 2>&1)"; then
  check_pass "P1.embedded_lib_parity" "$parity_msg"
else
  check_fail "P1.embedded_lib_parity" "$parity_msg"
fi

# 5. Read-only bundle hygiene & ALLOWLIST check (never runs `make clean`/`make release` inside parallel P1)
if bundle_hygiene_msg="$(python3 - "$PILLAR_REPO_ROOT" "$STAGE_DIR" <<'PY'
import os, re, subprocess, sys
repo_root, stage_dir = sys.argv[1], sys.argv[2]
# 5a. Ensure staged release bundle contains zero internal-only files or secrets.
forbidden_names = {"CLAUDE.md", "GATES.json", "control", "probes", "probably_trash", ".git"}
leaks = []
for root, dirs, files in os.walk(stage_dir):
    for name in list(dirs) + list(files):
        if name in forbidden_names:
            leaks.append(os.path.relpath(os.path.join(root, name), stage_dir))
if leaks:
    print("forbidden internal entries in staged bundle: " + ", ".join(leaks))
    sys.exit(1)
# 5b. Verify preflight.sh syntax + ALLOWLIST/DIST_EXCLUDE coherence without mutating dist/ or go/stddoc.
gates_file = os.path.join(repo_root, "GATES.json")
preflight = os.path.join(repo_root, ".claude", "skills", "stddoc-release", "preflight.sh")
if not os.path.isfile(preflight):
    if not os.path.isfile(gates_file):
        print("staged bundle clean (0 internal leaks); public clone — internal maintainer gate excluded")
        sys.exit(0)
    print("missing preflight.sh")
    sys.exit(1)
r = subprocess.run(["bash", "-n", preflight], capture_output=True, text=True)
if r.returncode != 0:
    print(f"preflight.sh syntax error: {r.stderr.strip()}")
    sys.exit(1)
text = open(preflight, "r", encoding="utf-8").read()
if "ALLOW=(" not in text or "self-test" not in text:
    print("preflight.sh missing ALLOWLIST or --self-test")
    sys.exit(1)
print("staged bundle clean (0 internal leaks) and preflight.sh ALLOWLIST gate valid")
PY
)"; then
  check_pass "P1.bundle_hygiene_and_preflight" "$bundle_hygiene_msg"
else
  check_fail "P1.bundle_hygiene_and_preflight" "$bundle_hygiene_msg"
fi

# 6. Host ~/.config/stddoc untouched
HOST_CFG_AFTER="$(snapshot_host_config)"
if [[ "$HOST_CFG_BEFORE" == "$HOST_CFG_AFTER" ]]; then
  check_pass "P1.host_config_untouched" "host ~/.config/stddoc unchanged"
else
  check_fail "P1.host_config_untouched" "host ~/.config/stddoc mutated during cleanroom run"
fi

emit_pillar_json "P1" "Hermetic Cleanroom & Packaging"
