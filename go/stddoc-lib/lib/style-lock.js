/* style-lock — the voice a doc is PUBLISHED in holds, and a voice the reader
 * chooses LOCKS IN across pages of that document (scoped per document on the
 * same origin so switching voice on /d/doc-a/ never bleeds into /d/doc-b/).
 *
 * Loaded synchronously in <head> by serve's injector, on every page, so the
 * palette in style-lock.css swaps BEFORE first paint with zero flash.
 *
 * Precedence (highest first):
 *   1. the reader's own pick      — localStorage["stddoc-style:" + _styleScope],
 *                                   ANY installed style name
 *   2. the doc's published style  — <html data-style-default="…">, stamped by
 *                                   `stddoc publish` from --style/$STDDOC_STYLE
 *   3. "techno-dark"              — the house dialect, for a page that declares
 *                                   nothing (e.g. hand-authored HTML)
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

  function savePick(name) {
    if (!name) return;
    try { localStorage.setItem(LS_KEY, name); } catch (e) {}
  }

  function setStyle(name) {
    if (!name) return;
    el.setAttribute("data-style", name);
    savePick(name);
  }

  window.__stddocSetStyle = setStyle;

  var v = el.getAttribute("data-style-default") || "techno-dark";
  try {
    var stored = localStorage.getItem(LS_KEY);
    if (stored) v = stored;
  } catch (e) { /* private mode / no storage — keep the doc's published voice */ }
  el.setAttribute("data-style", v);

  if (typeof MutationObserver !== "undefined") {
    var obs = new MutationObserver(function () {
      var cur = el.getAttribute("data-style");
      if (cur) {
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
      savePick(id);
      return;
    }
    var voice = t.getAttribute("data-voice");
    if (voice) {
      savePick(voice);
    }
  });
})();
