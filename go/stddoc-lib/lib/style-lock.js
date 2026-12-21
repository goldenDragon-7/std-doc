/* style-lock — the voice a doc is PUBLISHED in holds, and a voice the reader
 * chooses LOCKS IN across pages of that document (scoped per document on the
 * same origin so switching voice on /d/doc-a/ never bleeds into /d/doc-b/).
 *
 * Loaded synchronously in <head> by serve's injector, on every page, so the
 * palette in style-lock.css swaps BEFORE first paint with zero flash.
 *
 * Precedence (highest first):
 *   1. URL query parameter ?style=<name>  — non-persistent view override
 *                                           (never written to localStorage)
 *   2. the reader's own pick              — localStorage["stddoc-style:" + _styleScope],
 *                                           ANY installed style name
 *   3. the doc's published style          — <html data-style-default="…"> (or a
 *                                           pre-stamped <html data-style="…">),
 *                                           stamped by `stddoc publish`
 *   4. OS prefers-color-scheme: light     — "parchment-light" (tracks live OS
 *                                           changes while system-derived,
 *                                           without writing to localStorage)
 *   5. "techno-dark"                      — default dark fallback
 */
(function () {
  var el = document.documentElement;
  var _styleScope = window.__cfDocId || el.getAttribute("data-cf-doc-id");
  if (!_styleScope) {
    var p = (window.location && window.location.pathname) || "/";
    var m = p.match(/^((?:\/[^/]+)?\/d\/[^/]+)(?:\/|$)/);
    _styleScope = m ? m[1] : (p.replace(/\/[^/]*$/, "") || "/");
  }
  var LS_KEY = "stddoc-style:" + _styleScope;
  var STYLE_NAME_RE = /^[A-Za-z0-9_-]{1,64}$/;
  var obs = null;
  var suppressMutation = false;
  var systemDerived = false;

  function savePick(name) {
    if (!name) return;
    try { localStorage.setItem(LS_KEY, name); } catch (e) {}
  }

  function applyTransient(name) {
    if (!name) return;
    suppressMutation = true;
    if (obs) obs.disconnect();
    el.setAttribute("data-style", name);
    if (obs) {
      if (typeof obs.takeRecords === "function") obs.takeRecords();
      obs.observe(el, { attributes: true, attributeFilter: ["data-style"] });
    }
    suppressMutation = false;
  }

  function setStyle(name) {
    if (!name) return;
    systemDerived = false;
    el.setAttribute("data-style", name);
    savePick(name);
  }

  window.__stddocSetStyle = setStyle;

  function readQueryStyle() {
    var search = (window.location && window.location.search) || "";
    if (!search || search.length < 2) return "";
    var raw = "";
    try {
      if (typeof URLSearchParams !== "undefined") {
        raw = new URLSearchParams(search).get("style") || "";
      } else {
        var pairs = search.replace(/^\?/, "").split("&");
        for (var i = 0; i < pairs.length; i++) {
          var eq = pairs[i].indexOf("=");
          var k = eq >= 0 ? pairs[i].slice(0, eq) : pairs[i];
          if (decodeURIComponent(k.replace(/\+/g, " ")) === "style") {
            raw = eq >= 0 ? decodeURIComponent(pairs[i].slice(eq + 1).replace(/\+/g, " ")) : "";
            break;
          }
        }
      }
    } catch (e) {
      return "";
    }
    return STYLE_NAME_RE.test(raw) ? raw : "";
  }

  function readStoredStyle() {
    try {
      return localStorage.getItem(LS_KEY) || "";
    } catch (e) {
      /* private mode / no storage */
      return "";
    }
  }

  var mql = null;
  if (typeof window.matchMedia === "function") {
    try { mql = window.matchMedia("(prefers-color-scheme: light)"); } catch (e) {}
  }

  var v = readQueryStyle();
  if (!v) {
    v = readStoredStyle();
  }
  if (!v) {
    v = el.getAttribute("data-style-default") || el.getAttribute("data-style") || "";
  }
  if (!v) {
    systemDerived = true;
    v = (mql && mql.matches) ? "parchment-light" : "techno-dark";
  }

  el.setAttribute("data-style", v);

  if (typeof MutationObserver !== "undefined") {
    obs = new MutationObserver(function () {
      if (suppressMutation) return;
      var cur = el.getAttribute("data-style");
      if (cur) {
        systemDerived = false;
        savePick(cur);
        try {
          if (localStorage.getItem("stddoc-style") === cur) {
            localStorage.removeItem("stddoc-style");
          }
        } catch (e) {}
      }
    });
    obs.observe(el, { attributes: true, attributeFilter: ["data-style"] });
  }

  if (mql) {
    var onSchemeChange = function (e) {
      if (!systemDerived) return;
      var matches = (e && typeof e.matches === "boolean") ? e.matches : !!mql.matches;
      applyTransient(matches ? "parchment-light" : "techno-dark");
    };
    if (typeof mql.addEventListener === "function") {
      mql.addEventListener("change", onSchemeChange);
    } else if (typeof mql.addListener === "function") {
      mql.addListener(onSchemeChange);
    }
  }

  document.addEventListener("click", function (e) {
    var t = e.target && e.target.closest
      ? e.target.closest("[data-style-pick], [data-style-id], .sab-tab[data-voice]")
      : null;
    if (!t) return;
    var pick = t.getAttribute("data-style-pick");
    if (pick) {
      setStyle(pick);
      return;
    }
    var id = t.getAttribute("data-style-id");
    if (id) {
      systemDerived = false;
      savePick(id);
      return;
    }
    var voice = t.getAttribute("data-voice");
    if (voice) {
      systemDerived = false;
      savePick(voice);
    }
  });
})();
