/*
 * std-doc feedback widget
 * Copyright (c) 2026 goldenDragon-7 — MIT License (see LICENSE).
 *
 * Built on make-pages-interactive by Paras Chopra (MIT):
 *   https://github.com/paraschopra/make-pages-interactive
 * Forked from his proven core (snapshot-on-selection, the multi-tier anchor
 * fallback, the liveness-aware stale timer) and grown from there. His MIT
 * copyright and permission notice are reproduced in the NOTICE file.
 */
/*
 * Claude Feedback — drop-in in-page review library.
 *
 * Two modes for attaching a comment to a region of the page:
 *
 *   (1) Text-selection mode (always on): highlight any text. A "💬 comment"
 *       pill appears below the selection. Click it to open the editor.
 *
 *   (2) Element-selection mode (toggle): click the "select element" button in
 *       the panel. Hover any commentable element (images, tables, figures,
 *       paragraphs, sections, list items) to outline it. Click to select.
 *       Shift-click to add more elements to the selection. A floating popup
 *       gives you "comment" and "clear" buttons. Press Esc or toggle off to exit.
 *
 *   (3) General questions: "+ general" in the panel adds a comment that isn't
 *       tied to any region.
 *
 * Each comment carries rich anchor info so the agent can find the exact
 * region later: stable CSS selector, auto-assigned data-cf-id, element tag,
 * and text snippet.
 *
 * The page polls feedback/history.json. New entries appear as inline
 * highlights and in the History tab; the agent attaches data-cf-change="ch-N"
 * markers in the HTML which the library uses for the "tour" walkthrough.
 */
