#!/usr/bin/env bash
# Pillar 7 — Concurrency, Crash/Race Chaos, Sub-Second Reload & Zero-Orphan Gate
#
# Contract:
#   0 = PASS | 1 = FAIL | 2 = USAGE | 3 = REFUSED
#
# Flags:
#   --bin <path>     Path to stddoc binary (default: go/stddoc)
#   --lib <path>     Path to stddoc-lib dir (default: go/stddoc-lib)
#   --out <json>     Write structured JSON report to <json>
#   --selftest       Prove CLI contract (unknown flag -> 2, missing bin -> 3)
#   --help, -h       Show usage and exit 0

set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$SCRIPT_DIR/../.." && pwd)"
SCRIPT_PATH="$SCRIPT_DIR/$(basename "${BASH_SOURCE[0]}")"

EXIT_PASS=0
EXIT_FAIL=1
EXIT_USAGE=2
EXIT_REFUSED=3

BIN="${STDDOC_BIN:-$REPO/go/stddoc}"
LIB="${STDDOC_LIB:-$REPO/go/stddoc-lib}"
OUT=""
SELFTEST=0

usage() {
  cat <<'EOF'
Usage: bash scripts/pillars/p7_concurrency_chaos.sh [options]

Options:
  --bin <path>   Path to stddoc binary (default: $STDDOC_BIN or go/stddoc)
  --lib <path>   Path to stddoc-lib dir (default: $STDDOC_LIB or go/stddoc-lib)
  --out <json>   Write structured JSON report to path
  --selftest     Verify exit codes (unknown flag -> 2, missing bin -> 3)
  --help, -h     Print help and exit 0
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --help|-h)
      usage
      exit $EXIT_PASS
      ;;
    --selftest)
      SELFTEST=1
      shift
      ;;
    --bin)
      if [ $# -lt 2 ]; then
        echo "USAGE ERROR: missing value for --bin" >&2
        usage >&2
        exit $EXIT_USAGE
      fi
      BIN="$2"
      shift 2
      ;;
    --lib)
      if [ $# -lt 2 ]; then
        echo "USAGE ERROR: missing value for --lib" >&2
        usage >&2
        exit $EXIT_USAGE
      fi
      LIB="$2"
      shift 2
      ;;
    --out)
      if [ $# -lt 2 ]; then
        echo "USAGE ERROR: missing value for --out" >&2
        usage >&2
        exit $EXIT_USAGE
      fi
      OUT="$2"
      shift 2
      ;;
    *)
      echo "USAGE ERROR: unknown flag or argument: $1" >&2
      usage >&2
      exit $EXIT_USAGE
      ;;
  esac
done

abs_path() {
  python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "$1"
}

if command -v python3 >/dev/null 2>&1; then
  BIN="$(abs_path "$BIN")"
  LIB="$(abs_path "$LIB")"
  [ -n "$OUT" ] && OUT="$(abs_path "$OUT")"
fi

TMP_ROOT="$(mktemp -d /tmp/stddoc-p7-XXXXXX)"
CHECKS_FILE="$TMP_ROOT/checks.jsonl"
touch "$CHECKS_FILE"
SPAWNED_PIDS=()

cleanup() {
  for pid in "${SPAWNED_PIDS[@]:-}"; do
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      kill -9 "$pid" 2>/dev/null || true
    fi
  done
}
trap cleanup EXIT INT TERM

now_ms() {
  python3 -c 'import time; print(int(time.time() * 1000))'
}

record_check() {
  local id="$1"
  local status="$2"
  local detail="$3"
  python3 -c '
import json, sys
print(json.dumps({"id": sys.argv[1], "status": sys.argv[2], "detail": sys.argv[3]}))
' "$id" "$status" "$detail" >> "$CHECKS_FILE"
  if [ "$status" = "PASS" ]; then
    echo "✓ $id: $detail"
  else
    echo "✗ $id: $detail" >&2
  fi
}

