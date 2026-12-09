#!/usr/bin/env bash
# Master runner for std-doc's 7-Pillar Pre-Alpha Adversarial Harness.
#
# Usage:
#   scripts/run-7-pillars.sh [options]
#
# Options:
#   --pillar <list>    Comma-separated subset from P1..P7 or "all" (default: all)
#   --bin <path>       Path to stddoc binary (default: go/stddoc)
#   --lib <path>       Path to stddoc-lib dir (default: go/stddoc-lib)
#   --tarball <path>   Optional release tarball passed through to P1
#   --out <path>       Scorecard JSON output path (default: /tmp/stddoc-7-pillars-scorecard.json)
#   --jobs <N>         Max parallel pillars (default: 4)
#   --selftest         Prove 4-code contract (2/3/1/0) with zero production mutations
#   -h, --help         Show this help and exit 0
#
# Exit codes:
#   0 = PASS    (all selected pillars returned 0)
#   1 = FAIL    (at least one pillar failed with rc=1 or non-3 error)
#   2 = USAGE   (unknown flag or invalid arguments)
#   3 = REFUSED (missing bin/lib/tarball/pillar script or any pillar returned 3)

set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PILLARS_DIR="${STDDOC_PILLARS_DIR:-$REPO_ROOT/scripts/pillars}"

RC_PASS=0
RC_FAIL=1
RC_USAGE=2
RC_REFUSED=3

PILLAR_SPEC="all"
BIN_PATH="$REPO_ROOT/go/stddoc"
LIB_PATH="$REPO_ROOT/go/stddoc-lib"
TARBALL_PATH=""
OUT_PATH="/tmp/stddoc-7-pillars-scorecard.json"
JOBS=4
SELFTEST=0

abs_path() {
  python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "$1"
}

show_help() {
  sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help)
      show_help
      exit 0
      ;;
    --selftest)
      SELFTEST=1
      shift
      ;;
    --pillar)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        printf 'USAGE: --pillar requires a value\n' >&2
        exit "$RC_USAGE"
      fi
      PILLAR_SPEC="$2"
      shift 2
      ;;
    --bin)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        printf 'USAGE: --bin requires a path\n' >&2
        exit "$RC_USAGE"
      fi
      BIN_PATH="$(abs_path "$2")"
      shift 2
      ;;
    --lib)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        printf 'USAGE: --lib requires a path\n' >&2
        exit "$RC_USAGE"
      fi
      LIB_PATH="$(abs_path "$2")"
      shift 2
      ;;
    --tarball)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        printf 'USAGE: --tarball requires a path\n' >&2
        exit "$RC_USAGE"
      fi
      TARBALL_PATH="$(abs_path "$2")"
      shift 2
      ;;
    --out)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        printf 'USAGE: --out requires a path\n' >&2
        exit "$RC_USAGE"
      fi
      OUT_PATH="$(abs_path "$2")"
      shift 2
      ;;
    --jobs)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        printf 'USAGE: --jobs requires a positive integer\n' >&2
        exit "$RC_USAGE"
      fi
      JOBS="$2"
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

if ! [[ "$JOBS" =~ ^[1-9][0-9]*$ ]]; then
  printf 'USAGE: --jobs must be a positive integer, got %q\n' "$JOBS" >&2
  exit "$RC_USAGE"
fi

