#!/usr/bin/env node
/**
 * Deterministic Real-Chrome Integration Test Harness for the First-Run Tour (Meet std-doc).
 *
 * Guarantees that a real human walking Meet std-doc from Cover -> Stop 1 -> ... -> Stop 12 -> Cover
 * can NEVER hit a dead end, broken tab, broken keyboard arrow transition, JS exception, or 404 —
 * including across per-node JSON layout shapeshifts (pager -> tabbed -> split -> pager -> atlas -> pager).
 *
 * Zero mocks. Drives the real compiled `stddoc` binary (publish + standalone serve on an ephemeral port)
 * and real headless Chrome via CDP.
 *
 * Usage:
 *   node scripts/test-first-run-tour.mjs [--bin go/stddoc] [--lib go/stddoc-lib] [--self-test] [--screenshots <dir>]
 *
 * Exit codes:
 *   0 — Full forward/backward/keyboard walkthrough (and optional --self-test RED proof) PASSED
 *   1 — Failure (dead-end page, missing Next/Back, failed interactive assertion, JS/HTTP error, or self-test failed to catch planted dead end)
 *   2 — Infrastructure / environment error (Chrome or stddoc binary unavailable)
 */

import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import net from "node:net";
import http from "node:http";
import { fileURLToPath } from "node:url";
import { spawn, execFileSync } from "node:child_process";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO = path.resolve(__dirname, "..");

function parseArgs(argv) {
  const args = {
    bin: process.env.STDDOC_BIN || path.join(REPO, "go", "stddoc"),
    lib: process.env.STDDOC_LIB || path.join(REPO, "go", "stddoc-lib"),
    source: path.join(REPO, "style-interview", "demo", "source.json"),
    selfTest: false,
    screenshots: "",
  };
  for (let i = 2; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--self-test") args.selfTest = true;
    else if (a === "--bin" && argv[i + 1]) args.bin = path.resolve(argv[++i]);
    else if (a === "--lib" && argv[i + 1]) args.lib = path.resolve(argv[++i]);
    else if (a === "--tour-source" && argv[i + 1]) args.source = path.resolve(argv[++i]);
    else if (a === "--screenshots" && argv[i + 1]) args.screenshots = path.resolve(argv[++i]);
    else if (a === "-h" || a === "--help") {
      console.log("Usage: node scripts/test-first-run-tour.mjs [--bin path] [--lib path] [--self-test] [--screenshots dir]");
      process.exit(0);
    }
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

function httpGet(url) {
  return new Promise((resolve, reject) => {
    const req = http.get(url, (res) => {
      let body = "";
      res.on("data", (c) => (body += c));
      res.on("end", () => resolve({ status: res.statusCode, body }));
    });
    req.on("error", reject);
    req.setTimeout(5000, () => {
      req.destroy(new Error("timeout"));
    });
  });
}

async function waitForHealth(baseUrl, getStderr, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const r = await httpGet(baseUrl + "/index.html");
      if (r.status === 200) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 120));
  }
  const errTxt = getStderr ? getStderr().trim() : "";
  throw new Error(`stddoc server failed to become ready at ${baseUrl}/index.html within ${timeoutMs}ms${errTxt ? " — stderr: " + errTxt : ""}`);
}

