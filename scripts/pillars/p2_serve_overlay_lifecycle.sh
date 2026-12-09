#!/usr/bin/env bash
# Pillar 2 — End-to-End Serve / Overlay / Presence / Lifecycle State-Machine.
#
# Checks:
#   P2.1  RO 0555 overlay history.json merge (dir + state batches both served)
#   P2.2  Truthful watcher.json presence (false-idle when cold; reflects real beat)
#   P2.3  POST /d/<slug>/ping SSE non-clobber (never emits peer-less presence event)
#   P2.4  Corrupt state resilience (inbox.jsonl trailing corrupt line, corrupt history.json, corrupt mounts.json)
#   P2.5  Daemon restart persistence (2 mounts + pending feedback survive restart)

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PILLAR_USAGE="Usage: $0 [--bin <path>] [--lib <path>] [--out <json>] [--selftest] [-h|--help]"
# shellcheck source=common.sh
source "$SCRIPT_DIR/common.sh"

resolve_bin_and_lib "$@"

check_history_contains_both() {
  local json_text="$1"
  python3 - "$json_text" <<'PY'
import json, sys
try:
    data = json.loads(sys.argv[1])
except Exception as e:
    print(f"invalid history JSON: {e}")
    sys.exit(1)
if not isinstance(data, list):
    print(f"expected JSON array, got {type(data).__name__}")
    sys.exit(1)
ids = [b.get("batch_id") for b in data if isinstance(b, dict)]
missing = [x for x in ("b-from-dir", "b-from-state") if x not in ids]
if missing:
    print(f"missing batches {missing} in {ids}")
    sys.exit(1)
print(f"merged history contains both batches: {ids}")
PY
}

check_watcher_cold_honest() {
  local json_text="$1"
  python3 - "$json_text" <<'PY'
import json, sys, time
try:
    d = json.loads(sys.argv[1])
except Exception as e:
    print(f"invalid watcher JSON: {e}")
    sys.exit(1)
status = d.get("status")
ts = d.get("ts") or 0
try:
    ts = float(ts)
except Exception:
    ts = 0.0
now = time.time()
if status == "serving" and ts > 0 and abs(now - ts) < 15:
    print(f"lying watcher.json: reports status='serving' with fresh ts={ts} (now={now:.0f}) when no watcher is running")
    sys.exit(1)
print(f"honest cold watcher.json (status={status!r}, ts={ts})")
PY
}

check_sse_ping_non_clobber() {
  local sse_file="$1"
  python3 - "$sse_file" <<'PY'
import json, sys
raw = open(sys.argv[1], encoding="utf-8", errors="replace").read()
events = []
cur_ev = None
cur_data = []
for line in raw.splitlines():
    if line.startswith("event:"):
        cur_ev = line.split(":", 1)[1].strip()
    elif line.startswith("data:"):
        cur_data.append(line.split(":", 1)[1].strip())
    elif line.strip() == "":
        if cur_ev or cur_data:
            events.append((cur_ev or "message", "\n".join(cur_data)))
        cur_ev = None
        cur_data = []
for ev, data in events:
    if ev == "presence":
        try:
            d = json.loads(data or "{}")
        except Exception:
            d = {}
        peers = d.get("peers")
        if not isinstance(peers, list) or len(peers) == 0:
            print(f"ping emitted peer-less 'presence' SSE event (clobbers #stddoc-mp-presence): {data}")
            sys.exit(1)
print(f"SSE ping stream clean ({len(events)} event(s), zero peer-less presence clobbers)")
PY
}

if [[ "$PILLAR_SELFTEST" -eq 1 ]]; then
  st="$PILLAR_TMP/selftest"
  mkdir -p "$st"
  if check_history_contains_both '[{"batch_id":"b-from-state"}]' >/dev/null 2>&1; then
    printf '✗ P2 selftest: history merge missed missing b-from-dir\n' >&2
    exit 1
  fi
  now_ts="$(python3 -c 'import time; print(int(time.time()))')"
  if check_watcher_cold_honest "{\"status\":\"serving\",\"ts\":$now_ts}" >/dev/null 2>&1; then
    printf '✗ P2 selftest: watcher check missed lying fresh serving heartbeat\n' >&2
    exit 1
  fi
  printf 'event: connected\ndata: {"slug":"x"}\n\nevent: presence\ndata: {"slug":"x","ts":1}\n\n' > "$st/bad.sse"
  if check_sse_ping_non_clobber "$st/bad.sse" >/dev/null 2>&1; then
    printf '✗ P2 selftest: SSE check missed peer-less presence event\n' >&2
    exit 1
  fi
  printf 'SELFTEST PASS: P2 detectors catch split-brain history, lying watcher, and peer-less presence clobber\n'
  exit 0
