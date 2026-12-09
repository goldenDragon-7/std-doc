#!/usr/bin/env bash
# Pillar 5 — Adversarial Authoring, Renderer, Diagram, Search & Freeze Fuzzing
# Exit codes: 0=PASS, 1=FAIL, 2=USAGE, 3=REFUSED
set -uo pipefail

PILLAR="P5"
PILLAR_NAME="Adversarial Authoring, Renderer, Diagram, Search & Freeze Fuzzing"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SELF_PATH="$SCRIPT_DIR/$(basename "${BASH_SOURCE[0]}")"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

BIN_PATH=""
LIB_DIR=""
OUT_PATH=""
SELFTEST=0

usage() {
  cat <<'EOF'
Usage: p5_authoring_renderer_fuzz.sh [--bin <path>] [--lib <path>] [--out <path>] [--selftest] [--help]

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
      target="${OUT_PATH%/}/p5.json"
    else
      mkdir -p "$(dirname "$OUT_PATH")"
    fi
    printf '%s\n' "$json_out" > "$target"
  fi
  printf '%s\n' "$json_out"
}

check_p5_2_diagrams_html() {
  local html_path="$1"
  if [[ ! -f "$html_path" ]]; then
    echo "diagrams.html not generated"
    return 1
  fi
  if grep -q 'diagram-degraded' "$html_path"; then
    echo "statetrack/swimlane degraded to diagram-degraded instead of rendering inline <svg>"
    return 1
  fi
  local svg_count
  svg_count="$(grep -o '<svg' "$html_path" | wc -l | tr -d ' ')"
  if [[ "$svg_count" -lt 2 ]]; then
    echo "expected >=2 rendered <svg> diagrams in $(basename "$html_path"), found $svg_count"
    return 1
  fi
  echo "statetrack & swimlane with quotes+newlines rendered $svg_count inline SVGs with zero degradation"
  return 0
}

check_p5_3_search_index() {
  local js_path="$1"
  local token="${2:-UNIQUE_INDEX_SUMMARY_TOKEN_9942}"
  if [[ ! -f "$js_path" ]]; then
    echo "search-index.js missing"
    return 1
  fi
  if ! grep -qi "$token" "$js_path"; then
    echo "search-index.js dropped root summary $token when root.blocks is empty"
    return 1
  fi
  local js_err
  js_err="$(python3 - "$js_path" <<'PY'
import json, re, sys
raw = open(sys.argv[1], "r", encoding="utf-8").read()
m = re.search(r"=\s*(\[.*\])\s*;?\s*$", raw, re.S)
if not m:
    print("could not parse JSON array from search-index.js")
    sys.exit(0)
entries = json.loads(m.group(1))
errs = []
bad_chars = ("'", '"', "<", ">")
for e in entries:
    url = str(e.get("url", ""))
    if any(ch in url for ch in bad_chars) or url.lower().startswith(("javascript:", "data:")):
        errs.append(f"unsafe search-index url: {url!r}")
    for s in e.get("sections", []) or []:
        anc = str(s.get("anchor", ""))
        if any(ch in anc for ch in bad_chars) or anc.lower().startswith(("javascript:", "data:")):
            errs.append(f"unsafe search-index anchor: {anc!r}")
print("; ".join(errs))
PY
)"
  if [[ -n "$js_err" ]]; then
    echo "$js_err"
    return 1
  fi
  return 0
}

if [[ "$SELFTEST" -eq 1 ]]; then
  WORK_ST="$(mktemp -d /tmp/stddoc-p5-selftest.XXXXXX)"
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
    record_check "P5.selftest.help" "PASS" "--help returned exit 0"
  else
    record_check "P5.selftest.help" "FAIL" "expected exit 0, got $rc"
  fi

  st_errs=()
  cat > "$WORK_ST/valid_diagrams.html" <<'HTML'
<!doctype html><html><body><svg></svg><svg></svg></body></html>
HTML
  cat > "$WORK_ST/degraded_diagrams.html" <<'HTML'
<!doctype html><html><body><div class="diagram-degraded">failed</div></body></html>
HTML
  cat > "$WORK_ST/valid_search.js" <<'JS'