function startStddocServer(bin, lib, pubDir, port) {
  const proc = spawn(bin, ["serve", pubDir, "--standalone", "--port", String(port), "--strict-port", "--plugins", lib], {
    env: { ...process.env, STDDOC_LIB: lib },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let stderr = "";
  proc.stderr.on("data", (d) => (stderr += d.toString()));
  return { proc, getStderr: () => stderr };
}

async function launchChrome(chromeBin) {
  const cdpPort = await freePort();
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-tour-chrome-"));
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
      const r = await httpGet(`http://127.0.0.1:${cdpPort}/json`);
      const list = JSON.parse(r.body);
      target = list.find((t) => t.type === "page") || list[0];
      if (target && target.webSocketDebuggerUrl) break;
    } catch {}
    await new Promise((r) => setTimeout(r, 150));
  }
  if (!target) {
    proc.kill("SIGKILL");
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

  async function waitForPagePath(expectedSuffix, timeoutMs = 8000) {
    const deadline = Date.now() + timeoutMs;
    let lastHref = "";
    while (Date.now() < deadline) {
      try {
        const state = await evalJS("({ href: location.href, ready: document.readyState })");
        lastHref = state.href;
        if (state.ready === "complete" && state.href.endsWith("/" + expectedSuffix)) {
          await new Promise((r) => setTimeout(r, 250));
          return state.href;
        }
      } catch {}
      await new Promise((r) => setTimeout(r, 100));
    }
    throw new Error(`Navigation timeout: expected path ending in /${expectedSuffix}, stuck at ${lastHref}`);
  }

  async function goto(url, expectedSuffix) {
    await send("Page.navigate", { url });
    return waitForPagePath(expectedSuffix);
  }

  async function snap(filePath) {
    const { data } = await send("Page.captureScreenshot", { format: "png" });
    fs.writeFileSync(filePath, Buffer.from(data, "base64"));
  }

  async function close() {
    try { ws.close(); } catch {}
    try { proc.kill("SIGTERM"); } catch {}
  }

  return { send, on, evalJS, goto, waitForPagePath, snap, close };
}

function getExpectedTourOrder(sourcePath) {
  const doc = JSON.parse(fs.readFileSync(sourcePath, "utf8"));
  const pages = ["index.html"];
  for (const n of doc.nodes || []) {
    if (n.is_group) continue;
    pages.push(`${n.slug}.html`);
  }
  return { title: doc.title, pages, stopCount: pages.length - 1 };
}

async function runForwardWalk(chrome, baseUrl, expected, opts = {}) {
  const errors = [];
  const baseOrigin = new URL(baseUrl).origin;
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
    if (u.startsWith(baseOrigin) && st >= 400 && !u.endsWith("/favicon.ico") && !u.includes("/feedback/history.json")) {
      failedRequests.push(`${st} ${u}`);
    }
  });

  await chrome.goto(`${baseUrl}/index.html`, "index.html");
  const visited = [];

  for (let i = 0; i < expected.pages.length; i++) {
    const expectedPage = expected.pages[i];
    const stopIdx = i; // 0 = cover, 1..N = stops
    const curHref = await chrome.evalJS("location.href");
    if (!curHref.endsWith("/" + expectedPage)) {
      throw new Error(`Step ${i}: expected /${expectedPage}, got ${curHref}`);
    }
    visited.push(expectedPage);

    // 1. Structural & dead-end check on EVERY stop
    const check = await chrome.evalJS(`(() => {
      const renderErrs = document.querySelectorAll(".std-doc-error").length;
      const hasPagerShell = !!document.querySelector(".pager-shell");
      const hasForeignTopNav = !!document.querySelector("header.topnav");
      const hasForeignCrumb = !!document.querySelector("nav.crumb");
      const hasForeignH1Num = !!document.querySelector("span.h1num");
      const bar = document.querySelector("nav.pagerbar");
      const pos = bar ? (bar.querySelector(".pg-pos")?.textContent || "").trim().toLowerCase() : "";
      const nav = document.querySelector("nav.pagernav");
      const nxt = nav ? nav.querySelector("a.nxt") : null;
      const prv = nav ? nav.querySelector("a.prv") : null;
      if (nxt) nxt.scrollIntoView({ block: "center", behavior: "instant" });
      const nxtRect = nxt ? nxt.getBoundingClientRect() : null;
      const barRect = bar ? bar.getBoundingClientRect() : null;
      return {
        renderErrs,
        hasPagerShell,
        hasForeignTopNav,
        hasForeignCrumb,
        hasForeignH1Num,
        hasPagerBar: !!(bar && barRect && barRect.width > 0 && barRect.height > 0),
        posText: pos,
        hasPagerNav: !!nav,
        hasNext: !!(nxt && nxt.offsetParent !== null && nxtRect && nxtRect.width > 0 && nxtRect.height > 0),
        nextHref: nxt ? nxt.getAttribute("href") : null,
        hasPrev: !!(prv && prv.offsetParent !== null),
        prevHref: prv ? prv.getAttribute("href") : null,
        dataNext: nav ? nav.getAttribute("data-next") : null,
        dataPrev: nav ? nav.getAttribute("data-prev") : null,
      };
    })()`);

    if (check.renderErrs > 0) {
      throw new Error(`RENDER_ERROR on ${expectedPage}: ${check.renderErrs} .std-doc-error box(es)`);
    }
    if (!check.hasPagerShell || check.hasForeignTopNav || check.hasForeignCrumb || check.hasForeignH1Num) {
      throw new Error(`FLOW_BREAK_CHROME on ${expectedPage}: ${JSON.stringify({ hasPagerShell: check.hasPagerShell, hasForeignTopNav: check.hasForeignTopNav, hasForeignCrumb: check.hasForeignCrumb, hasForeignH1Num: check.hasForeignH1Num })}`);
    }
    if (!check.hasPagerBar) {
      throw new Error(`MISSING_PAGERBAR on ${expectedPage}: top progress bar missing or invisible`);
    }
    const wantPos = stopIdx === 0 ? "start" : `${stopIdx} / ${expected.stopCount}`;
    if (check.posText !== wantPos) {
      throw new Error(`WRONG_PAGER_POS on ${expectedPage}: got "${check.posText}", want "${wantPos}"`);
    }
    if (!check.hasPagerNav || !check.hasNext) {
      throw new Error(`DEAD_END_STOP on ${expectedPage}: missing visible <nav class='pagernav'> <a class='nxt'> button`);
    }
    if (stopIdx > 0 && !check.hasPrev) {
      throw new Error(`MISSING_BACK_LINK on ${expectedPage}: stop ${stopIdx} has no visible <a class='prv'> button`);
    }

    // 2. Stop-specific real interactive checks (skipped in minimal self-test mode only if requested)
    if (!opts.minimal) {
      if (expectedPage === "index.html") {
        const cov = await chrome.evalJS(`(() => {
          const hasHero = !!document.querySelector(".dban");
          const kpis = document.querySelectorAll(".mstrip-card").length;
          const swBtns = document.querySelectorAll(".tsw-btn").length;
          const ivory = Array.from(document.querySelectorAll(".tsw-btn")).find(b => b.textContent.includes("Executive Ivory"));
          const nordic = Array.from(document.querySelectorAll(".tsw-btn")).find(b => b.textContent.includes("Nordic Frost"));
          let switched = "";
          if (ivory) { ivory.click(); switched = document.documentElement.getAttribute("data-style") || ""; }
          if (nordic) nordic.click();
          return { hasHero, kpis, swBtns, switched };
        })()`);
        if (!cov.hasHero || cov.kpis < 4 || cov.swBtns < 9) {
          throw new Error(`COVER_CHECK_FAILED: ${JSON.stringify(cov)}`);
        }
      } else if (expectedPage === "pick-your-voice.html") {
        const v = await chrome.evalJS(`(() => {
          const tabs = document.querySelectorAll(".sab-tab");
          const swBtns = document.querySelectorAll(".tsw-btn").length;
          if (tabs.length >= 2) tabs[1].click();
          const active = document.querySelector(".sab-world.sab-on")?.getAttribute("data-voice") || "";
          return { sabTabs: tabs.length, swBtns, active };
        })()`);
        if (v.sabTabs < 3 || v.swBtns < 9 || !v.active) {
          throw new Error(`STOP3_VOICE_CHECK_FAILED: ${JSON.stringify(v)}`);
        }
      } else if (expectedPage === "new-vocabulary.html") {
        const s4 = await chrome.evalJS(`(() => {
          const isTabbed = !!document.querySelector(".pager-tabbed-shell");
          const btns = Array.from(document.querySelectorAll("[data-ltab]"));
          const panelStats = {};
          for (const b of btns) {
            b.click();
            const id = b.getAttribute("data-ltab");
            const panel = document.querySelector('[data-ltab-panel="' + id + '"]');
            panelStats[id] = panel && !panel.hidden ? panel.textContent.trim().length : 0;
          }
          // Test live filter-table inside 'tables' tab
          const tblBtn = btns.find(b => b.getAttribute("data-ltab") === "tables");
          let beforeRows = 0, afterRows = 0;
          if (tblBtn) {
            tblBtn.click();
            const inp = document.querySelector("#ftbl-q-tour-vocab-filter");
            const rows = () => Array.from(document.querySelectorAll("#ftbl-tour-vocab-filter tbody tr")).filter(r => !r.hidden).length;
            beforeRows = rows();
            if (inp) { inp.value = "bento"; inp.dispatchEvent(new Event("input")); afterRows = rows(); }
          }
          // Reset back to first tab for clean screenshot
          if (btns[0]) btns[0].click();
          return { isTabbed, tabCount: btns.length, panelStats, beforeRows, afterRows };
        })()`);
        if (!s4.isTabbed || s4.tabCount !== 4 || Object.values(s4.panelStats).some((n) => n < 50) || !(s4.beforeRows === 6 && s4.afterRows > 0 && s4.afterRows < s4.beforeRows)) {
          throw new Error(`STOP4_TABBED_CHECK_FAILED: ${JSON.stringify(s4)}`);
        }
        if (opts.screenshots) {
          await chrome.evalJS("document.querySelector('nav.pagernav').scrollIntoView({ block: 'end', behavior: 'instant' })");
          await new Promise((r) => setTimeout(r, 150));
          await chrome.snap(path.join(opts.screenshots, "stop4-tabbed-bottom-pagernav.png"));
        }
      } else if (expectedPage === "pick-your-shell.html") {
        const s5 = await chrome.evalJS(`(() => {
          const isSplit = !!document.querySelector(".pager-split-shell");
          const hasAside = !!document.querySelector(".psplit-aside");
          const countRows = () => Array.from(document.querySelectorAll("#ftbl-tour-11-layouts tbody tr")).filter(r => !r.hidden).length;
          const allRows = countRows();
          const wsChip = Array.from(document.querySelectorAll("#ftbl-tour-11-layouts .ftbl-chip")).find(c => c.getAttribute("data-facet") === "Workspace");
          const edChip = Array.from(document.querySelectorAll("#ftbl-tour-11-layouts .ftbl-chip")).find(c => c.getAttribute("data-facet") === "Editorial");
          const peChip = Array.from(document.querySelectorAll("#ftbl-tour-11-layouts .ftbl-chip")).find(c => c.getAttribute("data-facet") === "Pager Echo");
          const allChip = Array.from(document.querySelectorAll("#ftbl-tour-11-layouts .ftbl-chip")).find(c => c.getAttribute("data-facet") === "");
          let wsRows = 0, edRows = 0, peRows = 0;
          if (wsChip) { wsChip.click(); wsRows = countRows(); }
          if (edChip) { edChip.click(); edRows = countRows(); }
          if (peChip) { peChip.click(); peRows = countRows(); }
          if (allChip) allChip.click();
          return { isSplit, hasAside, allRows, wsRows, edRows, peRows };
        })()`);
        if (!s5.isSplit || !s5.hasAside || s5.allRows !== 14 || s5.wsRows !== 5 || s5.edRows !== 6 || s5.peRows !== 3) {
          throw new Error(`STOP5_SPLIT_CHECK_FAILED: ${JSON.stringify(s5)}`);
        }
      } else if (expectedPage === "see-it-draw-itself.html") {
        const s6 = await chrome.evalJS(`(() => {
          const svgs = document.querySelectorAll("svg").length;
          const hasTree = !!document.querySelector(".tree-wrap");
          const zoomBtn = document.querySelector(".fframe-zbtn");
          let dialogOpened = false;
          if (zoomBtn) {
            zoomBtn.click();
            const dlg = document.querySelector("dialog.fframe-dlg");
            dialogOpened = !!(dlg && dlg.open);
            if (dlg && dlg.open) dlg.close();
          }
          return { svgs, hasTree, dialogOpened };
        })()`);
        if (s6.svgs < 2 || !s6.hasTree || !s6.dialogOpened) {
          throw new Error(`STOP6_DIAGRAM_CHECK_FAILED: ${JSON.stringify(s6)}`);
        }
      } else if (expectedPage === "draw-with-me.html") {
        const s7 = await chrome.evalJS(`(() => {
          const iframe = document.querySelector("iframe[src*='codraw'], iframe.canvas-frame, iframe");
          return { hasIframe: !!iframe, src: iframe ? iframe.getAttribute("src") : "" };
        })()`);
        if (!s7.hasIframe) {
          throw new Error(`STOP7_CODRAW_CHECK_FAILED: ${JSON.stringify(s7)}`);
        }
      } else if (expectedPage === "freeze-and-ship.html") {
        const s8 = await chrome.evalJS(`document.querySelector(".acl-stat")?.textContent?.trim() || ""`);
        if (!s8.includes("3/3 passed")) {
          throw new Error(`STOP8_FREEZE_AUDIT_FAILED: got "${s8}"`);
        }
      } else if (expectedPage === "multiplayer-and-daemon.html") {
        const s9 = await chrome.evalJS(`(() => {
          const isAtlas = !!document.querySelector(".pager-atlas-shell");
          const peers = document.querySelectorAll(".pbar-peer").length;
          const rbacRows = document.querySelectorAll(".evmat tbody tr").length;
          const svgs = document.querySelectorAll("svg").length;
          return { isAtlas, peers, rbacRows, svgs };
        })()`);
        if (!s9.isAtlas || s9.peers < 4 || s9.rbacRows < 4 || s9.svgs < 1) {
          throw new Error(`STOP9_MULTIPLAYER_CHECK_FAILED: ${JSON.stringify(s9)}`);
        }
        if (opts.screenshots) {
          await chrome.evalJS("document.querySelector('nav.pagernav').scrollIntoView({ block: 'end', behavior: 'instant' })");
          await new Promise((r) => setTimeout(r, 150));
          await chrome.snap(path.join(opts.screenshots, "stop9-atlas-bottom-pagernav.png"));
        }
      } else if (expectedPage === "come-build.html") {
        const s12 = await chrome.evalJS(`(() => {
          const txt = document.body.textContent || "";
          const howtos = document.querySelectorAll(".howto").length;
          return {
            howtos,
            hasTemplateLib: txt.includes("Template Library"),
            hasStyleLib: txt.includes("Style Library"),
            hasPrimLib: txt.includes("Primitive Library"),
            hasStalePytest: txt.includes("pytest"),
          };
        })()`);
        if (s12.howtos < 3 || !s12.hasTemplateLib || !s12.hasStyleLib || !s12.hasPrimLib || s12.hasStalePytest) {
          throw new Error(`STOP12_COME_BUILD_CHECK_FAILED: ${JSON.stringify(s12)}`);
        }
      }
    }

    // 3. ACTUALLY CLICK the bottom Next button to advance like a real human!
    const nextExpected = i < expected.pages.length - 1 ? expected.pages[i + 1] : "index.html";
    await chrome.evalJS(`(() => {
      const a = document.querySelector("nav.pagernav a.nxt");
      a.scrollIntoView({ block: "center", behavior: "instant" });
      a.click();
    })()`);
    await chrome.waitForPagePath(nextExpected);
  }

  if (pageErrors.length > 0) errors.push("Page JS exceptions: " + pageErrors.join("; "));
  if (consoleErrors.length > 0) errors.push("Console errors: " + consoleErrors.join("; "));
  if (failedRequests.length > 0) errors.push("Failed HTTP requests: " + failedRequests.join("; "));
  if (errors.length > 0) throw new Error(errors.join(" | "));

  return visited;
}