fi

CFG_DIR="$PILLAR_TMP/cfg"
STATE_DIR="$PILLAR_TMP/state"
DOCS_DIR="$PILLAR_TMP/docs"
mkdir -p "$CFG_DIR" "$STATE_DIR" "$DOCS_DIR"
register_daemon_cfg "$CFG_DIR"

start_isolated_daemon() {
  local port="$1"
  local log_file="$2"
  STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="" STDDOC_LIB="$PILLAR_LIB" \
    "$PILLAR_BIN" daemon start --foreground --port "$port" --state-dir "$STATE_DIR" --plugins "$PILLAR_LIB" \
    >"$log_file" 2>&1 &
  local pid=$!
  register_pid "$pid"
  echo "$pid"
}

stop_isolated_daemon() {
  local pid="$1"
  if kill -0 "$pid" 2>/dev/null; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
}

PORT="$(alloc_free_port)"
D_LOG1="$PILLAR_TMP/daemon1.log"
DAEMON_PID="$(start_isolated_daemon "$PORT" "$D_LOG1")"
if ! wait_for_http_ok "http://127.0.0.1:$PORT/health" 60; then
  check_fail "P2.setup_daemon" "daemon failed to become healthy on 127.0.0.1:$PORT"
  emit_pillar_json "P2" "Serve / Overlay / Presence / Lifecycle"
  exit $?
fi
BASE_URL="http://127.0.0.1:$PORT"

# --- P2.1: RO 0555 Overlay history.json Merge ---
OV_DIR="$DOCS_DIR/overlay-doc"
mkdir -p "$OV_DIR/feedback"
cat > "$OV_DIR/index.html" <<'HTML'
<!doctype html><html><head><title>Overlay Doc</title></head><body><h1>Overlay</h1><p>Read only doc content.</p></body></html>
HTML
cat > "$OV_DIR/feedback/history.json" <<'JSON'
[
  {
    "batch_id": "b-from-dir",
    "ts": "2026-12-09T01:00:00Z",
    "changes": []
  }
]
JSON

if ! STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$BASE_URL" "$PILLAR_BIN" serve "$OV_DIR" --slug overlay-doc >/dev/null 2>&1; then
  check_fail "P2.1_ro_history_merge" "failed to mount overlay-doc"
else
  register_chmod_restore "$OV_DIR"
  register_chmod_restore "$OV_DIR/feedback"
  chmod 0555 "$OV_DIR/feedback"
  chmod 0555 "$OV_DIR"

  mkdir -p "$STATE_DIR/overlay-doc/feedback"
  cat > "$STATE_DIR/overlay-doc/feedback/history.json" <<'JSON'
[
  {
    "batch_id": "b-from-state",
    "ts": "2026-12-09T02:00:00Z",
    "changes": []
  }
]
JSON
  hist_resp="$(curl -fsS "$BASE_URL/d/overlay-doc/feedback/history.json" 2>&1)" || hist_resp=""
  if msg="$(check_history_contains_both "$hist_resp" 2>&1)"; then
    check_pass "P2.1_ro_history_merge" "$msg"
  else
    check_fail "P2.1_ro_history_merge" "$msg"
  fi
fi

# --- P2.2: Truthful watcher.json Presence ---
watcher_cold="$(curl -fsS "$BASE_URL/d/overlay-doc/feedback/watcher.json" 2>&1)" || watcher_cold=""
if cold_msg="$(check_watcher_cold_honest "$watcher_cold" 2>&1)"; then
  fresh_ts="$(python3 -c 'import time; print(int(time.time()))')"
  python3 - "$STATE_DIR/overlay-doc/feedback/watcher.json" "$fresh_ts" "$$" <<'PY'
import json, sys
path, ts, pid = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
with open(path, "w", encoding="utf-8") as f:
    json.dump({"status": "watching", "ts": ts, "pid": pid, "note": "p2-watcher"}, f)
PY
  watcher_hot="$(curl -fsS "$BASE_URL/d/overlay-doc/feedback/watcher.json" 2>&1)" || watcher_hot=""
  if hot_msg="$(python3 - "$watcher_hot" "$fresh_ts" <<'PY' 2>&1
