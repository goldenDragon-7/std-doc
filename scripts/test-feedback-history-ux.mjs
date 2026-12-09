#!/usr/bin/env node
/**
 * Real-Chrome E2E Test for std-doc Feedback History UX:
 *   1. Timestamp on YOU rows (explicit created_at, inbox backfill, c-<13-digit-ms> ID fallback)
 *      plus consistent YYYY-MM-DD HH:MM:SS local formatting across YOU & REPLY rows.
 *   2. Immediate move of submitted comments to top of History ("Out for feedback") with
 *      status pill, awaiting badge, and divider separating awaiting vs answered history.
 *   3. Persistence across page reload AND after localStorage.clear() + reload via /api/v1/inbox/<slug>.
 *   4. Multi-batch accumulation (Batch 2 does not orphan Batch 1).
 *   5. Partial graduation (2 answered -> below divider, 1 awaiting -> above divider).
 *   6. Full graduation (all answered -> .cf-out-section and .cf-history-divider disappear).
 *   7. Zero console/page/HTTP errors and .cf-selection-popup / .cf-editor pager invariant.
 *
 * Usage:
 *   node scripts/test-feedback-history-ux.mjs [--bin go/stddoc] [--lib go/stddoc-lib]
 */

import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import net from "node:net";
import http from "node:http";
import { fileURLToPath } from "node:url";
import { spawn } from "node:child_process";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO = path.resolve(__dirname, "..");

function parseArgs(argv) {
  const args = {
    bin: process.env.STDDOC_BIN || path.join(REPO, "go", "stddoc"),
    lib: process.env.STDDOC_LIB || path.join(REPO, "go", "stddoc-lib"),
  };
  for (let i = 2; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--bin" && argv[i + 1]) args.bin = path.resolve(argv[++i]);
    else if (a === "--lib" && argv[i + 1]) args.lib = path.resolve(argv[++i]);
  }
  return args;
}

function findChrome() {
  const candidates = [
    process.env.CHROME_BIN,
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
  ].filter(Boolean);
  for (const c of candidates) {
    if (fs.existsSync(c)) return c;
  }
  return "";
}

function freePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on("error", reject);
    srv.listen(0, "127.0.0.1", () => {
      const { port } = srv.address();
      srv.close(() => resolve(port));
    });
  });
}

function httpReq(url, opts = {}) {
  return new Promise((resolve, reject) => {
    const u = new URL(url);
    const req = http.request(
      {
        hostname: u.hostname,
        port: u.port,
        path: u.pathname + u.search,
        method: opts.method || "GET",
        headers: opts.headers || {},
      },
      (res) => {
        let body = "";
        res.on("data", (c) => (body += c));
        res.on("end", () => resolve({ status: res.statusCode, body }));
      }
    );
    req.on("error", reject);
    req.setTimeout(5000, () => req.destroy(new Error("timeout")));
    if (opts.body) req.write(opts.body);
    req.end();
  });
}

async function waitForDaemonHealth(baseUrl, getStderr, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const r = await httpReq(baseUrl + "/health");
      if (r.status === 200) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 120));
  }
  const errTxt = getStderr ? getStderr().trim() : "";
  throw new Error(`stddoc daemon failed to become ready at ${baseUrl}/health${errTxt ? " — " + errTxt : ""}`);
}