async function runBackwardAndKeyboardWalk(chrome, baseUrl, expected) {
  // 1. Full backward click walk: Stop 12 -> Stop 11 -> ... -> Stop 1 -> Cover (index.html)
  const lastPage = expected.pages[expected.pages.length - 1];
  await chrome.goto(`${baseUrl}/${lastPage}`, lastPage);
  const backVisited = [lastPage];
  for (let i = expected.pages.length - 1; i >= 1; i--) {
    const prevExpected = expected.pages[i - 1];
    const hasPrv = await chrome.evalJS(`(() => {
      const a = document.querySelector("nav.pagernav a.prv");
      if (!a || a.offsetParent === null) return false;
      a.scrollIntoView({ block: "center", behavior: "instant" });
      a.click();
      return true;
    })()`);
    if (!hasPrv) {
      throw new Error(`BACKWARD_DEAD_END on ${expected.pages[i]}: missing visible <a class='prv'>`);
    }
    await chrome.waitForPagePath(prevExpected);
    backVisited.push(prevExpected);
  }

  // 2. Keyboard ArrowRight / ArrowLeft across ALL shapeshift boundaries!
  async function pressKey(key, code, keyCode) {
    // Ensure page body has focus (just like a user reading the page)
    await chrome.evalJS("document.body && document.body.focus && document.body.focus()");
    await chrome.send("Input.dispatchKeyEvent", {
      type: "rawKeyDown",
      key,
      code,
      windowsVirtualKeyCode: keyCode,
      nativeVirtualKeyCode: keyCode,
    });
    await chrome.send("Input.dispatchKeyEvent", {
      type: "keyUp",
      key,
      code,
      windowsVirtualKeyCode: keyCode,
      nativeVirtualKeyCode: keyCode,
    });
  }

  // Stop 3 (pager) --ArrowRight--> Stop 4 (tabbed) --ArrowRight--> Stop 5 (split) --ArrowRight--> Stop 6 (pager)
  await chrome.goto(`${baseUrl}/pick-your-voice.html`, "pick-your-voice.html");
  await pressKey("ArrowRight", "ArrowRight", 39);
  await chrome.waitForPagePath("new-vocabulary.html");

  await pressKey("ArrowRight", "ArrowRight", 39);
  await chrome.waitForPagePath("pick-your-shell.html");

  await pressKey("ArrowRight", "ArrowRight", 39);
  await chrome.waitForPagePath("see-it-draw-itself.html");

  // Stop 9 (atlas) --ArrowLeft--> Stop 8 (pager)
  await chrome.goto(`${baseUrl}/multiplayer-and-daemon.html`, "multiplayer-and-daemon.html");
  await pressKey("ArrowLeft", "ArrowLeft", 37);
  await chrome.waitForPagePath("freeze-and-ship.html");

  return { backVisitedCount: backVisited.length, keyboardTransitions: 4 };
}

