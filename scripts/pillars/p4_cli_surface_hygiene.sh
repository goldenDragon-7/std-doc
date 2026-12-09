#!/usr/bin/env bash
# Pillar 4 — Exhaustive CLI Surface, Unknown-Flag Hygiene & Live-Host Honesty.
#
# Checks:
#   P4.1  contract_test.go 100% subcommand parity with main.go run()
#   P4.2  Zero silent flag swallowing across ALL subcommands (--definitely-unknown-flag-xyz)
#   P4.3  Live-host flag honesty (serve --port / --bind-all rejects conflict with running host)
#   P4.4  Zero panic / stack-trace hygiene on missing/corrupt inputs

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PILLAR_USAGE="Usage: $0 [--bin <path>] [--lib <path>] [--out <json>] [--selftest] [-h|--help]"
# shellcheck source=common.sh
source "$SCRIPT_DIR/common.sh"

resolve_bin_and_lib "$@"

check_contract_parity() {
  local main_go="$1"
  local contract_go="$2"
  python3 - "$main_go" "$contract_go" <<'PY'
import re, sys

main_src = open(sys.argv[1], encoding="utf-8").read()
contract_src = open(sys.argv[2], encoding="utf-8").read()

# Extract run() body from func run(args []string) error { ... }
m = re.search(r"func run\(args \[\]string\) error \{(.*?)\n\}", main_src, re.S)
if not m:
    print("could not locate func run() in main.go")
    sys.exit(1)
run_body = m.group(1)

verbs = []
for case_line in re.findall(r"case\s+([^\n:]+):", run_body):
    for lit in re.findall(r'"([^"]+)"', case_line):
        if lit.startswith("-"):
            continue
        if lit not in verbs:
            verbs.append(lit)

cm = re.search(r"documented\s*:=\s*\[\]string\{([^}]+)\}", contract_src, re.S)
if not cm:
    print("could not locate documented := []string{...} in contract_test.go")
    sys.exit(1)
documented = set(re.findall(r'"([^"]+)"', cm.group(1)))

missing = [v for v in verbs if v not in documented]
if missing:
    print(f"missing {len(missing)} subcommand(s) in contract_test.go: {missing} (discovered={len(verbs)}, documented={len(documented)})")
    sys.exit(1)
print(f"all {len(verbs)} main.go subcommands covered in contract_test.go")
PY
}

check_no_panic_output() {
  local text="$1"
  if printf '%s' "$text" | grep -qE '(^panic:|goroutine [0-9]+|runtime error:)'; then
    return 1
  fi
  return 0
}

check_unknown_flag_rejected() {
  local rc="$1"
  local out="$2"
  if [[ "$rc" -eq 0 ]]; then
    return 1
  fi
  if ! printf '%s' "$out" | grep -qiE '(unknown|unrecognized|invalid flag|unexpected)'; then
    return 1
  fi
  return 0
}

if [[ "$PILLAR_SELFTEST" -eq 1 ]]; then
  st="$PILLAR_TMP/selftest"
  mkdir -p "$st"
  cat > "$st/main.go" <<'GO'
package main
func run(args []string) error {
	switch args[0] {
	case "version", "-v":
		return nil
	case "secretcmd":
		return nil
	}
	return nil
}
GO
  cat > "$st/contract_test.go" <<'GO'
package main
func TestContract() {
	documented := []string{"version"}
	_ = documented
}
GO
  if check_contract_parity "$st/main.go" "$st/contract_test.go" >/dev/null 2>&1; then
    printf '✗ P4 selftest: parity check missed secretcmd\n' >&2
    exit 1
  fi
  if check_unknown_flag_rejected 0 "stddoc v1" >/dev/null 2>&1; then
    printf '✗ P4 selftest: flag check missed rc=0 silent swallow\n' >&2
    exit 1
  fi
  if check_no_panic_output "panic: nil pointer dereference" >/dev/null 2>&1; then
    printf '✗ P4 selftest: panic detector missed panic output\n' >&2
    exit 1
  fi
  printf 'SELFTEST PASS: P4 detectors catch missing contract verb, silent flag swallow, and Go panic\n'
  exit 0
fi

MAIN_GO="$PILLAR_REPO_ROOT/go/cmd/stddoc/main.go"
CONTRACT_GO="$PILLAR_REPO_ROOT/go/cmd/stddoc/contract_test.go"

# --- P4.1: contract_test.go 100% Subcommand Parity ---
if msg="$(check_contract_parity "$MAIN_GO" "$CONTRACT_GO" 2>&1)"; then
  check_pass "P4.1_contract_test_parity" "$msg"
else
  check_fail "P4.1_contract_test_parity" "$msg"
fi