run_selftest() {
  local work
  work="$(mktemp -d "${TMPDIR:-/tmp}/stddoc-7p-selftest-XXXXXX")"
  local fake_bin="$work/stddoc"
  local fake_lib="$work/stddoc-lib"
  mkdir -p "$fake_lib" "$work/pass_dir" "$work/fail_dir" "$work/refuse_dir"
  printf '#!/bin/sh\nexit 0\n' > "$fake_bin"
  chmod +x "$fake_bin"

  # 1. Unknown flag -> RC_USAGE (2)
  local rc=0
  "$0" --definitely-unknown-flag-xyz >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -ne "$RC_USAGE" ]]; then
    printf '✗ selftest arm1 (unknown flag -> rc=2): got rc=%d\n' "$rc" >&2
    exit 1
  fi
  printf '  ✓ arm1 unknown flag -> rc=2 (USAGE)\n'

  # 2. Missing binary -> RC_REFUSED (3)
  rc=0
  "$0" --bin "$work/nonexistent-stddoc" --lib "$fake_lib" --pillar P1 --out "$work/sc-missing.json" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -ne "$RC_REFUSED" ]]; then
    printf '✗ selftest arm2 (missing bin -> rc=3): got rc=%d\n' "$rc" >&2
    exit 1
  fi
  printf '  ✓ arm2 missing --bin -> rc=3 (REFUSED)\n'

  # 3. Planted failing synthetic pillar -> RC_FAIL (1)
  cat > "$work/fail_dir/p1_synth_fail.sh" <<'SH'
#!/usr/bin/env bash
out=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    --bin|--lib|--tarball) shift 2 ;;
    *) shift ;;
  esac
done
printf '{"schema_version":"stddoc-pillar/v1","pillar":"P1","name":"synth-fail","status":"FAIL","total":1,"passed":0,"failed":1,"checks":[{"id":"S1","status":"FAIL","detail":"planted fail"}]}\n' > "$out"
exit 1
SH
  chmod +x "$work/fail_dir/p1_synth_fail.sh"
  rc=0
  STDDOC_PILLARS_DIR="$work/fail_dir" "$0" --bin "$fake_bin" --lib "$fake_lib" --pillar P1 --out "$work/sc-fail.json" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -ne "$RC_FAIL" ]]; then
    printf '✗ selftest arm3 (failing synthetic pillar -> rc=1): got rc=%d\n' "$rc" >&2
    exit 1
  fi
  if ! python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d["overall"]=="FAIL" and d["schema_version"]=="stddoc-pillars/v1"' "$work/sc-fail.json"; then
    printf '✗ selftest arm3 scorecard schema/overall mismatch\n' >&2
    exit 1
  fi
  printf '  ✓ arm3 planted failing synthetic pillar -> rc=1 (FAIL) + valid scorecard\n'

  # 4. Passing synthetic pillar -> RC_PASS (0)
  cat > "$work/pass_dir/p1_synth_pass.sh" <<'SH'
#!/usr/bin/env bash
out=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    --bin|--lib|--tarball) shift 2 ;;
    *) shift ;;
  esac
done
printf '{"schema_version":"stddoc-pillar/v1","pillar":"P1","name":"synth-pass","status":"PASS","total":1,"passed":1,"failed":0,"checks":[{"id":"S1","status":"PASS","detail":"ok"}]}\n' > "$out"
exit 0
SH
  chmod +x "$work/pass_dir/p1_synth_pass.sh"
  rc=0
  STDDOC_PILLARS_DIR="$work/pass_dir" "$0" --bin "$fake_bin" --lib "$fake_lib" --pillar P1 --out "$work/sc-pass.json" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -ne "$RC_PASS" ]]; then
    printf '✗ selftest arm4 (passing synthetic pillar -> rc=0): got rc=%d\n' "$rc" >&2
    exit 1
  fi
  if ! python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d["overall"]=="PASS" and d["pillars"][0]["passed"]==1' "$work/sc-pass.json"; then
    printf '✗ selftest arm4 scorecard schema/overall mismatch\n' >&2
    exit 1
  fi
  printf '  ✓ arm4 passing synthetic pillar -> rc=0 (PASS) + valid scorecard\n'

  # 5. Refused synthetic pillar -> RC_REFUSED (3)
  cat > "$work/refuse_dir/p1_synth_refuse.sh" <<'SH'