write_report() {
  local status="$1"
  local exit_code="$2"
  local start_ms="$3"
  local err_msg="${4:-}"
  [ -z "$OUT" ] && return 0
  mkdir -p "$(dirname "$OUT")"
  local end_ms
  end_ms="$(now_ms)"
  python3 - "$CHECKS_FILE" "$OUT" "$status" "$exit_code" "$start_ms" "$end_ms" "$err_msg" <<'PY'
import json, sys
checks_file, out_path, status, exit_code, start_ms, end_ms, err_msg = sys.argv[1:8]
checks = []
with open(checks_file, "r", encoding="utf-8") as f:
    for line in f:
        line = line.strip()
        if line:
            checks.append(json.loads(line))
passed = sum(1 for c in checks if c["status"] == "PASS")
failed = sum(1 for c in checks if c["status"] == "FAIL")
report = {
    "pillar": "P7",
    "name": "Concurrency, Chaos & Zero-Orphan Registry",
    "status": status,
    "exit_code": int(exit_code),
    "duration_ms": max(0, int(end_ms) - int(start_ms)),
    "total": passed + failed,
    "passed": passed,
    "failed": failed,
    "checks": checks,
}
if err_msg:
    report["error"] = err_msg
with open(out_path, "w", encoding="utf-8") as f:
    json.dump(report, f, indent=2)
    f.write("\n")
PY
}

validate_jsonl_file() {
  local jsonl_path="$1"
  python3 - "$jsonl_path" <<'PY'
import json, sys
path = sys.argv[1]
try:
    with open(path, "r", encoding="utf-8") as f:
        lines = f.read().splitlines()
except Exception as e:
    print(f"FAIL:cannot read JSONL {path}: {e}")
    sys.exit(1)
if not lines:
    print("FAIL:empty JSONL file")
    sys.exit(1)
for idx, ln in enumerate(lines, 1):
    if not ln.strip():
        print(f"FAIL:blank JSONL line {idx}")
        sys.exit(1)
    try:
        obj = json.loads(ln)
    except Exception as e:
        print(f"FAIL:corrupt JSONL line {idx}: {e}")
        sys.exit(1)
    if not isinstance(obj, dict):
        print(f"FAIL:non-object JSONL line {idx}")
        sys.exit(1)
print(f"PASS:{len(lines)} valid JSONL line(s)")
PY
}

if [ "$SELFTEST" -eq 1 ]; then
  ST_START="$(now_ms)"
  bash "$SCRIPT_PATH" --definitely-unknown-flag >/dev/null 2>&1
  rc_unknown=$?
  if [ "$rc_unknown" -eq $EXIT_USAGE ]; then
    record_check "ST.unknown-flag" "PASS" "exit=$rc_unknown as expected"
  else
    record_check "ST.unknown-flag" "FAIL" "expected exit $EXIT_USAGE, got $rc_unknown"
  fi

  bash "$SCRIPT_PATH" --bin "/nonexistent/stddoc-missing-xyz" >/dev/null 2>&1
  rc_missing=$?
  if [ "$rc_missing" -eq $EXIT_REFUSED ]; then
    record_check "ST.missing-bin" "PASS" "exit=$rc_missing as expected"
  else
    record_check "ST.missing-bin" "FAIL" "expected exit $EXIT_REFUSED, got $rc_missing"
  fi

  cat >"$TMP_ROOT/st-valid.jsonl" <<'JSONL'
{"comments":[{"id":"race-r1-01"}]}
{"comments":[{"id":"race-r1-02"}]}
JSONL
  cat >"$TMP_ROOT/st-torn.jsonl" <<'JSONL'
{"comments":[{"id":"race-r1-01"}]}{"comments":[{"id":"race-r1-02"}]}
JSONL
  st_valid_out="$(validate_jsonl_file "$TMP_ROOT/st-valid.jsonl" 2>&1)"
  st_valid_rc=$?
  st_torn_out="$(validate_jsonl_file "$TMP_ROOT/st-torn.jsonl" 2>&1)"
  st_torn_rc=$?
  if [ "$st_valid_rc" -eq 0 ] && [ "$st_torn_rc" -ne 0 ] && printf '%s' "$st_torn_out" | grep -q '^FAIL:corrupt JSONL'; then
    record_check "ST.torn-jsonl-caught" "PASS" "torn JSONL line caught ($st_torn_out); valid JSONL passed ($st_valid_out)"
  else
    record_check "ST.torn-jsonl-caught" "FAIL" "valid_rc=$st_valid_rc torn_rc=$st_torn_rc torn_out=$st_torn_out"
  fi

  if grep -q '"status": "FAIL"' "$CHECKS_FILE"; then
    write_report "FAIL" "$EXIT_FAIL" "$ST_START"
    exit $EXIT_FAIL
  fi
  write_report "PASS" "$EXIT_PASS" "$ST_START"
  exit $EXIT_PASS