# Discover all subcommands dynamically from main.go
DISCOVERED_VERBS="$(python3 - "$MAIN_GO" <<'PY'
import re, sys
src = open(sys.argv[1], encoding="utf-8").read()
m = re.search(r"func run\(args \[\]string\) error \{(.*?)\n\}", src, re.S)
verbs = []
for case_line in re.findall(r"case\s+([^\n:]+):", m.group(1)):
    for lit in re.findall(r'"([^"]+)"', case_line):
        if not lit.startswith("-") and lit not in verbs:
            verbs.append(lit)
print("\n".join(verbs))
PY
)"

# Prepare isolated fixtures + daemon for P4.2 & P4.3
CFG_DIR="$PILLAR_TMP/cfg"
STATE_DIR="$PILLAR_TMP/state"
SRC_DIR="$PILLAR_TMP/src"
PUB_DIR="$PILLAR_TMP/pub"
mkdir -p "$CFG_DIR" "$STATE_DIR" "$SRC_DIR" "$PUB_DIR"
register_daemon_cfg "$CFG_DIR"

cat > "$SRC_DIR/source.json" <<'JSON'
{
  "title": "P4 CLI Fixture",
  "generated_date": "2026-12-09",
  "root": { "summary": "Fixture root." },
  "nodes": [
    { "slug": "n1", "title": "Node 1", "sections": [{ "name": "S1", "summary": "Text." }] }
  ]
}
JSON

p4_pub_rc=0
p4_pub_out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" publish "$SRC_DIR/source.json" "$PUB_DIR" 2>&1)" || p4_pub_rc=$?
if [[ "$p4_pub_rc" -eq 0 && -s "$PUB_DIR/index.html" ]]; then
  check_pass "P4.0_fixture_publish" "clean CLI fixture published cleanly (index.html present)"
else
  check_fail "P4.0_fixture_publish" "clean fixture publish failed (rc=$p4_pub_rc): $(printf '%s' "$p4_pub_out" | tr '\n' ' ' | cut -c1-160)"
fi
mkdir -p "$PUB_DIR/feedback"
touch "$PUB_DIR/feedback/inbox.jsonl"
printf '[]' > "$PUB_DIR/feedback/history.json"

PORT_A="$(alloc_free_port)"
STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="" STDDOC_LIB="$PILLAR_LIB" \
  "$PILLAR_BIN" daemon start --foreground --port "$PORT_A" --state-dir "$STATE_DIR" --plugins "$PILLAR_LIB" \
  >"$PILLAR_TMP/daemon.log" 2>&1 &
DAEMON_PID=$!
register_pid "$DAEMON_PID"

if ! wait_for_http_ok "http://127.0.0.1:$PORT_A/health" 60; then
  check_fail "P4.setup_daemon" "isolated daemon failed to start on 127.0.0.1:$PORT_A"
  emit_pillar_json "P4" "CLI Surface Hygiene & Live-Host Honesty"
  exit $?
fi
HOST_URL="http://127.0.0.1:$PORT_A"

# --- P4.2: Zero Silent Flag Swallowing across ALL discovered subcommands ---
FLAG="--definitely-unknown-flag-xyz"
swallowed=()
tested_count=0

while IFS= read -r verb; do
  [[ -z "$verb" ]] && continue
  tested_count=$((tested_count + 1))
  out=""
  rc=0
  case "$verb" in
    version)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" version "$FLAG" 2>&1)" || rc=$?
      ;;
    publish)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" publish "$SRC_DIR/source.json" "$PILLAR_TMP/pub_flag" "$FLAG" 2>&1)" || rc=$?
      ;;
    lint)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" lint "$SRC_DIR/source.json" "$FLAG" 2>&1)" || rc=$?
      ;;
    freeze)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" freeze "$PUB_DIR" "$FLAG" 2>&1)" || rc=$?
      ;;
    serve)
      out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$HOST_URL" STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" serve "$PUB_DIR" --slug p4-flag-test "$FLAG" 2>&1)" || rc=$?
      ;;
    daemon)
      out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" daemon start "$FLAG" 2>&1)" || rc=$?
      ;;
    unmount)
      out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$HOST_URL" "$PILLAR_BIN" unmount p4-nonexistent "$FLAG" 2>&1)" || rc=$?
      ;;
    inject)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" inject "$PUB_DIR" "$FLAG" 2>&1)" || rc=$?
      ;;
    ls)
      out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$HOST_URL" "$PILLAR_BIN" ls "$FLAG" 2>&1)" || rc=$?
      ;;
    status)
      out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$HOST_URL" "$PILLAR_BIN" status "$PUB_DIR" "$FLAG" 2>&1)" || rc=$?
      ;;
    roll)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" roll "$SRC_DIR/source.json" --no-commit "$FLAG" 2>&1)" || rc=$?
      ;;
    graduate)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" graduate "$PUB_DIR" --version p4-flag-v1 "$FLAG" 2>&1)" || rc=$?
      ;;
    primitives)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" primitives "$FLAG" 2>&1)" || rc=$?
      ;;
    templates)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" templates "$FLAG" 2>&1)" || rc=$?
      ;;
    bundle-codraw)
      out="$(STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" bundle-codraw "$FLAG" 2>&1)" || rc=$?
      ;;
    *)
      out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$HOST_URL" STDDOC_LIB="$PILLAR_LIB" "$PILLAR_BIN" "$verb" "$FLAG" 2>&1)" || rc=$?
      ;;
  esac

  if ! check_unknown_flag_rejected "$rc" "$out"; then
    swallowed+=("$verb(rc=$rc)")
  fi
