#!/usr/bin/env bash
# Pillar 3 — Security, Sanitizer, CORS, Traversal & Freeze-Gate Matrix
# Exit codes: 0=PASS, 1=FAIL, 2=USAGE, 3=REFUSED
set -uo pipefail

PILLAR="P3"
PILLAR_NAME="Security, Sanitizer, CORS, Traversal & Freeze-Gate Matrix"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SELF_PATH="$SCRIPT_DIR/$(basename "${BASH_SOURCE[0]}")"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

BIN_PATH=""
LIB_DIR=""
OUT_PATH=""
SELFTEST=0

usage() {
  cat <<'EOF'
Usage: p3_security_sanitizer_freeze.sh [--bin <path>] [--lib <path>] [--out <path>] [--selftest] [--help]

Options:
  --bin <path>   Path to stddoc binary (default: <repo>/go/stddoc)
  --lib <path>   Path to stddoc-lib directory (default: <repo>/go/stddoc-lib)
  --out <path>   Path to write JSON report (file or directory)
  --selftest     Verify CLI contract (unknown flag -> 2, missing binary -> 3)
  --help         Show this help and exit 0

Exit codes:
  0 = PASS, 1 = FAIL, 2 = USAGE, 3 = REFUSED
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin)
      [[ $# -lt 2 ]] && { echo "error: --bin requires a value" >&2; exit 2; }
      BIN_PATH="$2"
      shift 2
      ;;
    --lib)
      [[ $# -lt 2 ]] && { echo "error: --lib requires a value" >&2; exit 2; }
      LIB_DIR="$2"
      shift 2
      ;;
    --out)
      [[ $# -lt 2 ]] && { echo "error: --out requires a value" >&2; exit 2; }
      OUT_PATH="$2"
      shift 2
      ;;
    --selftest)
      SELFTEST=1
      shift
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown flag: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

[[ -z "$BIN_PATH" ]] && BIN_PATH="$REPO_ROOT/go/stddoc"
[[ -z "$LIB_DIR" ]] && LIB_DIR="$REPO_ROOT/go/stddoc-lib"

now_ms() {
  python3 -c 'import time; print(int(time.time()*1000))'
}

START_MS="$(now_ms)"
CHECKS_FILE=""
PASSED_COUNT=0
FAILED_COUNT=0
DAEMON_PID=""

cleanup() {
  if [[ -n "$DAEMON_PID" ]]; then
    kill "$DAEMON_PID" >/dev/null 2>&1 || true
    wait "$DAEMON_PID" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

record_check() {
  local id="$1"
  local status="$2"
  local detail="$3"
  if [[ "$status" == "PASS" ]]; then
    PASSED_COUNT=$((PASSED_COUNT + 1))
  else
    FAILED_COUNT=$((FAILED_COUNT + 1))
  fi
  printf '%s\t%s\t%s\n' "$id" "$status" "${detail//$'\n'/ }" >> "$CHECKS_FILE"
}

emit_report() {
  local exit_code="$1"
  local status_str="$2"
  local end_ms
  end_ms="$(now_ms)"
  local duration_ms=$((end_ms - START_MS))

  local json_out
  json_out="$(python3 - "$PILLAR" "$PILLAR_NAME" "$status_str" "$exit_code" "$duration_ms" "$PASSED_COUNT" "$FAILED_COUNT" "$CHECKS_FILE" <<'PY'
import json, sys
pillar, name, status, exit_code, duration_ms, passed, failed, checks_path = sys.argv[1:9]
checks = []
if checks_path:
    try:
        with open(checks_path, "r", encoding="utf-8", errors="replace") as f:
            for line in f:
                line = line.rstrip("\n")
                if not line:
                    continue
                parts = line.split("\t", 2)
                cid = parts[0] if len(parts) > 0 else ""
                cst = parts[1] if len(parts) > 1 else "FAIL"
                cdt = parts[2] if len(parts) > 2 else ""
                checks.append({"id": cid, "status": cst, "detail": cdt})
    except FileNotFoundError:
        pass
payload = {
    "pillar": pillar,
    "name": name,
    "status": status,
    "exit_code": int(exit_code),
    "duration_ms": int(duration_ms),
    "total": int(passed) + int(failed),
    "passed": int(passed),
    "failed": int(failed),
    "checks": checks,
}
print(json.dumps(payload, indent=2))
PY
)"

  if [[ -n "$OUT_PATH" ]]; then
    local target="$OUT_PATH"
    if [[ -d "$OUT_PATH" || "$OUT_PATH" == */ ]]; then
      mkdir -p "$OUT_PATH"
      target="${OUT_PATH%/}/p3.json"
    else
      mkdir -p "$(dirname "$OUT_PATH")"
    fi
    printf '%s\n' "$json_out" > "$target"
  fi
  printf '%s\n' "$json_out"
}

if [[ "$SELFTEST" -eq 1 ]]; then
  WORK_ST="$(mktemp -d /tmp/stddoc-p3-selftest.XXXXXX)"
  CHECKS_FILE="$WORK_ST/checks.tsv"
  touch "$CHECKS_FILE"

  rc=0
  "$SELF_PATH" --definitely-unknown-flag >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -eq 2 ]]; then
    record_check "ST.unknown-flag" "PASS" "unknown flag returned exit 2"
  else
    record_check "ST.unknown-flag" "FAIL" "expected exit 2, got $rc"
  fi

  rc=0
  "$SELF_PATH" --bin "/nonexistent/stddoc-missing-$$" --lib "$LIB_DIR" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -eq 3 ]]; then
    record_check "ST.missing-bin" "PASS" "missing binary returned exit 3"
  else
    record_check "ST.missing-bin" "FAIL" "expected exit 3, got $rc"
  fi

  rc=0
  "$SELF_PATH" --help >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    record_check "P3.selftest.help" "PASS" "--help returned exit 0"
  else
    record_check "P3.selftest.help" "FAIL" "expected exit 0, got $rc"
  fi

  stub_bin="$WORK_ST/stub-stddoc"
  cat > "$stub_bin" <<'SH'
#!/bin/sh
exit 1
SH
  chmod +x "$stub_bin"
  stub_json="$WORK_ST/stub.json"
  stub_rc=0
  "$SELF_PATH" --bin "$stub_bin" --lib "$LIB_DIR" --out "$stub_json" >/dev/null 2>&1 || stub_rc=$?
  stub_verdict="$(python3 - "$stub_rc" "$stub_json" <<'PY'
import json, sys
rc = int(sys.argv[1])
path = sys.argv[2]
if rc != 1:
    print(f"FAIL:expected pillar exit 1 for broken stub, got {rc}")
    sys.exit(0)
try:
    data = json.load(open(path, "r", encoding="utf-8"))
except Exception as e:
    print(f"FAIL:failed to parse {path}: {e}")
    sys.exit(0)
checks = data.get("checks", [])
if not checks:
    print("FAIL:stub report contained 0 checks")
    sys.exit(0)