fi

T_START="$(now_ms)"

for tool in python3 curl; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    msg="required tool not found: $tool"
    echo "REFUSED: $msg" >&2
    exit $EXIT_REFUSED
  fi
done

if [ ! -x "$BIN" ]; then
  msg="stddoc binary not found or not executable: $BIN"
  echo "REFUSED: $msg" >&2
  write_report "REFUSED" "$EXIT_REFUSED" "$T_START" "$msg"
  exit $EXIT_REFUSED
fi

if [ ! -d "$LIB" ]; then
  msg="stddoc-lib directory not found: $LIB"
  echo "REFUSED: $msg" >&2
  write_report "REFUSED" "$EXIT_REFUSED" "$T_START" "$msg"
  exit $EXIT_REFUSED
fi

PORT="$(python3 -c '
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
')"

CFG_DIR="$TMP_ROOT/cfg"
STATE_DIR="$TMP_ROOT/state"
mkdir -p "$CFG_DIR" "$STATE_DIR"

DAEMON_LOG="$TMP_ROOT/daemon.log"
STDDOC_LIB="$LIB" STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="" \
  "$BIN" daemon start --foreground --port "$PORT" --state-dir "$STATE_DIR" --plugins "$LIB" \
  >"$DAEMON_LOG" 2>&1 &
DAEMON_PID=$!
SPAWNED_PIDS+=("$DAEMON_PID")

BASE_URL="http://127.0.0.1:$PORT"
READY=0
for _ in $(seq 1 80); do
  if curl -fsS "$BASE_URL/health" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 0.15
done

if [ "$READY" -ne 1 ]; then
  msg="stddoc daemon failed to become healthy at $BASE_URL/health: $(cat "$DAEMON_LOG" 2>/dev/null || true)"
  echo "FAIL: $msg" >&2
  record_check "P7.0" "FAIL" "$msg"
  write_report "FAIL" "$EXIT_FAIL" "$T_START" "$msg"
  exit $EXIT_FAIL
fi

make_html_dir() {
  local dir="$1"
  local title="$2"
  mkdir -p "$dir"
  cat >"$dir/index.html" <<HTML
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>$title</title></head>
<body><main><h1>$title</h1><p>Pillar 7 chaos probe document.</p></main></body>
</html>
HTML
}

mount_dir() {
  local dir="$1"
  local slug="$2"
  local resp_file="$TMP_ROOT/mount-$slug.json"
  local code
  code="$(curl -sS -o "$resp_file" -w "%{http_code}" -X POST -H "Content-Type: application/json" \
    -d "{\"dir\":\"$dir\",\"slug\":\"$slug\",\"note\":\"p7-$slug\"}" "$BASE_URL/api/v1/mounts")"
  if [ "$code" != "200" ] && [ "$code" != "201" ]; then
    echo ""
    return 1
  fi
  python3 -c '
import json, sys
d = json.load(open(sys.argv[1]))
print((d.get("mount") or {}).get("state_dir") or d.get("state_dir") or "")
' "$resp_file"
}