import json, sys
d = json.loads(sys.argv[1])
expected_ts = int(sys.argv[2])
got_ts = int(d.get("ts", 0))
if abs(got_ts - expected_ts) > 2 or d.get("note") != "p2-watcher":
    print(f"real heartbeat not reflected: got={d}")
    sys.exit(1)
print(f"real heartbeat reflected (ts={got_ts}, note={d.get('note')})")
PY
)"; then
    check_pass "P2.2_watcher_truthful" "$cold_msg; $hot_msg"
  else
    check_fail "P2.2_watcher_truthful" "$cold_msg; $hot_msg"
  fi
else
  check_fail "P2.2_watcher_truthful" "$cold_msg"
fi

# --- P2.3: POST /d/<slug>/ping Presence Non-Clobber ---
SSE_OUT="$PILLAR_TMP/ping.sse"
touch "$SSE_OUT"
curl -sN --max-time 4 "$BASE_URL/d/overlay-doc/events" > "$SSE_OUT" &
SSE_PID=$!
register_pid "$SSE_PID"
for _ in $(seq 1 30); do
  if grep -q "event: connected" "$SSE_OUT" 2>/dev/null; then
    break
  fi
  sleep 0.1
done
curl -fsS -X POST "$BASE_URL/d/overlay-doc/ping" \
  -H 'Content-Type: application/json' \
  -d '{"page":"index.html"}' >/dev/null 2>&1 || true
sleep 0.4
kill -TERM "$SSE_PID" 2>/dev/null || true
wait "$SSE_PID" 2>/dev/null || true
if ping_msg="$(check_sse_ping_non_clobber "$SSE_OUT" 2>&1)"; then
  check_pass "P2.3_ping_non_clobber" "$ping_msg"
else
  check_fail "P2.3_ping_non_clobber" "$ping_msg"
fi

# --- P2.4: Corrupt State Resilience ---
# P2.4a: Corrupt trailing JSON line in inbox.jsonl
curl -fsS -X POST "$BASE_URL/d/overlay-doc/feedback" \
  -H 'Content-Type: application/json' \
  -d '{"page_url":"index.html","comments":[{"id":"p2-valid-1","comment":"valid before corrupt","quote":"Overlay"}]}' >/dev/null 2>&1 || true
printf '{corrupt-trailing-line\n' >> "$STATE_DIR/overlay-doc/feedback/inbox.jsonl"

inbox_code="$(curl -s -o "$PILLAR_TMP/inbox.json" -w '%{http_code}' "$BASE_URL/api/v1/inbox/overlay-doc")"
status_code="$(curl -s -o "$PILLAR_TMP/status.json" -w '%{http_code}' "$BASE_URL/api/v1/status/overlay-doc")"
if [[ "$inbox_code" == "200" && "$status_code" == "200" ]] && \
   python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); s=json.load(open(sys.argv[2])); assert d["count"]>=1 and s["open"]>=1' "$PILLAR_TMP/inbox.json" "$PILLAR_TMP/status.json" 2>/dev/null; then
  check_pass "P2.4a_corrupt_inbox_resilience" "inbox & status returned HTTP 200 with valid entry despite trailing corrupt JSONL line"
else
  check_fail "P2.4a_corrupt_inbox_resilience" "inbox_http=$inbox_code status_http=$status_code"
fi

# P2.4b: Corrupt history.json (no 500/panic, valid JSON response)
printf '{corrupt-history-json\n' > "$STATE_DIR/overlay-doc/feedback/history.json"
hist_code="$(curl -s -o "$PILLAR_TMP/corrupt_hist.out" -w '%{http_code}' "$BASE_URL/d/overlay-doc/feedback/history.json")"
if [[ "$hist_code" == "200" ]] && python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$PILLAR_TMP/corrupt_hist.out" 2>/dev/null; then
  check_pass "P2.4b_corrupt_history_resilience" "history.json returned HTTP 200 valid JSON despite corrupt state history"
else
  check_fail "P2.4b_corrupt_history_resilience" "hist_http=$hist_code body=$(head -c 80 "$PILLAR_TMP/corrupt_hist.out" 2>/dev/null)"
fi

# P2.4c: Corrupt mounts.json on daemon restart
stop_isolated_daemon "$DAEMON_PID"
printf '{corrupt-mounts-manifest\n' > "$STATE_DIR/mounts.json"
PORT2="$(alloc_free_port)"
D_LOG2="$PILLAR_TMP/daemon2.log"
DAEMON_PID="$(start_isolated_daemon "$PORT2" "$D_LOG2")"
if wait_for_http_ok "http://127.0.0.1:$PORT2/health" 60 && ! grep -q 'panic:' "$D_LOG2" 2>/dev/null; then
  check_pass "P2.4c_corrupt_mounts_restart" "daemon started cleanly despite corrupt mounts.json"
