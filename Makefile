# std-doc release pipeline — one single binary, given free.
#
# The `stddoc` binary loads its rendering library from `stddoc-lib/` *beside the
# executable* at runtime (see go/cmd/stddoc/publish.go:resolveLibRoot). So every
# artifact must ship the binary AND that data dir together. These targets enforce
# that invariant.
#
#   make build     local binary at go/stddoc (current platform)
#   make release   cross-compiled .tar.gz artifacts for the launch platforms
#   make verify    conformance gate + smoke publish + First-Run Tour Chrome harness
#   make test-tour deterministic real-Chrome First-Run Tour integration harness
#   make dist      pruned public source bundle (git archive HEAD, minus internals)
#   make sign      codesign + notarize the darwin binaries (needs signing creds)
#   make serve-kit launch single-host daemon with all 5 connected doc kits & open
#   make clean     remove build outputs

GO        ?= go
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

.PHONY: build release verify test-tour test-feedback-ux test-pillars test-pillars-selftest sign clean version dist check-floor serve-kit

# Internal-only paths pruned from the public source bundle (make dist).
#
# Keeping this list correct by hand is NOT the safety mechanism. A denylist only
# catches what someone already thought of, and on 2026-10-13 four directories
# added after this line was written (strategy services contrib docs) were sitting
# inside the public bundle while the documented leak-scan printed "clean". The
# real gate is the ALLOWLIST in .claude/skills/stddoc-release/preflight.sh, which
# blocks anything not deliberately admitted. This list is convenience; that gate
# is the guarantee.
DIST_EXCLUDE := briefs _audit_out prd HANDOFF.md CLAUDE.md COMING-ATTRACTIONS.md RELEASE.md Makefile.internal \
                strategy services contrib bridge control GATES.json VERSION.txt instruments probes .agents \
                docs/design docs/findings docs/primitive-candidates docs/templates/GAPS.md \
                docs/architecture docs/packages docs/history docs/plans docs/releases \
                .claude go/LETTER-to-the-next-maker.md go/probably_trash \
                style-interview/demo/_review-spec style-interview/demo/pager-preview \
                style-interview/demo/published-pager conformance/cases/prd-python-prep \
                scripts/control-status.py scripts/check-*.sh scripts/gen_arch_viewer.py \
                scripts/gen-backlog-triage.py scripts/gates_status_board.sh scripts/post-release-cleanup.sh \
                scripts/run_advisory.sh scripts/lib
DIST_NAME    := std-doc-$(VERSION)

build:
	cd $(MODULE_DIR) && $(GO) build -ldflags "$(LDFLAGS)" -o stddoc ./cmd/stddoc
	@echo "built go/stddoc  ($(VERSION))"

version: build
	@./$(MODULE_DIR)/stddoc version

# Cross-compile each platform and bundle binary + stddoc-lib/ into a .tar.gz.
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
	  rm -rf $$stage/stddoc-lib/flint/bake/node_modules $$stage/stddoc-lib/flint/bake/package-lock.json; \
	  find $$stage \( -name '._*' -o -name '.DS_Store' \) -delete; \
	  ( cd $(DIST) && COPYFILE_DISABLE=1 tar -czf $$name.tar.gz $$name ); \
	  rm -rf $$stage; \
	done
	@echo "----"; ls -la $(DIST)/*.tar.gz

# make dist — the public, GitHub-pushable source bundle. Exports the COMMITTED
# tree only (git archive HEAD, so no untracked cruft, no .gitignored runtime
# artifacts), prunes internal-only scratch (DIST_EXCLUDE), and zips it. This is
# "the repo we'd push" — source, skill framework, self-docs, onboarding,
# LICENSE, README. Binaries are a separate concern: `make release`.
dist:
	@rm -rf $(DIST)/$(DIST_NAME) $(DIST)/$(DIST_NAME)-dist.tar.gz
	@mkdir -p $(DIST)/$(DIST_NAME)
	@git archive HEAD | tar -x -C $(DIST)/$(DIST_NAME)
	@cd $(DIST)/$(DIST_NAME) && rm -rf $(DIST_EXCLUDE)
	@find $(DIST)/$(DIST_NAME) \( -name '._*' -o -name '.DS_Store' \) -delete
	@( cd $(DIST) && COPYFILE_DISABLE=1 tar -czf $(DIST_NAME)-dist.tar.gz $(DIST_NAME) )
	@echo "----"
	@echo "public bundle:  $(DIST)/$(DIST_NAME)/   (pruned: $(DIST_EXCLUDE))"
	@echo "dist tarball:   $(DIST)/$(DIST_NAME)-dist.tar.gz"
	@du -sh $(DIST)/$(DIST_NAME) | sed 's/^/total:          /'

# Tier 0 floor gate — SDLC control plane, ruling propagation, arch reconciliation,
# package-to-arch link, gates registry, and fast pure-Go unit suites (<2 min).
check-floor:
	python3 scripts/control-status.py --verify
	bash scripts/check-ruling-propagation.sh
	bash scripts/check-arch-reconciliation.sh
	bash scripts/check-package-arch-link.sh
	bash scripts/check-gates-registered.sh
	bash scripts/check-provisional-gates.sh
	bash scripts/check-tests-wired.sh
	cd $(MODULE_DIR) && $(GO) test ./internal/core ./internal/template ./internal/gate ./internal/palette ./internal/sanitize ./internal/wire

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
	bash scripts/check-tests-wired.sh --selftest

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

# Maintainer-only targets (golden-master mirroring, etc.). Pruned from the public
# bundle via DIST_EXCLUDE; `-include` makes its absence a silent no-op, so a clean
# public checkout builds/verifies/releases without it.
-include Makefile.internal