# ---------------------------------------------------------------------------
# P7.1 — Concurrent POST /d/<slug>/feedback Hammer (3 rounds x 20 parallel writers)
# ---------------------------------------------------------------------------
p7_1() {
  local doc_dir="$TMP_ROOT/race-doc"
  make_html_dir "$doc_dir" "Race Doc"
  local mstate
  mstate="$(mount_dir "$doc_dir" "race-doc")"
  if [ -z "$mstate" ]; then
    record_check "P7.1" "FAIL" "failed to mount race-doc"
    return
  fi

  local pdir="$TMP_ROOT/p71-payloads"
  mkdir -p "$pdir"
  python3 - "$pdir" <<'PY'
import json, os, sys
pdir = sys.argv[1]
pad = "X" * 4200
for r in range(1, 4):
    for i in range(1, 21):
        cid = f"race-r{r}-{i:02d}"
        payload = {
            "submitted_at": "2026-12-09T02:50:00.000Z",
            "page_url": "/d/race-doc/index.html",
            "comments": [{
                "id": cid,
                "type": "general",
                "comment": f"Concurrent payload {cid} {pad}",
                "created_at": "2026-12-09T02:50:00.000Z",
            }],
        }
        with open(os.path.join(pdir, f"r{r}-{i:02d}.json"), "w", encoding="utf-8") as f:
            json.dump(payload, f)
PY

  local bad_codes=0
  for r in 1 2 3; do
    local pids=()
    for n in $(seq 1 20); do
      local i
      i="$(printf '%02d' "$n")"
      curl -sS -o "$pdir/resp-r${r}-$i.json" -w "%{http_code}" \
        -X POST -H "Content-Type: application/json" \
        --data-binary @"$pdir/r${r}-$i.json" \
        "$BASE_URL/d/race-doc/feedback" >"$pdir/code-r${r}-$i.txt" &
      pids+=("$!")
    done
    for pid in "${pids[@]}"; do
      wait "$pid" || true
    done
    for n in $(seq 1 20); do
      local i c
      i="$(printf '%02d' "$n")"
      c="$(cat "$pdir/code-r${r}-$i.txt" 2>/dev/null || echo 000)"
      if [ "$c" != "200" ]; then
        bad_codes=$((bad_codes + 1))
      fi
    done
  done

  if [ "$bad_codes" -ne 0 ]; then
    record_check "P7.1" "FAIL" "$bad_codes/60 concurrent POSTs returned non-200"
    return
  fi

  local inbox_file="$mstate/feedback/inbox.jsonl"
  local api_inbox="$pdir/api-inbox.json"
  curl -fsS "$BASE_URL/api/v1/inbox/race-doc" >"$api_inbox" || true

  local jsonl_check
  jsonl_check="$(validate_jsonl_file "$inbox_file" 2>&1)"
  if [ $? -ne 0 ]; then
    record_check "P7.1" "FAIL" "${jsonl_check#FAIL:}"
    return
  fi

  local verdict
  verdict="$(python3 - "$inbox_file" "$api_inbox" <<'PY'
import json, sys
inbox_file, api_file = sys.argv[1], sys.argv[2]
with open(inbox_file, "r", encoding="utf-8") as f:
    lines = f.read().splitlines()
if len(lines) != 60:
    print(f"FAIL:inbox.jsonl has {len(lines)} lines, expected 60")
    sys.exit(0)
disk_ids = set()
for idx, ln in enumerate(lines, 1):
    try:
        obj = json.loads(ln)
    except Exception as e:
        print(f"FAIL:corrupt JSONL line {idx}: {e}")
        sys.exit(0)
    for c in obj.get("comments", []):
        if c.get("id"):
            disk_ids.add(c["id"])
expected = {f"race-r{r}-{i:02d}" for r in range(1, 4) for i in range(1, 21)}
if disk_ids != expected:
    print(f"FAIL:disk missing={sorted(expected - disk_ids)}")
    sys.exit(0)
api = json.load(open(api_file, "r", encoding="utf-8"))
api_ids = {c.get("id") for e in api.get("entries", []) for c in e.get("comments", []) if c.get("id")}
if api.get("count") != 60 or api_ids != expected:
    print(f"FAIL:api count={api.get('count')} missing={sorted(expected - api_ids)}")
    sys.exit(0)
print("PASS:60/60 valid JSONL lines (3x20 concurrent 4KiB POSTs), all 60 IDs intact in GET /api/v1/inbox/race-doc")
PY
)"
  if [[ "$verdict" == PASS:* ]]; then
    record_check "P7.1" "PASS" "${verdict#PASS:}"
  else
    record_check "P7.1" "FAIL" "${verdict#FAIL:}"
  fi
}