#!/usr/bin/env bash
exit 3
SH
  chmod +x "$work/refuse_dir/p1_synth_refuse.sh"
  rc=0
  STDDOC_PILLARS_DIR="$work/refuse_dir" "$0" --bin "$fake_bin" --lib "$fake_lib" --pillar P1 --out "$work/sc-refuse.json" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -ne "$RC_REFUSED" ]]; then
    printf '✗ selftest arm5 (refused synthetic pillar -> rc=3): got rc=%d\n' "$rc" >&2
    exit 1
  fi
  printf '  ✓ arm5 refused synthetic pillar -> rc=3 (REFUSED)\n'

  printf 'SELFTEST PASS: 5/5 arms (4-code contract 2/3/1/0 + zero production mutations)\n'
  exit 0
}

if [[ "$SELFTEST" -eq 1 ]]; then
  run_selftest
fi

# Validate prerequisites before dispatching pillars.
if [[ ! -f "$BIN_PATH" || ! -x "$BIN_PATH" ]]; then
  printf 'REFUSED: stddoc binary not found or not executable at %s\n' "$BIN_PATH" >&2
  exit "$RC_REFUSED"
fi
if [[ ! -d "$LIB_PATH" ]]; then
  printf 'REFUSED: stddoc-lib directory not found at %s\n' "$LIB_PATH" >&2
  exit "$RC_REFUSED"
fi
if [[ -n "$TARBALL_PATH" && ! -f "$TARBALL_PATH" ]]; then
  printf 'REFUSED: tarball not found at %s\n' "$TARBALL_PATH" >&2
  exit "$RC_REFUSED"
fi

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/stddoc-7p-run-XXXXXX")"

# Coordinate parallel pillar execution, scorecard aggregation, and terminal table.
rc=0
python3 - "$REPO_ROOT" "$PILLARS_DIR" "$PILLAR_SPEC" "$BIN_PATH" "$LIB_PATH" "$TARBALL_PATH" "$OUT_PATH" "$JOBS" "$WORK_DIR" <<'PY' || rc=$?
import concurrent.futures
import datetime
import glob
import hashlib
import json
import os
import subprocess
import sys
import time

(
    repo_root,
    pillars_dir,
    pillar_spec,
    bin_path,
    lib_path,
    tarball_path,
    out_path,
    jobs_str,
    work_dir,
) = sys.argv[1:10]
jobs = int(jobs_str)

VALID = ["P1", "P2", "P3", "P4", "P5", "P6", "P7"]
if pillar_spec.strip().lower() == "all":
    selected = list(VALID)
else:
    selected = []
    for tok in pillar_spec.split(","):
        t = tok.strip().upper()
        if not t:
            continue
        if t not in VALID:
            print(f"USAGE: invalid pillar id {tok!r} (valid: {', '.join(VALID)} or all)", file=sys.stderr)
            sys.exit(2)
        if t not in selected:
            selected.append(t)
    if not selected:
        print("USAGE: --pillar yielded empty selection", file=sys.stderr)
        sys.exit(2)

def find_pillar_script(pid: str):
    num = pid[1:]
    matches = sorted(
        glob.glob(os.path.join(pillars_dir, f"p{num}_*.sh"))
        + glob.glob(os.path.join(pillars_dir, f"p{num}_*.mjs"))
    )
    return matches[0] if matches else ""

def sha256_file(path: str) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        while True:
            chunk = f.read(65536)
            if not chunk:
                break
            h.update(chunk)
    return h.hexdigest()

def git_sha() -> str:
    try:
        out = subprocess.check_output(["git", "-C", repo_root, "rev-parse", "HEAD"], stderr=subprocess.DEVNULL)
        return out.decode("utf-8", errors="replace").strip()
    except Exception:
        return "unknown"