(function () {
  if (window.__claudeFeedbackInit) return;
  window.__claudeFeedbackInit = true;

  // ---------------- Constants ----------------
  // Scope localStorage per document so multiple mounts on the same host
  // (e.g. :33333/d/<slug>/) or reused ports never bleed pending comments
  // across documents.
  const _pathname = (window.location && window.location.pathname) || "/";
  const _mountMatch = _pathname.match(/^((?:\/[^/]+)?\/d\/[^/]+)(?:\/|$)/);
  const _mountPrefix = _mountMatch ? _mountMatch[1] : "";
  const _docScope = (
    window.__cfDocId ||
    (document.documentElement && document.documentElement.getAttribute("data-cf-doc-id")) ||
    _mountPrefix ||
    (_pathname + (document.title ? "::" + document.title : ""))
  );
  const LS_KEY = "cf-state-v1:" + _docScope;
  // Endpoints default to the standalone engine server, but a host page may
  // override them (e.g. when the doc is served under a larger app like the
  // Knowledge Library) by setting window.__cfHistoryUrl / window.__cfFeedbackUrl
  // before this script loads. Defaults preserve the original behaviour.
  const HISTORY_URL = window.__cfHistoryUrl || "feedback/history.json";
  const FEEDBACK_URL = window.__cfFeedbackUrl || "/feedback";
  const INFO_URL = window.__cfInfoUrl || (
    /\/feedback(?:\?.*)?$/.test(FEEDBACK_URL)
      ? FEEDBACK_URL.replace(/\/feedback(?:\?.*)?$/, "/info")
      : (_mountPrefix ? _mountPrefix + "/info" : "/info")
  );
  const INBOX_URL = window.__cfInboxUrl || (
    (window.__cfSlug && window.__cfEventsAllUrl)
      ? window.__cfEventsAllUrl.replace(/\/events$/, "/inbox/" + encodeURIComponent(window.__cfSlug))
      : HISTORY_URL.replace(/history\.json$/, "inbox.jsonl")
  );
  // Presence heartbeat written by `stddoc serve`. A FRESH beat means
  // an agent is home — drives the "watching / on it" indicator and suppresses
  // the false "nobody is watching" warning. Absent file → no presence shown.
  const WATCHER_URL = window.__cfWatcherUrl || "feedback/watcher.json";
  const WATCHER_FRESH_MS = 15000;   // a heartbeat older than this = cold
  const POLL_INTERVAL_MS = 4000;
  const TEXT_SNIPPET_MAX = 220;

  // Selectors that we consider "commentable" — i.e. you can click them in
  // element-selection mode. Anything that's a meaningful block of content.
  const COMMENTABLE_TAGS = new Set([
    "P", "H1", "H2", "H3", "H4", "H5", "H6",
    "UL", "OL", "LI", "DL",
    "TABLE", "TR",
    "FIGURE", "IMG", "SVG", "CANVAS", "VIDEO",
    "BLOCKQUOTE", "PRE",
    "SECTION", "ARTICLE",
  ]);
  const COMMENTABLE_CLASSES = new Set(["card", "tldr", "fig", "controls"]);

  // ---------------- State ----------------
  // One state object, grouped by concern, so the reload state machine is
  // legible in one place (R3). Every render*/save* threads S; nothing here is a
  // module-level global anymore. Constants (timeouts, the page URL) stay const
  // beside it — they are configuration, not state.
  const S = {
    // Queue + submitted-batch (persisted to localStorage via saveLS/loadLS).
    pending: [],                 // comments queued but not yet POSTed
    submittedBatches: [],        // [{ submitted_at, comments }] — optimistic local batches until answered
    lastSubmittedBatch: null,    // { comment_ids, submitted_at, pending_snapshot } — survives reloads
    author: "",                  // optional reader display name; stamped on each comment ("" → "you")

    // Inbox + History + polling.
    docInfo: null,               // parsed /info JSON ({ owner, members, unowned, last_delivery })
    lastInfoString: "",          // raw last /info fetch, to skip no-op re-renders
    lastDelivery: null,          // latest structured delivery receipt ({ recipients, sent_at })
    inboxEntries: [],            // parsed /api/v1/inbox/<slug> or feedback/inbox.jsonl entries
    lastInboxString: "",         // raw last inbox fetch, to skip no-op re-renders
    inboxUnavailable: false,     // set true on 404/405 to prevent console/network spam
    history: [],                 // parsed feedback/history.json
    lastHistoryString: "",       // raw last fetch, to skip no-op re-renders
    pollTimer: null,
    isFirstHistoryFetch: true,   // the first fetch establishes a SILENT baseline
    knownChangeIds: new Set(),   // a change is "new" only if it appears after the first fetch

    // Selection / element / tour modes.
    savedTextSelection: null,    // {range, quote, anchor} snapshotted at popup time
    elementMode: false,
    selectedElements: [],        // ordered, element-mode selection
    tourState: null,

    // Staleness ("nobody picked this up") — pushed back on proof-of-life.
    staleTimer: null,
    isBatchStale: false,

    // "Changes ready, reload to see" + cancelable auto-reload.
    originalTitle: "",
    pendingReload: false,
    pendingReloadCount: 0,
    autoReloadTimer: null,
    autoReloadPaused: false,

    // Content-change detection (board regen, separate from a feedback change).
    lastPageModified: null,      // baseline page Last-Modified; null = none yet / never fire

    // Presence — last heartbeat read from watcher.json (null = none/cold).
    watcherBeat: null,           // { status, ts(epoch s), note } or null
    lastWatcherAlive: null,      // previous watcherAlive() value to skip redundant History re-renders
  };

  // Longer than the raw "first-network-roundtrip" timeout — most real agent
  // edits involve multiple tool calls (read, edit, append history, rebuild)
  // and can easily take 30–60s. We also push this timer back whenever
  // history.json content changes (any change is proof of life from the
  // agent), so the deadline only fires if the file is genuinely untouched.
  const STALE_AFTER_MS = 90000;

  // Auto-reload: when truly-new changes arrive, reload the board in front of the
  // reader after a short, CANCELABLE delay instead of waiting for them to press
  // R. Suppressed while they're mid-comment, and pausable from the banner.
  const AUTO_RELOAD_DELAY_MS = 1500;

  // We probe the page's own Last-Modified (HEAD on the current path) each poll
  // and, when it advances past the baseline recorded on load, trigger the same
  // auto-reload.
  const PAGE_VERSION_URL = location.pathname;

  function watcherAlive() {
    return !!(S.watcherBeat && (Date.now() - S.watcherBeat.ts * 1000) < WATCHER_FRESH_MS);
  }

  // ---------------- LocalStorage ----------------
  function loadLS() {
    try { return JSON.parse(localStorage.getItem(LS_KEY) || "{}"); } catch { return {}; }
  }
  function saveLS() {
    const cur = loadLS();
    cur.pending = S.pending;
    cur.submittedBatches = S.submittedBatches;
    cur.lastSubmittedBatch = S.lastSubmittedBatch;
    cur.lastDelivery = S.lastDelivery;
    cur.author = S.author;
    localStorage.setItem(LS_KEY, JSON.stringify(cur));
  }

  // ---------------- Anchors ----------------
  function assignAnchors() {
    let n = 0;
    document.querySelectorAll("body *").forEach((el) => {
      if (insideOurUI(el)) return;
      if (el.dataset.cfId) return;
      if (!isCommentable(el)) return;
      el.dataset.cfId = "el-" + (++n);
    });
  }

  function isCommentable(el) {
    if (!el || el.nodeType !== 1) return false;
    if (insideOurUI(el)) return false;
    if (COMMENTABLE_TAGS.has(el.tagName)) return true;
    for (const c of el.classList) if (COMMENTABLE_CLASSES.has(c)) return true;
    // Also consider any element with an id (likely a meaningful section)
    if (el.id && el.id.length > 0 && !el.id.startsWith("cf-")) return true;
    return false;
  }

  function findCommentableAncestor(node) {
    let el = node && node.nodeType === 3 ? node.parentElement : node;
    while (el && el !== document.body && el !== document.documentElement) {
      if (insideOurUI(el)) return null;
      if (el.dataset && el.dataset.cfId) return el;
      if (isCommentable(el)) return el;
      el = el.parentElement;
    }
    return null;
  }

  function insideOurUI(el) {
    if (!el || !el.closest) return false;
    return !!el.closest("#claude-feedback-root, #cf-editor, #cf-selection-popup, #cf-elem-popup, .cf-editor, .cf-selection-popup, .cf-tour-bar, .cf-toast");
  }

  function stableSelector(el) {
    if (!el) return "";
    if (el.id) return "#" + CSS.escape(el.id);
    if (el.dataset && el.dataset.cfId) return '[data-cf-id="' + el.dataset.cfId + '"]';
    // walk up for an id or data-cf-id
    let cur = el.parentElement;
    let suffix = " > " + el.tagName.toLowerCase();
    let path = el.tagName.toLowerCase();
    while (cur && cur !== document.body) {
      if (cur.id) return "#" + CSS.escape(cur.id) + " " + path;
      if (cur.dataset && cur.dataset.cfId) return '[data-cf-id="' + cur.dataset.cfId + '"] ' + path;
      const idx = Array.prototype.indexOf.call(cur.children, el) + 1;
      path = cur.tagName.toLowerCase() + ":nth-child(" + idx + ") > " + path;
      el = cur;
      cur = cur.parentElement;
    }
    return path;
  }

  function anchorInfo(el) {
    if (!el) return null;
    return {
      cf_id: el.dataset.cfId || null,
      selector: stableSelector(el),
      tag: el.tagName.toLowerCase(),
      id: el.id || null,
      text_snippet: (el.textContent || "").replace(/\s+/g, " ").trim().slice(0, TEXT_SNIPPET_MAX),
    };
  }

  // ---------------- UI: build DOM ----------------
  // Heading for the first-class "general feedback" widget. The engine ships
  // system-wide so the default is neutral, but a specific doc can label it via
  // window.__cfWhisperHeading or a data-cf-whisper-heading attribute on <body>
  // or <html> (e.g. set it to "Notes for the author").
  function whisperHeading() {
    return (
      window.__cfWhisperHeading ||
      document.body.getAttribute("data-cf-whisper-heading") ||
      document.documentElement.getAttribute("data-cf-whisper-heading") ||
      "Message the author"
    );
  }

  function ensureDeliveryStyles() {
    if (document.getElementById("cf-delivery-styles")) return;
    const style = document.createElement("style");
    style.id = "cf-delivery-styles";
    style.textContent = [
      ".cf-recipient-pill{display:none;align-items:center;flex-wrap:wrap;gap:6px;padding:7px 14px;font-size:12px;line-height:1.35;border-bottom:1px solid var(--line,#33405a);background:var(--surface2,#26324a);color:var(--text-2,#cbd5e1);}",
      ".cf-recipient-pill.cf-recipient-owned{background:rgba(56,189,248,0.1);color:#bae6fd;border-bottom-color:rgba(56,189,248,0.28);}",
      ".cf-recipient-pill.cf-recipient-unowned{background:rgba(239,68,68,0.16);color:#fecaca;border-bottom-color:rgba(248,113,113,0.45);font-weight:600;}",
      ".cf-recipient-members{opacity:0.85;font-size:11.5px;}",
      ".cf-delivery-receipt{margin-top:6px;padding:7px 9px;border-radius:7px;font-size:12px;line-height:1.4;border:1px solid rgba(56,189,248,0.3);background:rgba(56,189,248,0.09);color:#e0f2fe;}",
      ".cf-delivery-receipt.cf-delivery-ok{border-color:rgba(52,211,153,0.45);background:rgba(16,185,129,0.14);color:#bbf7d0;}",
      ".cf-delivery-receipt.cf-delivery-queued{border-color:rgba(251,191,36,0.45);background:rgba(245,158,11,0.13);color:#fde68a;}",
      ".cf-delivery-receipt.cf-delivery-warn{border-color:rgba(248,113,113,0.6);background:rgba(239,68,68,0.16);color:#fecaca;font-weight:600;}",
      ".cf-delivery-line{word-break:break-word;}",
      ".cf-delivery-ts{margin-top:2px;font-size:11px;opacity:0.82;}",
      ".cf-status-pill.cf-status-delivered{color:#bbf7d0;background:rgba(16,185,129,0.18);border-color:rgba(52,211,153,0.45);}",
      ".cf-status-pill.cf-status-warn{color:#fecaca;background:rgba(239,68,68,0.18);border-color:rgba(248,113,113,0.5);}",
    ].join("\n");
    (document.head || document.body || document.documentElement).appendChild(style);
  }

  function formatSeatAddress(seat, host) {
    const s = String(seat || "").trim();
    const h = String(host || "").trim();
    if (!s && !h) return "";
    if (!s) return h;
    if (!h || s.indexOf("@") !== -1) return s;
    return s + "@" + h;
  }

  function shortMsgId(id) {
    const s = String(id || "").trim();
    return s ? s.slice(0, 8) : "";
  }

  function formatRecipientLine(r) {
    const state = (r && r.state) ? String(r.state).trim().toLowerCase() : "unowned";
    const addr = formatSeatAddress(r && r.seat, r && r.host);
    const id8 = shortMsgId(r && r.message_id);
    if (state === "delivered") {
      return "Delivered -> " + (addr || "owner") + (id8 ? " (msg " + id8 + ")" : "");
    }
    if (state === "stored") {
      return "Queued in mailbox -> " + (addr || "owner") + (id8 ? " (msg " + id8 + " · will wake on next turn)" : " (will wake on next turn)");
    }
    if (state === "failed") {
      const errTxt = r && r.error ? String(r.error).trim() : "";
      return "Delivery failed -> " + (addr || "owner") + (errTxt ? " (" + errTxt + ")" : "") + " — saved locally only";
    }
    return "Saved locally only — NO seat notified!";
  }

  function deliverySummary(delivery) {
    if (!delivery || typeof delivery !== "object") return null;
    const rawList = Array.isArray(delivery.recipients) ? delivery.recipients : [];
    const recipients = rawList.length > 0 ? rawList : [{ state: "unowned" }];
    const lines = recipients.map(formatRecipientLine);
    const states = recipients.map((r) => (r && r.state) ? String(r.state).trim().toLowerCase() : "unowned");
    const isWarn = states.some((st) => st === "failed" || st === "unowned" || st === "");
    const isDelivered = !isWarn && states.every((st) => st === "delivered");
    const primaryState = isWarn
      ? (states.includes("failed") ? "failed" : "unowned")
      : (isDelivered ? "delivered" : "stored");
    return {
      recipients,
      lines,
      headline: lines[0],
      isWarn,
      isDelivered,
      primaryState,
      sentAt: delivery.sent_at || null,
    };
  }

  function formatDeliveryToast(delivery) {
    const sum = deliverySummary(delivery);
    if (!sum) return "sent — moved to History (out for feedback)";
    return sum.lines.join(" · ");
  }

  function activeDeliveryFor(awaiting) {
    if (S.lastSubmittedBatch && S.lastSubmittedBatch.delivery && typeof S.lastSubmittedBatch.delivery === "object") {
      return S.lastSubmittedBatch.delivery;
    }
    const entries = S.inboxEntries || [];
    if (Array.isArray(awaiting) && awaiting.length > 0) {
      const awaitingIds = new Set(awaiting.map((c) => c && c.id).filter(Boolean));
      for (let i = entries.length - 1; i >= 0; i--) {
        const entry = entries[i];
        if (!entry || typeof entry !== "object" || !entry.delivery) continue;
        const list = Array.isArray(entry.comments) ? entry.comments : (entry.id ? [entry] : []);
        if (list.some((c) => c && c.id && awaitingIds.has(c.id))) {
          return entry.delivery;
        }
      }
    }
    if (S.lastDelivery && typeof S.lastDelivery === "object") return S.lastDelivery;
    if (S.docInfo && S.docInfo.last_delivery && typeof S.docInfo.last_delivery === "object") {
      return S.docInfo.last_delivery;
    }
    for (let i = entries.length - 1; i >= 0; i--) {
      if (entries[i] && entries[i].delivery && typeof entries[i].delivery === "object") {
        return entries[i].delivery;
      }
    }
    return null;
  }

  function buildDeliveryReceiptNode(delivery, fallbackSubmittedAt) {
    const sum = deliverySummary(delivery);
    if (!sum) return null;
    const box = document.createElement("div");
    box.className = "cf-delivery-receipt " + (
      sum.isWarn ? "cf-delivery-warn" : (sum.isDelivered ? "cf-delivery-ok" : "cf-delivery-queued")
    );
    box.setAttribute("data-cf-delivery-state", sum.primaryState);
    for (const line of sum.lines) {
      const row = document.createElement("div");
      row.className = "cf-delivery-line";
      row.textContent = line;
      box.appendChild(row);
    }
    const tsRaw = sum.sentAt || fallbackSubmittedAt;
    if (tsRaw) {
      const ts = document.createElement("div");
      ts.className = "cf-delivery-ts";
      const ft = formatHistoryTime(tsRaw);
      ts.textContent = "submitted " + relTime(tsRaw) + (ft ? " · " + ft.label : "");
      box.appendChild(ts);
    }
    return box;
  }

  function renderRecipientPill() {
    const pill = $("cf-recipient-pill");
    if (!pill) return;
    pill.textContent = "";
    if (!S.docInfo || typeof S.docInfo !== "object") {
      pill.style.display = "none";
      pill.classList.remove("cf-recipient-owned", "cf-recipient-unowned");
      pill.removeAttribute("data-cf-recipient-state");
      return;
    }
    const owner = S.docInfo.owner && typeof S.docInfo.owner === "object" ? S.docInfo.owner : null;
    const ownerSeat = owner ? String(owner.seat || owner.name || "").trim() : "";
    const hasExplicitUnowned = typeof S.docInfo.unowned === "boolean";
    const isUnowned = hasExplicitUnowned ? (S.docInfo.unowned === true || !ownerSeat) : false;
    if (!isUnowned && !ownerSeat) {
      pill.style.display = "none";
      pill.classList.remove("cf-recipient-owned", "cf-recipient-unowned");
      pill.removeAttribute("data-cf-recipient-state");
      return;
    }
    pill.style.display = "flex";
    if (isUnowned) {
      pill.classList.remove("cf-recipient-owned");
      pill.classList.add("cf-recipient-unowned");
      pill.setAttribute("data-cf-recipient-state", "unowned");
      const label = document.createElement("span");
      label.textContent = "⚠ No recipient bound (inbox.jsonl only)";
      pill.appendChild(label);
      return;
    }
    pill.classList.remove("cf-recipient-unowned");
    pill.classList.add("cf-recipient-owned");
    pill.setAttribute("data-cf-recipient-state", "owned");
    const addr = formatSeatAddress(ownerSeat, owner.host);
    const label = document.createElement("span");
    label.textContent = "Owner: " + addr;
    pill.appendChild(label);

    const members = Array.isArray(S.docInfo.members) ? S.docInfo.members : [];
    if (members.length > 0) {
      const names = members
        .map((m) => (m && (m.seat || m.name)) ? String(m.seat || m.name).trim() : "")
        .filter(Boolean);
      const memEl = document.createElement("span");
      memEl.className = "cf-recipient-members";
      if (names.length > 0) {
        const preview = names.slice(0, 3).join(", ") + (names.length > 3 ? ", …" : "");
        memEl.textContent = "· +" + members.length + " joined (" + preview + ")";
      } else {
        memEl.textContent = "· +" + members.length + " joined";
      }
      pill.appendChild(memEl);
    }
  }

  function buildUI() {
    ensureDeliveryStyles();
    const root = document.createElement("div");
    root.id = "claude-feedback-root";
    root.innerHTML = [
      '<div class="cf-launcher">',
      '  <button id="cf-toggle" class="cf-btn-primary" title="Feedback (press F)">',
      '    <span>feedback</span> <span class="cf-kbd-hint">F</span> <span id="cf-badge"></span>',
      '  </button>',
      '</div>',
      '<div id="cf-panel" class="cf-panel" aria-hidden="true">',
      '  <div class="cf-panel-header">',
      '    <strong>Feedback</strong>',
      '    <span class="cf-header-hint">F · P · H · T · ? · Esc</span>',
      '    <button id="cf-close" class="cf-icon-btn" aria-label="Close">×</button>',
      '  </div>',
      '  <div id="cf-recipient-pill" class="cf-recipient-pill" role="status" aria-live="polite"></div>',
      '  <div class="cf-tabs">',
      '    <button data-tab="pending" class="cf-tab cf-tab-active" title="Pending (P)">Pending <span class="cf-kbd-hint">P</span></button>',
      '    <button data-tab="history" class="cf-tab" title="History (H)">History <span class="cf-kbd-hint">H</span> <span id="cf-awaiting-badge" class="cf-awaiting-badge"></span></button>',
      '  </div>',
      // Optional identity — stamped on every comment so a multi-author doc can
      // say WHO in History instead of a wall of "you". Blank → today's "you".
      '  <div class="cf-identity">',
      '    <label for="cf-author-input" class="cf-identity-label">signed as</label>',
      '    <input id="cf-author-input" class="cf-identity-input" type="text" placeholder="you" maxlength="40" autocomplete="name" spellcheck="false">',
      '  </div>',
      '  <div id="cf-tab-pending" class="cf-tab-pane cf-tab-pane-active">',
      '    <div id="cf-pending-list" class="cf-list"></div>',
      '    <div class="cf-panel-actions">',
      '      <button id="cf-elem-toggle" class="cf-btn">🎯 select element</button>',
      '      <button id="cf-add-general" class="cf-btn">+ general</button>',
      '    </div>',
      '    <div class="cf-panel-actions" style="margin-top:6px;">',
      '      <button id="cf-submit" class="cf-btn-primary" disabled>submit batch</button>',
      '    </div>',
      '    <p class="cf-hint">Highlight any text to comment on it. Or click <em>select element</em>, then click any block on the page (image, table, paragraph, section). Shift-click to add more elements. Esc cancels.</p>',
      '  </div>',
      '  <div id="cf-tab-history" class="cf-tab-pane">',
      '    <div id="cf-history-list" class="cf-list"></div>',
      '    <div class="cf-panel-actions">',
      '      <button id="cf-tour" class="cf-btn" disabled title="Start tour (T)">start tour <span class="cf-kbd-hint">T</span></button>',
      '    </div>',
      '  </div>',
      '</div>',
      // text-selection popup (cf-selection-popup class is toggled only while visible so pager ArrowLeft/ArrowRight keys stay active)
      '<div id="cf-selection-popup" class="cf-popup-shell">',
      '  <button id="cf-popup-comment" class="cf-btn-primary cf-btn-small">💬 comment <kbd class="cf-kbd-hint">C</kbd></button>',
      '</div>',
      // element-selection popup
      '<div id="cf-elem-popup" class="cf-popup-shell">',
      '  <button id="cf-elem-popup-comment" class="cf-btn-primary cf-btn-small">💬 comment</button>',
      '  <button id="cf-elem-popup-clear"   class="cf-btn cf-btn-small">clear</button>',
      '</div>',
      // editor (cf-editor class is toggled only while visible so pager ArrowLeft/ArrowRight keys stay active)
      '<div id="cf-editor" class="cf-editor-shell" role="dialog" aria-label="Comment editor">',
      '  <div class="cf-editor-quote" id="cf-editor-quote"></div>',
      '  <textarea id="cf-editor-text" placeholder="your comment or question…" rows="3"></textarea>',
      '  <div class="cf-editor-actions">',
      '    <button id="cf-editor-cancel" class="cf-btn cf-btn-small">cancel</button>',
      '    <button id="cf-editor-save" class="cf-btn-primary cf-btn-small">add (⌘↵)</button>',
      '  </div>',
      '</div>',
      // tour bar
      '<div id="cf-tour-bar" class="cf-tour-bar">',
      '  <button id="cf-tour-prev" class="cf-btn cf-btn-small" title="Prev (←)">← prev</button>',
      '  <span id="cf-tour-label" class="cf-tour-label"></span>',
      '  <button id="cf-tour-next" class="cf-btn cf-btn-small" title="Next (→)">next →</button>',
      '  <button id="cf-tour-exit" class="cf-btn cf-btn-small" title="Exit (Esc)">exit</button>',
      '</div>',
      '<div id="cf-toast" class="cf-toast"></div>',
      // "Changes ready, reload to see" banner — persistent, top-center
      '<div id="cf-reload-banner" class="cf-reload-banner" role="status" aria-live="polite">',
      '  <span class="cf-reload-bell" aria-hidden="true">🔔</span>',
      '  <span id="cf-reload-msg" class="cf-reload-msg">Changes ready, reload to see</span>',
      '  <button id="cf-reload-now" class="cf-btn-primary cf-btn-small" title="Reload (R)">reload <span class="cf-kbd-hint">R</span></button>',
      '  <button id="cf-reload-pause" class="cf-btn cf-btn-small" title="Pause auto-reload">pause auto</button>',
      '</div>'
    ].join("");
    document.body.appendChild(root);

    // First-class general-feedback widget — a persistent compose box that lives
    // INLINE in the document flow (NOT a floating overlay) so you can talk to
    // the author WITHOUT selecting any text. Sends through the exact same path
    // as the panel batch (→ inbox.jsonl). Mount point preference: an explicit
    // #cf-whisper-mount, else the main content container, else <body>, so the
    // box appears as a block at the END of the document content.
    const whisperWrap = document.createElement("div");
    whisperWrap.innerHTML = [
      '<div id="cf-whisper" class="cf-whisper">',
      '  <div class="cf-whisper-head" id="cf-whisper-head">' + escapeHtml(whisperHeading()) + '</div>',
      '  <textarea id="cf-whisper-text" class="cf-whisper-text" rows="2" placeholder="Type a note — no need to select anything. ⌘↵ to queue."></textarea>',
      '  <div class="cf-whisper-actions">',
      '    <button id="cf-whisper-send" class="cf-btn-primary cf-btn-small" disabled>queue</button>',
      '  </div>',
      '</div>'
    ].join("");
    const whisper = whisperWrap.firstElementChild;
    // Opt-IN only: the inline compose box appears solely where a doc explicitly
    // places <div id="cf-whisper-mount">. With no explicit mount we inject
    // NOTHING — general feedback is always one click away on the "feedback"
    // launcher (→ panel → "+ general"), so the box never pops up unbidden and
    // there is nothing to dismiss. (Previously it auto-appended to main/.content/
    // body on every page, which read as a feedback pane popping up every time.)
    const whisperMount = document.getElementById("cf-whisper-mount");
    if (whisperMount) whisperMount.appendChild(whisper);
  }

  const $ = (id) => document.getElementById(id);

  // Acknowledge a captured comment WITHOUT taking the page over: the launcher
  // pulses and the badge pops (renderPending has already bumped the count), and
  // the panel stays DOWN. This used to call openPanel(), which covered the very
  // sentence the reader had just commented on — the acknowledgement obscured the
  // subject. Acknowledge in the corner; let them keep reading.
  function pulseLauncher() {
    const els = [$("cf-toggle"), $("cf-badge")];
    for (const el of els) {
      if (!el) continue;
      el.classList.remove("cf-captured");
      void el.offsetWidth;          // restart the animation on rapid repeat comments
      el.classList.add("cf-captured");
    }
    clearTimeout(pulseLauncher._timeout);
    pulseLauncher._timeout = setTimeout(() => {
      for (const el of els) if (el) el.classList.remove("cf-captured");
    }, 900);
  }

  function showToast(msg, ms = 2500) {
    const t = $("cf-toast");
    t.textContent = msg;
    t.classList.add("cf-visible");
    clearTimeout(t._timeout);
    t._timeout = setTimeout(() => t.classList.remove("cf-visible"), ms);
  }

  // ---------------- Text selection ----------------
  function onSelectionChange() {
    if (S.elementMode) { hideTextPopup(); return; }
    const sel = window.getSelection();
    if (!sel || sel.isCollapsed) { hideTextPopup(); return; }
    const txt = sel.toString().trim();
    if (txt.length < 2) { hideTextPopup(); return; }
    const node = sel.anchorNode;
    if (node && insideOurUI(node.nodeType === 3 ? node.parentElement : node)) {
      hideTextPopup();
      return;
    }
    showTextPopup(sel);
  }

  function showTextPopup(selection) {
    const popup = $("cf-selection-popup");
    const range = selection.getRangeAt(0);
    const rect = range.getBoundingClientRect();
    popup.style.top = (window.scrollY + rect.bottom + 6) + "px";
    popup.style.left = (window.scrollX + rect.left + rect.width / 2 - 50) + "px";
    popup.classList.add("cf-selection-popup", "cf-visible");
    // SNAPSHOT the relevant state immediately — don't rely on live selection later
    const anchorEl = findCommentableAncestor(range.startContainer);
    S.savedTextSelection = {
      range: range.cloneRange(),
      quote: selection.toString().trim(),
      anchor: anchorInfo(anchorEl),
    };
  }

  function hideTextPopup() {
    $("cf-selection-popup").classList.remove("cf-selection-popup", "cf-visible");
  }

  // ---------------- Element selection ----------------
  function toggleElementMode() {
    S.elementMode = !S.elementMode;
    document.body.classList.toggle("cf-elem-mode", S.elementMode);
    const btn = $("cf-elem-toggle");
    btn.classList.toggle("cf-active", S.elementMode);
    btn.textContent = S.elementMode ? "✓ element mode (on)" : "🎯 select element";
    if (!S.elementMode) {
      clearElementSelection();
      hideElemPopup();
    } else {
      hideTextPopup();
      showToast("Click anything (image, table, paragraph). Shift-click adds. Esc exits.", 3500);
    }
  }

  function clearElementSelection() {
    S.selectedElements.forEach(el => el.classList.remove("cf-elem-selected"));
    S.selectedElements = [];
    document.querySelectorAll(".cf-elem-hover").forEach(el => el.classList.remove("cf-elem-hover"));
  }

  function onElemMouseOver(e) {
    if (!S.elementMode) return;
    if (insideOurUI(e.target)) return;
    const el = findCommentableAncestor(e.target);
    document.querySelectorAll(".cf-elem-hover").forEach(x => x.classList.remove("cf-elem-hover"));
    if (el && !S.selectedElements.includes(el)) el.classList.add("cf-elem-hover");
  }

  function onElemMouseOut(e) {
    if (!S.elementMode) return;
    if (insideOurUI(e.target)) return;
    document.querySelectorAll(".cf-elem-hover").forEach(x => x.classList.remove("cf-elem-hover"));
  }

  function onElemClick(e) {
    if (!S.elementMode) return;
    if (insideOurUI(e.target)) return;
    const el = findCommentableAncestor(e.target);
    if (!el) return;
    e.preventDefault();
    e.stopPropagation();
    if (!e.shiftKey) {
      // single select: clear others
      S.selectedElements.forEach(x => { if (x !== el) x.classList.remove("cf-elem-selected"); });
      S.selectedElements = [];
    }
    const idx = S.selectedElements.indexOf(el);
    if (idx === -1) {
      S.selectedElements.push(el);
      el.classList.add("cf-elem-selected");
      el.classList.remove("cf-elem-hover");
    } else {
      S.selectedElements.splice(idx, 1);
      el.classList.remove("cf-elem-selected");
    }
    if (S.selectedElements.length > 0) {
      showElemPopup(S.selectedElements[S.selectedElements.length - 1]);
    } else {
      hideElemPopup();
    }
  }

  function showElemPopup(nearEl) {
    const popup = $("cf-elem-popup");
    const r = nearEl.getBoundingClientRect();
    popup.style.top = (window.scrollY + r.bottom + 6) + "px";
    popup.style.left = (window.scrollX + r.left + Math.min(r.width / 2, 120)) + "px";
    popup.classList.add("cf-selection-popup", "cf-visible");
  }
  function hideElemPopup() {
    $("cf-elem-popup").classList.remove("cf-selection-popup", "cf-visible");
  }

  // ---------------- Comment editor ----------------
  function openTextCommentEditor() {
    if (!S.savedTextSelection) return;
    const editor = $("cf-editor");
    const quoteEl = $("cf-editor-quote");
    quoteEl.classList.remove("cf-comment-general");
    quoteEl.textContent = '"' + S.savedTextSelection.quote + '"';
    editor._payload = {
      type: "selection",
      comment: "",
      quote: S.savedTextSelection.quote,
      anchor: S.savedTextSelection.anchor,
    };
    positionEditor(S.savedTextSelection.range.getBoundingClientRect());
    editor.classList.add("cf-editor", "cf-visible");
    hideTextPopup();
    setTimeout(() => $("cf-editor-text").focus(), 50);
  }

  function openElementCommentEditor() {
    if (S.selectedElements.length === 0) return;
    const editor = $("cf-editor");
    const quoteEl = $("cf-editor-quote");
    quoteEl.classList.remove("cf-comment-general");
    const elements = S.selectedElements.map(el => anchorInfo(el));
    // Build a compact summary for the quote display
    quoteEl.innerHTML = elements.map(e => `<div>${escapeHtml(e.tag)}${e.id ? "#" + escapeHtml(e.id) : ""}${e.cf_id ? " <span style='opacity:0.5'>(" + escapeHtml(e.cf_id) + ")</span>" : ""} — <span style="opacity:0.7">${escapeHtml(e.text_snippet.slice(0, 80))}${e.text_snippet.length > 80 ? "…" : ""}</span></div>`).join("");
    editor._payload = {
      type: "elements",
      comment: "",
      elements,
    };
    positionEditor(S.selectedElements[S.selectedElements.length - 1].getBoundingClientRect());
    editor.classList.add("cf-editor", "cf-visible");
    hideElemPopup();
    setTimeout(() => $("cf-editor-text").focus(), 50);
  }

  function openGeneralEditor() {
    const editor = $("cf-editor");
    const quoteEl = $("cf-editor-quote");
    quoteEl.classList.add("cf-comment-general");
    quoteEl.textContent = "General question";
    editor._payload = { type: "general", comment: "" };
    // The editor is position: fixed → viewport coords, NO scrollY
    const w = Math.min(320, Math.max(200, window.innerWidth - 24));
    editor.style.top = Math.max(12, window.innerHeight / 2 - 100) + "px";
    editor.style.left = Math.max(12, (window.innerWidth - w) / 2) + "px";
    editor.classList.add("cf-editor", "cf-visible");
    setTimeout(() => $("cf-editor-text").focus(), 50);
  }

  function positionEditor(rect) {
    // CRITICAL: .cf-editor is position:fixed → coords are VIEWPORT coords, no scroll offset.
    const editor = $("cf-editor");
    const width = Math.min(320, Math.max(200, window.innerWidth - 24));
    const estimatedHeight = 200;
    let top = rect.bottom + 12;
    // If that pushes the editor off the bottom, flip above the selection
    if (top + estimatedHeight > window.innerHeight - 12) {
      top = rect.top - estimatedHeight - 12;
    }
    top = Math.max(12, Math.min(top, window.innerHeight - estimatedHeight - 12));
    let left = rect.left + Math.min(rect.width / 2, 200) - width / 2;
    left = Math.max(12, Math.min(left, window.innerWidth - width - 12));
    editor.style.top = top + "px";
    editor.style.left = left + "px";
  }

  function closeEditor() {
    const editor = $("cf-editor");
    editor.classList.remove("cf-editor", "cf-visible");
    $("cf-editor-text").value = "";
    editor._payload = null;
    // If changes arrived while they were mid-comment, the auto-reload was held;
    // now that the editor is closed it can resume.
    scheduleAutoReload();
  }

  function saveEditorComment() {
    const editor = $("cf-editor");
    const text = $("cf-editor-text").value.trim();
    if (!text || !editor._payload) return;
    const payload = editor._payload;
    payload.id = "c-" + Date.now() + "-" + Math.random().toString(36).slice(2, 6);
    payload.comment = text;
    payload.created_at = new Date().toISOString();
    S.pending.push(payload);
    saveLS();
    renderPending();
    closeEditor();
    // Exit element mode after committing (less surprising than staying in)
    if (payload.type === "elements") {
      clearElementSelection();
      if (S.elementMode) toggleElementMode();
    } else if (payload.type === "selection") {
      window.getSelection().removeAllRanges();
      S.savedTextSelection = null;
    }
    pulseLauncher();
    showToast("comment added");
  }

  // ---------------- Pending list ----------------
  // The set of OUR comment ids that history.json has answered — a comment is
  // answered the moment any history change names it in `in_response_to`. Lets a
  // partial reply show per-comment status instead of clearing the whole banner.
  function answeredIds() {
    const ids = new Set();
    for (const batch of (S.history || [])) {
      for (const ch of (batch.changes || [])) {
        for (const id of (ch.in_response_to || [])) ids.add(id);
      }
    }
    return ids;
  }

  // Ids a change deliberately DECLINED — considered and not acted on. A change
  // says so with disposition:"declined". Kept distinct from a plain answer so
  // "we thought about it and said no" doesn't read to the reader as "ignored" —
  // declined-with-a-reason is the state that keeps a reader trusting the loop.
  function declinedIds() {
    const ids = new Set();
    for (const batch of (S.history || [])) {
      for (const ch of (batch.changes || [])) {
        if (ch.disposition === "declined") {
          for (const id of (ch.in_response_to || [])) ids.add(id);
        }
      }
    }
    return ids;
  }

  // Three-state disposition for one comment id: "declined" | "answered" | "pending".
  function dispositionOf(id) {
    if (declinedIds().has(id)) return "declined";
    if (answeredIds().has(id)) return "answered";
    return "pending";
  }

  // One per-comment status chip: ✓ answered (green), ✗ declined (dim red), or
  // ⏳ awaiting (amber). Accepts a disposition string OR a legacy boolean.
  function answerChip(state) {
    if (state === true) state = "answered";
    if (state === false) state = "pending";
    if (state === "declined")
      return '<span style="flex:none;font-size:11px;font-weight:700;color:#a13a3a;background:rgba(239,68,68,.12);border:1px solid rgba(239,68,68,.4);border-radius:99px;padding:1px 7px">✗ declined</span>';
    if (state === "answered")
      return '<span style="flex:none;font-size:11px;font-weight:700;color:#1f7d4d;background:rgba(52,211,153,.16);border:1px solid rgba(52,211,153,.4);border-radius:99px;padding:1px 7px">✓ answered</span>';
    return '<span style="flex:none;font-size:11px;font-weight:700;color:#9a7b1a;background:rgba(251,191,36,.14);border:1px solid rgba(251,191,36,.4);border-radius:99px;padding:1px 7px">⏳ awaiting</span>';
  }

  function renderPending() {
    const list = $("cf-pending-list");
    list.innerHTML = "";

    const awaiting = getAwaitingComments();
    const showBanner = awaiting.length > 0 || !!S.lastSubmittedBatch;
    if (showBanner) {
      const banner = document.createElement("div");
      const live = watcherAlive();
      banner.className = "cf-processing-banner" + (S.isBatchStale && !live ? " cf-processing-stale" : "");
      const n = awaiting.length > 0
        ? awaiting.length
        : (S.lastSubmittedBatch ? S.lastSubmittedBatch.comment_ids.length : 0);
      const itemWord = n === 1 ? "item" : "items";
      const inboxIdx = buildInboxIndex();
      const submittedAt = awaiting.length > 0
        ? (awaiting[0]._submitted_at || commentTimestamp(awaiting[0], inboxIdx))
        : (S.lastSubmittedBatch && S.lastSubmittedBatch.submitted_at);
      const submittedAgo = submittedAt ? relTime(submittedAt) : "just now";
      const delivery = activeDeliveryFor(awaiting);
      const sum = deliverySummary(delivery);

      if (sum) {
        const row = document.createElement("div");
        row.className = "cf-processing-row";
        const icon = document.createElement("div");
        if (sum.isWarn || (S.isBatchStale && !live)) {
          icon.className = "cf-stale-icon";
          icon.textContent = "⚠";
        } else {
          icon.className = live ? "cf-pulse" : "cf-out-dot";
        }
        icon.setAttribute("aria-hidden", "true");
        row.appendChild(icon);

        const body = document.createElement("div");
        body.className = "cf-processing-body";
        const strong = document.createElement("strong");
        strong.textContent = (S.isBatchStale && !live)
          ? `Still waiting (${n} ${itemWord})`
          : `${n} ${itemWord} submitted`;
        const meta = document.createElement("span");
        meta.className = "cf-processing-meta";
        meta.textContent = `${live ? "agent watching · " : ""}submitted ${submittedAgo}`;
        body.appendChild(strong);
        body.appendChild(meta);
        row.appendChild(body);
        banner.appendChild(row);

        const receiptNode = buildDeliveryReceiptNode(delivery, submittedAt);
        if (receiptNode) banner.appendChild(receiptNode);

        const actions = document.createElement("div");
        actions.className = "cf-processing-actions";
        const viewBtn = document.createElement("button");
        viewBtn.type = "button";
        viewBtn.className = "cf-btn cf-btn-small cf-view-history-btn";
        viewBtn.textContent = "View in History →";
        actions.appendChild(viewBtn);
        if (S.isBatchStale && !live) {
          const disBtn = document.createElement("button");
          disBtn.type = "button";
          disBtn.className = "cf-btn cf-btn-small";
          disBtn.id = "cf-dismiss-stale";
          disBtn.textContent = "dismiss";
          const waitBtn = document.createElement("button");
          waitBtn.type = "button";
          waitBtn.className = "cf-btn cf-btn-small";
          waitBtn.id = "cf-keep-waiting";
          waitBtn.textContent = "keep waiting";
          actions.appendChild(disBtn);
          actions.appendChild(waitBtn);
        }
        banner.appendChild(actions);
      } else if (S.isBatchStale && !live) {
        banner.innerHTML = `
          <div class="cf-processing-row">
            <div class="cf-stale-icon" aria-hidden="true">⚠</div>
            <div class="cf-processing-body">
              <strong>Still waiting — ${n} ${itemWord} out for feedback</strong>
              <span class="cf-processing-meta">submitted ${escapeHtml(submittedAgo)}</span>
            </div>
          </div>
          <div class="cf-processing-status">
            Saved in <code>feedback/inbox.jsonl</code>, no agent heartbeat detected yet. Open History to track or ask your agent to process pending feedback.
          </div>
          <div class="cf-processing-actions">
            <button type="button" class="cf-btn cf-btn-small cf-view-history-btn">View in History →</button>
            <button type="button" class="cf-btn cf-btn-small" id="cf-dismiss-stale">dismiss</button>
            <button type="button" class="cf-btn cf-btn-small" id="cf-keep-waiting">keep waiting</button>
          </div>
        `;
      } else {
        banner.innerHTML = `
          <div class="cf-processing-row">
            <div class="${live ? "cf-pulse" : "cf-out-dot"}" aria-hidden="true"></div>
            <div class="cf-processing-body">
              <strong>${n} ${itemWord} out for feedback</strong>
              <span class="cf-processing-meta">${live ? "agent watching · " : ""}submitted ${escapeHtml(submittedAgo)}</span>
            </div>
          </div>
          <div class="cf-processing-actions">
            <button type="button" class="cf-btn cf-btn-small cf-view-history-btn">View in History →</button>
          </div>
        `;
      }
      const viewBtn = banner.querySelector(".cf-view-history-btn");
      if (viewBtn) viewBtn.addEventListener("click", () => setActiveTab("history"));
      list.appendChild(banner);
      if (S.isBatchStale && !live) {
        const dis = document.getElementById("cf-dismiss-stale");
        const wait = document.getElementById("cf-keep-waiting");
        if (dis) dis.addEventListener("click", () => {
          S.lastSubmittedBatch = null;
          S.isBatchStale = false;
          if (S.staleTimer) { clearTimeout(S.staleTimer); S.staleTimer = null; }
          saveLS();
          syncTitle();
          renderPending();
        });
        if (wait) wait.addEventListener("click", () => {
          S.isBatchStale = false;
          armStaleTimer();
          renderPending();
          renderHistory();
        });
      }
    }

    S.pending.forEach((c) => {
      const item = document.createElement("div");
      item.className = "cf-comment-item";
      const quote = document.createElement("div");
      quote.className = "cf-comment-quote";
      if (c.type === "general") {
        quote.classList.add("cf-comment-general");
        quote.textContent = "general question";
      } else if (c.type === "elements") {
        quote.innerHTML = c.elements.map(e =>
          `<div>${escapeHtml(e.tag)}${e.id ? "#" + escapeHtml(e.id) : ""} — <span style="opacity:0.7">${escapeHtml(e.text_snippet.slice(0, 60))}${e.text_snippet.length > 60 ? "…" : ""}</span></div>`
        ).join("");
      } else if (c.type === "control") {
        quote.classList.add("cf-comment-control");
        const picked = Array.isArray(c.label) ? c.label.join(", ") : c.label;
        quote.innerHTML =
          `<div style="opacity:0.7">${escapeHtml(c.prompt || c.field || "answer")}</div>` +
          `<div>▸ ${escapeHtml(picked || "(no selection)")}</div>`;
      } else {
        quote.textContent = '"' + (c.quote || "") + '"';
      }
      const body = document.createElement("div");
      body.className = "cf-comment-body";
      body.textContent = c.comment;
      const meta = document.createElement("div");
      meta.className = "cf-comment-meta";
      const ts = document.createElement("span");
      ts.textContent = relTime(c.created_at);
      const del = document.createElement("button");
      del.className = "cf-comment-delete";
      del.textContent = "remove";
      del.addEventListener("click", () => {
        S.pending = S.pending.filter((x) => x.id !== c.id);
        saveLS();
        renderPending();
      });
      meta.appendChild(ts);
      meta.appendChild(del);
      item.appendChild(quote);
      item.appendChild(body);
      item.appendChild(meta);
      list.appendChild(item);
    });
    $("cf-submit").disabled = S.pending.length === 0;
    updateBadge();
  }

  function escapeHtml(s) {
    return String(s == null ? "" : s)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function relTime(iso) {
    const d = new Date(iso);
    const diff = (Date.now() - d.getTime()) / 1000;
    if (diff < 60) return "just now";
    if (diff < 3600) return Math.floor(diff / 60) + "m ago";
    return d.toLocaleTimeString();
  }

  function updateBadge() {
    const badge = $("cf-badge");
    // Badge counts only pending comments. Once submitted, the History tab
    // awaiting badge + processing banner carry the in-flight state.
    if (badge) badge.textContent = S.pending.length > 0 ? String(S.pending.length) : "";
    const awaitingBadge = $("cf-awaiting-badge");
    if (awaitingBadge) {
      const awaitingCount = getAwaitingComments().length;
      awaitingBadge.textContent = awaitingCount > 0 ? String(awaitingCount) : "";
    }
  }

  // ---------------- Submit batch ----------------
  // Arm the "nobody picked this up" warning. Restarted on every submit.
  function armStaleTimer() {
    if (S.staleTimer) clearTimeout(S.staleTimer);
    S.staleTimer = setTimeout(() => {
      if ((S.lastSubmittedBatch || getAwaitingComments().length > 0) && !lastBatchProcessed() && !watcherAlive()) {
        S.isBatchStale = true;
        renderPending();
        renderHistory();
      }
    }, STALE_AFTER_MS);
  }

  // The ONE network path to the inbox. Both the panel batch and the first-class
  // whisper widget POST through here → FEEDBACK_URL → feedback/inbox.jsonl.
  // There is deliberately no second inbox or parallel endpoint.
  async function sendComments(snapshot) {
    const commentIds = snapshot.map(c => c.id);
    // Stamp the reader's chosen name onto each comment (if set, and not already
    // stamped). Carried verbatim through the inbox into history.json, where the
    // History thread shows it in place of "you". No name → field stays absent.
    if (S.author) snapshot.forEach((c) => { if (!c.author) c.author = S.author; });
    const batch = {
      submitted_at: new Date().toISOString(),
      page_url: location.pathname,
      author: S.author || undefined,
      comments: snapshot,
    };
    const resp = await fetch(FEEDBACK_URL, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(batch),
    });
    if (!resp.ok) {
      let body = "";
      try { body = await resp.text(); } catch (_) {}
      const msg = resp.status === 403
        ? "Session token expired (server restarted) — copy your note & reload tab to send"
        : ("server returned " + resp.status);
      const err = new Error(msg);
      err.status = resp.status;
      err.body = body;
      throw err;
    }
    let respData = null;
    try { respData = await resp.json(); } catch (_) {}
    const delivery = (respData && respData.delivery && typeof respData.delivery === "object")
      ? respData.delivery
      : null;
    S.submittedBatches.push({
      submitted_at: batch.submitted_at,
      comments: snapshot,
      delivery: delivery,
    });
    S.lastSubmittedBatch = {
      comment_ids: commentIds,
      submitted_at: batch.submitted_at,
      pending_snapshot: snapshot,
      delivery: delivery,
    };
    S.lastDelivery = delivery;
    S.isBatchStale = false;
    armStaleTimer();
    return { batch, delivery };
  }

  async function submitBatch() {
    if (!S.pending.length) return;
    const snapshot = S.pending.slice();
    try {
      const res = await sendComments(snapshot);
      S.pending = [];
      saveLS();
      syncTitle();
      renderPending();
      renderHistory();
      setActiveTab("history");
      const histList = $("cf-history-list");
      if (histList) histList.scrollTop = 0;
      const sum = deliverySummary(res && res.delivery);
      showToast(formatDeliveryToast(res && res.delivery), (sum && sum.isWarn) ? 6500 : 4000);
    } catch (e) {
      console.error(e);
      if (e && e.status === 403) {
        renderPending();
        openPanel();
        setActiveTab("pending");
        const ta = $("cf-whisper-text");
        if (ta && ta.value.trim() === "") {
          const draft = snapshot
            .map((c) => String((c && (c.comment || c.note)) || "").trim())
            .filter(Boolean)
            .join("\n\n");
          if (draft) {
            ta.value = draft;
            syncWhisperSendState();
          }
        }
        showToast(e.message, 12000);
        return;
      }
      showToast("failed to send: " + e.message, 4500);
    }
  }

  // ---------------- First-class whisper widget ----------------
  async function sendWhisper() {
    const ta = $("cf-whisper-text");
    if (!ta) return;
    const text = ta.value.trim();
    if (!text) return;
    const comment = {
      type: "general",
      comment: text,
      id: "c-" + Date.now() + "-" + Math.random().toString(36).slice(2, 6),
      created_at: new Date().toISOString(),
    };
    const btn = $("cf-whisper-send");
    if (btn) btn.disabled = true;
    // Queue onto the SAME pending→inbox path as selections and controls — one
    // submit-batch sends everything together. (A whisper used to POST instantly,
    // bypassing the batch; that surprised the reader and split the conversation.)
    const alreadyQueued = S.pending.some(
      (c) => c && c.type === "general" && String(c.comment || "").trim() === text
    );
    if (!alreadyQueued) {
      S.pending.push(comment);
    }
    ta.value = "";
    saveLS();
    renderPending();
    openPanel();
    setActiveTab("pending");
    showToast(
      alreadyQueued ? "already in pending queue ✨" : "queued — submit batch to send ✨",
      2800
    );
    // Box is empty again — a held auto-reload can resume.
    scheduleAutoReload();
    // re-disable until the box has text again
    if (btn) btn.disabled = ta.value.trim().length === 0;
  }

  function syncWhisperSendState() {
    const ta = $("cf-whisper-text");
    const btn = $("cf-whisper-send");
    if (ta && btn) btn.disabled = ta.value.trim().length === 0;
  }

  // ---------------- Title sync ----------------
  // The tab title reflects what state the batch is in, so the user can tell
  // at a glance from another tab. Precedence (highest first):
  //   🔔  changes ready (pendingReload active)
  //   ⏳  agent is processing a submitted batch
  //   (no prefix) — idle
  function syncTitle() {
    if (!S.originalTitle) return;
    let prefix = "";
    if (S.pendingReload) prefix = "🔔 ";
    else if (getAwaitingComments().length > 0 || S.lastSubmittedBatch) prefix = "⏳ ";
    document.title = prefix + S.originalTitle;
  }

  // ---------------- Pending-reload state ----------------
  function setPendingReload(addCount) {
    S.pendingReloadCount += addCount;
    const n = S.pendingReloadCount;
    const msg = `${n} change${n === 1 ? "" : "s"} ready, reload to see`;
    $("cf-reload-msg").textContent = msg;
    $("cf-reload-banner").classList.add("cf-visible");
    if (!S.pendingReload) {
      S.pendingReload = true;
      if (!S.originalTitle) S.originalTitle = document.title;
    }
    syncTitle();
    scheduleAutoReload();
  }

  // The doc AUTHOR regenerated the page (new index.html / source.json). That's
  // a different signal from a feedback change, so it doesn't inflate the
  // "N changes ready" count — but it feeds the SAME cancelable auto-reload path
  // (and honors the same pause / unsent-work guards via scheduleAutoReload).
  function triggerContentReload() {
    if (S.pendingReload) { scheduleAutoReload(); return; }
    S.pendingReload = true;
    if (!S.originalTitle) S.originalTitle = document.title;
    $("cf-reload-msg").textContent = "document updated, reloading…";
    $("cf-reload-banner").classList.add("cf-visible");
    syncTitle();
    scheduleAutoReload();
  }

  // Don't yank a reader who's mid-thought: an open editor or unsent whisper text
  // means we hold off the auto-reload (the banner + R still work). Pending
  // comments survive the reload via localStorage, so they don't block it.
  function hasUnsentWork() {
    const ed = $("cf-editor");
    if (ed && ed.classList.contains("cf-visible")) return true;
    const w = $("cf-whisper-text");
    if (w && w.value.trim()) return true;
    return false;
  }

  function scheduleAutoReload() {
    if (!S.pendingReload) return;
    if (S.autoReloadPaused) return;
    if (hasUnsentWork()) return;
    if (S.autoReloadTimer) return;   // already counting down
    showToast("updating…", AUTO_RELOAD_DELAY_MS + 600);
    S.autoReloadTimer = setTimeout(() => {
      S.autoReloadTimer = null;
      // Re-check at fire time — the reader may have started typing in the window.
      if (S.autoReloadPaused || hasUnsentWork()) return;
      doReload();
    }, AUTO_RELOAD_DELAY_MS);
  }

  function cancelAutoReload() {
    if (S.autoReloadTimer) { clearTimeout(S.autoReloadTimer); S.autoReloadTimer = null; }
  }

  function toggleAutoReloadPause() {
    S.autoReloadPaused = !S.autoReloadPaused;
    const btn = $("cf-reload-pause");
    if (btn) btn.textContent = S.autoReloadPaused ? "resume auto" : "pause auto";
    if (S.autoReloadPaused) {
      cancelAutoReload();
      showToast("auto-reload paused — press R when ready", 2500);
    } else {
      showToast("auto-reload on", 1500);
      scheduleAutoReload();
    }
  }

  function doReload() {
    if (!S.pendingReload) return;
    sessionStorage.setItem("cf-scroll-y", String(window.scrollY));
    sessionStorage.setItem("cf-auto-tour", "1");
    // Restore the title before unload so the OS tab-list briefly sees the
    // clean version (mostly cosmetic; the new page sets its own title anyway).
    if (S.originalTitle) document.title = S.originalTitle;
    location.reload();
  }

  function lastBatchProcessed() {
    if (!S.lastSubmittedBatch && S.submittedBatches.length === 0) return true;
    const answered = answeredIds();
    // Processed only when EVERY submitted comment has a response. A PARTIAL
    // reply keeps the awaiting items visible until all are answered.
    if (S.submittedBatches.length > 0) {
      for (const b of S.submittedBatches) {
        for (const c of (b.comments || [])) {
          if (c && c.id && !answered.has(c.id)) return false;
        }
      }
      return true;
    }
    for (const id of S.lastSubmittedBatch.comment_ids) {
      if (!answered.has(id)) return false;
    }
    return true;
  }

  // ---------------- Inbox / History / polling ----------------
  function parseInboxResponse(text) {
    if (!text) return [];
    const trimmed = String(text).trim();
    if (!trimmed) return [];
    try {
      const parsed = JSON.parse(trimmed);
      if (parsed && Array.isArray(parsed.entries)) return parsed.entries;
      if (Array.isArray(parsed)) return parsed;
      if (parsed && typeof parsed === "object") return [parsed];
    } catch (_) {
      // Multi-line JSONL falls through to line-by-line parsing.
    }
    const entries = [];
    for (const rawLine of trimmed.split(/\r?\n/)) {
      const line = rawLine.trim();
      if (!line) continue;
      try {
        const obj = JSON.parse(line);
        if (obj && typeof obj === "object") entries.push(obj);
      } catch (_) {
        // Ignore empty or malformed lines.
      }
    }
    return entries;
  }

  function adoptLatestDelivery(candidate) {
    if (!candidate || typeof candidate !== "object") return false;
    const candMs = parseEpochMs(candidate.sent_at);
    const curMs = S.lastDelivery ? parseEpochMs(S.lastDelivery.sent_at) : 0;
    if (!S.lastDelivery || candMs >= curMs) {
      S.lastDelivery = candidate;
      return true;
    }
    return false;
  }

  async function fetchInfo() {
    if (!INFO_URL) return;
    try {
      const resp = await fetch(INFO_URL + (INFO_URL.indexOf("?") >= 0 ? "&t=" : "?t=") + Date.now());
      if (!resp.ok) return;
      const text = await resp.text();
      if (text === S.lastInfoString) return;
      const info = JSON.parse(text);
      if (!info || typeof info !== "object") return;
      S.lastInfoString = text;
      S.docInfo = info;
      renderRecipientPill();
      const ld = (info.last_delivery && typeof info.last_delivery === "object")
        ? info.last_delivery
        : ((info.delivery && typeof info.delivery === "object") ? info.delivery : null);
      if (ld && adoptLatestDelivery(ld)) {
        saveLS();
        renderPending();
        renderHistory();
      }
    } catch (e) { /* network glitch or standalone static file */ }
  }

  async function fetchInbox() {
    if (!INBOX_URL || S.inboxUnavailable) return;
    try {
      const resp = await fetch(INBOX_URL + "?t=" + Date.now());
      if (resp.status === 404 || resp.status === 405) {
        S.inboxUnavailable = true;
        return;
      }
      if (!resp.ok) return;
      const text = await resp.text();
      if (text === S.lastInboxString) return;
      S.lastInboxString = text;
      S.inboxEntries = parseInboxResponse(text);
      for (let i = S.inboxEntries.length - 1; i >= 0; i--) {
        const entry = S.inboxEntries[i];
        if (entry && entry.delivery && typeof entry.delivery === "object") {
          if (adoptLatestDelivery(entry.delivery)) saveLS();
          break;
        }
      }
      renderHistory();
      renderPending();
      updateBadge();
      syncTitle();
    } catch (e) { /* network glitch */ }
  }

  async function fetchHistory() {
    try {
      const resp = await fetch(HISTORY_URL + "?t=" + Date.now());
      if (!resp.ok) return;
      const text = await resp.text();
      if (text === S.lastHistoryString) return;
      S.lastHistoryString = text;
      // history.json changed → an agent is alive and writing. Push the stale
      // warning back so users don't see "no agent picked this up" while the
      // agent is actively working (just slower than the raw timeout).
      if ((S.lastSubmittedBatch || getAwaitingComments().length > 0) && !S.isBatchStale) {
        armStaleTimer();
      }
      const parsed = JSON.parse(text);
      S.history = Array.isArray(parsed) ? parsed : [];
      onHistoryUpdated();
    } catch (e) { /* network glitch */ }
  }

  async function fetchWatcher() {
    try {
      const resp = await fetch(WATCHER_URL + "?t=" + Date.now());
      if (!resp.ok) { S.watcherBeat = null; renderPresence(); return; }
      const b = await resp.json();
      S.watcherBeat = (b && typeof b.ts === "number") ? b : null;
    } catch (e) {
      S.watcherBeat = null;   // no file / not served → no presence claimed
    }
    // A live agent means the "nobody's watching" alarm should never fire.
    if (watcherAlive() && S.isBatchStale) {
      S.isBatchStale = false;
      renderPending();
      renderHistory();
    }
    renderPresence();
  }

  // Poll the page's own version header (ETag, X-StdDoc-Content-Sha, or Last-Modified).
  // A HEAD is cheap and the dev server strips the "?t=" query before stat-ing
  // the file, so the cache-buster is safe. The first probe records the baseline;
  // any later change means the board was regenerated → reuse the cancelable
  // auto-reload path.
  async function fetchPageVersion() {
    try {
      const resp = await fetch(PAGE_VERSION_URL + "?t=" + Date.now(), { method: "HEAD" });
      if (!resp.ok) return;
      const ver = resp.headers.get("ETag") || resp.headers.get("X-StdDoc-Content-Sha") || resp.headers.get("Last-Modified");
      if (!ver) return;   // server doesn't expose it → never fire (no false reloads)
      if (S.lastPageModified === null) { S.lastPageModified = ver; return; }
      if (ver !== S.lastPageModified) {
        S.lastPageModified = ver;
        triggerContentReload();
      }
    } catch (e) { /* network glitch */ }
  }

  // Paint the presence dot on the floating button + reflect it in any open panel.
  function renderPresence() {
    const alive = watcherAlive();
    const changed = S.lastWatcherAlive !== alive;
    S.lastWatcherAlive = alive;
    const fab = $("cf-toggle");
    if (fab) fab.classList.toggle("cf-present", alive);
    // If items are in flight, the banner/header copy depends on presence.
    const hasAwaiting = getAwaitingComments().length > 0;
    if (S.lastSubmittedBatch || hasAwaiting) renderPending();
    if (changed && hasAwaiting) renderHistory();
  }

  function onHistoryUpdated() {
    const answered = answeredIds();
    S.submittedBatches = (S.submittedBatches || [])
      .map((b) => ({
        submitted_at: b.submitted_at,
        comments: (b.comments || []).filter((c) => c && c.id && !answered.has(c.id)),
        delivery: b.delivery || null,
      }))
      .filter((b) => b.comments.length > 0);
    if (S.submittedBatches.length > 0) {
      const latest = S.submittedBatches[S.submittedBatches.length - 1];
      S.lastSubmittedBatch = {
        comment_ids: latest.comments.map((c) => c.id),
        submitted_at: latest.submitted_at,
        pending_snapshot: latest.comments,
        delivery: latest.delivery || S.lastDelivery || null,
      };
    } else {
      S.lastSubmittedBatch = null;
      S.isBatchStale = false;
      if (S.staleTimer) { clearTimeout(S.staleTimer); S.staleTimer = null; }
    }
    saveLS();
    renderHistory();
    renderPending();
    updateBadge();
    syncTitle();

    // Identify genuinely-new changes (arrived since the previous poll).
    const all = flattenChanges();
    const trulyNew = all.filter(ch => !S.knownChangeIds.has(ch.id));
    S.knownChangeIds = new Set(all.map(ch => ch.id));

    if (S.isFirstHistoryFetch) {
      // First fetch on page load — establish baseline silently. No toast,
      // no reload. Any changes already in history are already on the page.
      S.isFirstHistoryFetch = false;
      // If we just reloaded in response to a "Changes ready" banner, verify
      // the expected anchors actually materialized. Any still missing means
      // the agent's history.json doesn't match the HTML — surface that loudly
      // instead of letting the user trigger reload after reload.
      const expected = sessionStorage.getItem("cf-last-reload-anchors");
      if (expected) {
        sessionStorage.removeItem("cf-last-reload-anchors");
        const stillMissing = expected.split("|").filter(a => a && !findAnchorNode(a));
        if (stillMissing.length > 0) {
          console.error("[cf] anchor still missing after reload:", stillMissing);
          showToast(`⚠ anchor${stillMissing.length === 1 ? "" : "s"} not found: ${stillMissing.join(", ")}. Likely a typo in history.json or the HTML.`, 10000);
        }
      }
      return;
    }
    if (trulyNew.length === 0) {
      syncTitle();
      return;
    }
    // Only changes on THIS page warrant reloading THIS page. In a multi-page
    // (data-derived) doc, a new change on another node still appears in the
    // History thread — it just shouldn't nag this page to reload.
    const trulyNewHere = trulyNew.filter(changeIsHere);
    if (trulyNewHere.length === 0) {
      syncTitle();
      return;
    }

    // Live update — content arrived while the page was open. The user has
    // likely switched tabs, so surface a 🔔 + persistent banner instead of
    // hijacking the page with an auto-reload. Stash the expected anchors so
    // the post-reload first-fetch can detect a stale history.json.
    const missing = trulyNewHere.filter(ch => !findAnchorNode(ch.anchor || ch.id));
    if (missing.length > 0) {
      const missingIds = missing.map(ch => ch.anchor || ch.id).sort().join("|");
      sessionStorage.setItem("cf-last-reload-anchors", missingIds);
    } else {
      sessionStorage.removeItem("cf-last-reload-anchors");
    }
    setPendingReload(trulyNewHere.length);
  }

  function flattenChanges() {
    const out = [];
    for (const b of S.history) {
      for (const ch of (b.changes || [])) {
        out.push(Object.assign({ batch_id: b.batch_id, batch_ts: b.timestamp, comments: b.comments || [] }, ch));
      }
    }
    return out;
  }

  function findAnchorNode(anchor) {
    // Resolve a change anchor by, in order of preference:
    //   1. a responder-placed data-cf-change (may carry several, ~= word match);
    //   2. a renderer-stable data-cf-anchor (e.g. "n=the-binary§1") — these are
    //      content-addressed and regenerate identically on every re-bake, so a
    //      walkthrough survives `stddoc publish` re-running (PRD P0-1);
    //   3. a fragment-safe element id (e.g. "cf-the-binary-s1").
    const esc = CSS.escape(anchor);
    return (
      document.querySelector(`[data-cf-change~="${esc}"]`) ||
      document.querySelector(`[data-cf-anchor="${esc}"]`) ||
      (/^[A-Za-z][\w-]*$/.test(anchor) ? document.getElementById(anchor) : null)
    );
  }

  // ---- Multi-page awareness ----------------------------------------------
  // A data-derived (std-doc v2) doc is MANY pages sharing one feedback dir, so
  // a change's anchor may live on a different page than the one you're viewing.
  // Resolve mount-relative paths while preserving subdirectory segments so
  // "sub/index.html" stays distinct from "index.html" and links resolve under
  // _mountPrefix (e.g. /d/<slug>/sub/guide.html).
  function docRelPath(p) {
    if (!p) return "";
    let s = String(p).split("?")[0].split("#")[0].trim();
    if (!s) return "";
    if (_mountPrefix) {
      if (s === _mountPrefix || s === _mountPrefix + "/") {
        s = "";
      } else if (s.startsWith(_mountPrefix + "/")) {
        s = s.slice(_mountPrefix.length + 1);
      }
    }
    s = s.replace(/^\/+/, "").replace(/^(\.\/)+/, "");
    if (!s) return "index.html";
    if (s.endsWith("/")) return s + "index.html";
    return s;
  }
  function currentPage() { return docRelPath((window.location && window.location.pathname) || "/") || "index.html"; }
  function changePage(ch) { return ch && ch.page ? docRelPath(ch.page) : ""; }
  function changeIsHere(ch) {
    const cp = changePage(ch);
    return !cp || cp === currentPage();
  }

  function formatHistoryTime(raw) {
    if (!raw) return null;
    const s = String(raw).trim();
    if (!s) return null;
    if (/^\d{4}-\d{2}-\d{2}$/.test(s)) {
      return { label: s, datetime: s, title: s };
    }
    const d = new Date(s);
    if (Number.isNaN(d.getTime())) {
      const clean = s.replace("T", " ").replace(/\.\d+Z?$/, "").replace(/Z$/, "");
      return { label: clean, datetime: s, title: s };
    }
    const pad2 = (n) => String(n).padStart(2, "0");
    const label = `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
    return {
      label,
      datetime: d.toISOString(),
      title: d.toLocaleString(),
    };
  }

  function mergeCommentFields(prev, next) {
    const merged = prev ? Object.assign({}, prev) : {};
    for (const [k, v] of Object.entries(next || {})) {
      if (v !== undefined && v !== null && v !== "") merged[k] = v;
    }
    return merged;
  }

  function buildInboxIndex() {
    const idx = new Map();
    const ingest = (batch) => {
      if (!batch || typeof batch !== "object") return;
      const list = Array.isArray(batch.comments) ? batch.comments : (batch.id ? [batch] : []);
      for (const c of list) {
        if (!c || !c.id) continue;
        const prev = idx.get(c.id);
        idx.set(c.id, {
          comment: mergeCommentFields(prev && prev.comment, c),
          submitted_at: batch.submitted_at || (prev && prev.submitted_at) || null,
          received_iso: batch.received_iso || (prev && prev.received_iso) || null,
        });
      }
    };
    for (const entry of (S.inboxEntries || [])) ingest(entry);
    for (const batch of (S.submittedBatches || [])) ingest(batch);
    return idx;
  }

  function commentTimestamp(c, inboxIdx) {
    if (!c) return null;
    const inboxRec = (inboxIdx && c.id) ? inboxIdx.get(c.id) : null;
    if (c.created_at) return c.created_at;
    if (inboxRec && inboxRec.comment && inboxRec.comment.created_at) return inboxRec.comment.created_at;
    const direct = c.timestamp || c.ts || c.submitted_at;
    if (direct) return direct;
    if (inboxRec && (inboxRec.submitted_at || inboxRec.received_iso)) {
      return inboxRec.submitted_at || inboxRec.received_iso;
    }
    if (typeof c.id === "string") {
      const m = /^c-(\d{13})(?:-|$)/.exec(c.id);
      if (m) {
        const ms = Number(m[1]);
        if (ms >= 1577836800000 && ms <= 4102444800000) {
          return new Date(ms).toISOString();
        }
      }
    }
    return null;
  }

  function appendBubbleWho(container, authorLabel, rawTs, trailingEl) {
    const who = document.createElement("div");
    who.className = "cf-bubble-who";
    const main = document.createElement("span");
    main.className = "cf-bubble-who-main";
    const author = document.createElement("span");
    author.className = "cf-bubble-author";
    author.textContent = authorLabel;
    main.appendChild(author);
    const ft = formatHistoryTime(rawTs);
    if (ft) {
      main.appendChild(document.createTextNode(" · "));
      const timeEl = document.createElement("time");
      timeEl.className = "cf-bubble-time";
      timeEl.setAttribute("datetime", ft.datetime);
      if (ft.title) timeEl.title = ft.title;
      timeEl.textContent = ft.label;
      main.appendChild(timeEl);
    }
    who.appendChild(main);
    if (trailingEl) who.appendChild(trailingEl);
    container.appendChild(who);
    return who;
  }

  function parseEpochMs(raw) {
    if (!raw) return 0;
    const t = Date.parse(raw);
    return Number.isNaN(t) ? 0 : t;
  }

  function getAwaitingComments() {
    const answered = answeredIds();
    const byId = new Map();
    let order = 0;
    const ingest = (batch) => {
      if (!batch || typeof batch !== "object") return;
      const list = Array.isArray(batch.comments) ? batch.comments : (batch.id ? [batch] : []);
      for (const c of list) {
        if (!c || !c.id || answered.has(c.id)) continue;
        const prev = byId.get(c.id);
        const merged = mergeCommentFields(prev, c);
        merged._submitted_at = batch.submitted_at || batch.received_iso || merged._submitted_at || merged.created_at || null;
        merged._order = ++order;
        byId.set(c.id, merged);
      }
    };
    for (const entry of (S.inboxEntries || [])) ingest(entry);
    for (const batch of (S.submittedBatches || [])) ingest(batch);

    const inboxIdx = buildInboxIndex();
    const out = Array.from(byId.values());
    out.sort((a, b) => {
      const aBatch = parseEpochMs(a._submitted_at) || parseEpochMs(commentTimestamp(a, inboxIdx));
      const bBatch = parseEpochMs(b._submitted_at) || parseEpochMs(commentTimestamp(b, inboxIdx));
      if (bBatch !== aBatch) return bBatch - aBatch;
      const aTs = parseEpochMs(commentTimestamp(a, inboxIdx));
      const bTs = parseEpochMs(commentTimestamp(b, inboxIdx));
      if (bTs !== aTs) return bTs - aTs;
      return (b._order || 0) - (a._order || 0);
    });
    return out;
  }

  function renderBubbleText(c) {
    if (c.type === "control") {
      const v = Array.isArray(c.label) ? c.label.join(", ") : c.label;
      return `${c.prompt || c.field || "answer"}: ${v}` + (c.comment ? ` — ${c.comment}` : "");
    }
    return c.comment || c.quote || "(comment)";
  }

  function renderHistory() {
    const list = $("cf-history-list");
    list.innerHTML = "";
    const here = currentPage();
    const inboxIdx = buildInboxIndex();
    const awaiting = getAwaitingComments();
    const hasAnswered = (S.history || []).some((b) => Array.isArray(b.changes) && b.changes.length > 0);

    if (awaiting.length > 0) {
      const outSection = document.createElement("div");
      outSection.className = "cf-out-section";
      outSection.setAttribute("data-cf-out-section", "true");

      const live = watcherAlive();
      const staleCold = S.isBatchStale && !live;
      const delivery = activeDeliveryFor(awaiting);
      const sum = deliverySummary(delivery);
      const header = document.createElement("div");
      header.className = "cf-out-header";
      header.setAttribute("role", "status");
      header.setAttribute("aria-live", "polite");

      const icon = document.createElement("span");
      if (sum && sum.isWarn) {
        icon.className = "cf-stale-icon";
        icon.textContent = "⚠";
      } else if (live) {
        icon.className = "cf-pulse";
      } else if (staleCold) {
        icon.className = "cf-stale-icon";
        icon.textContent = "⚠";
      } else {
        icon.className = "cf-out-dot";
      }
      icon.setAttribute("aria-hidden", "true");
      header.appendChild(icon);

      const headerBody = document.createElement("div");
      headerBody.className = "cf-out-header-body";
      const title = document.createElement("div");
      title.className = "cf-out-title";
      if (sum) {
        title.textContent = staleCold
          ? `Still waiting · ${awaiting.length} awaiting`
          : sum.headline;
      } else {
        title.textContent = staleCold
          ? `Still waiting · ${awaiting.length} out for feedback`
          : `Out for feedback · ${awaiting.length} awaiting`;
      }
      headerBody.appendChild(title);

      const newestSubmittedAt = awaiting[0]._submitted_at || commentTimestamp(awaiting[0], inboxIdx);
      const meta = document.createElement("div");
      meta.className = "cf-out-meta";
      meta.textContent = (live ? "agent watching · " : "") +
        (newestSubmittedAt ? "submitted " + relTime(newestSubmittedAt) : "submitted");
      headerBody.appendChild(meta);
      header.appendChild(headerBody);
      outSection.appendChild(header);

      if (sum) {
        const receiptNode = buildDeliveryReceiptNode(delivery, newestSubmittedAt);
        if (receiptNode) outSection.appendChild(receiptNode);
      }

      if (staleCold) {
        const staleNote = document.createElement("div");
        staleNote.className = "cf-out-stale-note";
        staleNote.innerHTML = `<span>Saved in <code>feedback/inbox.jsonl</code> — waiting on an agent session to reply.</span>`;
        const actions = document.createElement("div");
        actions.className = "cf-out-stale-actions";
        const keepBtn = document.createElement("button");
        keepBtn.type = "button";
        keepBtn.className = "cf-btn cf-btn-small";
        keepBtn.textContent = "keep waiting";
        keepBtn.addEventListener("click", () => {
          S.isBatchStale = false;
          armStaleTimer();
          renderPending();
          renderHistory();
        });
        actions.appendChild(keepBtn);
        staleNote.appendChild(actions);
        outSection.appendChild(staleNote);
      }

      awaiting.forEach((c) => {
        const you = document.createElement("div");
        you.className = "cf-bubble cf-you cf-bubble-awaiting";
        you.dataset.commentId = c.id;

        const pill = document.createElement("span");
        if (sum) {
          if (sum.primaryState === "delivered") {
            pill.className = "cf-status-pill cf-status-awaiting cf-status-delivered";
            pill.textContent = "✓ delivered";
          } else if (sum.primaryState === "stored") {
            pill.className = "cf-status-pill cf-status-awaiting";
            pill.textContent = "⏳ queued";
          } else if (sum.primaryState === "failed") {
            pill.className = "cf-status-pill cf-status-awaiting cf-status-warn";
            pill.textContent = "⚠ delivery failed";
          } else {
            pill.className = "cf-status-pill cf-status-awaiting cf-status-warn";
            pill.textContent = "⚠ local only";
          }
        } else {
          pill.className = "cf-status-pill cf-status-awaiting";
          pill.textContent = "⏳ out for feedback";
        }
        appendBubbleWho(you, c.author || "you", commentTimestamp(c, inboxIdx), pill);

        if (c.type === "selection" && c.quote) {
          const q = document.createElement("div");
          q.className = "cf-bubble-quote";
          q.textContent = `“${c.quote.slice(0, 140)}${c.quote.length > 140 ? "…" : ""}”`;
          you.appendChild(q);
        } else if (c.type === "elements" && Array.isArray(c.elements) && c.elements.length > 0) {
          const q = document.createElement("div");
          q.className = "cf-bubble-quote";
          q.textContent = c.elements.map((e) => {
            const snip = (e.text_snippet || "").slice(0, 60);
            return `${e.tag || "element"}${e.id ? "#" + e.id : ""}` +
              (snip ? ` — ${snip}${e.text_snippet.length > 60 ? "…" : ""}` : "");
          }).join("; ");
          you.appendChild(q);
        } else if (c.type === "general") {
          const q = document.createElement("div");
          q.className = "cf-bubble-quote cf-bubble-quote-general";
          q.textContent = "general question";
          you.appendChild(q);
        }

        const txt = document.createElement("div");
        txt.className = "cf-bubble-text";
        txt.textContent = renderBubbleText(c);
        you.appendChild(txt);
        outSection.appendChild(you);
      });

      list.appendChild(outSection);

      const divider = document.createElement("div");
      divider.className = "cf-history-divider";
      divider.setAttribute("role", "separator");
      const divLabel = document.createElement("span");
      divLabel.className = "cf-history-divider-label";
      divLabel.textContent = hasAnswered ? "Answered history" : "Replies will appear below";
      divider.appendChild(divLabel);
      list.appendChild(divider);
    }

    let anyAnswered = false;
    // Newest first — render each answered change as a conversation: the
    // reader's comment box ("you"), then the agent's reply box ("reply").
    for (let i = S.history.length - 1; i >= 0; i--) {
      const b = S.history[i];
      (b.changes || []).forEach((ch) => {
        anyAnswered = true;
        const thread = document.createElement("div");
        thread.className = "cf-thread";

        // YOU — the comment(s) that prompted this change
        const asked = (ch.in_response_to || [])
          .map((cid) => (b.comments || []).find((c) => c.id === cid))
          .filter(Boolean);
        asked.forEach((c) => {
          const you = document.createElement("div");
          you.className = "cf-bubble cf-you";
          appendBubbleWho(you, c.author || "you", commentTimestamp(c, inboxIdx));
          const txt = document.createElement("div");
          txt.className = "cf-bubble-text";
          txt.textContent = renderBubbleText(c);
          you.appendChild(txt);
          thread.appendChild(you);
        });

        // REPLY — the agent's change
        const reply = document.createElement("div");
        reply.className = "cf-bubble cf-reply";
        reply.dataset.changeId = ch.id;
        appendBubbleWho(reply, "reply", b.timestamp);
        const rtitle = document.createElement("div");
        rtitle.className = "cf-bubble-text cf-reply-title";
        rtitle.textContent = ch.title || ch.id;
        reply.appendChild(rtitle);
        if (ch.description) {
          const d = document.createElement("div");
          d.className = "cf-bubble-desc";
          d.textContent = ch.description;
          reply.appendChild(d);
        }
        const cp = changePage(ch);
        if (cp && cp !== here) {
          const pg = document.createElement("div");
          pg.className = "cf-bubble-page";
          pg.textContent = "↗ on " + cp + " — click to open";
          reply.appendChild(pg);
        } else if (!findAnchorNode(ch.anchor || ch.id)) {
          // Here-page change whose anchored region no longer exists after a
          // board regen (element ids shift between bakes). Quiet, non-alarming
          // note — the reply itself is never lost; it lives right here.
          const moved = document.createElement("div");
          moved.className = "cf-bubble-page";
          moved.textContent = "↳ the section this refers to has since changed";
          reply.appendChild(moved);
        }
        reply.title = (cp && cp !== here) ? ("open " + cp + " and jump to this change") : "jump to this change";
        reply.addEventListener("click", () => focusChange(ch, reply));
        thread.appendChild(reply);
        list.appendChild(thread);
      });
    }
    if (awaiting.length === 0 && !anyAnswered) {
      const empty = document.createElement("div");
      empty.className = "cf-history-empty";
      empty.textContent = "No replies yet. Once a comment is answered, the conversation shows up here — your note, then the reply.";
      list.appendChild(empty);
    }
    $("cf-tour").disabled = flattenChanges().length === 0;
  }

  function focusChange(ch, replyEl) {
    const anchor = ch.anchor || ch.id;
    if (!changeIsHere(ch)) {
      // Lives on another page — navigate there and focus once it loads.
      const cp = changePage(ch);
      sessionStorage.setItem("cf-focus-anchor", anchor);
      location.href = _mountPrefix ? (_mountPrefix + "/" + cp) : cp;
      return;
    }
    focusAnchor(anchor, replyEl);
  }

  // `fallbackEl`, when given, is the reply bubble in the conversation thread.
  // The thread is the single source of truth: every message renders there
  // regardless of whether its original anchored region still exists. So when
  // a board regen restructures the page and an anchor can no longer resolve,
  // we never show a scary "couldn't find region" error and we never lose the
  // message — we quietly fall back to the reply in the thread.
  function focusAnchor(anchor, fallbackEl) {
    const node = findAnchorNode(anchor);
    if (!node) {
      if (fallbackEl) {
        document.querySelectorAll(".cf-change-active").forEach((el) => el.classList.remove("cf-change-active"));
        fallbackEl.classList.add("cf-change-active");
        fallbackEl.scrollIntoView({ behavior: "smooth", block: "center" });
      }
      showToast("That section of the document has since changed — the reply still lives here in the conversation.", 4000);
      return;
    }
    document.querySelectorAll(".cf-change-active").forEach((el) => el.classList.remove("cf-change-active"));
    node.classList.add("cf-change-active");
    node.scrollIntoView({ behavior: "smooth", block: "center" });
  }

  // ---------------- Tour ----------------
  // Tour walks the FULL change history (all batches). The label shows N/M
  // absolute position. Start position is always the FIRST change of the
  // LATEST batch — so after a fresh batch the tour drops you straight onto
  // the newest content (e.g. 4/4 if the last batch added a single change).
  function startTour() {
    const all = flattenChanges();
    if (!all.length) return;
    let startIdx = 0;
    if (S.history.length > 0) {
      // Find the last batch that actually has changes
      for (let i = S.history.length - 1; i >= 0; i--) {
        const b = S.history[i];
        if (b.changes && b.changes.length > 0) {
          const firstOfLast = b.changes[0];
          const idx = all.findIndex(c => c.id === firstOfLast.id);
          if (idx >= 0) startIdx = idx;
          break;
        }
      }
    }
    S.tourState = { changes: all, index: startIdx };
    $("cf-tour-bar").classList.add("cf-visible");
    closePanel();
    tourStep(0);
  }
  function tourStep(delta) {
    if (!S.tourState) return;
    S.tourState.index = Math.max(0, Math.min(S.tourState.changes.length - 1, S.tourState.index + delta));
    const ch = S.tourState.changes[S.tourState.index];
    focusChange(ch);
    $("cf-tour-label").textContent = `${S.tourState.index + 1} / ${S.tourState.changes.length}`;
    $("cf-tour-prev").disabled = S.tourState.index === 0;
    $("cf-tour-next").disabled = S.tourState.index === S.tourState.changes.length - 1;
  }
  function exitTour() {
    S.tourState = null;
    $("cf-tour-bar").classList.remove("cf-visible");
    document.querySelectorAll(".cf-change-active").forEach((el) => el.classList.remove("cf-change-active"));
  }

  // ---------------- Panel ----------------
  function openPanel() { $("cf-panel").classList.add("cf-open"); }
  function closePanel() { $("cf-panel").classList.remove("cf-open"); }
  function togglePanel() {
    const p = $("cf-panel");
    if (p.classList.contains("cf-open")) closePanel(); else openPanel();
  }
  function setActiveTab(name) {
    document.querySelectorAll(".cf-tab").forEach((t) => t.classList.toggle("cf-tab-active", t.dataset.tab === name));
    document.querySelectorAll(".cf-tab-pane").forEach((p) => p.classList.toggle("cf-tab-pane-active", p.id === "cf-tab-" + name));
  }

  // ---------------- Event wiring ----------------
  function bindEvents() {
    $("cf-toggle").addEventListener("click", togglePanel);
    $("cf-close").addEventListener("click", closePanel);
    $("cf-add-general").addEventListener("click", openGeneralEditor);
    $("cf-submit").addEventListener("click", submitBatch);
    $("cf-elem-toggle").addEventListener("click", toggleElementMode);

    // CRITICAL FIX: mousedown.preventDefault keeps the text selection alive
    // through the click. Without it, the browser clears the selection on
    // mousedown, which causes our saved range to look invalid.
    const popupBtn = $("cf-popup-comment");
    popupBtn.addEventListener("mousedown", (e) => e.preventDefault());
    popupBtn.addEventListener("click", openTextCommentEditor);

    $("cf-elem-popup-comment").addEventListener("click", openElementCommentEditor);
    $("cf-elem-popup-clear").addEventListener("click", () => {
      clearElementSelection();
      hideElemPopup();
    });

    $("cf-editor-cancel").addEventListener("click", closeEditor);
    $("cf-editor-save").addEventListener("click", saveEditorComment);
    $("cf-editor-text").addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); e.stopPropagation(); saveEditorComment(); }
      if (e.key === "Escape") closeEditor();
    });

    document.querySelectorAll(".cf-tab").forEach((t) => t.addEventListener("click", () => setActiveTab(t.dataset.tab)));
    $("cf-tour").addEventListener("click", startTour);
    $("cf-tour-prev").addEventListener("click", () => tourStep(-1));
    $("cf-tour-next").addEventListener("click", () => tourStep(1));
    $("cf-tour-exit").addEventListener("click", exitTour);
    $("cf-reload-now").addEventListener("click", doReload);
    $("cf-reload-pause").addEventListener("click", toggleAutoReloadPause);

    // First-class whisper widget — OPTIONAL now (only mounted when a doc opts in
    // with #cf-whisper-mount). Guard every reference: if the box isn't present,
    // wire nothing rather than throwing a null.addEventListener that would abort
    // bindEvents/init and disable the WHOLE feedback widget. (This is exactly the
    // regression the opt-in change introduced — the panel/selection path must
    // survive with no whisper box.)
    if ($("cf-whisper-send") && $("cf-whisper-text")) {
      $("cf-whisper-send").addEventListener("click", sendWhisper);
      $("cf-whisper-text").addEventListener("input", () => {
        syncWhisperSendState();
        // The reader is typing — don't reload out from under them.
        if (S.autoReloadTimer) cancelAutoReload();
      });
      $("cf-whisper-text").addEventListener("keydown", (e) => {
        if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); e.stopPropagation(); sendWhisper(); }
      });
    }

    // If the page is reloaded any other way (browser refresh, Cmd-R), still
    // carry the auto-tour flag forward so the user's mental model holds:
    // "changes ready" → reload → tour opens.
    window.addEventListener("beforeunload", () => {
      if (S.pendingReload) {
        sessionStorage.setItem("cf-auto-tour", "1");
        sessionStorage.setItem("cf-scroll-y", String(window.scrollY));
      }
    });

    document.addEventListener("selectionchange", debounce(onSelectionChange, 120));

    // Element-mode interactions
    document.addEventListener("mouseover", onElemMouseOver);
    document.addEventListener("mouseout", onElemMouseOut);
    document.addEventListener("click", onElemClick, true);  // capture phase

    document.addEventListener("keydown", (e) => {
      // Esc is always-on (works inside text inputs too)
      if (e.key === "Escape") {
        if ($("cf-editor").classList.contains("cf-visible")) closeEditor();
        else if (S.elementMode) toggleElementMode();
        else if (S.tourState) exitTour();
        else closePanel();
        return;
      }
      // Cmd/Ctrl+Enter submits the pending batch — only when the panel is open
      // and you're NOT mid-comment in the editor (the editor textarea has its own
      // Cmd+Enter to save the single comment first). Restored from 18f4325 — it
      // was dropped in the c33e933 queue-merge.
      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
        if (!$("cf-editor").classList.contains("cf-visible") &&
            $("cf-panel").classList.contains("cf-open") &&
            !$("cf-submit").disabled) {
          e.preventDefault(); submitBatch();
        }
        return;
      }
      // Tour arrows: only while tour is active
      if (S.tourState && !isTypingTarget(e.target) && !e.metaKey && !e.ctrlKey && !e.altKey) {
        if (e.key === "ArrowLeft")  { e.preventDefault(); tourStep(-1); return; }
        if (e.key === "ArrowRight") { e.preventDefault(); tourStep(1);  return; }
      }
      // Single-letter shortcuts only when not typing and no modifiers held
      if (isTypingTarget(e.target)) return;
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      switch (e.key) {
        case "c": case "C":
          // Comment on the current text selection without reaching for the
          // floating 💬 — keyboard path to the same composer the popup opens.
          // Restored from 18f4325 (dropped in the c33e933 queue-merge).
          if (S.savedTextSelection && $("cf-selection-popup").classList.contains("cf-visible")) {
            e.preventDefault(); openTextCommentEditor();
          }
          break;
        case "f": case "F":
          e.preventDefault(); togglePanel(); break;
        case "p": case "P":
          e.preventDefault(); openPanel(); setActiveTab("pending"); break;
        case "h": case "H":
          e.preventDefault(); openPanel(); setActiveTab("history"); break;
        case "t": case "T":
          e.preventDefault();
          if (!$("cf-tour").disabled) startTour();
          break;
        case "r": case "R":
          if (S.pendingReload) { e.preventDefault(); doReload(); }
          break;
        case "?":
          e.preventDefault();
          showToast("C: comment on selection · F: feedback · P: pending · H: history · T: tour · R: reload when changes ready · ⌘/Ctrl+Enter: submit batch · ←/→: tour nav · Esc: close", 6500);
          break;
      }
    });
  }

  function isTypingTarget(el) {
    if (!el) return false;
    const tag = (el.tagName || "").toLowerCase();
    return tag === "input" || tag === "textarea" || el.isContentEditable;
  }

  function debounce(fn, ms) {
    let t = null;
    return function (...args) { clearTimeout(t); t = setTimeout(() => fn.apply(this, args), ms); };
  }

  // ---------------- Structured controls (radio / checkbox / select) ----------------
  // A doc author marks a question block with data-cf-control. The reader answers
  // with a real 1980s control; "submit answer" pushes a STRUCTURED `control`-type
  // comment onto the same pending→inbox pipeline as text comments — so the agent
  // reads the choice directly (no prose to parse). Crash-safe via saveLS like any
  // other pending comment.
  function scanControls() {
    let auto = 0;
    document.querySelectorAll("[data-cf-control]").forEach((block) => {
      if (block._cfWired || insideOurUI(block)) return;
      const kind = (block.getAttribute("data-cf-control") || "").toLowerCase();
      if (!["radio", "checkbox", "select", "text"].includes(kind)) return;
      block._cfWired = true;
      const field = block.getAttribute("data-cf-id") || ("q-" + (++auto));
      block.dataset.cfId = field;
      // radios/checkboxes in one block share a name so the browser groups them
      if (kind === "radio" || kind === "checkbox") {
        block.querySelectorAll('input[type="' + kind + '"]').forEach((inp) => {
          if (!inp.name) inp.name = "cf-q-" + field;
        });
      }
      // inline footer: optional note + "submit answer" button
      const footer = document.createElement("div");
      footer.className = "cf-q-actions";
      const note = document.createElement("input");
      note.type = "text";
      note.className = "cf-q-note";
      note.placeholder = "add a note (optional)";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "cf-q-submit";
      btn.textContent = "submit answer";
      btn.addEventListener("click", () => addControlAnswer(block, kind, field, note));
      footer.appendChild(note);
      footer.appendChild(btn);
      block.appendChild(footer);
      // Persisted answered-state: if this control already has an answer (queued
      // OR submitted, surviving a reload via localStorage), paint it answered NOW
      // so it's immediately obvious which questions are already done.
      paintControlAnswered(block);
    });
  }

  // controlAnswerFor returns the most recent answer record for a field — checking
  // unsent pending first, then the last submitted batch's snapshot — or null.
  function controlAnswerFor(field) {
    for (let i = S.pending.length - 1; i >= 0; i--) {
      const c = S.pending[i];
      if (c && c.type === "control" && c.field === field) return c;
    }
    for (let bi = (S.submittedBatches || []).length - 1; bi >= 0; bi--) {
      const list = S.submittedBatches[bi] && S.submittedBatches[bi].comments;
      if (!Array.isArray(list)) continue;
      for (let i = list.length - 1; i >= 0; i--) {
        const c = list[i];
        if (c && c.type === "control" && c.field === field) return c;
      }
    }
    const snap = S.lastSubmittedBatch && S.lastSubmittedBatch.pending_snapshot;
    if (Array.isArray(snap)) {
      for (let i = snap.length - 1; i >= 0; i--) {
        const c = snap[i];
        if (c && c.type === "control" && c.field === field) return c;
      }
    }
    return null;
  }

  // paintControlAnswered flips the block's submit button to an obvious INVERSE-
  // VIDEO "answered" state and locks in the chosen value, so a reader can see at
  // a glance which Submit Answers have already happened (the bug: no such signal).
  function paintControlAnswered(block) {
    const field = block.dataset.cfId;
    const btn = block.querySelector(".cf-q-submit");
    if (!btn) return;
    const ans = controlAnswerFor(field);
    if (!ans) {
      btn.classList.remove("cf-answered");
      btn.textContent = "submit answer";
      btn.removeAttribute("title");
      return;
    }
    const shown = Array.isArray(ans.label) ? ans.label.join(", ") : (ans.label || ans.value || "");
    btn.classList.add("cf-answered");                 // inverse video (feedback.css)
    btn.textContent = "✓ answered" + (shown ? ": " + shown : "");
    btn.title = "answered — click to change";
  }

  function controlChoices(block, kind) {
    if (kind === "text") return [];   // free-form: the textarea is the answer
    if (kind === "select") {
      const sel = block.querySelector("select");
      return sel ? Array.from(sel.options)
        .filter(o => o.value !== "")
        .map(o => ({ value: o.value, label: (o.textContent || "").trim() })) : [];
    }
    return Array.from(block.querySelectorAll('input[type="' + kind + '"]')).map((inp) => {
      const lab = inp.closest("label");
      return { value: inp.value, label: lab ? lab.textContent.trim() : inp.value, checked: inp.checked };
    });
  }

  function addControlAnswer(block, kind, field, noteEl) {
    const prompt = block.getAttribute("data-cf-prompt") || "";
    const choices = controlChoices(block, kind);
    let value, label;
    if (kind === "select") {
      const sel = block.querySelector("select");
      if (!sel || sel.value === "") { showToast("pick an option first"); return; }
      value = sel.value;
      label = (sel.options[sel.selectedIndex].textContent || "").trim();
    } else if (kind === "checkbox") {
      const on = choices.filter(c => c.checked);
      if (!on.length) { showToast("check at least one box"); return; }
      value = on.map(c => c.value);
      label = on.map(c => c.label);
    } else if (kind === "text") {
      const ta = block.querySelector("textarea.cf-q-text");
      const v = ta ? ta.value.trim() : "";
      if (!v) { showToast("type an answer first"); return; }
      value = v;
      label = v;
    } else { // radio
      const on = choices.find(c => c.checked);
      if (!on) { showToast("pick an option first"); return; }
      value = on.value;
      label = on.label;
    }
    const note = noteEl ? noteEl.value.trim() : "";
    S.pending.push({
      id: "c-" + Date.now() + "-" + Math.random().toString(36).slice(2, 6),
      type: "control",
      control: kind,
      field: field,
      prompt: prompt,
      value: value,
      label: label,
      choices: choices.map(c => ({ value: c.value, label: c.label })),
      comment: note,
      anchor: { cf_id: field },
      created_at: new Date().toISOString(),
    });
    if (noteEl) noteEl.value = "";
    saveLS();
    renderPending();
    paintControlAnswered(block);   // flip THIS control to the inverse-video answered state now
    pulseLauncher();
    showToast("answer added");
  }

  // ---------------- Bootstrap ----------------
  function init() {
    S.originalTitle = document.title;
    assignAnchors();
    buildUI();
    bindEvents();
    scanControls();
    const ls = loadLS();
    S.pending = ls.pending || [];
    S.submittedBatches = Array.isArray(ls.submittedBatches) ? ls.submittedBatches.slice() : [];
    if (
      S.submittedBatches.length === 0 &&
      ls.lastSubmittedBatch &&
      Array.isArray(ls.lastSubmittedBatch.pending_snapshot) &&
      ls.lastSubmittedBatch.pending_snapshot.length > 0
    ) {
      S.submittedBatches = [{
        submitted_at: ls.lastSubmittedBatch.submitted_at || new Date().toISOString(),
        comments: ls.lastSubmittedBatch.pending_snapshot.slice(),
        delivery: ls.lastSubmittedBatch.delivery || ls.lastDelivery || null,
      }];
    }
    S.lastSubmittedBatch = ls.lastSubmittedBatch || null;
    S.lastDelivery = ls.lastDelivery || (S.lastSubmittedBatch && S.lastSubmittedBatch.delivery) || null;
    if (!S.lastSubmittedBatch && S.submittedBatches.length > 0) {
      const latest = S.submittedBatches[S.submittedBatches.length - 1];
      S.lastSubmittedBatch = {
        comment_ids: (latest.comments || []).map((c) => c.id),
        submitted_at: latest.submitted_at,
        pending_snapshot: latest.comments || [],
        delivery: latest.delivery || S.lastDelivery || null,
      };
    }
    S.author = ls.author || "";
    const authorInput = $("cf-author-input");
    if (authorInput) {
      authorInput.value = S.author;
      const syncAuthor = () => { S.author = authorInput.value.trim(); saveLS(); };
      authorInput.addEventListener("input", syncAuthor);
      authorInput.addEventListener("blur", syncAuthor);
    }
    syncTitle();
    renderRecipientPill();
    renderPending();
    renderHistory();
    const shouldAutoTour = sessionStorage.getItem("cf-auto-tour") === "1";
    if (shouldAutoTour) sessionStorage.removeItem("cf-auto-tour");
    fetchInfo();
    fetchInbox();
    fetchHistory().then(() => {
      if (shouldAutoTour && flattenChanges().length > 0) {
        setTimeout(startTour, 250);
      }
      // Cross-page focus: a click on an off-page change navigated here with the
      // anchor stashed; now that the page (and its history) is loaded, focus it.
      const want = sessionStorage.getItem("cf-focus-anchor");
      if (want) {
        sessionStorage.removeItem("cf-focus-anchor");
        setTimeout(() => focusAnchor(want), 300);
      }
    });
    S.pollTimer = setInterval(() => {
      fetchInfo();
      fetchInbox();
      fetchHistory();
    }, POLL_INTERVAL_MS);
    // Presence: poll the heartbeat too (drives the watching/on-it indicator).
    fetchWatcher();
    setInterval(fetchWatcher, POLL_INTERVAL_MS);
    // Content-change: record the page's baseline Last-Modified, then poll for
    // regenerations (board rewrites that don't touch history.json).
    fetchPageVersion();
    setInterval(fetchPageVersion, POLL_INTERVAL_MS);
    // Restore scroll position after a reload triggered by the "changes ready" flow
    const sy = sessionStorage.getItem("cf-scroll-y");
    if (sy) {
      sessionStorage.removeItem("cf-scroll-y");
      setTimeout(() => window.scrollTo(0, parseInt(sy, 10)), 0);
    }
  }

  // Exposed so an external reload timer (e.g. the board's "next tick" countdown)
  // can honor the SAME guards before forcing a reload: never yank a reader
  // mid-thought (open editor / unsent whisper text) and respect the pause
  // toggle. Returns true when a reload must be held off.
  window.__cfReloadBlocked = function () {
    return S.autoReloadPaused || hasUnsentWork();
  };

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
})();