# ---------------------------------------------------------------------------
# P7.2 — Concurrent Graduate vs POST /feedback Safety
# ---------------------------------------------------------------------------
p7_2() {
  local doc_dir="$TMP_ROOT/grad-doc"
  make_html_dir "$doc_dir" "Grad Doc"
  local gstate
  gstate="$(mount_dir "$doc_dir" "grad-doc")"
  if [ -z "$gstate" ]; then
    record_check "P7.2" "FAIL" "failed to mount grad-doc"
    return
  fi
  mkdir -p "$gstate/feedback"
  touch "$gstate/feedback/inbox.jsonl"
  echo '[]' > "$gstate/feedback/history.json"

  local pdir="$TMP_ROOT/p72-payloads"
  mkdir -p "$pdir"
  python3 - "$pdir" <<'PY'
import json, os, sys
pdir = sys.argv[1]
pad = "G" * 2048
for i in range(1, 16):
    cid = f"grad-{i:02d}"
    payload = {
        "submitted_at": "2026-12-09T02:51:00.000Z",
        "page_url": "/d/grad-doc/index.html",
        "comments": [{
            "id": cid,
            "type": "general",
            "comment": f"Graduate race {cid} {pad}",
            "created_at": "2026-12-09T02:51:00.000Z",
        }],
    }
    with open(os.path.join(pdir, f"{i:02d}.json"), "w", encoding="utf-8") as f:
        json.dump(payload, f)
PY

  local pids=()
  for n in $(seq 1 5); do
    local i
    i="$(printf '%02d' "$n")"
    curl -sS -o "$pdir/resp-$i.json" -w "%{http_code}" \
      -X POST -H "Content-Type: application/json" \
      --data-binary @"$pdir/$i.json" \
      "$BASE_URL/d/grad-doc/feedback" >"$pdir/code-$i.txt" &
    pids+=("$!")
  done

  "$BIN" graduate "$gstate" --version "v-chaos" >"$pdir/grad.out" 2>"$pdir/grad.err" &
  local grad_pid=$!

  for n in $(seq 6 15); do
    local i
    i="$(printf '%02d' "$n")"
    curl -sS -o "$pdir/resp-$i.json" -w "%{http_code}" \
      -X POST -H "Content-Type: application/json" \
      --data-binary @"$pdir/$i.json" \
      "$BASE_URL/d/grad-doc/feedback" >"$pdir/code-$i.txt" &
    pids+=("$!")
  done

  wait "$grad_pid"
  local grad_rc=$?
  for pid in "${pids[@]}"; do
    wait "$pid" || true
  done

  if [ "$grad_rc" -ne 0 ]; then
    record_check "P7.2" "FAIL" "stddoc graduate exited $grad_rc: $(cat "$pdir/grad.err")"
    return
  fi

  local verdict
  verdict="$(python3 - "$gstate/feedback/archive/v-chaos/inbox.jsonl" "$gstate/feedback/inbox.jsonl" "$pdir" <<'PY'
import json, os, sys
arch_path, live_path, pdir = sys.argv[1:4]
for i in range(1, 16):
    cf = os.path.join(pdir, f"code-{i:02d}.txt")
    code = open(cf).read().strip() if os.path.exists(cf) else "000"
    if code != "200":
        print(f"FAIL:POST grad-{i:02d} returned {code}")
        sys.exit(0)

found = set()
arch_count = 0
live_count = 0
for label, path in [("archive", arch_path), ("active", live_path)]:
    if not os.path.exists(path):
        continue
    with open(path, "r", encoding="utf-8") as f:
        for idx, raw in enumerate(f, 1):
            ln = raw.strip()
            if not ln:
                continue
            try:
                obj = json.loads(ln)
            except Exception as e:
                print(f"FAIL:corrupt JSONL in {label} line {idx}: {e}")
                sys.exit(0)
            if label == "archive":
                arch_count += 1
            else:
                live_count += 1
            for c in obj.get("comments", []):
                if c.get("id"):
                    found.add(c["id"])

expected = {f"grad-{i:02d}" for i in range(1, 16)}
if found != expected:
    print(f"FAIL:lost comments across archive+active: missing={sorted(expected - found)} (arch={arch_count}, live={live_count})")
    sys.exit(0)
print(f"PASS:0 corrupt lines, 15/15 comments preserved (archive={arch_count}, active={live_count})")
PY
)"
  if [[ "$verdict" == PASS:* ]]; then
    record_check "P7.2" "PASS" "${verdict#PASS:}"
  else
    record_check "P7.2" "FAIL" "${verdict#FAIL:}"
  fi
}