def run_one(pid: str):
    script = find_pillar_script(pid)
    pjson = os.path.join(work_dir, f"{pid}.json")
    plog = os.path.join(work_dir, f"{pid}.log")
    if not script:
        return {
            "pillar": pid,
            "script": "",
            "exit_code": 3,
            "status": "REFUSED",
            "wall_ms": 0,
            "total": 0,
            "passed": 0,
            "failed": 0,
            "checks": [],
            "log_path": plog,
            "error": f"pillar script p{pid[1:]}_*.{{sh,mjs}} not found in {pillars_dir}",
        }

    cmd = (["node", script] if script.endswith(".mjs") else [script]) + ["--bin", bin_path, "--lib", lib_path, "--out", pjson]
    if pid == "P1" and tarball_path:
        cmd.extend(["--tarball", tarball_path])

    t0 = time.monotonic()
    proc = subprocess.run(cmd, cwd=repo_root, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    wall_ms = int(round((time.monotonic() - t0) * 1000))
    with open(plog, "w", encoding="utf-8") as lf:
        lf.write(proc.stdout or "")

    parsed = None
    if os.path.isfile(pjson):
        try:
            with open(pjson, encoding="utf-8") as jf:
                parsed = json.load(jf)
        except Exception:
            parsed = None

    code = proc.returncode
    if code == 0:
        status = "PASS"
    elif code == 3:
        status = "REFUSED"
    else:
        status = "FAIL"

    _passed = (parsed or {}).get("passed", 0)
    _failed = (parsed or {}).get("failed", 0)
    _total = (parsed or {}).get("total", _passed + _failed)
    entry = {
        "pillar": pid,
        "name": (parsed or {}).get("name", os.path.basename(script)),
        "script": os.path.relpath(script, repo_root) if script.startswith(repo_root) else script,
        "exit_code": code,
        "status": status,
        "wall_ms": wall_ms,
        "total": _total,
        "passed": _passed,
        "failed": _failed,
        "checks": (parsed or {}).get("checks", []),
        "log_path": plog,
    }
    if parsed is None and code != 0:
        tail = (proc.stdout or "").strip().splitlines()[-3:]
        if tail:
            entry["error"] = " | ".join(tail)
    return entry

bin_sha = sha256_file(bin_path)
results_map = {}
with concurrent.futures.ThreadPoolExecutor(max_workers=jobs) as pool:
    fut_to_pid = {pool.submit(run_one, pid): pid for pid in selected}
    for fut in concurrent.futures.as_completed(fut_to_pid):
        pid = fut_to_pid[fut]
        results_map[pid] = fut.result()

results = [results_map[pid] for pid in selected]

if any(r["exit_code"] == 3 for r in results):
    overall = "REFUSED"
    final_rc = 3
elif all(r["exit_code"] == 0 for r in results):
    overall = "PASS"
    final_rc = 0
else:
    overall = "FAIL"
    final_rc = 1

scorecard = {
    "schema_version": "stddoc-pillars/v1",
    "git_sha": git_sha(),
    "bin_path": bin_path,
    "bin_sha256": bin_sha,
    "lib_path": lib_path,
    "generated_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "overall": overall,
    "pillars": results,
}

out_parent = os.path.dirname(os.path.abspath(out_path))
if out_parent:
    os.makedirs(out_parent, exist_ok=True)
with open(out_path, "w", encoding="utf-8") as f:
    json.dump(scorecard, f, indent=2)
    f.write("\n")

print(f"std-doc 7-Pillar Scorecard  (git={scorecard['git_sha'][:10]}  overall={overall})")
print(f"{'PILLAR':<7} {'STATUS':<8} {'CHECKS':<10} {'WALL':<9} {'DETAIL'}")
print("-" * 78)
for r in results:
    chk = f"{r['passed']}/{r['total']}" if r["total"] else "-"
    wall = f"{r['wall_ms']}ms"
    detail = r.get("name", "")
    if r["status"] != "PASS":
        failed_ids = [c["id"] for c in r.get("checks", []) if c.get("status") != "PASS"]
        if failed_ids:
            detail = f"{detail} [failed: {', '.join(failed_ids[:4])}]"
        elif r.get("error"):
            detail = r["error"][:60]
    print(f"{r['pillar']:<7} {r['status']:<8} {chk:<10} {wall:<9} {detail}")
print("-" * 78)
print(f"Scorecard written: {out_path}")
sys.exit(final_rc)
PY
exit "$rc"
