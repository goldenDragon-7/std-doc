#!/usr/bin/env bash
# Shared helper library for std-doc's 7-Pillar Pre-Alpha Adversarial Harness.
# Sourced by scripts/pillars/p*.sh.
#
# 4-code contract:
#   0 = PASS    (all checks executed >= 1 and passed)
#   1 = FAIL    (at least one check failed)
#   2 = USAGE   (unknown flag, missing flag value, invalid args)
#   3 = REFUSED (missing binary/lib/prerequisites or 0 checks executed)

RC_PASS=0
RC_FAIL=1
RC_USAGE=2
RC_REFUSED=3

PILLAR_REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PILLAR_BIN="${PILLAR_BIN:-$PILLAR_REPO_ROOT/go/stddoc}"
PILLAR_LIB="${PILLAR_LIB:-$PILLAR_REPO_ROOT/go/stddoc-lib}"
PILLAR_TARBALL="${PILLAR_TARBALL:-}"
PILLAR_OUT="${PILLAR_OUT:-}"
PILLAR_SELFTEST="${PILLAR_SELFTEST:-0}"
PILLAR_ALLOW_TARBALL="${PILLAR_ALLOW_TARBALL:-0}"

PILLAR_TMP=""
PILLAR_CHECKS_FILE=""
declare -a PILLAR_PIDS=()
declare -a PILLAR_CHMOD_PATHS=()
declare -a PILLAR_DAEMON_CFGS=()

pillar_abs_path() {
  python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "$1"
}

init_pillar_tmp() {
  if [[ -z "$PILLAR_TMP" ]]; then
    PILLAR_TMP="$(mktemp -d "${TMPDIR:-/tmp}/stddoc-pillar-XXXXXX")"
    PILLAR_CHECKS_FILE="$PILLAR_TMP/checks.jsonl"
    touch "$PILLAR_CHECKS_FILE"
    trap pillar_cleanup EXIT
  fi
}

register_pid() {
  local pid="${1:-}"
  if [[ -n "$pid" ]]; then
    PILLAR_PIDS+=("$pid")
  fi
}

register_chmod_restore() {
  local p="${1:-}"
  if [[ -n "$p" ]]; then
    PILLAR_CHMOD_PATHS+=("$p")
  fi
}

register_daemon_cfg() {
  local cfg="${1:-}"
  if [[ -n "$cfg" ]]; then
    PILLAR_DAEMON_CFGS+=("$cfg")
  fi
}