# ---------------------------------------------------------------------------
# P7.3 — Sub-Second Rebuild Reload Detection (ETag / Content Revision)
# ---------------------------------------------------------------------------
p7_3() {
  local doc_dir="$TMP_ROOT/rev-doc"
  make_html_dir "$doc_dir" "Revision Doc v1"
  mount_dir "$doc_dir" "rev-doc" >/dev/null || {
    record_check "P7.3" "FAIL" "failed to mount rev-doc"
    return
  }

  local backup="$TMP_ROOT/rev-index-backup.html"
  cp -p "$doc_dir/index.html" "$backup"

  local hdr1="$TMP_ROOT/rev-h1.txt"
  local hdr2="$TMP_ROOT/rev-h2.txt"
  curl -sSI "$BASE_URL/d/rev-doc/index.html" >"$hdr1"

  # Overwrite content while preserving identical mtime second
  cat >"$doc_dir/index.html" <<'HTML'
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Revision Doc v2</title></head>
<body><main><h1>Revision Doc v2</h1><p>Updated within identical mtime second.</p></main></body>
</html>
HTML
  touch -r "$backup" "$doc_dir/index.html"

  curl -sSI "$BASE_URL/d/rev-doc/index.html" >"$hdr2"

  local verdict
  verdict="$(python3 - "$hdr1" "$hdr2" "$LIB/lib/feedback.js" <<'PY'
import re, sys
h1_txt = open(sys.argv[1], "r", encoding="utf-8", errors="replace").read()
h2_txt = open(sys.argv[2], "r", encoding="utf-8", errors="replace").read()
fb_js = open(sys.argv[3], "r", encoding="utf-8").read()

def get_hdr(txt, name):
    m = re.search(rf"^{re.escape(name)}:\s*(.+)$", txt, re.IGNORECASE | re.MULTILINE)
    return m.group(1).strip() if m else ""

etag1, etag2 = get_hdr(h1_txt, "ETag"), get_hdr(h2_txt, "ETag")
sha1, sha2 = get_hdr(h1_txt, "X-StdDoc-Content-Sha"), get_hdr(h2_txt, "X-StdDoc-Content-Sha")
lm1, lm2 = get_hdr(h1_txt, "Last-Modified"), get_hdr(h2_txt, "Last-Modified")

rev1 = etag1 or sha1
rev2 = etag2 or sha2
if not rev1 or not rev2:
    print(f"FAIL:missing ETag/X-StdDoc-Content-Sha on HEAD /d/rev-doc/index.html (etag1={etag1!r}, lm1={lm1!r}, lm2={lm2!r})")
    sys.exit(0)
if rev1 == rev2:
    print(f"FAIL:ETag/Content-Sha did not change across sub-second overwrite ({rev1!r} == {rev2!r})")
    sys.exit(0)

m_fn = re.search(r"async function fetchPageVersion\s*\(\)\s*\{(.*?)\n\s*\}", fb_js, re.DOTALL)
fn_body = m_fn.group(1) if m_fn else ""
if "ETag" not in fn_body and "etag" not in fn_body.lower():
    print("FAIL:feedback.js fetchPageVersion() does not inspect ETag (still relies solely on 1s Last-Modified)")
    sys.exit(0)

print(f"PASS:ETag changed ({rev1} -> {rev2}) with identical Last-Modified ({lm1}) and feedback.js checks ETag")
PY
)"
  if [[ "$verdict" == PASS:* ]]; then
    record_check "P7.3" "PASS" "${verdict#PASS:}"
  else
    record_check "P7.3" "FAIL" "${verdict#FAIL:}"
  fi
}