async function launchChrome(chromeBin) {
  const cdpPort = await freePort();
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-fbux-chrome-"));
  const proc = spawn(
    chromeBin,
    [
      "--headless=new",
      "--no-sandbox",
      "--disable-gpu",
      "--disable-dev-shm-usage",
      "--remote-debugging-port=" + cdpPort,
      "--user-data-dir=" + userDataDir,
      "--window-size=1440,960",
      "about:blank",
    ],
    { stdio: "ignore" }
  );

  let target = null;
  for (let i = 0; i < 60; i++) {
    try {
      const r = await httpReq(`http://127.0.0.1:${cdpPort}/json`);
      const list = JSON.parse(r.body);
      target = list.find((t) => t.type === "page") || list[0];
      if (target && target.webSocketDebuggerUrl) break;
    } catch {}
    await new Promise((r) => setTimeout(r, 150));
  }
  if (!target) {
    proc.kill("SIGKILL");
    fs.rmSync(userDataDir, { recursive: true, force: true });
    throw new Error("Chrome CDP target failed to start");
  }

  const ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.onopen = resolve;
    ws.onerror = reject;
  });

  let nextId = 0;
  const pending = new Map();
  const listeners = new Map();

  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      if (msg.error) reject(new Error(msg.error.message));
      else resolve(msg.result);
    } else if (msg.method && listeners.has(msg.method)) {
      for (const fn of listeners.get(msg.method)) fn(msg.params);
    }
  };

  const send = (method, params = {}) =>
    new Promise((resolve, reject) => {
      const id = ++nextId;
      pending.set(id, { resolve, reject });
      ws.send(JSON.stringify({ id, method, params }));
    });

  const on = (method, fn) => {
    if (!listeners.has(method)) listeners.set(method, []);
    listeners.get(method).push(fn);
  };

  await send("Page.enable");
  await send("Runtime.enable");
  await send("Network.enable");
  await send("Emulation.setDeviceMetricsOverride", {
    width: 1440,
    height: 960,
    deviceScaleFactor: 1,
    mobile: false,
  });

  async function evalJS(expression) {
    const res = await send("Runtime.evaluate", {
      expression,
      returnByValue: true,
      awaitPromise: true,
    });
    if (res.exceptionDetails) {
      throw new Error("JS exception in evaluate: " + JSON.stringify(res.exceptionDetails));
    }
    return res.result ? res.result.value : undefined;
  }

  async function waitFor(fnExpr, predicate, label, timeoutMs = 12000) {
    const deadline = Date.now() + timeoutMs;
    let lastVal;
    let lastErr;
    while (Date.now() < deadline) {
      try {
        lastVal = await evalJS(fnExpr);
        if (predicate(lastVal)) return lastVal;
      } catch (e) {
        lastErr = e;
      }
      await new Promise((r) => setTimeout(r, 150));
    }
    throw new Error(`Timeout waiting for ${label}: lastVal=${JSON.stringify(lastVal)} lastErr=${lastErr ? lastErr.message : ""}`);
  }

  async function goto(url) {
    await send("Page.navigate", { url });
    await waitFor(
      "({ ready: document.readyState, init: !!window.__claudeFeedbackInit, list: !!document.getElementById('cf-history-list') })",
      (v) => v && v.ready === "complete" && v.init && v.list,
      "page ready"
    );
    await new Promise((r) => setTimeout(r, 200));
  }

  async function close() {
    try { ws.close(); } catch {}
    try { proc.kill("SIGTERM"); } catch {}
    await new Promise((r) => setTimeout(r, 200));
    try { proc.kill("SIGKILL"); } catch {}
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }

  return { send, on, evalJS, waitFor, goto, close };
}

function assert(cond, msg) {
  if (!cond) throw new Error("ASSERTION FAILED: " + msg);
}

const TS_RE = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/;