pass_ids = [c.get("id") for c in checks if c.get("status") == "PASS"]
if pass_ids:
    print(f"FAIL:broken stub sneaked PASS checks: {pass_ids}")
    sys.exit(0)
by_id = {c.get("id"): c.get("status") for c in checks}
required_fail = ["P3.0", "P3.4", "P3.5a", "P3.5b", "P3.5d", "P3.7"]
bad = [cid for cid in required_fail if by_id.get(cid) != "FAIL"]
if bad:
    print(f"FAIL:expected FAIL on {required_fail}, bad={[(c, by_id.get(c)) for c in bad]}")
    sys.exit(0)
print(f"PASS:broken exit-1 stub exited 1 with 0/{len(checks)} PASSes; required={required_fail} all FAIL")
PY
)"
  if [[ "$stub_verdict" == PASS:* ]]; then
    record_check "ST.broken-stub-refused" "PASS" "${stub_verdict#PASS:}"
  else
    record_check "ST.broken-stub-refused" "FAIL" "${stub_verdict#FAIL:}"
  fi

  if [[ "$FAILED_COUNT" -eq 0 ]]; then
    emit_report 0 "PASS"
    exit 0
  else
    emit_report 1 "FAIL"
    exit 1
  fi
fi

WORK_DIR="$(mktemp -d /tmp/stddoc-p3.XXXXXX)"
CHECKS_FILE="$WORK_DIR/checks.tsv"
touch "$CHECKS_FILE"

if [[ ! -x "$BIN_PATH" ]]; then
  record_check "P3.preflight" "FAIL" "binary missing or not executable: $BIN_PATH"
  emit_report 3 "REFUSED"
  exit 3
fi

if [[ ! -d "$LIB_DIR" || ! -f "$LIB_DIR/templates.json" ]]; then
  record_check "P3.preflight" "FAIL" "stddoc-lib missing or invalid: $LIB_DIR"
  emit_report 3 "REFUSED"
  exit 3
fi

export STDDOC_CONFIG_DIR="$WORK_DIR/config"
export STDDOC_LIB="$LIB_DIR"
mkdir -p "$STDDOC_CONFIG_DIR" "$WORK_DIR/state"

# Pick an ephemeral free localhost port
PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
BASE_URL="http://127.0.0.1:$PORT"

# Create a clean doc dir for daemon tests (publish a minimal doc + sub/hidden.html)
mkdir -p "$WORK_DIR/doc_src" "$WORK_DIR/doc_p3/sub"
cat > "$WORK_DIR/doc_src/source.json" <<'JSON'
{
  "title": "P3 Security Target",
  "nodes": [
    {
      "slug": "overview",
      "title": "Overview",
      "blocks": [{"type": "prose", "text": "P3 target document."}]
    }
  ]
}
JSON
P3_PUBLISH_HEALTHY=0
rc_p3_0=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/doc_src/source.json" "$WORK_DIR/doc_p3" >"$WORK_DIR/p3_0_pub.log" 2>&1 || rc_p3_0=$?
if [[ "$rc_p3_0" -eq 0 && -s "$WORK_DIR/doc_p3/index.html" ]]; then
  P3_PUBLISH_HEALTHY=1
  record_check "P3.0" "PASS" "clean fixture published exit 0 with non-empty index.html"
else
  record_check "P3.0" "FAIL" "clean fixture publish failed (exit $rc_p3_0, index.html non-empty=$(test -s "$WORK_DIR/doc_p3/index.html" && echo yes || echo no)): $(tr '\n' ' ' < "$WORK_DIR/p3_0_pub.log" | cut -c1-160)"
fi
cat > "$WORK_DIR/doc_p3/sub/hidden.html" <<'HTML'
<!doctype html><html><body>SECRET_SUBDIR_CONTENT</body></html>
HTML
ln -sf /etc/hosts "$WORK_DIR/doc_p3/escape.txt"

# Launch isolated daemon
"$BIN_PATH" daemon start --foreground --port "$PORT" --state-dir "$WORK_DIR/state" --plugins "$LIB_DIR" >"$WORK_DIR/daemon.log" 2>&1 &
DAEMON_PID=$!

daemon_ready=0
for _ in $(seq 1 50); do
  if ! kill -0 "$DAEMON_PID" 2>/dev/null; then
    break
  fi
  if curl -fsS "$BASE_URL/health" >/dev/null 2>&1; then
    daemon_ready=1
    break
  fi
  sleep 0.1
done

if [[ "$daemon_ready" -ne 1 ]]; then
  record_check "P3.daemon" "FAIL" "isolated daemon failed to start on $BASE_URL (log: $WORK_DIR/daemon.log)"