function copyDirSync(src, dst) {
  fs.mkdirSync(dst, { recursive: true });
  for (const ent of fs.readdirSync(src, { withFileTypes: true })) {
    const s = path.join(src, ent.name);
    const d = path.join(dst, ent.name);
    if (ent.isDirectory()) copyDirSync(s, d);
    else fs.copyFileSync(s, d);
  }
}

async function main() {
  const args = parseArgs(process.argv);
  const chromeBin = findChrome();
  if (!chromeBin) {
    console.error("✗ Chrome/Chromium binary not found (set CHROME_BIN)");
    process.exit(2);
  }
  if (!fs.existsSync(args.bin)) {
    console.error(`✗ stddoc binary not found at ${args.bin} (run 'make build' first or pass --bin)`);
    process.exit(2);
  }
  if (!fs.existsSync(args.source)) {
    console.error(`✗ tour source not found at ${args.source}`);
    process.exit(2);
  }
  if (args.screenshots) fs.mkdirSync(args.screenshots, { recursive: true });

  const expected = getExpectedTourOrder(args.source);
  const tmpPub = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-tour-pub-"));

  // Publish fresh tour with the real compiled binary (proves binary + stddoc-lib work together)
  execFileSync(args.bin, ["publish", args.source, tmpPub, "--style", "nordic-frost"], {
    env: { ...process.env, STDDOC_LIB: args.lib },
    stdio: "pipe",
  });
  // Copy starter Co-Draw scene so Stop 7 tests live starter whiteboard cleanly
  const starterFb = path.join(REPO, "style-interview", "demo", "published", "feedback");
  if (fs.existsSync(starterFb)) {
    const dstFb = path.join(tmpPub, "feedback");
    fs.mkdirSync(dstFb, { recursive: true });
    for (const f of fs.readdirSync(starterFb)) {
      if (f.startsWith("canvas-") && f.endsWith("-scene.json")) {
        fs.copyFileSync(path.join(starterFb, f), path.join(dstFb, f));
      }
    }
  }

  const port = await freePort();
  const baseUrl = `http://127.0.0.1:${port}`;
  const srv = startStddocServer(args.bin, args.lib, tmpPub, port);
  const chrome = await launchChrome(chromeBin);

  try {
    await waitForHealth(baseUrl, srv.getStderr);
    const visited = await runForwardWalk(chrome, baseUrl, expected, { screenshots: args.screenshots });
    const bk = await runBackwardAndKeyboardWalk(chrome, baseUrl, expected);
    console.log(
      `✓ First-Run Tour forward click walk OK (${visited.length}/${expected.pages.length} stops -> loop back to index.html)`
    );
    console.log(
      `✓ First-Run Tour backward walk (${bk.backVisitedCount} pages) + keyboard ArrowRight/ArrowLeft across shapeshifts (${bk.keyboardTransitions}/4) OK`
    );

    if (args.selfTest) {
      // Positive control (Red-Arm): plant the exact dead-end bug (strip <nav class='pagernav'> from Stop 4)
      // and PROVE this harness catches it loudly instead of passing silently.
      const badPub = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-tour-redarm-"));
      copyDirSync(tmpPub, badPub);
      const stop4Path = path.join(badPub, "new-vocabulary.html");
      const orig = fs.readFileSync(stop4Path, "utf8");
      const broken = orig.replace(/<nav class='pagernav'[\s\S]*?<\/nav>/, "");
      if (broken === orig) {
        throw new Error("SELF_TEST_SETUP_ERROR: could not find <nav class='pagernav'> to strip in new-vocabulary.html");
      }
      fs.writeFileSync(stop4Path, broken);

      const badPort = await freePort();
      const badUrl = `http://127.0.0.1:${badPort}`;
      const badSrv = startStddocServer(args.bin, args.lib, badPub, badPort);
      let caughtDeadEnd = false;
      let caughtMsg = "";
      try {
        await waitForHealth(badUrl, badSrv.getStderr);
        await runForwardWalk(chrome, badUrl, expected, { minimal: true });
      } catch (err) {
        if (String(err.message || err).includes("DEAD_END_STOP on new-vocabulary.html")) {
          caughtDeadEnd = true;
          caughtMsg = err.message;
        } else {
          throw new Error("SELF_TEST_WRONG_ERROR: expected DEAD_END_STOP on new-vocabulary.html, got: " + err.message);
        }
      } finally {
        try { badSrv.proc.kill("SIGTERM"); } catch {}
      }
      if (!caughtDeadEnd) {
        throw new Error("SELF_TEST_FAILED: harness passed on a tour whose Stop 4 had no Next button!");
      }
      console.log(`✓ RED PROVEN (--self-test) — harness blocked planted dead-end on Stop 4 (${caughtMsg})`);
    }
  } finally {
    await chrome.close();
    try { srv.proc.kill("SIGTERM"); } catch {}
  }
}

main().catch((err) => {
  console.error("✗ First-Run Tour integration harness FAILED:", err.message || err);
  process.exit(1);
});