async function main() {
  const args = parseArgs(process.argv);
  const chromeBin = findChrome();
  if (!chromeBin) {
    console.error("✗ Chrome/Chromium binary not found (set CHROME_BIN)");
    process.exit(2);
  }
  if (!fs.existsSync(args.bin)) {
    console.error(`✗ stddoc binary not found at ${args.bin} (run 'make build' first)`);
    process.exit(2);
  }

  const tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-fbux-"));
  const docDir = path.join(tmpRoot, "doc");
  const cfgDir = path.join(tmpRoot, "cfg");
  const stateDirRoot = path.join(tmpRoot, "state");
  fs.mkdirSync(docDir, { recursive: true });
  fs.mkdirSync(cfgDir, { recursive: true });
  fs.mkdirSync(stateDirRoot, { recursive: true });

  fs.writeFileSync(
    path.join(docDir, "index.html"),
    `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Feedback UX Test Doc</title></head>
<body>
  <main>
    <h1>Feedback UX Test</h1>
    <p data-cf-change="ch-legacy-1">Legacy paragraph one.</p>
    <p data-cf-change="ch-legacy-2">Legacy paragraph two.</p>
    <div class="cf-q" data-cf-control="radio" data-cf-id="q-cadence" data-cf-prompt="Preferred cadence?">
      <label><input type="radio" value="fast"> Fast</label>
      <label><input type="radio" value="thorough"> Thorough</label>
    </div>
  </main>
</body>
</html>`
  );

  const port = await freePort();
  const baseUrl = `http://127.0.0.1:${port}`;
  const daemonProc = spawn(
    args.bin,
    ["daemon", "start", "--foreground", "--port", String(port), "--state-dir", stateDirRoot, "--plugins", args.lib],
    {
      env: { ...process.env, STDDOC_LIB: args.lib, STDDOC_CONFIG_DIR: cfgDir, STDDOC_HOST_URL: "" },
      stdio: ["ignore", "pipe", "pipe"],
    }
  );
  let daemonStderr = "";
  daemonProc.stderr.on("data", (d) => (daemonStderr += d.toString()));

  const chrome = await launchChrome(chromeBin);
  const pageErrors = [];
  const consoleErrors = [];
  const failedRequests = [];

  chrome.on("Runtime.exceptionThrown", (p) => {
    pageErrors.push(p.exceptionDetails?.text || "exception");
  });
  chrome.on("Runtime.consoleAPICalled", (p) => {
    if (p.type === "error") {
      const txt = (p.args || []).map((a) => a.value || a.description || "").join(" ");
      if (!txt.includes("favicon.ico")) consoleErrors.push(txt);
    }
  });
  chrome.on("Network.responseReceived", (p) => {
    const u = p.response?.url || "";
    const st = p.response?.status || 0;
    if (u.startsWith(baseUrl) && st >= 400 && !u.endsWith("/favicon.ico")) {
      failedRequests.push(`${st} ${u}`);
    }
  });

  try {
    await waitForDaemonHealth(baseUrl, () => daemonStderr);

    const mountResp = await httpReq(baseUrl + "/api/v1/mounts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ dir: docDir, slug: "fb-ux", note: "fb-ux-test" }),
    });
    assert(mountResp.status === 200 || mountResp.status === 201, `mount failed: ${mountResp.status} ${mountResp.body}`);
    const mountData = JSON.parse(mountResp.body);
    const mountStateDir = mountData.mount?.state_dir || mountData.state_dir;
    assert(mountStateDir, `missing state_dir in mount response: ${mountResp.body}`);

    const fbDir = path.join(mountStateDir, "feedback");
    fs.mkdirSync(fbDir, { recursive: true });
    const inboxPath = path.join(fbDir, "inbox.jsonl");
    const historyPath = path.join(fbDir, "history.json");

    // Seed legacy inbox + history WITHOUT created_at on history comments[].
    fs.writeFileSync(
      inboxPath,
      JSON.stringify({
        submitted_at: "2026-12-08T14:06:00.000Z",
        page_url: "/d/fb-ux/",
        comments: [
          {
            id: "c-legacy-inbox-1",
            type: "general",
            comment: "Legacy comment enriched from inbox",
            created_at: "2026-12-08T14:05:09.000Z",
          },
        ],
      }) + "\n"
    );

    const initialHistory = [
      {
        batch_id: "b-legacy-1",
        timestamp: "2026-12-08T14:10:00.000Z",
        comments: [
          { id: "c-legacy-inbox-1", comment: "Legacy comment enriched from inbox" },
        ],
        changes: [
          {
            id: "ch-legacy-1",
            in_response_to: ["c-legacy-inbox-1"],
            anchor: "ch-legacy-1",
            title: "Legacy inbox enrichment",
          },
        ],
      },
      {
        batch_id: "b-legacy-2",
        timestamp: "2026-12-08T15:20:30.000Z",
        comments: [
          { id: "c-1760000000123-noid", comment: "Legacy comment from ID epoch" },
        ],
        changes: [
          {
            id: "ch-legacy-2",
            in_response_to: ["c-1760000000123-noid"],
            anchor: "ch-legacy-2",
            title: "Legacy ID fallback",
          },
        ],
      },
    ];
    fs.writeFileSync(historyPath, JSON.stringify(initialHistory, null, 2));

    const docUrl = `${baseUrl}/d/fb-ux/`;
    await chrome.goto(docUrl);

    // 7a. Pager invariant on initial load: popup and editor MUST NOT carry active classes while hidden.
    const initialPager = await chrome.evalJS(`({
      popupHasActive: document.getElementById("cf-selection-popup").classList.contains("cf-selection-popup"),
      editorHasActive: document.getElementById("cf-editor").classList.contains("cf-editor"),
      inboxUrl: window.__cfInboxUrl || ""
    })`);
    assert(!initialPager.popupHasActive, "cf-selection-popup class must be absent when hidden");
    assert(!initialPager.editorHasActive, "cf-editor class must be absent when hidden");
    assert(initialPager.inboxUrl === "/api/v1/inbox/fb-ux", `unexpected __cfInboxUrl: ${initialPager.inboxUrl}`);

    // 1. Verify legacy answered YOU rows render <time class="cf-bubble-time"> (both inbox-backfilled AND ID-epoch fallback).
    await chrome.evalJS(`document.querySelector('.cf-tab[data-tab="history"]').click()`);
    const legacyCheck = await chrome.waitFor(
      `(() => {
        const threads = Array.from(document.querySelectorAll("#cf-history-list .cf-thread"));
        return {
          count: threads.length,
          rows: threads.map(t => ({
            youText: t.querySelector(".cf-you .cf-bubble-text")?.textContent || "",
            youTime: t.querySelector(".cf-you time.cf-bubble-time")?.textContent || "",
            youDatetime: t.querySelector(".cf-you time.cf-bubble-time")?.getAttribute("datetime") || "",
            replyTime: t.querySelector(".cf-reply time.cf-bubble-time")?.textContent || "",
          }))
        };
      })()`,
      (v) => v.count === 2 && v.rows.every((r) => r.youTime && r.replyTime),
      "legacy YOU + REPLY timestamps"
    );
    for (const r of legacyCheck.rows) {
      assert(TS_RE.test(r.youTime), `YOU timestamp format mismatch: ${r.youTime}`);
      assert(TS_RE.test(r.replyTime), `REPLY timestamp format mismatch: ${r.replyTime}`);
    }
    console.log("✓ (1) Legacy answered YOU rows show local timestamps via inbox backfill + ID epoch fallback");

    // 2. Queue 2 comments (1 general + 1 structured control) and check pager invariant on editor open/close.
    await chrome.evalJS(`(() => {
      document.getElementById("cf-toggle").click();
      document.querySelector('.cf-tab[data-tab="pending"]').click();
      document.getElementById("cf-add-general").click();
    })()`);
    const edOpen = await chrome.evalJS(`document.getElementById("cf-editor").classList.contains("cf-editor")`);
    assert(edOpen, "cf-editor class should be present while editor is open");
    await chrome.evalJS(`(() => {
      document.getElementById("cf-editor-text").value = "First batch general comment";
      document.getElementById("cf-editor-save").click();
      const radio = document.querySelector('[data-cf-id="q-cadence"] input[value="thorough"]');
      radio.checked = true;
      document.querySelector('[data-cf-id="q-cadence"] .cf-q-submit').click();
    })()`);
    const edClosed = await chrome.evalJS(`document.getElementById("cf-editor").classList.contains("cf-editor")`);
    assert(!edClosed, "cf-editor class must be removed after editor closes");

    // Click Submit -> immediately verify Pending empty, History active, .cf-out-section, badge=2, divider.
    await chrome.evalJS(`document.getElementById("cf-submit").click()`);
    const afterSubmit1 = await chrome.waitFor(
      `(() => {
        const list = document.getElementById("cf-history-list");
        const children = Array.from(list.children);
        const out = list.querySelector(".cf-out-section");
        const div = list.querySelector(".cf-history-divider");
        const thread = list.querySelector(".cf-thread");
        const awaiting = Array.from(list.querySelectorAll(".cf-bubble-awaiting"));
        return {
          pendingCount: document.querySelectorAll("#cf-pending-list .cf-comment-item").length,
          bannerText: document.querySelector("#cf-pending-list .cf-processing-banner")?.textContent || "",
          historyActive: document.querySelector('.cf-tab[data-tab="history"]').classList.contains("cf-tab-active"),
          historyPaneActive: document.getElementById("cf-tab-history").classList.contains("cf-tab-pane-active"),
          awaitingBadge: document.getElementById("cf-awaiting-badge").textContent,
          awaitingCount: awaiting.length,
          awaitingTimes: awaiting.map(a => a.querySelector("time.cf-bubble-time")?.textContent || ""),
          awaitingPills: awaiting.map(a => a.querySelector(".cf-status-pill.cf-status-awaiting")?.textContent || ""),
          hasOut: !!out,
          hasDivider: !!div,
          dividerText: div ? div.textContent.trim() : "",
          orderValid: !!(out && div && thread && children.indexOf(out) < children.indexOf(div) && children.indexOf(div) < children.indexOf(thread)),
          title: document.title,
        };
      })()`,
      (v) => v.historyActive && v.awaitingCount === 2,
      "immediate move to History after submit"
    );
    assert(afterSubmit1.pendingCount === 0, `expected 0 pending items, got ${afterSubmit1.pendingCount}`);
    assert(afterSubmit1.bannerText.includes("2 items out for feedback"), `unexpected pending banner: ${afterSubmit1.bannerText}`);
    assert(afterSubmit1.historyPaneActive, "history pane should be active");
    assert(afterSubmit1.awaitingBadge === "2", `expected badge "2", got "${afterSubmit1.awaitingBadge}"`);
    assert(afterSubmit1.hasOut && afterSubmit1.hasDivider, "missing .cf-out-section or .cf-history-divider");
    assert(afterSubmit1.orderValid, "DOM order must be out-section < divider < answered thread");
    assert(afterSubmit1.awaitingTimes.every((t) => TS_RE.test(t)), `bad awaiting timestamps: ${JSON.stringify(afterSubmit1.awaitingTimes)}`);
    assert(afterSubmit1.awaitingPills.every((p) => p.includes("out for feedback")), `bad status pills: ${JSON.stringify(afterSubmit1.awaitingPills)}`);
    assert(afterSubmit1.title.startsWith("⏳ "), `expected title prefix ⏳, got ${afterSubmit1.title}`);
    console.log("✓ (2) Submit immediately empties Pending, switches to History, renders 2 awaiting cards + badge + divider");

    // 3. Reload page AND also test localStorage.clear() + reload -> awaiting items survive via /api/v1/inbox/<slug>.
    await chrome.goto(docUrl);
    await chrome.evalJS(`document.getElementById("cf-toggle").click(); document.querySelector('.cf-tab[data-tab="history"]').click();`);
    await chrome.waitFor(
      `document.querySelectorAll("#cf-history-list .cf-bubble-awaiting").length`,
      (n) => n === 2,
      "2 awaiting items after normal reload"
    );

    await chrome.evalJS(`localStorage.clear()`);
    await chrome.goto(docUrl);
    await chrome.evalJS(`document.getElementById("cf-toggle").click(); document.querySelector('.cf-tab[data-tab="history"]').click();`);
    const afterClear = await chrome.waitFor(
      `({
        count: document.querySelectorAll("#cf-history-list .cf-bubble-awaiting").length,
        badge: document.getElementById("cf-awaiting-badge").textContent,
        title: document.title,
      })`,
      (v) => v.count === 2 && v.badge === "2",
      "2 awaiting items after localStorage.clear() + reload"
    );
    assert(afterClear.title.startsWith("⏳ "), `expected ⏳ title after LS clear, got ${afterClear.title}`);
    console.log("✓ (3) Awaiting items survive reload AND localStorage.clear() + reload via /api/v1/inbox/<slug>");

    // 4. Submit 2nd batch of 1 comment while Batch 1 is still awaiting -> all 3 render!
    await chrome.evalJS(`(() => {
      document.querySelector('.cf-tab[data-tab="pending"]').click();
      document.getElementById("cf-add-general").click();
      document.getElementById("cf-editor-text").value = "Second batch general comment";
      document.getElementById("cf-editor-save").click();
      document.getElementById("cf-submit").click();
    })()`);
    const afterSubmit2 = await chrome.waitFor(
      `({
        count: document.querySelectorAll("#cf-history-list .cf-bubble-awaiting").length,
        badge: document.getElementById("cf-awaiting-badge").textContent,
        ids: Array.from(document.querySelectorAll("#cf-history-list .cf-bubble-awaiting")).map(el => el.dataset.commentId),
        texts: Array.from(document.querySelectorAll("#cf-history-list .cf-bubble-awaiting .cf-bubble-text")).map(el => el.textContent),
      })`,
      (v) => v.count === 3 && v.badge === "3",
      "3 awaiting items across 2 batches"
    );
    assert(afterSubmit2.texts[0].includes("Second batch"), `expected newest batch first, got ${JSON.stringify(afterSubmit2.texts)}`);
    console.log("✓ (4) Second batch accumulates all 3 awaiting items newest-first without orphaning Batch 1");

    // 5. Partial reply answering 2 of the 3 awaiting comments.
    const inboxLines = fs.readFileSync(inboxPath, "utf8").trim().split(/\r?\n/).map((l) => JSON.parse(l));
    const allNewComments = [];
    for (const line of inboxLines) {
      for (const c of (line.comments || [])) {
        if (c.id !== "c-legacy-inbox-1") allNewComments.push(c);
      }
    }
    assert(allNewComments.length === 3, `expected 3 new comments in inbox.jsonl, got ${allNewComments.length}`);
    const [cA, cB, cC] = allNewComments;

    const partialHistory = initialHistory.concat([
      {
        batch_id: "b-partial-1",
        timestamp: "2026-12-09T02:25:00.000Z",
        comments: [cA, cB],
        changes: [
          {
            id: "ch-partial-1",
            in_response_to: [cA.id, cB.id],
            anchor: "ch-legacy-1",
            title: "Answered first two comments",
            description: "Graduated two items.",
          },
        ],
      },
    ]);
    fs.writeFileSync(historyPath, JSON.stringify(partialHistory, null, 2));

    // Wait for poll (+ auto-reload if triggered) until 1 awaiting + 3 answered threads appear.
    const afterPartial = await chrome.waitFor(
      `({
        awaitingCount: document.querySelectorAll("#cf-history-list .cf-bubble-awaiting").length,
        awaitingIds: Array.from(document.querySelectorAll("#cf-history-list .cf-bubble-awaiting")).map(el => el.dataset.commentId),
        threadCount: document.querySelectorAll("#cf-history-list .cf-thread").length,
        badge: document.getElementById("cf-awaiting-badge").textContent,
        hasDivider: !!document.querySelector("#cf-history-list .cf-history-divider"),
        topYouTimes: Array.from((document.querySelector("#cf-history-list .cf-thread")?.querySelectorAll(".cf-you time.cf-bubble-time")) || []).map(t => t.textContent),
        topReplyTime: document.querySelector("#cf-history-list .cf-thread .cf-reply time.cf-bubble-time")?.textContent || "",
      })`,
      (v) => v.awaitingCount === 1 && v.threadCount === 3 && v.badge === "1",
      "partial reply graduation"
    );
    assert(afterPartial.awaitingIds[0] === cC.id, `expected ${cC.id} remaining awaiting, got ${afterPartial.awaitingIds[0]}`);
    assert(afterPartial.hasDivider, "divider must still be present while 1 item remains awaiting");
    assert(afterPartial.topYouTimes.length === 2 && afterPartial.topYouTimes.every((t) => TS_RE.test(t)), `bad graduated YOU timestamps: ${JSON.stringify(afterPartial.topYouTimes)}`);
    assert(TS_RE.test(afterPartial.topReplyTime), `bad graduated REPLY timestamp: ${afterPartial.topReplyTime}`);
    console.log("✓ (5) Partial reply graduates 2 comments below divider with YOU + REPLY timestamps and keeps 1 awaiting");

    // 6. Final reply answering the 3rd comment.
    const finalHistory = partialHistory.concat([
      {
        batch_id: "b-final-2",
        timestamp: "2026-12-09T02:26:00.000Z",
        comments: [cC],
        changes: [
          {
            id: "ch-final-2",
            in_response_to: [cC.id],
            anchor: "ch-legacy-2",
            title: "Answered final comment",
          },
        ],
      },
    ]);
    fs.writeFileSync(historyPath, JSON.stringify(finalHistory, null, 2));

    const afterFinal = await chrome.waitFor(
      `({
        outCount: document.querySelectorAll("#cf-history-list .cf-out-section").length,
        dividerCount: document.querySelectorAll("#cf-history-list .cf-history-divider").length,
        threadCount: document.querySelectorAll("#cf-history-list .cf-thread").length,
        badge: document.getElementById("cf-awaiting-badge").textContent,
        title: document.title,
        allTimes: Array.from(document.querySelectorAll("#cf-history-list time.cf-bubble-time")).map(t => t.textContent),
      })`,
      (v) => v.outCount === 0 && v.dividerCount === 0 && v.threadCount === 4 && v.badge === "",
      "full graduation clearing out-section and divider"
    );
    assert(!afterFinal.title.startsWith("⏳ "), `expected ⏳ cleared from title, got ${afterFinal.title}`);
    assert(afterFinal.allTimes.length >= 8 && afterFinal.allTimes.every((t) => TS_RE.test(t)), `invalid timestamps after full graduation: ${JSON.stringify(afterFinal.allTimes)}`);
    console.log("✓ (6) Final reply removes .cf-out-section, .cf-history-divider, and badge; all YOU + REPLY rows show timestamps");

    // 7. Verify zero console/page/HTTP errors.
    assert(pageErrors.length === 0, `Page JS errors: ${pageErrors.join("; ")}`);
    assert(consoleErrors.length === 0, `Console errors: ${consoleErrors.join("; ")}`);
    assert(failedRequests.length === 0, `Failed HTTP requests: ${failedRequests.join("; ")}`);
    console.log("✓ (7) Zero console/page/HTTP errors and pager invariants verified");
  } finally {
    await chrome.close();
    try { daemonProc.kill("SIGTERM"); } catch {}
    await new Promise((r) => setTimeout(r, 200));
    try { daemonProc.kill("SIGKILL"); } catch {}
    fs.rmSync(tmpRoot, { recursive: true, force: true });
  }
}

main().catch((err) => {
  console.error("✗ Feedback History UX E2E test FAILED:", err.message || err);
  process.exit(1);
});