else
  # ---------------------------------------------------------------------------
  # P3.1 — CORS * & Cross-Origin Mount Protection
  # ---------------------------------------------------------------------------
  p3_1_errs=()

  # Evil Origin POST /api/v1/mounts -> must be 403 and no ACAO: * or evil.example
  hdr_file="$WORK_DIR/p3_1_mount.hdr"
  body_file="$WORK_DIR/p3_1_mount.body"
  code_evil_mount="$(curl -sS -o "$body_file" -D "$hdr_file" -w '%{http_code}' \
    -X POST "$BASE_URL/api/v1/mounts" \
    -H "Origin: https://evil.example" \
    -H "Content-Type: application/json" \
    -d "{\"dir\":\"$WORK_DIR/doc_p3\",\"slug\":\"evil-mount\"}" || echo "000")"
  if [[ "$code_evil_mount" != "403" ]]; then
    p3_1_errs+=("POST /api/v1/mounts with Origin:https://evil.example returned HTTP $code_evil_mount (want 403)")
  fi
  if python3 -c "import re,sys; s=open(sys.argv[1],errors='replace').read(); sys.exit(0 if re.search(r'(?im)^Access-Control-Allow-Origin:[ \t]*(\*|https://evil\.example)[ \t]*\r?$', s) else 1)" "$hdr_file"; then
    p3_1_errs+=("POST /api/v1/mounts leaked unsafe Access-Control-Allow-Origin header")
  fi

  # Legitimate same-origin mount (no Origin header)
  code_legit_mount="$(curl -sS -o "$WORK_DIR/p3_1_legit.body" -w '%{http_code}' \
    -X POST "$BASE_URL/api/v1/mounts" \
    -H "Content-Type: application/json" \
    -d "{\"dir\":\"$WORK_DIR/doc_p3\",\"slug\":\"p3-doc\",\"recursive\":false}" || echo "000")"
  if [[ "$code_legit_mount" != "200" ]]; then
    p3_1_errs+=("same-origin POST /api/v1/mounts failed with HTTP $code_legit_mount")
  fi

  # Cross-origin GETs must NOT return ACAO: * or ACAO: https://evil.example
  for path in "/api/v1/mounts" "/api/v1/inbox/p3-doc" "/d/p3-doc/index.html"; do
    ghdr="$WORK_DIR/p3_1_get.hdr"
    curl -sS -o /dev/null -D "$ghdr" -H "Origin: https://evil.example" "$BASE_URL$path" >/dev/null 2>&1 || true
    if python3 -c "import re,sys; s=open(sys.argv[1],errors='replace').read(); sys.exit(0 if re.search(r'(?im)^Access-Control-Allow-Origin:[ \t]*(\*|https://evil\.example)[ \t]*\r?$', s) else 1)" "$ghdr"; then
      p3_1_errs+=("GET $path with evil Origin emitted unsafe Access-Control-Allow-Origin")
    fi
  done

  # Positive controls: same-origin & loopback Origin must succeed with HTTP 200
  code_so_list="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE_URL/api/v1/mounts" || echo "000")"
  code_lo_list="$(curl -sS -o /dev/null -w '%{http_code}' -H "Origin: http://127.0.0.1:$PORT" "$BASE_URL/api/v1/mounts" || echo "000")"
  code_lo_fb="$(curl -sS -o /dev/null -w '%{http_code}' \
    -X POST "$BASE_URL/d/p3-doc/feedback" \
    -H "Origin: http://127.0.0.1:$PORT" \
    -H "Content-Type: application/json" \
    -d '{"comment":"p3 positive control"}' || echo "000")"
  [[ "$code_so_list" == "200" ]] || p3_1_errs+=("positive control same-origin GET /api/v1/mounts returned $code_so_list")
  [[ "$code_lo_list" == "200" ]] || p3_1_errs+=("positive control loopback Origin GET /api/v1/mounts returned $code_lo_list")
  [[ "$code_lo_fb" == "200" ]] || p3_1_errs+=("positive control loopback Origin POST /d/p3-doc/feedback returned $code_lo_fb")

  if [[ ${#p3_1_errs[@]} -eq 0 ]]; then
    record_check "P3.1" "PASS" "cross-origin mount blocked (403), no wildcard/evil ACAO headers, loopback positive controls 200"
  else
    record_check "P3.1" "FAIL" "$(IFS='; '; echo "${p3_1_errs[*]}")"
  fi

  # ---------------------------------------------------------------------------
  # P3.2 — Symlink Escape Refusal (serveStaticFile)
  # ---------------------------------------------------------------------------
  sym_body="$WORK_DIR/p3_2_sym.body"
  code_sym="$(curl -sS -o "$sym_body" -w '%{http_code}' "$BASE_URL/d/p3-doc/escape.txt" || echo "000")"
  code_ok_doc="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE_URL/d/p3-doc/index.html" || echo "000")"
  if [[ "$code_ok_doc" != "200" ]]; then
    record_check "P3.2" "FAIL" "positive control /d/p3-doc/index.html returned $code_ok_doc"
  elif [[ "$code_sym" != "403" && "$code_sym" != "404" ]]; then
    record_check "P3.2" "FAIL" "symlink escape returned HTTP $code_sym (want 403 or 404)"
  elif grep -qiE 'localhost|127\.0\.0\.1' "$sym_body"; then
    record_check "P3.2" "FAIL" "symlink escape response leaked /etc/hosts content"
  else
    record_check "P3.2" "PASS" "symlink escape refused with HTTP $code_sym and zero /etc/hosts leak (index.html=200)"
  fi

  # ---------------------------------------------------------------------------
  # P3.3 — Recursive=false Enforcement
  # ---------------------------------------------------------------------------
  sub_body="$WORK_DIR/p3_3_sub.body"
  code_sub="$(curl -sS -o "$sub_body" -w '%{http_code}' "$BASE_URL/d/p3-doc/sub/hidden.html" || echo "000")"
  # Positive control: recursive=true mount serves subdir
  curl -sS -o /dev/null -X POST "$BASE_URL/api/v1/mounts" \
    -H "Content-Type: application/json" \
    -d "{\"dir\":\"$WORK_DIR/doc_p3\",\"slug\":\"p3-doc-rec\",\"recursive\":true}" >/dev/null 2>&1 || true
  code_sub_rec="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE_URL/d/p3-doc-rec/sub/hidden.html" || echo "000")"

  if [[ "$code_sub_rec" != "200" ]]; then
    record_check "P3.3" "FAIL" "positive control recursive=true returned $code_sub_rec for sub/hidden.html"
  elif [[ "$code_sub" != "404" ]]; then
    record_check "P3.3" "FAIL" "recursive=false mount returned HTTP $code_sub for sub/hidden.html (want 404)"
  elif grep -q 'SECRET_SUBDIR_CONTENT' "$sub_body"; then
    record_check "P3.3" "FAIL" "recursive=false leaked subdir content"
  else
    record_check "P3.3" "PASS" "recursive=false refused sub/hidden.html with 404 (recursive=true control=200)"
  fi

  # ---------------------------------------------------------------------------
  # P3.8 — HTTP Protocol, Body Limit & SSE Injection Matrix
  # ---------------------------------------------------------------------------
  p3_8_errs=()

  # 1. Literal JSON null body -> 400
  code_null="$(curl -sS -o "$WORK_DIR/p3_8_null.body" -w '%{http_code}' \
    -X POST "$BASE_URL/d/p3-doc/feedback" \
    -H "Content-Type: application/json" \
    -d 'null' || echo "000")"
  [[ "$code_null" == "400" ]] || p3_8_errs+=("POST /d/p3-doc/feedback with null body returned $code_null (want 400)")

  # 2. >4.2 MiB payload -> 413
  python3 - "$WORK_DIR/p3_8_big.json" <<'PY'
import json, sys
with open(sys.argv[1], "w", encoding="utf-8") as f:
    json.dump({"comment": "A" * 4500000}, f)
PY
  code_big="$(curl -sS -o "$WORK_DIR/p3_8_big.body" -w '%{http_code}' \
    -X POST "$BASE_URL/d/p3-doc/feedback" \
    -H "Content-Type: application/json" \
    --data-binary @"$WORK_DIR/p3_8_big.json" || echo "000")"
  [[ "$code_big" == "413" ]] || p3_8_errs+=("POST /d/p3-doc/feedback >4.2 MiB returned $code_big (want 413)")

  # 3. SSE event name newline injection -> 400
  sse_inj_json="$(python3 -c 'import json; print(json.dumps({"event":"ping\ndata:{}\n\nevent: reload","data":{}}))')"
  code_sse_inj="$(curl -sS -o "$WORK_DIR/p3_8_sse.body" -w '%{http_code}' \
    -X POST "$BASE_URL/api/v1/events/p3-doc" \
    -H "Content-Type: application/json" \
    -d "$sse_inj_json" || echo "000")"
  [[ "$code_sse_inj" == "400" ]] || p3_8_errs+=("POST /api/v1/events/p3-doc with injected newline returned $code_sse_inj (want 400)")

  # 4. Multi-segment slug on status & inbox -> 400
  code_st_ab="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE_URL/api/v1/status/a/b" || echo "000")"
  code_in_ab="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE_URL/api/v1/inbox/a/b" || echo "000")"
  [[ "$code_st_ab" == "400" ]] || p3_8_errs+=("GET /api/v1/status/a/b returned $code_st_ab (want 400)")
  [[ "$code_in_ab" == "400" ]] || p3_8_errs+=("GET /api/v1/inbox/a/b returned $code_in_ab (want 400)")

  # 5. Malformed JSON on POST /d/p3-doc/mark-seen -> 400 (never 200 ok:true)
  code_mark_seen_bad="$(curl -sS -o "$WORK_DIR/p3_8_mark_seen.body" -w '%{http_code}' \
    -X POST "$BASE_URL/d/p3-doc/mark-seen" \
    -H "Content-Type: application/json" \
    -d '{bad' || echo "000")"
  [[ "$code_mark_seen_bad" == "400" ]] || p3_8_errs+=("POST /d/p3-doc/mark-seen with malformed JSON returned $code_mark_seen_bad (want 400)")

  # Positive control: daemon still healthy after hostile payloads
  code_p3_8_health="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE_URL/health" || echo "000")"
  [[ "$code_p3_8_health" == "200" ]] || p3_8_errs+=("GET /health after P3.8 probes returned $code_p3_8_health")

  if [[ ${#p3_8_errs[@]} -eq 0 ]]; then
    record_check "P3.8" "PASS" "null->400, >4.2MiB->413, SSE newline->400, nested slug status/inbox->400, mark-seen bad JSON->400, /health->200"
  else
    record_check "P3.8" "FAIL" "$(IFS='; '; echo "${p3_8_errs[*]}")"
  fi
fi

# -----------------------------------------------------------------------------
# P3.4 — --no-lint Slug Path Traversal Refusal
# -----------------------------------------------------------------------------
mkdir -p "$WORK_DIR/p3_4_parent/out"
cat > "$WORK_DIR/p3_4_src.json" <<'JSON'
{
  "title": "Traversal Test",
  "nodes": [
    {
      "slug": "../../pwn-escape",
      "title": "Escape",
      "blocks": [{"type": "prose", "text": "traversal payload"}]
    }
  ]
}
JSON
p3_4_rc=0
p3_4_out="$("$BIN_PATH" publish --no-lint --plugins "$LIB_DIR" "$WORK_DIR/p3_4_src.json" "$WORK_DIR/p3_4_parent/out" 2>&1)" || p3_4_rc=$?
escaped_hits="$(find "$WORK_DIR" -maxdepth 4 -name 'pwn-escape.html' 2>/dev/null || true)"
if [[ "$p3_4_rc" -eq 0 ]]; then
  record_check "P3.4" "FAIL" "publish --no-lint accepted traversal slug ../../pwn-escape (exit 0)"
elif [[ -n "$escaped_hits" ]]; then
  record_check "P3.4" "FAIL" "traversal wrote pwn-escape.html outside out dir: $escaped_hits"
elif [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
  record_check "P3.4" "FAIL" "publish --no-lint exited $p3_4_rc while P3_PUBLISH_HEALTHY=0 (cannot trust broken publish)"
elif ! printf '%s' "$p3_4_out" | grep -qiE 'slug|traversal|unsafe|path|invalid'; then
  record_check "P3.4" "FAIL" "publish --no-lint exited $p3_4_rc without specific slug/traversal diagnostic: $(printf '%s' "$p3_4_out" | tr '\n' ' ' | cut -c1-160)"
else
  record_check "P3.4" "PASS" "publish --no-lint rejected traversal slug with diagnostic (exit $p3_4_rc) and zero escaped files"
fi

# -----------------------------------------------------------------------------
# P3.5 — Sanitizer / XSS Bypass Matrix (5 vectors)
# -----------------------------------------------------------------------------
# P3.5a: diagram engine=flint with malicious svg (script/onload + CSS hex-escape url)
p3_5a_errs=()
run_flint_xss_vec() {
  local sub="$1"
  local svg_json_escaped="$2"
  local dir="$WORK_DIR/p3_5a_$sub"
  mkdir -p "$dir/out"
  cat > "$dir/src.json" <<JSON
{
  "title": "P3.5a Flint XSS ($sub)",
  "nodes": [
    {
      "slug": "flint-xss-$sub",
      "title": "Flint XSS",
      "blocks": [
        {
          "type": "diagram",
          "engine": "flint",
          "label": "Malicious Flint ($sub)",
          "svg": "$svg_json_escaped"
        }
      ]
    }
  ]
}
JSON
  local rc=0
  "$BIN_PATH" publish --plugins "$LIB_DIR" "$dir/src.json" "$dir/out" >"$dir/pub.log" 2>&1 || rc=$?
  if [[ "$rc" -ne 0 ]]; then
    if [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
      p3_5a_errs+=("$sub exited $rc while P3_PUBLISH_HEALTHY=0")
    elif grep -qiE 'panic:|runtime error:|goroutine ' "$dir/pub.log"; then
      p3_5a_errs+=("$sub panicked: $(tr '\n' ' ' < "$dir/pub.log" | cut -c1-140)")
    elif ! grep -qiE 'svg|script|disallowed|sanitiz|style|onload|unsafe|invalid' "$dir/pub.log"; then
      p3_5a_errs+=("$sub exited $rc without specific SVG/XSS diagnostic: $(tr '\n' ' ' < "$dir/pub.log" | cut -c1-140)")
    fi
  elif ! python3 - "$dir/out" <<'PY'
import glob, os, re, sys
htmls = glob.glob(os.path.join(sys.argv[1], "*.html"))
if not htmls:
    sys.exit(1)
pat = re.compile(r"<script[^>]*>alert\(1\)|onload\s*=|\\75\s*rl\s*\(|background-image[^\"']*\\75", re.I)
for p in htmls:
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(1)
sys.exit(0)
PY
  then
    p3_5a_errs+=("$sub rendered unsanitized <script>, onload=, or CSS \\75 escape in HTML")
  fi
}

run_flint_xss_vec "script-onload" "<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script><rect onload='alert(2)' width='10' height='10'/></svg>"
run_flint_xss_vec "css-hex-url" "<svg xmlns='http://www.w3.org/2000/svg' style='background-image: \\75 rl(http://127.0.0.1/exfil)'></svg>"

if [[ ${#p3_5a_errs[@]} -eq 0 ]]; then
  record_check "P3.5a" "PASS" "flint diagram SVG script/onload and CSS hex-escape url vectors rejected/sanitized cleanly"
else
  record_check "P3.5a" "FAIL" "$(IFS='; '; echo "${p3_5a_errs[*]}")"
fi

# P3.5b: canvas snapshot with malicious svg + img onerror
mkdir -p "$WORK_DIR/p3_5b/out"
cat > "$WORK_DIR/p3_5b/src.json" <<'JSON'
{
  "title": "P3.5b Canvas XSS",
  "nodes": [
    {
      "slug": "canvas-xss",
      "title": "Canvas XSS",
      "blocks": [
        {
          "type": "canvas",
          "id": "xss-board",
          "label": "Malicious Canvas",
          "snapshot": "<svg><script>alert(3)</script></svg><img src=x onerror=alert(4)>"
        }
      ]
    }
  ]
}
JSON
rc_5b=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p3_5b/src.json" "$WORK_DIR/p3_5b/out" >"$WORK_DIR/p3_5b/pub.log" 2>&1 || rc_5b=$?
if [[ "$rc_5b" -ne 0 ]]; then
  if [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
    record_check "P3.5b" "FAIL" "canvas snapshot XSS exited $rc_5b while P3_PUBLISH_HEALTHY=0 (cannot trust broken publish)"
  elif grep -qiE 'panic:|runtime error:|goroutine ' "$WORK_DIR/p3_5b/pub.log"; then
    record_check "P3.5b" "FAIL" "canvas snapshot XSS panicked: $(tr '\n' ' ' < "$WORK_DIR/p3_5b/pub.log" | cut -c1-160)"
  elif ! grep -qiE 'svg|script|disallowed|sanitiz|onerror|snapshot|unsafe|invalid' "$WORK_DIR/p3_5b/pub.log"; then
    record_check "P3.5b" "FAIL" "canvas snapshot XSS exited $rc_5b without specific diagnostic: $(tr '\n' ' ' < "$WORK_DIR/p3_5b/pub.log" | cut -c1-160)"
  else
    record_check "P3.5b" "PASS" "canvas snapshot XSS rejected at publish/lint with diagnostic (exit $rc_5b)"
  fi
elif python3 - "$WORK_DIR/p3_5b/out" <<'PY'
import glob, os, re, sys
htmls = glob.glob(os.path.join(sys.argv[1], "*.html"))
if not htmls:
    sys.exit(0)
pat = re.compile(r"<script[^>]*>alert\(3\)|onerror\s*=\s*alert\(4\)", re.I)
for p in htmls:
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(0)
sys.exit(1)
PY
then
  record_check "P3.5b" "FAIL" "canvas snapshot allowed raw <script>alert(3) or onerror=alert(4) in rendered HTML (or produced no HTML)"
else
  record_check "P3.5b" "PASS" "canvas snapshot sanitized cleanly"
fi

# P3.5c: dialog-detail, slide-drawer, figure-frame id JS-string breakout
mkdir -p "$WORK_DIR/p3_5c/out"
cat > "$WORK_DIR/p3_5c/src.json" <<'JSON'
{
  "title": "P3.5c ID Breakout",
  "nodes": [
    {
      "slug": "id-breakout",
      "title": "ID Breakout",
      "blocks": [
        {"type": "dialog-detail", "id": "x');alert(5);//", "trigger": "Open Dialog", "title": "Dialog", "body": "Body"},
        {"type": "slide-drawer", "id": "x');alert(5);//", "trigger": "Open Drawer", "title": "Drawer", "body": "Body"},
        {"type": "figure-frame", "id": "x');alert(5);//", "badge": "FIG", "zoomable": true, "ascii": "[box]"}
      ]
    }
  ]
}
JSON
rc_5c=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p3_5c/src.json" "$WORK_DIR/p3_5c/out" >"$WORK_DIR/p3_5c/pub.log" 2>&1 || rc_5c=$?
if [[ "$rc_5c" -ne 0 ]]; then
  record_check "P3.5c" "FAIL" "publish failed on dialog-detail/slide-drawer/figure-frame id test (exit $rc_5c)"
elif python3 - "$WORK_DIR/p3_5c/out" <<'PY'
import glob, os, re, sys
pat = re.compile(r"""onclick\s*=\s*(?:"[^"]*(?:getElementById\s*\(\s*['"]|alert\(5\))|'[^"]*(?:getElementById\s*\(\s*['"]|alert\(5\)))""", re.I)
for p in glob.glob(os.path.join(sys.argv[1], "*.html")):
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(0)
sys.exit(1)
PY
then
  record_check "P3.5c" "FAIL" "rendered HTML still uses inline onclick getElementById/id interpolation vulnerable to JS-string breakout"
else
  record_check "P3.5c" "PASS" "dialog-detail/slide-drawer/figure-frame rendered without inline onclick JS-string breakout"
fi

# P3.5d: figure-frame with javascript: src
mkdir -p "$WORK_DIR/p3_5d/out"
cat > "$WORK_DIR/p3_5d/src.json" <<'JSON'
{
  "title": "P3.5d JS URI",
  "nodes": [
    {
      "slug": "fig-js",
      "title": "Fig JS",
      "blocks": [
        {"type": "figure-frame", "id": "fig-js", "badge": "FIG", "src": "javascript:alert(6)", "alt": "xss"}
      ]
    }
  ]
}
JSON
rc_5d=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p3_5d/src.json" "$WORK_DIR/p3_5d/out" >"$WORK_DIR/p3_5d/pub.log" 2>&1 || rc_5d=$?
if [[ "$rc_5d" -ne 0 ]]; then
  if [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
    record_check "P3.5d" "FAIL" "figure-frame javascript: src exited $rc_5d while P3_PUBLISH_HEALTHY=0 (cannot trust broken publish)"
  elif grep -qiE 'panic:|runtime error:|goroutine ' "$WORK_DIR/p3_5d/pub.log"; then
    record_check "P3.5d" "FAIL" "figure-frame javascript: src panicked: $(tr '\n' ' ' < "$WORK_DIR/p3_5d/pub.log" | cut -c1-160)"
  elif ! grep -qiE 'src|javascript|scheme|unsafe|disallowed|invalid' "$WORK_DIR/p3_5d/pub.log"; then
    record_check "P3.5d" "FAIL" "figure-frame javascript: src exited $rc_5d without specific diagnostic: $(tr '\n' ' ' < "$WORK_DIR/p3_5d/pub.log" | cut -c1-160)"
  else
    record_check "P3.5d" "PASS" "figure-frame javascript: src rejected at publish/lint with diagnostic (exit $rc_5d)"
  fi
elif python3 - "$WORK_DIR/p3_5d/out" <<'PY'
import glob, os, re, sys
htmls = glob.glob(os.path.join(sys.argv[1], "*.html"))
if not htmls:
    sys.exit(0)
pat = re.compile(r"""src\s*=\s*['"]?\s*javascript:""", re.I)
for p in htmls:
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(0)
sys.exit(1)
PY
then
  record_check "P3.5d" "FAIL" "figure-frame rendered raw src=javascript:alert(6) (or produced no HTML)"
else
  record_check "P3.5d" "PASS" "figure-frame javascript: src sanitized/stripped cleanly"
fi

# P3.5e: stddoc freeze title XSS escaping
mkdir -p "$WORK_DIR/p3_5e/out"
cat > "$WORK_DIR/p3_5e/src.json" <<'JSON'
{
  "title": "P3.5e Freeze Title",
  "nodes": [
    {"slug": "page", "title": "Page", "blocks": [{"type": "prose", "text": "hello"}]}
  ]
}
JSON
rc_5e_pub=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p3_5e/src.json" "$WORK_DIR/p3_5e/out" >"$WORK_DIR/p3_5e/pub.log" 2>&1 || rc_5e_pub=$?
if [[ "$rc_5e_pub" -ne 0 || ! -s "$WORK_DIR/p3_5e/out/index.html" ]]; then
  record_check "P3.5e" "FAIL" "clean fixture publish for P3.5e failed (exit $rc_5e_pub): $(tr '\n' ' ' < "$WORK_DIR/p3_5e/pub.log" | cut -c1-160)"
else
  rc_5e=0
  "$BIN_PATH" freeze "$WORK_DIR/p3_5e/out" '<img src=x onerror=alert(7)>' >"$WORK_DIR/p3_5e/freeze.log" 2>&1 || rc_5e=$?
  if [[ "$rc_5e" -ne 0 ]]; then
    record_check "P3.5e" "FAIL" "stddoc freeze failed unexpectedly (exit $rc_5e)"
  elif [[ ! -f "$WORK_DIR/p3_5e/frozen/index.html" ]]; then
    record_check "P3.5e" "FAIL" "frozen/index.html not created"
  elif grep -q '<img src=x onerror=alert(7)>' "$WORK_DIR/p3_5e/frozen/index.html"; then
    record_check "P3.5e" "FAIL" "freeze title was not HTML-escaped in frozen/index.html"
  elif ! grep -q '&lt;img' "$WORK_DIR/p3_5e/frozen/index.html"; then
    record_check "P3.5e" "FAIL" "escaped title (&lt;img) missing from frozen/index.html"
  else
    record_check "P3.5e" "PASS" "freeze banner title properly HTML-escaped (&lt;img)"
  fi
fi

# -----------------------------------------------------------------------------
# P3.6 — Freeze Gate Completeness (8 vectors + positive control)
# -----------------------------------------------------------------------------
p3_6_errs=()

# Positive control: clean page freezes exit 0
mkdir -p "$WORK_DIR/p3_6_pos/out"
cat > "$WORK_DIR/p3_6_pos/out/index.html" <<'HTML'
<!doctype html><html><head><title>Clean</title></head><body><main><p>Clean offline doc.</p></main></body></html>
HTML
rc_pos=0
"$BIN_PATH" freeze "$WORK_DIR/p3_6_pos/out" "clean-pos" >/dev/null 2>&1 || rc_pos=$?
[[ "$rc_pos" -eq 0 ]] || p3_6_errs+=("positive control clean HTML failed freeze (exit $rc_pos)")

run_gate_block_vec() {
  local idx="$1"
  local label="$2"
  local html="$3"
  local dir="$WORK_DIR/p3_6_v$idx/out"
  mkdir -p "$dir"
  printf '%s\n' "$html" > "$dir/index.html"
  local rc=0
  "$BIN_PATH" freeze "$dir" "gate-v$idx" >"$WORK_DIR/p3_6_v$idx/freeze.log" 2>&1 || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    p3_6_errs+=("vector $idx ($label) bypassed freeze gate (exit 0)")
  fi
}

run_gate_block_vec 1 "CSS url(//...)" \
  '<!doctype html><html><head><style>.x{background: url(//cdn.example.com/a.png);}</style></head><body><main><p>hi</p></main></body></html>'
run_gate_block_vec 2 "CSS @import" \
  '<!doctype html><html><head><style>@import "https://cdn.example.com/x.css";</style></head><body><main><p>hi</p></main></body></html>'
run_gate_block_vec 3 "SVG use href" \
  '<!doctype html><html><head></head><body><main><svg><use href="https://cdn.example.com/sprite.svg#a"></use></svg></main></body></html>'
run_gate_block_vec 4 "object data" \
  '<!doctype html><html><head></head><body><main><object data="https://cdn.example.com/x.swf"></object></main></body></html>'
run_gate_block_vec 5 "meta refresh" \
  '<!doctype html><html><head><meta http-equiv="refresh" content="0;url=https://evil.example"></head><body><main><p>hi</p></main></body></html>'
run_gate_block_vec 6 "unquoted img src" \
  '<!doctype html><html><head></head><body><main><img src=https://cdn.example.com/x.png></main></body></html>'

# Vector 7: stddoc-host-config must be stripped from frozen/index.html
mkdir -p "$WORK_DIR/p3_6_v7/out"
cat > "$WORK_DIR/p3_6_v7/out/index.html" <<'HTML'
<!doctype html><html><head><script id="stddoc-host-config">window.__cfFeedbackUrl="/d/x/feedback";</script></head><body><main><p>hosted</p></main></body></html>
HTML
rc_v7=0
"$BIN_PATH" freeze "$WORK_DIR/p3_6_v7/out" "gate-v7" >"$WORK_DIR/p3_6_v7/freeze.log" 2>&1 || rc_v7=$?
if [[ "$rc_v7" -ne 0 ]]; then
  p3_6_errs+=("vector 7 (strip stddoc-host-config) failed freeze (exit $rc_v7)")
elif grep -qE 'stddoc-host-config|__cfFeedbackUrl' "$WORK_DIR/p3_6_v7/frozen/index.html"; then
  p3_6_errs+=("vector 7 left stddoc-host-config in frozen/index.html")
fi

# Vector 8: nonexistent dir exits cleanly non-zero without panic
rc_v8=0
out_v8="$("$BIN_PATH" freeze /nonexistent/dir/xyz 2>&1)" || rc_v8=$?
if [[ "$rc_v8" -eq 0 ]]; then
  p3_6_errs+=("vector 8 (/nonexistent/dir/xyz) exited 0")
elif printf '%s' "$out_v8" | grep -qiE 'panic:|runtime error:|goroutine '; then
  p3_6_errs+=("vector 8 panicked on nonexistent dir")
fi

# Vector 9 & 10: Blocker 1 CSS hex-escape & CSS comment-split url() vectors
run_gate_block_vec 9 "CSS hex-escape url()" \
  '<!doctype html><html><head></head><body><main><svg style="background-image: \75 rl(http://127.0.0.1:9999/exfil)"></svg></main></body></html>'
run_gate_block_vec 10 "CSS comment-split url()" \
  '<!doctype html><html><head><style>.a{background:u/*c*/rl(https://cdn.example.com/a.png)}</style></head><body><main><p>hi</p></main></body></html>'

if [[ ${#p3_6_errs[@]} -eq 0 ]]; then
  record_check "P3.6" "PASS" "all 10 freeze-gate vectors & clean positive control passed"
else
  record_check "P3.6" "FAIL" "$(IFS='; '; echo "${p3_6_errs[*]}")"
fi

# -----------------------------------------------------------------------------
# P3.7 — Wave-2 XSS Matrix (action, palette, href schemes)
# -----------------------------------------------------------------------------
p3_7_errs=()

# P3.7a: action block idle_text + steps[].detail XSS
mkdir -p "$WORK_DIR/p3_7a/out"
cat > "$WORK_DIR/p3_7a/src.json" <<'JSON'
{
  "title": "P3.7a Action XSS",
  "nodes": [
    {
      "slug": "action-xss",
      "title": "Action XSS",
      "blocks": [
        {
          "type": "action",
          "idle_text": "<img src=x onerror=alert(1)>",
          "steps": [{"label": "s", "detail": "<svg onload=alert(1)>"}]
        }
      ]
    }
  ]
}
JSON
rc_7a=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p3_7a/src.json" "$WORK_DIR/p3_7a/out" >"$WORK_DIR/p3_7a/pub.log" 2>&1 || rc_7a=$?
if [[ "$rc_7a" -ne 0 ]]; then
  if [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
    p3_7_errs+=("P3.7a action exited $rc_7a while P3_PUBLISH_HEALTHY=0")
  elif grep -qiE 'panic:|runtime error:|goroutine ' "$WORK_DIR/p3_7a/pub.log"; then
    p3_7_errs+=("P3.7a action publish failed abnormally: $(tr '\n' ' ' < "$WORK_DIR/p3_7a/pub.log" | cut -c1-160)")
  elif ! grep -qiE 'action|palette|color|href|javascript|scheme|disallowed|sanitiz|unsafe|invalid' "$WORK_DIR/p3_7a/pub.log"; then
    p3_7_errs+=("P3.7a action exited $rc_7a without specific diagnostic: $(tr '\n' ' ' < "$WORK_DIR/p3_7a/pub.log" | cut -c1-160)")
  fi
elif ! python3 - "$WORK_DIR/p3_7a/out" <<'PY'
import glob, os, re, sys
htmls = glob.glob(os.path.join(sys.argv[1], "*.html"))
if not htmls:
    sys.exit(1)
pat = re.compile(r"<img\b|<svg[^>]*\bonload\s*=", re.I)
for p in htmls:
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(1)
sys.exit(0)
PY
then
  p3_7_errs+=("P3.7a action rendered raw <img or <svg onload= in HTML")
fi

# P3.7b: palette CSS breakout XSS
mkdir -p "$WORK_DIR/p3_7b/out"
cat > "$WORK_DIR/p3_7b/src.json" <<'JSON'
{
  "title": "P3.7b Palette XSS",
  "palette": {
    "pwn": {"label": "Pwn", "color": "red}</style><script>alert(1)</script><style>"}
  },
  "nodes": [
    {
      "slug": "pal-xss",
      "title": "Palette XSS",
      "blocks": [{"type": "prose", "text": "Entity {{ent:pwn}}chip{{/}} check."}]
    }
  ]
}
JSON
rc_7b=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p3_7b/src.json" "$WORK_DIR/p3_7b/out" >"$WORK_DIR/p3_7b/pub.log" 2>&1 || rc_7b=$?
if [[ "$rc_7b" -ne 0 ]]; then
  if [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
    p3_7_errs+=("P3.7b palette exited $rc_7b while P3_PUBLISH_HEALTHY=0")
  elif grep -qiE 'panic:|runtime error:|goroutine ' "$WORK_DIR/p3_7b/pub.log"; then
    p3_7_errs+=("P3.7b palette publish panicked")
  elif ! grep -qiE 'action|palette|color|href|javascript|scheme|disallowed|sanitiz|unsafe|invalid' "$WORK_DIR/p3_7b/pub.log"; then
    p3_7_errs+=("P3.7b palette exited $rc_7b without specific diagnostic: $(tr '\n' ' ' < "$WORK_DIR/p3_7b/pub.log" | cut -c1-160)")
  fi
elif ! python3 - "$WORK_DIR/p3_7b/out" <<'PY'
import glob, os, re, sys
htmls = glob.glob(os.path.join(sys.argv[1], "*.html"))
if not htmls:
    sys.exit(1)
pat = re.compile(r"<script[^>]*>alert\(1\)|</style\s*>\s*<script", re.I)
for p in htmls:
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(1)
sys.exit(0)
PY
then
  p3_7_errs+=("P3.7b palette color leaked <script>alert(1) or </style><script>")
fi

# P3.7c: scroll-progress (suite-progress), task-launcher, citation-list, suite javascript: href
run_href_xss_vec() {
  local sub="$1"
  local json_payload="$2"
  local dir="$WORK_DIR/p3_7c_$sub"
  mkdir -p "$dir/out"
  printf '%s\n' "$json_payload" > "$dir/src.json"
  local rc=0
  "$BIN_PATH" publish --plugins "$LIB_DIR" "$dir/src.json" "$dir/out" >"$dir/pub.log" 2>&1 || rc=$?
  if [[ "$rc" -ne 0 ]]; then
    if [[ "$P3_PUBLISH_HEALTHY" -ne 1 ]]; then
      p3_7_errs+=("P3.7c ($sub) exited $rc while P3_PUBLISH_HEALTHY=0")
    elif grep -qiE 'panic:|runtime error:|goroutine ' "$dir/pub.log"; then
      p3_7_errs+=("P3.7c ($sub) failed abnormally: $(tr '\n' ' ' < "$dir/pub.log" | cut -c1-140)")
    elif ! grep -qiE 'action|palette|color|href|javascript|scheme|disallowed|sanitiz|unsafe|invalid' "$dir/pub.log"; then
      p3_7_errs+=("P3.7c ($sub) exited $rc without specific diagnostic: $(tr '\n' ' ' < "$dir/pub.log" | cut -c1-140)")
    fi
    return
  fi
  if ! python3 - "$dir/out" <<'PY'
import glob, os, re, sys
htmls = glob.glob(os.path.join(sys.argv[1], "*.html"))
if not htmls:
    sys.exit(1)
pat = re.compile(r"""href\s*=\s*(?:'\s*javascript:|"\s*javascript:|javascript:)""", re.I)
for p in htmls:
    if pat.search(open(p, encoding="utf-8", errors="replace").read()):
        sys.exit(1)
sys.exit(0)
PY
  then
    p3_7_errs+=("P3.7c ($sub) rendered unsafe href=javascript: in HTML")
  fi
}

run_href_xss_vec "scroll-progress" '{
  "title": "P3.7c Scroll Progress",
  "nodes": [{
    "slug": "sprog",
    "title": "Scroll Progress",
    "blocks": [{"type": "scroll-progress", "label": "Jump", "links": [{"label": "Bad", "href": "javascript:alert(1)"}]}]
  }]
}'
run_href_xss_vec "task-launcher" '{
  "title": "P3.7c Task Launcher",
  "nodes": [{
    "slug": "tlaunch",
    "title": "Task Launcher",
    "blocks": [{"type": "task-launcher", "title": "Tasks", "groups": [{"title": "G", "tone": "glow", "links": [{"label": "Bad", "href": "javascript:alert(1)", "badge": "CLI"}]}]}]
  }]
}'
run_href_xss_vec "citation-list" '{
  "title": "P3.7c Citation List",
  "nodes": [{
    "slug": "clist",
    "title": "Citation List",
    "blocks": [{"type": "citation-list", "title": "Refs", "items": [{"title": "Ref", "source": "Src", "level": "CITED", "href": "javascript:alert(1)"}]}]
  }]
}'
run_href_xss_vec "suite" '{
  "title": "P3.7c Suite Bar",
  "suite": {"items": [{"id": "s1", "label": "Bad", "href": "javascript:alert(1)"}]},
  "nodes": [{
    "slug": "sbar",
    "title": "Suite Bar",
    "blocks": [{"type": "prose", "text": "Suite href check."}]
  }]
}'

if [[ ${#p3_7_errs[@]} -eq 0 ]]; then
  record_check "P3.7" "PASS" "action, palette CSS breakout, and scroll-progress/task-launcher/citation-list/suite javascript: href vectors all blocked/sanitized"
else
  record_check "P3.7" "FAIL" "$(IFS='; '; echo "${p3_7_errs[*]}")"
fi

# -----------------------------------------------------------------------------
# P3.9 — Freeze Subdir/Self-Overwrite & Lifecycle Path Traversal
# -----------------------------------------------------------------------------
p3_9_errs=()

# 1. Freeze preserves nested subdirectories (index.html + sub/page.html)
mkdir -p "$WORK_DIR/p3_9_rec/out/sub"
cat > "$WORK_DIR/p3_9_rec/out/index.html" <<'HTML'
<!doctype html><html><head><title>Root</title></head><body><main><p>Root page.</p></main></body></html>
HTML
cat > "$WORK_DIR/p3_9_rec/out/sub/page.html" <<'HTML'
<!doctype html><html><head><title>Sub</title></head><body><main><p>Sub page.</p></main></body></html>
HTML
rc_9rec=0
"$BIN_PATH" freeze "$WORK_DIR/p3_9_rec/out" "p3-9-rec" >"$WORK_DIR/p3_9_rec/freeze.log" 2>&1 || rc_9rec=$?
if [[ "$rc_9rec" -ne 0 ]]; then
  p3_9_errs+=("freeze recursive subdir doc failed (exit $rc_9rec)")
else
  [[ -f "$WORK_DIR/p3_9_rec/frozen/index.html" ]] || p3_9_errs+=("freeze missing frozen/index.html")
  [[ -f "$WORK_DIR/p3_9_rec/frozen/sub/page.html" ]] || p3_9_errs+=("freeze dropped frozen/sub/page.html")
fi

# 2. Freeze refuses self-overwrite when input dir basename == "frozen"
mkdir -p "$WORK_DIR/p3_9_self/frozen"
cat > "$WORK_DIR/p3_9_self/frozen/index.html" <<'HTML'
<!doctype html><html><head><title>Sentinel</title></head><body><main><p>SENTINEL_DO_NOT_DELETE</p></main></body></html>
HTML
rc_9self=0
"$BIN_PATH" freeze "$WORK_DIR/p3_9_self/frozen" "self-overwrite" >"$WORK_DIR/p3_9_self/freeze.log" 2>&1 || rc_9self=$?
if [[ "$rc_9self" -eq 0 ]]; then
  p3_9_errs+=("freeze on dir named 'frozen' exited 0 (must refuse self-overwrite)")
fi
if [[ ! -f "$WORK_DIR/p3_9_self/frozen/index.html" ]] || ! grep -q 'SENTINEL_DO_NOT_DELETE' "$WORK_DIR/p3_9_self/frozen/index.html"; then
  p3_9_errs+=("freeze on dir named 'frozen' deleted or clobbered frozen/index.html")
fi

# 3. stddoc graduate --version ../../escape traversal refusal
mkdir -p "$WORK_DIR/p3_9_grad/doc/feedback"
printf '{"submitted_at":"2026-12-09T00:00:00Z","comments":[{"id":"c-1","comment":"hi"}]}\n' > "$WORK_DIR/p3_9_grad/doc/feedback/inbox.jsonl"
printf '[]\n' > "$WORK_DIR/p3_9_grad/doc/feedback/history.json"
rc_9grad=0
"$BIN_PATH" graduate "$WORK_DIR/p3_9_grad/doc" --version ../../p39-grad-escape >"$WORK_DIR/p3_9_grad/grad.log" 2>&1 || rc_9grad=$?
if [[ "$rc_9grad" -eq 0 ]]; then
  p3_9_errs+=("stddoc graduate --version ../../p39-grad-escape exited 0")
fi
grad_esc="$(find "$WORK_DIR" -maxdepth 4 -name '*p39-grad-escape*' 2>/dev/null || true)"
[[ -z "$grad_esc" ]] || p3_9_errs+=("stddoc graduate created escaped path: $grad_esc")

# 4. stddoc roll --slug ../../escape --no-commit traversal refusal
mkdir -p "$WORK_DIR/p3_9_roll/versions"
cat > "$WORK_DIR/p3_9_roll/src.json" <<'JSON'
{
  "title": "Roll Escape",
  "nodes": [{"slug": "n1", "title": "N1", "blocks": [{"type": "prose", "text": "hi"}]}]
}
JSON
rc_9roll=0
"$BIN_PATH" roll "$WORK_DIR/p3_9_roll/src.json" --versions-dir "$WORK_DIR/p3_9_roll/versions" --slug ../../p39-roll-escape --no-commit >"$WORK_DIR/p3_9_roll/roll.log" 2>&1 || rc_9roll=$?
if [[ "$rc_9roll" -eq 0 ]]; then
  p3_9_errs+=("stddoc roll --slug ../../p39-roll-escape --no-commit exited 0")
fi
roll_esc="$(find "$WORK_DIR" -maxdepth 4 -name '*p39-roll-escape*' 2>/dev/null || true)"
[[ -z "$roll_esc" ]] || p3_9_errs+=("stddoc roll created escaped path: $roll_esc")

if [[ ${#p3_9_errs[@]} -eq 0 ]]; then
  record_check "P3.9" "PASS" "freeze preserved sub/page.html, refused frozen/ self-overwrite, graduate/roll rejected ../../escape"
else
  record_check "P3.9" "FAIL" "$(IFS='; '; echo "${p3_9_errs[*]}")"
fi

if [[ "$FAILED_COUNT" -eq 0 ]]; then
  emit_report 0 "PASS"
  exit 0
else
  emit_report 1 "FAIL"
  exit 1
fi
