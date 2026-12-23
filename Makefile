# std-doc release pipeline — one single binary, given free.
#
# The `stddoc` binary loads its rendering library from `stddoc-lib/` *beside the
# executable* at runtime (see go/cmd/stddoc/publish.go:resolveLibRoot). So every
# artifact must ship the binary AND that data dir together. These targets enforce
# that invariant.
#
#   make build                 local binary at go/stddoc (current platform)
#   make test                  full Go unit & integration test suite
#   make release               cross-compiled .tar.gz artifacts for the launch platforms
#   make verify                conformance gate + smoke publish + Chrome integration harnesses
#   make test-tour             deterministic real-Chrome First-Run Tour integration harness
#   make test-feedback-ux      deterministic real-Chrome Feedback History UX harness
#   make test-pillars          7-pillar adversarial pre-alpha harness
#   make test-pillars-selftest 4-code contract + wiring self-tests
#   make sign                  codesign + notarize the darwin binaries (needs signing creds)
#   make serve-kit             launch single-host daemon with all 5 connected doc kits & open
#   make clean                 remove build outputs

GO         ?= go
MODULE_DIR := go
LIB_DIR    := go/stddoc-lib
DIST       := dist

# Version: an explicit VERSION= wins; else git describe; else "dev".
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)

# Launch platforms: macOS arm64 + Intel, Linux amd64 + arm64, Windows amd64.
# CGO_ENABLED=0 + pure-Go deps → one static binary per ARCH covers every distro
# (no glibc/musl linkage); cross-compiled entirely from one host, no Windows box.
PLATFORMS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64

.PHONY: build version test release verify test-tour test-feedback-ux test-pillars test-pillars-selftest sign serve-kit clean _smoke

build:
	cd $(MODULE_DIR) && $(GO) build -ldflags "$(LDFLAGS)" -o stddoc ./cmd/stddoc
	@echo "built go/stddoc  ($(VERSION))"

version: build
	@./$(MODULE_DIR)/stddoc version

test:
	cd $(MODULE_DIR) && $(GO) test ./...

# Cross-compile each platform and bundle binary + stddoc-lib/ + licenses into a .tar.gz.
release: clean
	@mkdir -p $(DIST)
	@set -e; for plat in $(PLATFORMS); do \
	  os=$${plat%/*}; arch=$${plat#*/}; \
	  name=stddoc-$$os-$$arch; \
	  ext=; [ "$$os" = windows ] && ext=.exe; \
	  stage=$(DIST)/$$name; \
	  echo "→ $$name ($(VERSION))"; \
	  mkdir -p $$stage; \
	  ( cd $(MODULE_DIR) && GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 \
	      $(GO) build -ldflags "$(LDFLAGS)" -o ../$$stage/stddoc$$ext ./cmd/stddoc ); \
	  cp -R $(LIB_DIR) $$stage/stddoc-lib; \
	  cp LICENSE NOTICE $$stage/; \
	  if [ -f THIRD_PARTY_NOTICES.md ]; then cp THIRD_PARTY_NOTICES.md $$stage/; fi; \
	  rm -rf $$stage/stddoc-lib/flint/bake/node_modules $$stage/stddoc-lib/flint/bake/package-lock.json; \
	  find $$stage \( -name '._*' -o -name '.DS_Store' \) -delete; \
	  ( cd $(DIST) && COPYFILE_DISABLE=1 tar -czf $$name.tar.gz $$name ); \
	  rm -rf $$stage; \
	done
	@echo "----"; ls -la $(DIST)/*.tar.gz

# Prove a real artifact works: conformance gate, extract one tarball to a
# clean dir and smoke-publish from it, and walk the entire First-Run Tour +
# Feedback History UX in real headless Chrome (including red-arm self-test).
verify: build
	bash conformance/run_go.sh
	@$(MAKE) --no-print-directory _smoke
	@$(MAKE) --no-print-directory test-tour
	@$(MAKE) --no-print-directory test-feedback-ux

test-tour: build
	node scripts/test-first-run-tour.mjs --bin $(MODULE_DIR)/stddoc --lib $(LIB_DIR) --self-test

test-feedback-ux: build
	node scripts/test-feedback-history-ux.mjs --bin $(MODULE_DIR)/stddoc --lib $(LIB_DIR)

test-pillars: build
	bash scripts/run-7-pillars.sh --bin $(MODULE_DIR)/stddoc --lib $(LIB_DIR)

test-pillars-selftest:
	bash scripts/run-7-pillars.sh --selftest
	if [ -f scripts/check-tests-wired.sh ]; then bash scripts/check-tests-wired.sh --selftest; fi

_smoke:
	@set -e; \
	host_os=$$($(GO) env GOOS); host_arch=$$($(GO) env GOARCH); \
	tarball=$(DIST)/stddoc-$$host_os-$$host_arch.tar.gz; \
	if [ ! -f $$tarball ] || [ $(MODULE_DIR)/stddoc -nt $$tarball ]; then echo "  (building release artifacts for smoke test…)"; $(MAKE) --no-print-directory release >/dev/null; fi; \
	tmp=$$(mktemp -d); tar -xzf $$tarball -C $$tmp; \
	bin=$$tmp/stddoc-$$host_os-$$host_arch/stddoc; \
	out=$$(mktemp -d); \
	echo "smoke: $$bin publish (self-doc) --style playful"; \
	$$bin publish self-doc/source.json $$out --style playful; \
	test -f $$out/index.html && echo "✓ smoke OK — artifact published $$(ls $$out | wc -l | tr -d ' ') file(s) with its own lib"; \
	rm -rf $$tmp $$out

sign:
	bash scripts/sign-macos.sh

serve-kit:
	bash scripts/serve-kit.sh --open

clean:
	rm -rf $(DIST)
	rm -f $(MODULE_DIR)/stddoc

# Optional maintainer-only targets. Excluded from public source bundles;
# `-include` makes its absence a silent no-op so clean public checkouts
# build, verify, and release without it.
-include Makefile.internal