else
  check_fail "P2.4c_corrupt_mounts_restart" "daemon crashed/failed on corrupt mounts.json: $(cat "$D_LOG2" 2>/dev/null)"
fi

# --- P2.5: Daemon Restart Persistence (2 mounts + pending feedback) ---
# Clean start on fresh state subdir so P2.4c's intentionally corrupted manifest doesn't pollute P2.5
stop_isolated_daemon "$DAEMON_PID"
STATE_P5="$PILLAR_TMP/state_p5"
CFG_P5="$PILLAR_TMP/cfg_p5"
mkdir -p "$STATE_P5" "$CFG_P5"
register_daemon_cfg "$CFG_P5"

for slug in persist-1 persist-2; do
  mkdir -p "$DOCS_DIR/$slug"
  printf '<!doctype html><html><body><h1>%s</h1><p>Persisted doc</p></body></html>\n' "$slug" > "$DOCS_DIR/$slug/index.html"
done

PORT3="$(alloc_free_port)"
STDDOC_CONFIG_DIR="$CFG_P5" STDDOC_HOST_URL="" STDDOC_LIB="$PILLAR_LIB" \
  "$PILLAR_BIN" daemon start --foreground --port "$PORT3" --state-dir "$STATE_P5" --plugins "$PILLAR_LIB" \
  >"$PILLAR_TMP/daemon3.log" 2>&1 &
PID3=$!
register_pid "$PID3"

if ! wait_for_http_ok "http://127.0.0.1:$PORT3/health" 60; then
  check_fail "P2.5_restart_persistence" "daemon failed initial start for P2.5"
else
  STDDOC_CONFIG_DIR="$CFG_P5" STDDOC_HOST_URL="http://127.0.0.1:$PORT3" "$PILLAR_BIN" serve "$DOCS_DIR/persist-1" --slug persist-1 >/dev/null 2>&1
  STDDOC_CONFIG_DIR="$CFG_P5" STDDOC_HOST_URL="http://127.0.0.1:$PORT3" "$PILLAR_BIN" serve "$DOCS_DIR/persist-2" --slug persist-2 >/dev/null 2>&1
  curl -fsS -X POST "http://127.0.0.1:$PORT3/d/persist-1/feedback" \
    -H 'Content-Type: application/json' \
    -d '{"page_url":"index.html","comments":[{"id":"p2-persist-1","comment":"survives restart","quote":"Persisted"}]}' >/dev/null 2>&1 || true

  stop_isolated_daemon "$PID3"

  PORT4="$(alloc_free_port)"
  STDDOC_CONFIG_DIR="$CFG_P5" STDDOC_HOST_URL="" STDDOC_LIB="$PILLAR_LIB" \
    "$PILLAR_BIN" daemon start --foreground --port "$PORT4" --state-dir "$STATE_P5" --plugins "$PILLAR_LIB" \
    >"$PILLAR_TMP/daemon4.log" 2>&1 &
  PID4=$!
  register_pid "$PID4"

  if wait_for_http_ok "http://127.0.0.1:$PORT4/health" 60; then
    mounts_json="$(curl -fsS "http://127.0.0.1:$PORT4/api/v1/mounts" 2>&1)" || mounts_json=""
    status_json="$(curl -fsS "http://127.0.0.1:$PORT4/api/v1/status/persist-1" 2>&1)" || status_json=""
    if p5_msg="$(python3 - "$mounts_json" "$status_json" <<'PY' 2>&1
import json, sys
m = json.loads(sys.argv[1])
s = json.loads(sys.argv[2])
slugs = sorted(x["slug"] for x in m.get("mounts", []))
if "persist-1" not in slugs or "persist-2" not in slugs:
    print(f"missing mounts after restart: {slugs}")
    sys.exit(1)
if s.get("open", 0) != 1:
    print(f"expected open=1 after restart, got {s.get('open')}")
    sys.exit(1)
print(f"2 mounts ({slugs}) and pending feedback (open=1) survived daemon restart")
PY
)"; then
      check_pass "P2.5_restart_persistence" "$p5_msg"
    else
      check_fail "P2.5_restart_persistence" "$p5_msg"
    fi
  else
    check_fail "P2.5_restart_persistence" "daemon failed restart"
  fi
  stop_isolated_daemon "$PID4"
fi

emit_pillar_json "P2" "Serve / Overlay / Presence / Lifecycle"