done <<< "$DISCOVERED_VERBS"

if [[ ${#swallowed[@]} -eq 0 ]]; then
  check_pass "P4.2_zero_silent_flag_swallowing" "all $tested_count subcommands rejected $FLAG with clean error"
else
  check_fail "P4.2_zero_silent_flag_swallowing" "${#swallowed[@]}/$tested_count subcommand(s) swallowed $FLAG: ${swallowed[*]}"
fi

# --- P4.3: Live-Host Flag Honesty ---
PORT_B="$(alloc_free_port)"
lh_out=""
lh_rc=0
lh_out="$(STDDOC_CONFIG_DIR="$CFG_DIR" STDDOC_HOST_URL="$HOST_URL" STDDOC_LIB="$PILLAR_LIB" \
  "$PILLAR_BIN" serve "$PUB_DIR" --slug p4-honest --port "$PORT_B" --bind-all 2>&1)" || lh_rc=$?

if [[ "$lh_rc" -ne 0 ]] && printf '%s' "$lh_out" | grep -qiE '(--port|--bind-all|standalone|running|host)'; then
  check_pass "P4.3_live_host_flag_honesty" "serve rejected conflicting --port/--bind-all against live host: $(printf '%s' "$lh_out" | head -n 1)"
else
  check_fail "P4.3_live_host_flag_honesty" "serve silently accepted/ignored --port & --bind-all against live host (rc=$lh_rc)"
fi

# --- P4.4: Zero Panic / Stack-Trace Hygiene ---
CFG_EMPTY="$PILLAR_TMP/cfg_empty"
mkdir -p "$CFG_EMPTY"
CORRUPT_JSON="$PILLAR_TMP/corrupt.json"
printf '{not-valid-json\n' > "$CORRUPT_JSON"
MISSING_PATH="$PILLAR_TMP/does-not-exist"

panic_failures=()
run_negative_case() {
  local label="$1"; shift
  local out="" rc=0
  out="$(STDDOC_CONFIG_DIR="$CFG_EMPTY" STDDOC_HOST_URL="" STDDOC_LIB="$PILLAR_LIB" "$@" 2>&1)" || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    panic_failures+=("$label(unexpected_rc=0)")
  elif ! check_no_panic_output "$out"; then
    panic_failures+=("$label(PANIC)")
  fi
}

run_negative_case "publish-missing" "$PILLAR_BIN" publish "$MISSING_PATH/source.json" "$PILLAR_TMP/neg_out"
run_negative_case "publish-corrupt" "$PILLAR_BIN" publish "$CORRUPT_JSON" "$PILLAR_TMP/neg_out2"
run_negative_case "lint-missing" "$PILLAR_BIN" lint "$MISSING_PATH/source.json"
run_negative_case "lint-corrupt" "$PILLAR_BIN" lint "$CORRUPT_JSON"
run_negative_case "freeze-missing" "$PILLAR_BIN" freeze "$MISSING_PATH"
run_negative_case "status-missing" "$PILLAR_BIN" status "$MISSING_PATH"
run_negative_case "unmount-missing" "$PILLAR_BIN" unmount nonexistent-slug-p4
run_negative_case "roll-missing" "$PILLAR_BIN" roll "$MISSING_PATH/source.json" --no-commit
run_negative_case "roll-corrupt" "$PILLAR_BIN" roll "$CORRUPT_JSON" --no-commit
run_negative_case "graduate-missing" "$PILLAR_BIN" graduate "$MISSING_PATH" --version v1
run_negative_case "inject-missing" "$PILLAR_BIN" inject "$MISSING_PATH"

if [[ ${#panic_failures[@]} -eq 0 ]]; then
  check_pass "P4.4_zero_panic_hygiene" "all 11 negative CLI invocations exited non-zero with 0 panics/stack traces"
else
  check_fail "P4.4_zero_panic_hygiene" "failures: ${panic_failures[*]}"
fi

emit_pillar_json "P4" "CLI Surface Hygiene & Live-Host Honesty"
