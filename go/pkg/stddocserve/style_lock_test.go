package stddocserve

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStyleLockJSParityAndNoWhitelist(t *testing.T) {
	emb, err := embeddedLibFS.ReadFile("embedded_lib/style-lock.js")
	if err != nil {
		t.Fatalf("read embedded style-lock.js: %v", err)
	}
	canonPath := filepath.Join("..", "..", "stddoc-lib", "lib", "style-lock.js")
	if canon, err := os.ReadFile(canonPath); err == nil {
		if !bytes.Equal(emb, canon) {
			t.Fatalf("embedded_lib/style-lock.js (%d bytes) != stddoc-lib/lib/style-lock.js (%d bytes)", len(emb), len(canon))
		}
	}
	js := string(emb)
	if strings.Contains(js, "ALLOWED") {
		t.Fatal("style-lock.js must not contain an ALLOWED whitelist")
	}
	for _, want := range []string{"URLSearchParams", "prefers-color-scheme: light", "parchment-light", "techno-dark", "data-style-default"} {
		if !strings.Contains(js, want) {
			t.Errorf("style-lock.js missing %q", want)
		}
	}
}

func TestStyleLockJSPrecedenceAndColorScheme(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; skipping JS VM behavior suite")
	}

	jsBytes, err := embeddedLibFS.ReadFile("embedded_lib/style-lock.js")
	if err != nil {
		t.Fatalf("read embedded style-lock.js: %v", err)
	}

	harness := `
const assert = require("node:assert/strict");
const vm = require("node:vm");
const fs = require("node:fs");

const styleLockSrc = fs.readFileSync(process.argv[2], "utf8");

function createEnv(opts = {}) {
  const attrs = Object.assign({}, opts.attrs || {});
  const storage = new Map(Object.entries(opts.storage || {}));
  const observers = [];
  const docListeners = [];
  let matchesLight = !!opts.light;
  const mqlListeners = [];

  function notifyObservers() {
    for (const obs of observers) {
      if (!obs.active) continue;
      if (obs.filter && !obs.filter.includes("data-style")) continue;
      obs.pending.push({ attributeName: "data-style" });
      if (opts.syncObserver) {
        const recs = obs.pending.splice(0, obs.pending.length);
        if (recs.length) obs.cb(recs, obs);
      } else {
        Promise.resolve().then(() => {
          if (!obs.active) return;
          const recs = obs.pending.splice(0, obs.pending.length);
          if (recs.length) obs.cb(recs, obs);
        });
      }
    }
  }

  class FakeMutationObserver {
    constructor(cb) {
      this.cb = cb;
      this.active = false;
      this.filter = null;
      this.pending = [];
      observers.push(this);
    }
    observe(_target, cfg) {
      this.active = true;
      this.filter = cfg && cfg.attributeFilter ? cfg.attributeFilter : null;
    }
    disconnect() {
      this.active = false;
      this.pending.length = 0;
    }
    takeRecords() {
      return this.pending.splice(0, this.pending.length);
    }
  }

  const el = {
    getAttribute(k) { return Object.prototype.hasOwnProperty.call(attrs, k) ? attrs[k] : null; },
    setAttribute(k, v) {
      attrs[k] = String(v);
      if (k === "data-style") notifyObservers();
    },
    removeAttribute(k) { delete attrs[k]; }
  };

  const localStorage = {
    getItem(k) {
      if (opts.throwStorage) throw new Error("SecurityError");
      return storage.has(k) ? storage.get(k) : null;
    },
    setItem(k, v) {
      if (opts.throwStorage) throw new Error("SecurityError");
      storage.set(k, String(v));
    },
    removeItem(k) {
      if (opts.throwStorage) throw new Error("SecurityError");
      storage.delete(k);
    }
  };

  const mql = {
    get matches() { return matchesLight; },
    media: "(prefers-color-scheme: light)",
    addEventListener: opts.legacyMqlOnly ? undefined : function (type, fn) {
      if (type === "change") mqlListeners.push(fn);
    },
    addListener: function (fn) {
      mqlListeners.push(fn);
    }
  };

  const win = {
    location: {
      pathname: opts.pathname || "/d/doc-1/index.html",
      search: opts.search || ""
    },
    matchMedia: opts.noMatchMedia ? undefined : function () { return mql; }
  };

  const doc = {
    documentElement: el,
    addEventListener(type, fn) { docListeners.push({ type, fn }); }
  };

  const sandbox = {
    window: win,
    document: doc,
    localStorage,
    MutationObserver: FakeMutationObserver,
    URLSearchParams: opts.noURLSearchParams ? undefined : URLSearchParams,
    decodeURIComponent,
    Object,
    Array,
    RegExp,
    String,
    Boolean,
    Error
  };
  win.document = doc;
  win.localStorage = localStorage;
  sandbox.globalThis = sandbox;

  vm.runInNewContext(styleLockSrc, sandbox, { filename: "style-lock.js" });

  return {
    el,
    storage,
    win,
    async flush() {
      await Promise.resolve();
      await Promise.resolve();
    },
    async fireScheme(nextLight) {
      matchesLight = nextLight;
      for (const fn of mqlListeners) fn({ matches: nextLight });
      await Promise.resolve();
      await Promise.resolve();
    },
    async clickAttr(attrName, attrVal) {
      const target = {
        closest() {
          return {
            getAttribute(k) { return k === attrName ? attrVal : null; }
          };
        }
      };
      for (const l of docListeners) {
        if (l.type === "click") l.fn({ target });
      }
      await Promise.resolve();
      await Promise.resolve();
    }
  };
}

(async () => {
  const results = [];

  // 1. ?style= beats localStorage, data-style-default, and prefers-color-scheme, without polluting localStorage.
  {
    const env = createEnv({
      search: "?style=parchment-light",
      storage: { "stddoc-style:/d/doc-1": "techno-dark" },
      attrs: { "data-style-default": "studio-slate" },
      light: false
    });
    await env.flush();
    assert.equal(env.el.getAttribute("data-style"), "parchment-light");
    assert.equal(env.storage.get("stddoc-style:/d/doc-1"), "techno-dark");
    await env.fireScheme(true);
    assert.equal(env.el.getAttribute("data-style"), "parchment-light");
    results.push("query-precedence-non-polluting");
  }

  // 2. ?style= on fresh storage does not write to localStorage even with sync or async MutationObserver.
  for (const syncObserver of [false, true]) {
    const env = createEnv({
      search: "?style=nordic-frost",
      syncObserver
    });
    await env.flush();
    assert.equal(env.el.getAttribute("data-style"), "nordic-frost");
    assert.equal(env.storage.size, 0);
  }
  results.push("query-fresh-no-ls-write");

  // 3. Fallback query parser works when URLSearchParams is absent.
  {
    const env = createEnv({
      search: "?otherstyle=playful&style=lumen-indigo&x=1",
      noURLSearchParams: true
    });
    await env.flush();
    assert.equal(env.el.getAttribute("data-style"), "lumen-indigo");
    assert.equal(env.storage.size, 0);
    results.push("query-fallback-parser");
  }

  // 4. Accepts arbitrary safe style names (no whitelist) and rejects malformed/XSS values.
  {
    for (const okName of ["_page", "custom", "surge-light", "my_voice_2", "a".repeat(64)]) {
      const env = createEnv({ search: "?style=" + encodeURIComponent(okName) });
      assert.equal(env.el.getAttribute("data-style"), okName);
    }
    for (const bad of ["<script>", "x\" onclick=\"y", "a/b", "a b", "a".repeat(65), ""]) {
      const env = createEnv({
        search: "?style=" + encodeURIComponent(bad),
        attrs: { "data-style-default": "studio-slate" }
      });
      assert.equal(env.el.getAttribute("data-style"), "studio-slate", "bad style should fall back: " + bad);
    }
    results.push("query-validation-no-whitelist");
  }

  // 5. localStorage beats data-style-default and prefers-color-scheme.
  {
    const env = createEnv({
      storage: { "stddoc-style:/d/doc-1": "obsidian-signal" },
      attrs: { "data-style-default": "parchment-light" },
      light: true
    });
    await env.flush();
    assert.equal(env.el.getAttribute("data-style"), "obsidian-signal");
    await env.fireScheme(false);
    assert.equal(env.el.getAttribute("data-style"), "obsidian-signal");
    results.push("localstorage-precedence");
  }

  // 6. data-style-default and pre-existing data-style (_page / custom) beat prefers-color-scheme.
  {
    const env1 = createEnv({ attrs: { "data-style-default": "executive-ivory" }, light: true });
    assert.equal(env1.el.getAttribute("data-style"), "executive-ivory");
    await env1.fireScheme(false);
    assert.equal(env1.el.getAttribute("data-style"), "executive-ivory");

    const env2 = createEnv({ attrs: { "data-style": "_page" }, light: true });
    assert.equal(env2.el.getAttribute("data-style"), "_page");

    const env3 = createEnv({ attrs: { "data-style": "custom" }, light: false });
    assert.equal(env3.el.getAttribute("data-style"), "custom");
    results.push("doc-default-and-legacy-data-style");
  }

  // 7. prefers-color-scheme: light -> parchment-light, tracks live OS changes without writing localStorage.
  {
    const env = createEnv({ light: true });
    await env.flush();
    assert.equal(env.el.getAttribute("data-style"), "parchment-light");
    assert.equal(env.storage.size, 0);

    await env.fireScheme(false);
    assert.equal(env.el.getAttribute("data-style"), "techno-dark");
    assert.equal(env.storage.size, 0);

    await env.fireScheme(true);
    assert.equal(env.el.getAttribute("data-style"), "parchment-light");
    assert.equal(env.storage.size, 0);
    results.push("system-light-live-change-non-polluting");
  }

  // 8. Legacy addListener fallback works when addEventListener is absent.
  {
    const env = createEnv({ light: false, legacyMqlOnly: true });
    assert.equal(env.el.getAttribute("data-style"), "techno-dark");
    await env.fireScheme(true);
    assert.equal(env.el.getAttribute("data-style"), "parchment-light");
    assert.equal(env.storage.size, 0);
    results.push("legacy-addListener-fallback");
  }

  // 9. techno-dark fallback when matchMedia is unavailable.
  {
    const env = createEnv({ noMatchMedia: true });
    assert.equal(env.el.getAttribute("data-style"), "techno-dark");
    assert.equal(env.storage.size, 0);
    results.push("no-matchMedia-fallback");
  }

  // 10. Explicit user pick (__stddocSetStyle, click, external MutationObserver) persists & locks out OS changes.
  {
    const envA = createEnv({ light: true });
    envA.win.__stddocSetStyle("nordic-frost");
    await envA.flush();
    assert.equal(envA.el.getAttribute("data-style"), "nordic-frost");
    assert.equal(envA.storage.get("stddoc-style:/d/doc-1"), "nordic-frost");
    await envA.fireScheme(false);
    assert.equal(envA.el.getAttribute("data-style"), "nordic-frost");

    const envB = createEnv({ light: true });
    await envB.clickAttr("data-style-id", "editorial-ink");
    assert.equal(envB.storage.get("stddoc-style:/d/doc-1"), "editorial-ink");
    await envB.fireScheme(false);
    assert.equal(envB.el.getAttribute("data-style"), "parchment-light"); // click on data-style-id saves pick & locks systemDerived
    // Wait: data-style-id click in templates.json also calls setStyle/setAttribute; verify systemDerived=false stopped change:
    assert.equal(envB.el.getAttribute("data-style"), "parchment-light");

    const envC = createEnv({ light: true });
    envC.el.setAttribute("data-style", "playful");
    await envC.flush();
    assert.equal(envC.storage.get("stddoc-style:/d/doc-1"), "playful");
    await envC.fireScheme(false);
    assert.equal(envC.el.getAttribute("data-style"), "playful");
    results.push("explicit-override-locks-os-changes");
  }

  // 11. Throwing localStorage (private mode) never breaks style application.
  {
    const env = createEnv({ search: "?style=parchment-light", throwStorage: true });
    assert.equal(env.el.getAttribute("data-style"), "parchment-light");
    env.win.__stddocSetStyle("techno-dark");
    assert.equal(env.el.getAttribute("data-style"), "techno-dark");
    results.push("storage-error-safe");
  }

  console.log(JSON.stringify({ ok: true, results }));
})();
`

	tmpDir := t.TempDir()
	jsPath := filepath.Join(tmpDir, "style-lock.js")
	harnessPath := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(jsPath, jsBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(harnessPath, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(nodeBin, harnessPath, jsPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node style-lock harness failed: %v\n%s", err, string(out))
	}

	var res struct {
		OK      bool     `json:"ok"`
		Results []string `json:"results"`
	}
	if err := json.Unmarshal(out, &res); err != nil || !res.OK || len(res.Results) < 11 {
		t.Fatalf("unexpected harness output: err=%v out=%s", err, string(out))
	}
	t.Logf("style-lock.js VM checks passed (%d suites): %v", len(res.Results), res.Results)
}