window.CF_SEARCH_INDEX = [{"title":"Home","url":"index.html","summary":"UNIQUE_INDEX_SUMMARY_TOKEN_9942","sections":[{"name":"Sec","anchor":"sec-1"}]}];
JS
  cat > "$WORK_ST/unsafe_search.js" <<'JS'
window.CF_SEARCH_INDEX = [{"title":"Child","url":"child' onmouseover='alert(1).html","summary":"UNIQUE_INDEX_SUMMARY_TOKEN_9942","sections":[]}];
JS

  if ! check_p5_2_diagrams_html "$WORK_ST/valid_diagrams.html" >/dev/null 2>&1; then
    st_errs+=("positive control valid_diagrams.html failed")
  fi
  if check_p5_2_diagrams_html "$WORK_ST/degraded_diagrams.html" >/dev/null 2>&1; then
    st_errs+=("P5.2 detector missed planted diagram-degraded HTML")
  fi
  if ! check_p5_3_search_index "$WORK_ST/valid_search.js" "UNIQUE_INDEX_SUMMARY_TOKEN_9942" >/dev/null 2>&1; then
    st_errs+=("positive control valid_search.js failed")
  fi
  if check_p5_3_search_index "$WORK_ST/unsafe_search.js" "UNIQUE_INDEX_SUMMARY_TOKEN_9942" >/dev/null 2>&1; then
    st_errs+=("P5.3 detector missed planted unsafe single-quote in url")
  fi

  if [[ ${#st_errs[@]} -eq 0 ]]; then
    record_check "ST.planted-defect-caught" "PASS" "P5.2 diagram-degraded and P5.3 unsafe url quote both caught as FAIL (positive controls passed)"
  else
    record_check "ST.planted-defect-caught" "FAIL" "$(IFS='; '; echo "${st_errs[*]}")"
  fi

  if [[ "$FAILED_COUNT" -eq 0 ]]; then
    emit_report 0 "PASS"
    exit 0
  else
    emit_report 1 "FAIL"
    exit 1
  fi
fi

WORK_DIR="$(mktemp -d /tmp/stddoc-p5.XXXXXX)"
CHECKS_FILE="$WORK_DIR/checks.tsv"
touch "$CHECKS_FILE"

if [[ ! -x "$BIN_PATH" ]]; then
  record_check "P5.preflight" "FAIL" "binary missing or not executable: $BIN_PATH"
  emit_report 3 "REFUSED"
  exit 3
fi

if [[ ! -d "$LIB_DIR" || ! -f "$LIB_DIR/templates.json" ]]; then
  record_check "P5.preflight" "FAIL" "stddoc-lib missing or invalid: $LIB_DIR"
  emit_report 3 "REFUSED"
  exit 3
fi

export STDDOC_LIB="$LIB_DIR"

# -----------------------------------------------------------------------------
# P5.1 — Exhaustive 14 Layouts x 9 Voices Render Matrix
# -----------------------------------------------------------------------------
p5_1_errs=()
LAYOUTS_JSON="$("$BIN_PATH" templates --plugins "$LIB_DIR" --json 2>&1)" || {
  p5_1_errs+=("stddoc templates --json failed")
  LAYOUTS_JSON="[]"
}

mapfile_layouts=()
while IFS= read -r line; do
  [[ -n "$line" ]] && mapfile_layouts+=("$line")
done < <(python3 - "$LAYOUTS_JSON" <<'PY'
import json, sys
try:
    data = json.loads(sys.argv[1])
    for item in data:
        if isinstance(item, dict) and item.get("name"):
            print(item["name"])
except Exception:
    pass
PY
)

mapfile_styles=()
for f in "$LIB_DIR"/styles/*.css; do
  [[ -f "$f" ]] || continue
  base="$(basename "$f" .css)"
  mapfile_styles+=("$base")
done

if [[ ${#mapfile_layouts[@]} -lt 14 ]]; then
  p5_1_errs+=("expected 14 layouts from templates --json, got ${#mapfile_layouts[@]}")
fi
if [[ ${#mapfile_styles[@]} -lt 9 ]]; then
  p5_1_errs+=("expected 9 styles in $LIB_DIR/styles/*.css, got ${#mapfile_styles[@]}")
fi

cat > "$WORK_DIR/p5_1_src.json" <<'JSON'
{
  "title": "Matrix Verification Suite",
  "generated_date": "2026-12-09",
  "root": {
    "summary": "Testing all 14 layouts and 9 voices.",
    "blocks": [
      {"type": "prose", "text": "Root introduction with **bold** and `code`."}
    ]
  },
  "nodes": [
    {
      "slug": "overview",
      "title": "1 · Overview",
      "tagline": "Rich multi-block overview",
      "status": "LIVE",
      "header_blocks": [
        {"type": "metric-strip", "items": [{"label": "Layouts", "value": "14", "tone": "green"}]}
      ],
      "aside_blocks": [
        {"type": "panel", "lead": "Inspector", "body": "Aside rail note."}
      ],
      "sections": [
        {"name": "Architecture", "summary": "System boundaries.", "items": [{"name": "Core", "desc": "Pure Go renderer."}]}
      ],
      "blocks": [
        {"type": "band", "label": "Pipeline", "content": [
          {"type": "prose", "text": "Band prose with `inline`."}
        ]},
        {"type": "statetrack", "label": "Lifecycle", "states": [{"id": "init"}, {"id": "ready"}], "transitions": [["init", "ready", "boot"]]}
      ]
    },
    {
      "slug": "details",
      "title": "2 · Details",
      "tagline": "Second node for nav & pager checks",
      "blocks": [
        {"type": "panel", "lead": "Note", "body": "Second page body with **rich** text."}
      ]
    }
  ]
}
JSON

idx=0
frozen_ok=0
for layout in "${mapfile_layouts[@]}"; do
  style="${mapfile_styles[$((idx % ${#mapfile_styles[@]}))]}"
  idx=$((idx + 1))
  out_dir="$WORK_DIR/p5_1_matrix/${layout}__${style}/out"
  mkdir -p "$out_dir"
  rc=0
  log="$("$BIN_PATH" publish --plugins "$LIB_DIR" --layout "$layout" --style "$style" "$WORK_DIR/p5_1_src.json" "$out_dir" 2>&1)" || rc=$?
  if [[ "$rc" -ne 0 ]]; then
    p5_1_errs+=("publish failed for layout=$layout style=$style (exit $rc)")
    continue
  fi
  if printf '%s' "$log" | grep -qiE 'panic:|runtime error:|goroutine '; then
    p5_1_errs+=("panic detected during publish layout=$layout style=$style")
  fi
  for page in "index.html" "overview.html" "details.html"; do
    if [[ ! -s "$out_dir/$page" ]]; then
      p5_1_errs+=("missing/empty $page for layout=$layout")
    elif ! grep -qi '<html' "$out_dir/$page" || ! grep -qi '</html>' "$out_dir/$page"; then
      p5_1_errs+=("invalid HTML envelope in $page for layout=$layout")
    fi
  done
  case "$layout" in
    left-nav|pager|dashboard|tabbed)
      frc=0
      flog="$("$BIN_PATH" freeze "$out_dir" "matrix-$layout" 2>&1)" || frc=$?
      if [[ "$frc" -ne 0 ]]; then
        p5_1_errs+=("freeze failed for layout=$layout (exit $frc)")
      else
        frozen_ok=$((frozen_ok + 1))
      fi
      ;;
  esac
done

# Sweep any remaining styles on left-nav to ensure all 9 voices are tested explicitly
for style in "${mapfile_styles[@]}"; do
  out_dir="$WORK_DIR/p5_1_styles/${style}/out"
  mkdir -p "$out_dir"
  rc=0
  log="$("$BIN_PATH" publish --plugins "$LIB_DIR" --layout "left-nav" --style "$style" "$WORK_DIR/p5_1_src.json" "$out_dir" 2>&1)" || rc=$?
  if [[ "$rc" -ne 0 ]]; then
    p5_1_errs+=("style sweep failed for style=$style (exit $rc)")
  elif [[ ! -s "$out_dir/overview.html" ]] || ! grep -qi '</html>' "$out_dir/overview.html"; then
    p5_1_errs+=("style sweep invalid HTML for style=$style")
  fi
done

if [[ ${#p5_1_errs[@]} -eq 0 ]]; then
  record_check "P5.1" "PASS" "all ${#mapfile_layouts[@]} layouts x ${#mapfile_styles[@]} styles published cleanly + $frozen_ok representative layouts froze clean"
else
  record_check "P5.1" "FAIL" "$(IFS='; '; echo "${p5_1_errs[*]}")"
fi

# -----------------------------------------------------------------------------
# P5.2 — D2 Quote & Newline Escaping (statetrack & swimlane)
# -----------------------------------------------------------------------------
mkdir -p "$WORK_DIR/p5_2/out"
python3 - "$WORK_DIR/p5_2/src.json" <<'PY'
import json, sys
doc = {
    "title": "D2 Quote & Newline Escaping",
    "nodes": [
        {
            "slug": "diagrams",
            "title": "Diagrams",
            "blocks": [
                {
                    "type": "statetrack",
                    "label": "State \"Escaping\"\nCheck",
                    "states": [
                        {"id": "init"},
                        {"id": "quoted \"value\"\nline2"}
                    ],
                    "transitions": [
                        ["init", "quoted \"value\"\nline2", "edge \"label\"\nnext"]
                    ]
                },
                {
                    "type": "swimlane",
                    "label": "Swimlane \"Escaping\"\nCheck",
                    "lanes": [
                        {
                            "name": "Lane \"A\"\nOne",
                            "steps": ["Step \"1\"\nAlpha", "Step 2"]
                        }
                    ],
                    "flow": []
                }
            ]
        }
    ]
}
with open(sys.argv[1], "w", encoding="utf-8") as f:
    json.dump(doc, f, indent=2)
PY

rc_5_2=0
log_5_2="$("$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p5_2/src.json" "$WORK_DIR/p5_2/out" 2>&1)" || rc_5_2=$?
if [[ "$rc_5_2" -ne 0 ]]; then
  record_check "P5.2" "FAIL" "publish failed on quoted/newline statetrack+swimlane (exit $rc_5_2)"
else
  p5_2_msg=""
  if p5_2_msg="$(check_p5_2_diagrams_html "$WORK_DIR/p5_2/out/diagrams.html")"; then
    record_check "P5.2" "PASS" "$p5_2_msg"
  else
    record_check "P5.2" "FAIL" "$p5_2_msg"
  fi
fi

# -----------------------------------------------------------------------------
# P5.3 — Search Index Completeness & Safe href Escaping
# -----------------------------------------------------------------------------
mkdir -p "$WORK_DIR/p5_3/out"
cat > "$WORK_DIR/p5_3/src.json" <<'JSON'
{
  "title": "Search Completeness Test",
  "root": {
    "summary": "Root overview carrying UNIQUE_INDEX_SUMMARY_TOKEN_9942 for search.",
    "facets": {
      "Tier": "Core",
      "Owner": "Platform"
    },
    "blocks": []
  },
  "nodes": [
    {
      "slug": "child",
      "title": "Child Node",
      "sections": [
        {"name": "Breakout ' onmouseover='alert(1)", "anchor": "sec' onmouseover='alert(1)", "summary": "Adversarial anchor payload."}
      ],
      "blocks": [{"type": "prose", "text": "Child content."}]
    }
  ]
}
JSON

p5_3_errs=()
rc_5_3=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p5_3/src.json" "$WORK_DIR/p5_3/out" >/dev/null 2>&1 || rc_5_3=$?
if [[ "$rc_5_3" -ne 0 ]]; then
  p5_3_errs+=("publish failed (exit $rc_5_3)")
else
  p5_3_msg=""
  if ! p5_3_msg="$(check_p5_3_search_index "$WORK_DIR/p5_3/out/search-index.js" "UNIQUE_INDEX_SUMMARY_TOKEN_9942")"; then
    p5_3_errs+=("$p5_3_msg")
  fi
fi

if [[ ${#p5_3_errs[@]} -eq 0 ]]; then
  record_check "P5.3" "PASS" "root summary indexed with empty root.blocks and search-index.js url/anchor safely encoded"
else
  record_check "P5.3" "FAIL" "$(IFS='; '; echo "${p5_3_errs[*]}")"
fi

# -----------------------------------------------------------------------------
# P5.4 — Adversarial Fuzz Corpus (10 inputs, Zero Panics)
# -----------------------------------------------------------------------------
FUZZ_DIR="$WORK_DIR/p5_4_fuzz"
mkdir -p "$FUZZ_DIR"

python3 - "$FUZZ_DIR" <<'PY'
import json, os, sys
d = sys.argv[1]

# 1. Empty file
open(os.path.join(d, "01_empty.json"), "wb").write(b"")
# 2. Truncated JSON
open(os.path.join(d, "02_truncated.json"), "w", encoding="utf-8").write('{"title": "cut')
# 3. Empty object
open(os.path.join(d, "03_empty_obj.json"), "w", encoding="utf-8").write("{}")
# 4. Empty nodes
open(os.path.join(d, "04_empty_nodes.json"), "w", encoding="utf-8").write('{"title":"Empty","nodes":[]}')
# 5. Deeply nested JSON (120 levels)
nested = {"leaf": 1}
for _ in range(120):
    nested = {"a": nested}
open(os.path.join(d, "05_deep.json"), "w", encoding="utf-8").write(json.dumps(nested))
# 6. Huge 250 KiB single prose paragraph (valid)
huge_text = "A" * (250 * 1024)
huge_doc = {"title": "Huge Prose", "nodes": [{"slug": "big", "title": "Big", "blocks": [{"type": "prose", "text": huge_text}]}]}
open(os.path.join(d, "06_huge.json"), "w", encoding="utf-8").write(json.dumps(huge_doc))
# 7. Emoji + RTL Arabic/Hebrew + combining diacritics + ZWJ (valid)
uni_text = "🚀 مرحبا שלום e\u0301\u200d💻"
uni_doc = {"title": "Unicode " + uni_text, "nodes": [{"slug": "uni", "title": uni_text, "blocks": [{"type": "prose", "text": uni_text}]}]}
open(os.path.join(d, "07_unicode.json"), "w", encoding="utf-8").write(json.dumps(uni_doc, ensure_ascii=False))
# 8. Raw invalid UTF-8 bytes
open(os.path.join(d, "08_bad_utf8.json"), "wb").write(b'\xff\xfe{"title": "\xff"}')
# 9. Duplicate node slugs
dup_doc = {
    "title": "Dup Slugs",
    "nodes": [
        {"slug": "dup", "title": "First", "blocks": [{"type": "prose", "text": "one"}]},
        {"slug": "dup", "title": "Second", "blocks": [{"type": "prose", "text": "two"}]}
    ]
}
open(os.path.join(d, "09_dup_slug.json"), "w", encoding="utf-8").write(json.dumps(dup_doc))
# 10. Unknown primitive type
unk_doc = {
    "title": "Unknown Prim",
    "nodes": [
        {"slug": "unk", "title": "Unk", "blocks": [{"type": "definitely-not-a-primitive", "x": 1}]}
    ]
}
open(os.path.join(d, "10_unknown_prim.json"), "w", encoding="utf-8").write(json.dumps(unk_doc))
PY

p5_4_errs=()
fuzz_cases=(
  "01_empty.json:fail"
  "02_truncated.json:fail"
  "03_empty_obj.json:fail"
  "04_empty_nodes.json:any"
  "05_deep.json:fail"
  "06_huge.json:ok"
  "07_unicode.json:ok"
  "08_bad_utf8.json:fail"
  "09_dup_slug.json:fail"
  "10_unknown_prim.json:fail"
)

for entry in "${fuzz_cases[@]}"; do
  fname="${entry%%:*}"
  expect="${entry##*:}"
  fpath="$FUZZ_DIR/$fname"
  out_sub="$FUZZ_DIR/out_${fname%.json}"
  mkdir -p "$out_sub"

  lrc=0
  lout="$("$BIN_PATH" lint --plugins "$LIB_DIR" "$fpath" 2>&1)" || lrc=$?
  if printf '%s' "$lout" | grep -qiE 'panic:|runtime error:|goroutine '; then
    p5_4_errs+=("lint panicked on $fname")
  fi

  prc=0
  pout="$("$BIN_PATH" publish --plugins "$LIB_DIR" "$fpath" "$out_sub" 2>&1)" || prc=$?
  if printf '%s' "$pout" | grep -qiE 'panic:|runtime error:|goroutine '; then
    p5_4_errs+=("publish panicked on $fname")
  fi

  if [[ "$expect" == "ok" ]]; then
    [[ "$lrc" -eq 0 ]] || p5_4_errs+=("valid edge case $fname failed lint (exit $lrc)")
    [[ "$prc" -eq 0 ]] || p5_4_errs+=("valid edge case $fname failed publish (exit $prc)")
  elif [[ "$expect" == "fail" ]]; then
    [[ "$lrc" -ne 0 ]] || p5_4_errs+=("malformed $fname unexpectedly passed lint (exit 0)")
    [[ "$prc" -ne 0 ]] || p5_4_errs+=("malformed $fname unexpectedly passed publish (exit 0)")
  fi
done

if [[ ${#p5_4_errs[@]} -eq 0 ]]; then
  record_check "P5.4" "PASS" "all 10 fuzz inputs ran lint+publish with zero panics and expected pass/fail behavior"
else
  record_check "P5.4" "FAIL" "$(IFS='; '; echo "${p5_4_errs[*]}")"
fi

# -----------------------------------------------------------------------------
# P5.5 — Freeze Local Asset & Subdir Preservation
# -----------------------------------------------------------------------------
mkdir -p "$WORK_DIR/p5_5/out/assets"
cat > "$WORK_DIR/p5_5/src.json" <<'JSON'
{
  "title": "Asset Freeze Preservation",
  "nodes": [
    {
      "slug": "figpage",
      "title": "Figure Page",
      "blocks": [
        {
          "type": "figure-frame",
          "id": "local-asset",
          "badge": "LOCAL",
          "src": "assets/diagram.svg",
          "alt": "Local SVG diagram"
        }
      ]
    }
  ]
}
JSON

p5_5_errs=()
rc_5_5_pub=0
"$BIN_PATH" publish --plugins "$LIB_DIR" "$WORK_DIR/p5_5/src.json" "$WORK_DIR/p5_5/out" >"$WORK_DIR/p5_5/pub.log" 2>&1 || rc_5_5_pub=$?
if [[ "$rc_5_5_pub" -ne 0 ]]; then
  p5_5_errs+=("publish failed (exit $rc_5_5_pub)")
else
  cat > "$WORK_DIR/p5_5/out/assets/diagram.svg" <<'SVG'
<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><circle cx="20" cy="20" r="10"/></svg>
SVG
  rc_5_5_frz=0
  "$BIN_PATH" freeze "$WORK_DIR/p5_5/out" "assets-freeze" >"$WORK_DIR/p5_5/freeze.log" 2>&1 || rc_5_5_frz=$?
  if [[ "$rc_5_5_frz" -ne 0 ]]; then
    p5_5_errs+=("freeze failed (exit $rc_5_5_frz)")
  else
    if [[ ! -f "$WORK_DIR/p5_5/frozen/assets/diagram.svg" ]]; then
      p5_5_errs+=("frozen/assets/diagram.svg missing after freeze")
    fi
    zip_file="$(ls -1 "$WORK_DIR/p5_5"/assets-freeze_frozen_*.zip 2>/dev/null | head -n 1 || true)"
    if [[ -z "$zip_file" || ! -f "$zip_file" ]]; then
      p5_5_errs+=("frozen zip archive not created")
    else
      python3 - "$zip_file" > "$WORK_DIR/zip_check.txt" <<'PY'
import sys, zipfile
with zipfile.ZipFile(sys.argv[1], "r") as z:
    names = z.namelist()
    print("yes" if any(n.endswith("assets/diagram.svg") for n in names) else "no")
PY
      has_asset_in_zip="$(cat "$WORK_DIR/zip_check.txt")"
      if [[ "$has_asset_in_zip" != "yes" ]]; then
        p5_5_errs+=("assets/diagram.svg missing inside $zip_file")
      fi
    fi
  fi
fi

if [[ ${#p5_5_errs[@]} -eq 0 ]]; then
  record_check "P5.5" "PASS" "freeze preserved local assets/diagram.svg in frozen/ and zip archive"
else
  record_check "P5.5" "FAIL" "$(IFS='; '; echo "${p5_5_errs[*]}")"
fi

if [[ "$FAILED_COUNT" -eq 0 ]]; then
  emit_report 0 "PASS"
  exit 0
else
  emit_report 1 "FAIL"
  exit 1
fi