pillar_cleanup() {
  local rc=$?
  # Restore read-only test directories so OS tmp reaper / future runs aren't stuck.
  if [[ ${#PILLAR_CHMOD_PATHS[@]} -gt 0 ]]; then
    local p
    for p in "${PILLAR_CHMOD_PATHS[@]}"; do
      if [[ -d "$p" ]]; then
        chmod 0755 "$p" 2>/dev/null || true
        if [[ -f "$p/index.html" ]]; then
          chmod 0644 "$p/index.html" 2>/dev/null || true
        fi
      elif [[ -e "$p" ]]; then
        chmod 0644 "$p" 2>/dev/null || true
      fi
    done
  fi
  # Gracefully stop any daemon scoped to an isolated STDDOC_CONFIG_DIR.
  if [[ ${#PILLAR_DAEMON_CFGS[@]} -gt 0 ]]; then
    local cfg
    for cfg in "${PILLAR_DAEMON_CFGS[@]}"; do
      if [[ -f "$cfg/daemon.json" && -x "$PILLAR_BIN" ]]; then
        STDDOC_CONFIG_DIR="$cfg" "$PILLAR_BIN" daemon stop >/dev/null 2>&1 || true
      fi
    done
  fi
  # Kill ONLY child PIDs explicitly recorded by this pillar process.
  if [[ ${#PILLAR_PIDS[@]} -gt 0 ]]; then
    local pid
    for pid in "${PILLAR_PIDS[@]}"; do
      if kill -0 "$pid" 2>/dev/null; then
        kill -TERM "$pid" 2>/dev/null || true
      fi
    done
    sleep 0.15
    for pid in "${PILLAR_PIDS[@]}"; do
      if kill -0 "$pid" 2>/dev/null; then
        kill -KILL "$pid" 2>/dev/null || true
      fi
      wait "$pid" 2>/dev/null || true
    done
  fi
  return "$rc"
}

alloc_free_port() {
  python3 -c 'import socket; s=socket.socket(socket.AF_INET, socket.SOCK_STREAM); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}

wait_for_http_ok() {
  local url="$1"
  local max_tenths="${2:-60}"
  local i
  for i in $(seq 1 "$max_tenths"); do
    if curl -fsS --max-time 1 "$url" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.1
  done
  return 1
}

guard_refuse_unknown_args() {
  local self="${1:-pillar}"; shift || true
  local allowed=" ${1:-} "; shift || true
  local name; name="$(basename "$self")"
  local seen_ddash=0 a base
  for a in "$@"; do
    if [[ "$seen_ddash" -eq 1 ]]; then
      if [[ "${GUARD_ALLOW_POSITIONAL:-0}" != "1" ]]; then
        printf 'USAGE: %s: unexpected positional argument %q\n' "$name" "$a" >&2
        return "$RC_USAGE"
      fi
      continue
    fi
    case "$a" in
      --) seen_ddash=1 ;;
      -*)
        base="${a%%=*}"
        case "$allowed" in
          *" $base "*) ;;
          *)
            printf 'USAGE: %s: unknown option %q (allowed:%s)\n' "$name" "$a" "$allowed" >&2
            return "$RC_USAGE"
            ;;
        esac
        ;;
      *)
        if [[ "${GUARD_ALLOW_POSITIONAL:-0}" != "1" ]]; then
          printf 'USAGE: %s: unexpected argument %q\n' "$name" "$a" >&2
          return "$RC_USAGE"
        fi
        ;;
    esac
  done
  return 0
}

resolve_bin_and_lib() {
  local usage_text="${PILLAR_USAGE:-Usage: $0 [--bin <path>] [--lib <path>] [--out <json>] [--selftest] [-h|--help]}"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      -h|--help)
        printf '%s\n' "$usage_text"
        exit 0
        ;;
      --selftest)
        PILLAR_SELFTEST=1
        shift
        ;;
      --bin)
        if [[ $# -lt 2 || -z "${2:-}" ]]; then
          printf 'USAGE: --bin requires a path\n' >&2
          exit "$RC_USAGE"
        fi
        PILLAR_BIN="$(pillar_abs_path "$2")"
        shift 2
        ;;
      --lib)
        if [[ $# -lt 2 || -z "${2:-}" ]]; then
          printf 'USAGE: --lib requires a path\n' >&2
          exit "$RC_USAGE"
        fi
        PILLAR_LIB="$(pillar_abs_path "$2")"
        shift 2
        ;;
      --out)
        if [[ $# -lt 2 || -z "${2:-}" ]]; then
          printf 'USAGE: --out requires a path\n' >&2
          exit "$RC_USAGE"
        fi
        PILLAR_OUT="$(pillar_abs_path "$2")"
        shift 2
        ;;
      --tarball)
        if [[ "$PILLAR_ALLOW_TARBALL" != "1" ]]; then
          printf 'USAGE: unknown option --tarball for %s\n' "$(basename "$0")" >&2
          exit "$RC_USAGE"
        fi
        if [[ $# -lt 2 || -z "${2:-}" ]]; then
          printf 'USAGE: --tarball requires a path\n' >&2
          exit "$RC_USAGE"
        fi
        PILLAR_TARBALL="$(pillar_abs_path "$2")"
        shift 2
        ;;
      -*)
        printf 'USAGE: unknown flag %q\n' "$1" >&2
        exit "$RC_USAGE"
        ;;
      *)
        printf 'USAGE: unexpected positional argument %q\n' "$1" >&2
        exit "$RC_USAGE"
        ;;
    esac
  done

  if [[ "$PILLAR_SELFTEST" -eq 0 ]]; then
    if [[ ! -f "$PILLAR_BIN" || ! -x "$PILLAR_BIN" ]]; then
      printf 'REFUSED: --bin executable not found at %s\n' "$PILLAR_BIN" >&2
      exit "$RC_REFUSED"
    fi
    if [[ ! -d "$PILLAR_LIB" ]]; then
      printf 'REFUSED: --lib directory not found at %s\n' "$PILLAR_LIB" >&2
      exit "$RC_REFUSED"
    fi
    if [[ -n "$PILLAR_TARBALL" && ! -f "$PILLAR_TARBALL" ]]; then
      printf 'REFUSED: --tarball not found at %s\n' "$PILLAR_TARBALL" >&2
      exit "$RC_REFUSED"
    fi
  fi

  init_pillar_tmp
}

record_check() {
  local id="$1"
  local status="$2"
  local detail="$3"
  init_pillar_tmp
  python3 - "$PILLAR_CHECKS_FILE" "$id" "$status" "$detail" <<'PY'
import json, sys
path, cid, status, detail = sys.argv[1:5]
with open(path, "a", encoding="utf-8") as f:
    f.write(json.dumps({"id": cid, "status": status, "detail": detail}) + "\n")
PY
  if [[ "$status" == "PASS" ]]; then
    printf '  ✓ %s: %s\n' "$id" "$detail"
  else
    printf '  ✗ %s: %s\n' "$id" "$detail"
  fi
}

check_pass() {
  record_check "$1" "PASS" "$2"
}

check_fail() {
  record_check "$1" "FAIL" "$2"
}

emit_pillar_json() {
  local pillar_id="$1"
  local pillar_name="$2"
  local out_path="${3:-$PILLAR_OUT}"
  init_pillar_tmp
  local rc=0
  python3 - "$PILLAR_CHECKS_FILE" "$pillar_id" "$pillar_name" "$out_path" <<'PY' || rc=$?
import json, os, sys

checks_path, pid, pname, out_path = sys.argv[1:5]
checks = []
if os.path.isfile(checks_path):
    with open(checks_path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line:
                checks.append(json.loads(line))

total = len(checks)
passed = sum(1 for c in checks if c.get("status") == "PASS")
failed = sum(1 for c in checks if c.get("status") != "PASS")

if total == 0:
    status = "REFUSED"
    exit_code = 3
elif failed > 0:
    status = "FAIL"
    exit_code = 1
else:
    status = "PASS"
    exit_code = 0

payload = {
    "schema_version": "stddoc-pillar/v1",
    "pillar": pid,
    "name": pname,
    "status": status,
    "total": total,
    "passed": passed,
    "failed": failed,
    "checks": checks,
}

if out_path:
    parent = os.path.dirname(os.path.abspath(out_path))
    if parent:
        os.makedirs(parent, exist_ok=True)
    with open(out_path, "w", encoding="utf-8") as f:
        json.dump(payload, f, indent=2)
        f.write("\n")

print(f"[{pid}] {pname}: {status} ({passed}/{total} passed, {failed} failed)")
sys.exit(exit_code)
PY
  return "$rc"
}