# ---------------------------------------------------------------------------
# P7.4 — SSE Subscriber Disconnect Storm & Zero-Leak Recovery
# ---------------------------------------------------------------------------
p7_4() {
  for round in 1 2; do
    local sse_pids=()
    for idx in $(seq 1 8); do
      curl -sN "$BASE_URL/api/v1/events" >/dev/null 2>&1 &
      sse_pids+=("$!")
    done
    for idx in $(seq 1 7); do
      curl -sN "$BASE_URL/d/race-doc/events" >/dev/null 2>&1 &
      sse_pids+=("$!")
    done
    sleep 0.25
    for pid in "${sse_pids[@]}"; do
      kill -9 "$pid" 2>/dev/null || true
    done
    for pid in "${sse_pids[@]}"; do
      wait "$pid" 2>/dev/null || true
    done
  done

  local health_ms
  health_ms="$(python3 - "$BASE_URL/health" <<'PY'
import time, urllib.request, sys
t0 = time.monotonic()
with urllib.request.urlopen(sys.argv[1], timeout=2) as r:
    code = r.status
dt = int((time.monotonic() - t0) * 1000)
if code != 200:
    print(f"FAIL:status={code}")
else:
    print(f"OK:{dt}")
PY
)"
  if [[ "$health_ms" != OK:* ]]; then
    record_check "P7.4" "FAIL" "/health failed after SSE disconnect storm: $health_ms"
    return
  fi
  local ms_val="${health_ms#OK:}"
  if [ "$ms_val" -ge 250 ]; then
    record_check "P7.4" "FAIL" "/health took ${ms_val}ms (>=250ms) after SSE disconnect storm"
    return
  fi

  local sse_out="$TMP_ROOT/p74-sse.out"
  touch "$sse_out"
  curl -sN "$BASE_URL/d/race-doc/events" >"$sse_out" 2>/dev/null &
  local sub_pid=$!
  SPAWNED_PIDS+=("$sub_pid")
  sleep 0.15

  local pub_code
  pub_code="$(curl -sS -o "$TMP_ROOT/p74-pub.json" -w "%{http_code}" -X POST \
    -H "Content-Type: application/json" \
    -d '{"event":"reload","data":{"probe":"p7.4"}}' \
    "$BASE_URL/api/v1/events/race-doc")"

  local got_event=0
  for _ in $(seq 1 20); do
    if grep -q "p7.4" "$sse_out" 2>/dev/null; then
      got_event=1
      break
    fi
    sleep 0.05
  done

  kill -9 "$sub_pid" 2>/dev/null || true
  wait "$sub_pid" 2>/dev/null || true

  if [ "$pub_code" != "200" ]; then
    record_check "P7.4" "FAIL" "POST /api/v1/events/race-doc returned $pub_code"
    return
  fi
  if [ "$got_event" -ne 1 ]; then
    record_check "P7.4" "FAIL" "fresh SSE client did not receive event within 1s after storm"
    return
  fi
  record_check "P7.4" "PASS" "2x15 SIGKILL storm survived; /health in ${ms_val}ms; fresh SSE delivered <1s"
}

# ---------------------------------------------------------------------------
# P7.5 — Zero-Orphan Test Registry Gate
# ---------------------------------------------------------------------------
p7_5() {
  local wire_script="$REPO/scripts/check-tests-wired.sh"
  if [ ! -f "$REPO/GATES.json" ]; then
    record_check "P7.5" "PASS" "public clone — internal maintainer gate excluded (GATES.json absent)"
    return
  fi
  if [ ! -f "$wire_script" ]; then
    record_check "P7.5" "FAIL" "missing scripts/check-tests-wired.sh"
    return
  fi

  local out1 out2 rc1 rc2
  out1="$(bash "$wire_script" 2>&1)"
  rc1=$?
  if [ "$rc1" -ne 0 ]; then
    record_check "P7.5" "FAIL" "check-tests-wired.sh exited $rc1: $(echo "$out1" | tr '\n' ' ' | cut -c1-240)"
    return
  fi

  out2="$(bash "$wire_script" --selftest 2>&1)"
  rc2=$?
  if [ "$rc2" -ne 0 ]; then
    record_check "P7.5" "FAIL" "check-tests-wired.sh --selftest exited $rc2: $(echo "$out2" | tr '\n' ' ' | cut -c1-240)"
    return
  fi

  record_check "P7.5" "PASS" "check-tests-wired.sh and --selftest both passed"
}

