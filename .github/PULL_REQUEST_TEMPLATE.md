## Summary

<!-- Briefly describe what this PR changes and why. -->

## Verification Checklist

- [ ] `(cd go && go test -race ./...)` passes cleanly
- [ ] `bash conformance/run_go.sh` passes (91-page golden SHA-1 unchanged)
- [ ] Any edits under `go/stddoc-lib/lib/` are synced byte-for-byte to `go/pkg/stddocserve/embedded_lib/`
- [ ] Frozen output contains zero remote CDNs, remote fonts, or external scripts
- [ ] New/changed behavior includes a regression test