# ---------------------------------------------------------------------------
# P7.6 — Slowloris ReadHeaderTimeout & FIFO Discovery-File Non-Hang
# ---------------------------------------------------------------------------
p7_6() {
  local fifo_cfg="$TMP_ROOT/fifo-cfg"
  mkdir -p "$fifo_cfg"
  if ! mkfifo "$fifo_cfg/daemon.json"; then
    record_check "P7.6" "FAIL" "failed to create mkfifo at $fifo_cfg/daemon.json"
    return
  fi

  local verdict
  verdict="$(python3 - "$PORT" "$BASE_URL/health" "$BIN" "$fifo_cfg" <<'PY'
import os, socket, subprocess, sys, time, urllib.request

port = int(sys.argv[1])
health_url = sys.argv[2]
bin_path = sys.argv[3]
fifo_cfg = sys.argv[4]

# 1. Slowloris ReadHeaderTimeout probe (must close within 7s while /health stays 200)
s = socket.create_connection(("127.0.0.1", port), timeout=7.0)
try:
    s.sendall(b"GET /health HTTP/1.1\r\nHost: 127.0.0.1\r\n")
    with urllib.request.urlopen(health_url, timeout=2.0) as r:
        if r.status != 200:
            print(f"FAIL:/health returned {r.status} during slowloris")
            sys.exit(0)
    t0 = time.monotonic()
    s.settimeout(7.0)
    closed = False
    while time.monotonic() - t0 < 7.0:
        try:
            data = s.recv(1024)
            if data == b"":
                closed = True
                break
        except (ConnectionResetError, BrokenPipeError):
            closed = True
            break
        except socket.timeout:
            break
    elapsed = time.monotonic() - t0
    if not closed:
        print(f"FAIL:slowloris incomplete header socket stayed open >={elapsed:.2f}s (missing ReadHeaderTimeout)")
        sys.exit(0)
finally:
    try:
        s.close()
    except Exception:
        pass

with urllib.request.urlopen(health_url, timeout=2.0) as r:
    if r.status != 200:
        print(f"FAIL:/health returned {r.status} after slowloris")
        sys.exit(0)

# 2. FIFO discovery-file non-hang check (<3s)
env = os.environ.copy()
env["STDDOC_CONFIG_DIR"] = fifo_cfg
t_fifo = time.monotonic()
try:
    res = subprocess.run(
        [bin_path, "ls"],
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        timeout=3.0,
    )
except subprocess.TimeoutExpired:
    print("FAIL:stddoc ls hung >3s on FIFO daemon.json")
    sys.exit(0)
fifo_dt = time.monotonic() - t_fifo

print(f"PASS:slowloris closed in {elapsed:.2f}s (/health=200), FIFO stddoc ls completed in {fifo_dt:.2f}s (rc={res.returncode})")
PY
)"
  if [[ "$verdict" == PASS:* ]]; then
    record_check "P7.6" "PASS" "${verdict#PASS:}"
  else
    record_check "P7.6" "FAIL" "${verdict#FAIL:}"
  fi
}

p7_1
p7_2
p7_3
p7_4
p7_5
p7_6

if grep -q '"status": "FAIL"' "$CHECKS_FILE"; then
  write_report "FAIL" "$EXIT_FAIL" "$T_START"
  echo ""
  echo "Pillar 7 summary: FAILED"
  exit $EXIT_FAIL
fi

write_report "PASS" "$EXIT_PASS" "$T_START"
echo ""
echo "Pillar 7 summary: ALL PASSED"
exit $EXIT_PASS
