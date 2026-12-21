#!/usr/bin/env node
/**
 * Pillar 6 — Live-Chrome Living-UX, Mobile, Cross-Voice, Controls, Search & Tour Torture
 *
 * Contract:
 *   0 = PASS | 1 = FAIL | 2 = USAGE | 3 = REFUSED
 *
 * Flags:
 *   --bin <path>     Path to stddoc binary (default: go/stddoc)
 *   --lib <path>     Path to stddoc-lib dir (default: go/stddoc-lib)
 *   --out <json>     Write structured JSON report to <json>
 *   --selftest       Prove CLI contract (unknown flag -> 2, missing bin/Chrome -> 3)
 *   --help, -h       Show usage and exit 0
 */

import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import net from "node:net";
import http from "node:http";
import { fileURLToPath } from "node:url";
import { spawn, execFileSync, spawnSync } from "node:child_process";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO = path.resolve(__dirname, "..", "..");

const EXIT_PASS = 0;
const EXIT_FAIL = 1;
const EXIT_USAGE = 2;
const EXIT_REFUSED = 3;

function usage() {
  return [
    "Usage: node scripts/pillars/p6_browser_living_ux.mjs [options]",
    "",
    "Options:",
    "  --bin <path>   Path to stddoc binary (default: $STDDOC_BIN or go/stddoc)",
    "  --lib <path>   Path to stddoc-lib dir (default: $STDDOC_LIB or go/stddoc-lib)",
    "  --out <json>   Write structured JSON report to path",
    "  --selftest     Verify exit codes (unknown flag -> 2, missing bin/Chrome -> 3)",
    "  --help, -h     Print help and exit 0",
  ].join("\n");
}

function parseArgs(argv) {
  const args = {
    bin: process.env.STDDOC_BIN || path.join(REPO, "go", "stddoc"),
    lib: process.env.STDDOC_LIB || path.join(REPO, "go", "stddoc-lib"),
    out: "",
    selftest: false,
    help: false,
  };
  for (let i = 2; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--help" || a === "-h") {
      args.help = true;
    } else if (a === "--selftest") {
      args.selftest = true;
    } else if (a === "--bin") {
      if (i + 1 >= argv.length) return { error: "missing value for --bin" };
      args.bin = path.resolve(argv[++i]);
    } else if (a === "--lib") {
      if (i + 1 >= argv.length) return { error: "missing value for --lib" };
      args.lib = path.resolve(argv[++i]);
    } else if (a === "--out") {
      if (i + 1 >= argv.length) return { error: "missing value for --out" };
      args.out = path.resolve(argv[++i]);
    } else {
      return { error: `unknown flag or argument: ${a}` };
    }
  }
  return { args };
}

function writeOut(outPath, payload) {
  if (!outPath) return;
  fs.mkdirSync(path.dirname(outPath), { recursive: true });
  fs.writeFileSync(outPath, JSON.stringify(payload, null, 2) + "\n", "utf8");
}

function findChrome() {
  if (process.env.CHROME_BIN !== undefined) {
    return process.env.CHROME_BIN && fs.existsSync(process.env.CHROME_BIN)
      ? process.env.CHROME_BIN
      : "";
  }
  const candidates = [
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
  ];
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
        res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body }));
      }
    );
    req.on("error", reject);
    req.setTimeout(8000, () => req.destroy(new Error("http request timeout")));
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
  throw new Error(`stddoc daemon not ready at ${baseUrl}/health${errTxt ? ": " + errTxt : ""}`);
}

function assert(cond, msg) {
  if (!cond) throw new Error(msg);
}

function assertViewportFits(measure, maxWidth = 375, label = "element") {
  assert(
    measure && measure.left >= 0 && measure.right <= maxWidth,
    `${label} overflows ${maxWidth}px viewport: ${JSON.stringify(measure)}`
  );
  assert(
    measure.scrollWidth <= maxWidth,
    `document.scrollWidth (${measure.scrollWidth}) > ${maxWidth} on ${label}`
  );
}

function assertNoW2Xss(xssState) {
  assert(xssState && xssState.w2xss === undefined, `XSS executed: window.__w2xss=${xssState?.w2xss}`);
  assert(!xssState.hasImgTag, `unescaped <img> injected into #cf-editor-quote: ${xssState.quoteText}`);
  assert(
    typeof xssState.quoteText === "string" && xssState.quoteText.includes('<img src=x onerror="window.__w2xss=1">'),
    `expected escaped literal data-cf-id in quote, got: ${xssState?.quoteText}`
  );
}

function assertLocalSvgPanZoom(mmdResp) {
  assert(mmdResp && mmdResp.status === 200, `GET /d/p6-w2-mmd/index.html returned ${mmdResp?.status}`);
  assert(
    typeof mmdResp.body === "string" && mmdResp.body.includes("/lib/vendor/svg-pan-zoom.min.js"),
    "served mermaid page missing local /lib/vendor/svg-pan-zoom.min.js in <head>"
  );
  assert(
    !mmdResp.body.includes("cdn.jsdelivr.net/npm/svg-pan-zoom"),
    "served mermaid page still references cdn.jsdelivr.net/npm/svg-pan-zoom"
  );
}

function assertWcagContrast(rows, label = "theme", minRatio = 4.5) {
  assert(Array.isArray(rows) && rows.length > 0, `${label}: empty contrast measurement rows`);
  for (const r of rows) {
    assert(!r.missing, `${label} ${r.name}: element missing`);
    assert(
      typeof r.ratio === "number" && r.ratio >= minRatio,
      `${label} ${r.name}: contrast ${r.ratio}:1 < ${minRatio}:1 (fg=${JSON.stringify(r.fgRGB)} bg=${JSON.stringify(r.bgRGB)})`
    );
  }
}

function publishDoc(bin, lib, workDir, name, sourceObj, extraArgs = []) {
  const srcPath = path.join(workDir, `${name}.source.json`);
  const outDir = path.join(workDir, `${name}-pub`);
  fs.writeFileSync(srcPath, JSON.stringify(sourceObj, null, 2), "utf8");
  execFileSync(bin, ["publish", srcPath, outDir, "--plugins", lib, ...extraArgs], {
    env: { ...process.env, STDDOC_LIB: lib },
    stdio: ["ignore", "pipe", "pipe"],
  });
  return outDir;
}

async function mountDoc(baseUrl, dir, slug, extraOpts = {}) {
  const resp = await httpReq(baseUrl + "/api/v1/mounts", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ dir, slug, note: `p6-${slug}`, ...extraOpts }),
  });
  assert(resp.status === 200 || resp.status === 201, `mount ${slug} failed: ${resp.status} ${resp.body}`);
  const data = JSON.parse(resp.body);
  const stateDir = data.mount?.state_dir || data.state_dir;
  assert(stateDir, `missing state_dir for ${slug}: ${resp.body}`);
  return stateDir;
}

function startStaticServer(rootDir) {
  const requests = [];
  const mimeMap = {
    ".html": "text/html; charset=utf-8",
    ".js": "application/javascript; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".json": "application/json; charset=utf-8",
    ".svg": "image/svg+xml",
    ".png": "image/png",
  };
  const baseAbs = path.resolve(rootDir);
  const server = http.createServer((req, res) => {
    const reqUrl = new URL(req.url || "/", "http://127.0.0.1");
    let rel = decodeURIComponent(reqUrl.pathname);
    if (rel === "/") rel = "/index.html";
    const target = path.resolve(baseAbs, "." + rel);
    if (target !== baseAbs && !target.startsWith(baseAbs + path.sep)) {
      requests.push({ path: reqUrl.pathname, status: 403 });
      res.writeHead(403);
      res.end("forbidden");
      return;
    }
    if (!fs.existsSync(target) || fs.statSync(target).isDirectory()) {
      requests.push({ path: reqUrl.pathname, status: 404 });
      res.writeHead(404);
      res.end("not found");
      return;
    }
    const ext = path.extname(target).toLowerCase();
    requests.push({ path: reqUrl.pathname, status: 200 });
    res.writeHead(200, { "Content-Type": mimeMap[ext] || "application/octet-stream" });
    fs.createReadStream(target).pipe(res);
  });
  return {
    requests,
    listen: () =>
      new Promise((resolve, reject) => {
        server.on("error", reject);
        server.listen(0, "127.0.0.1", () => resolve(server.address().port));
      }),
    close: () =>
      new Promise((resolve) => {
        server.close(() => resolve());
      }),
  };
}

async function launchChrome(chromeBin, spawnedPids) {
  const cdpPort = await freePort();
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-p6-chrome-"));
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
  if (proc.pid) spawnedPids.add(proc.pid);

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
    try { proc.kill("SIGKILL"); } catch {}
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
      const desc =
        res.exceptionDetails.exception?.description ||
        res.exceptionDetails.text ||
        JSON.stringify(res.exceptionDetails);
      throw new Error("JS exception in evaluate: " + desc);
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
    throw new Error(
      `Timeout waiting for ${label}: lastVal=${JSON.stringify(lastVal)} lastErr=${lastErr ? lastErr.message : ""}`
    );
  }

  async function goto(url, waitForFeedback = true) {
    await send("Page.navigate", { url });
    if (waitForFeedback) {
      await waitFor(
        "({ ready: document.readyState, init: !!window.__claudeFeedbackInit })",
        (v) => v && v.ready === "complete" && v.init,
        "served page ready"
      );
    } else {
      await waitFor(
        "document.readyState",
        (v) => v === "complete",
        "static page ready"
      );
    }
    await new Promise((r) => setTimeout(r, 200));
  }

  async function close() {
    try { ws.close(); } catch {}
    try { proc.kill("SIGTERM"); } catch {}
    await new Promise((r) => setTimeout(r, 150));
    try { proc.kill("SIGKILL"); } catch {}
  }

  return { send, on, evalJS, waitFor, goto, close, proc };
}

function runSelfTest(outPath) {
  const start = Date.now();
  const checks = [];
  const runCase = (id, extraArgs, envOverride, expectedExit) => {
    const res = spawnSync(process.execPath, [__filename, ...extraArgs], {
      env: { ...process.env, ...envOverride },
      encoding: "utf8",
    });
    if (res.status === expectedExit) {
      checks.push({ id, status: "PASS", detail: `exit=${res.status} as expected` });
    } else {
      checks.push({
        id,
        status: "FAIL",
        detail: `expected exit ${expectedExit}, got ${res.status} (stderr=${(res.stderr || "").trim()})`,
      });
    }
  };

  runCase("ST.unknown-flag", ["--definitely-unknown-flag"], {}, EXIT_USAGE);
  runCase("ST.missing-bin", ["--bin", "/nonexistent/stddoc-missing-xyz"], {}, EXIT_REFUSED);
  runCase("ST.missing-chrome", [], { CHROME_BIN: "/nonexistent/chrome-missing-xyz" }, EXIT_REFUSED);

  {
    const detectorErrs = [];
    const expectThrows = (label, fn) => {
      try {
        fn();
        detectorErrs.push(`${label} unexpectedly passed`);
      } catch {}
    };

    try {
      assertViewportFits({ left: 8, right: 367, width: 359, scrollWidth: 375 }, 375, "valid");
      assertNoW2Xss({ w2xss: undefined, hasImgTag: false, quoteText: '<img src=x onerror="window.__w2xss=1">' });
      assertLocalSvgPanZoom({ status: 200, body: '<script src="/lib/vendor/svg-pan-zoom.min.js"></script>' });
      assertWcagContrast([{ name: ".cf-q label", ratio: 15.8, fgRGB: [31, 35, 40], bgRGB: [255, 255, 255] }], "valid");
    } catch (e) {
      detectorErrs.push(`positive control failed: ${e.message}`);
    }

    expectThrows("viewport-overflow", () =>
      assertViewportFits({ left: -23, right: 357, width: 380, scrollWidth: 375 }, 375, "planted-overflow")
    );
    expectThrows("w2xss=1", () =>
      assertNoW2Xss({ w2xss: 1, hasImgTag: false, quoteText: '<img src=x onerror="window.__w2xss=1">' })
    );
    expectThrows("cdn-svg-pan-zoom", () =>
      assertLocalSvgPanZoom({
        status: 200,
        body: '<script src="/lib/vendor/svg-pan-zoom.min.js"></script><script src="https://cdn.jsdelivr.net/npm/svg-pan-zoom@3.6.1/dist/svg-pan-zoom.min.js"></script>',
      })
    );
    expectThrows("low-contrast", () =>
      assertWcagContrast([{ name: ".cf-q label", ratio: 1.48, fgRGB: [203, 213, 225], bgRGB: [255, 255, 255] }], "planted-low-contrast")
    );

    if (detectorErrs.length === 0) {
      checks.push({
        id: "ST.detector-red-control",
        status: "PASS",
        detail: "viewport-overflow, w2xss=1, cdn.jsdelivr.net/npm/svg-pan-zoom, and low-contrast all caught RED (positive controls passed)",
      });
    } else {
      checks.push({ id: "ST.detector-red-control", status: "FAIL", detail: detectorErrs.join("; ") });
    }
  }

  const failed = checks.filter((c) => c.status === "FAIL").length;
  const passed = checks.length - failed;
  const exitCode = failed === 0 ? EXIT_PASS : EXIT_FAIL;
  const report = {
    pillar: 6,
    name: "browser-living-ux-selftest",
    status: failed === 0 ? "PASS" : "FAIL",
    exit_code: exitCode,
    duration_ms: Date.now() - start,
    total: checks.length,
    passed,
    failed,
    checks,
  };
  writeOut(outPath, report);
  for (const c of checks) {
    console.log(`${c.status === "PASS" ? "✓" : "✗"} ${c.id}: ${c.detail}`);
  }
  process.exit(exitCode);
}

async function main() {
  const t0 = Date.now();
  const parsed = parseArgs(process.argv);
  if (parsed.error) {
    console.error(`USAGE ERROR: ${parsed.error}\n\n${usage()}`);
    process.exit(EXIT_USAGE);
  }
  const { args } = parsed;
  if (args.help) {
    console.log(usage());
    process.exit(EXIT_PASS);
  }
  if (args.selftest) {
    runSelfTest(args.out);
    return;
  }

  const chromeBin = findChrome();
  if (!chromeBin) {
    const msg = "Chrome/Chromium binary not found (set CHROME_BIN)";
    console.error(`REFUSED: ${msg}`);
    writeOut(args.out, {
      pillar: 6,
      name: "browser-living-ux",
      status: "REFUSED",
      exit_code: EXIT_REFUSED,
      duration_ms: Date.now() - t0,
      passed: 0,
      failed: 0,
      error: msg,
      checks: [],
    });
    process.exit(EXIT_REFUSED);
  }
  if (!fs.existsSync(args.bin)) {
    const msg = `stddoc binary not found at ${args.bin}`;
    console.error(`REFUSED: ${msg}`);
    writeOut(args.out, {
      pillar: 6,
      name: "browser-living-ux",
      status: "REFUSED",
      exit_code: EXIT_REFUSED,
      duration_ms: Date.now() - t0,
      passed: 0,
      failed: 0,
      error: msg,
      checks: [],
    });
    process.exit(EXIT_REFUSED);
  }
  if (!fs.existsSync(args.lib)) {
    const msg = `stddoc-lib directory not found at ${args.lib}`;
    console.error(`REFUSED: ${msg}`);
    writeOut(args.out, {
      pillar: 6,
      name: "browser-living-ux",
      status: "REFUSED",
      exit_code: EXIT_REFUSED,
      duration_ms: Date.now() - t0,
      passed: 0,
      failed: 0,
      error: msg,
      checks: [],
    });
    process.exit(EXIT_REFUSED);
  }

  const spawnedPids = new Set();
  const cleanupSignals = () => {
    for (const pid of spawnedPids) {
      try { process.kill(pid, "SIGKILL"); } catch {}
    }
  };
  process.on("SIGINT", () => { cleanupSignals(); process.exit(130); });
  process.on("SIGTERM", () => { cleanupSignals(); process.exit(143); });

  const tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), "stddoc-p6-"));
  const cfgDir = path.join(tmpRoot, "cfg");
  const stateDirRoot = path.join(tmpRoot, "state");
  const docsWork = path.join(tmpRoot, "docs");
  fs.mkdirSync(cfgDir, { recursive: true });
  fs.mkdirSync(stateDirRoot, { recursive: true });
  fs.mkdirSync(docsWork, { recursive: true });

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
  if (daemonProc.pid) spawnedPids.add(daemonProc.pid);
  let daemonStderr = "";
  daemonProc.stderr.on("data", (d) => (daemonStderr += d.toString()));

  let chrome = null;
  const checks = [];
  let pageErrors = [];
  let consoleErrors = [];
  let failedRequests = [];
  let trackedExternalRequests = [];
  let allowedOrigin = baseUrl;

  const resetBrowserTrackers = (origin) => {
    pageErrors = [];
    consoleErrors = [];
    failedRequests = [];
    trackedExternalRequests = [];
    allowedOrigin = origin;
  };

  async function runCheck(id, fn) {
    try {
      const detail = await fn();
      checks.push({ id, status: "PASS", detail: detail || "ok" });
      console.log(`✓ ${id}: ${detail || "ok"}`);
    } catch (err) {
      const detail = err?.message || String(err);
      checks.push({ id, status: "FAIL", detail });
      console.error(`✗ ${id}: ${detail}`);
    }
  }

  try {
    await waitForDaemonHealth(baseUrl, () => daemonStderr);
    chrome = await launchChrome(chromeBin, spawnedPids);

    chrome.on("Runtime.exceptionThrown", (p) => {
      const desc = p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || "exception";
      pageErrors.push(desc);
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
      if (u.startsWith(allowedOrigin) && st >= 400 && !u.endsWith("/favicon.ico") && !u.includes("/feedback/history.json")) {
        failedRequests.push(`${st} ${u}`);
      }
    });
    chrome.on("Network.requestWillBeSent", (p) => {
      const u = p.request?.url || "";
      if (!u || u.startsWith("data:") || u.startsWith("blob:") || u.startsWith("about:")) return;
      if (!u.startsWith(allowedOrigin)) {
        trackedExternalRequests.push(u);
      }
    });

    // -----------------------------------------------------------------------
    // P6.1 — Mobile 375x812 Viewport Zero-Overflow
    // -----------------------------------------------------------------------
    await runCheck("P6.1", async () => {
      const pub = publishDoc(args.bin, args.lib, docsWork, "mobile", {
        title: "Mobile Check",
        root: {
          summary: "Mobile panel overflow check",
          blocks: [{ type: "prose", text: "Paragraph content for mobile viewport check." }],
        },
        nodes: [
          {
            slug: "overview",
            title: "Overview",
            sections: [{ name: "Body", summary: "Mobile body text." }],
          },
        ],
      });
      await mountDoc(baseUrl, pub, "p6-mobile");
      resetBrowserTrackers(baseUrl);
      await chrome.send("Emulation.setDeviceMetricsOverride", {
        width: 375,
        height: 812,
        deviceScaleFactor: 2,
        mobile: true,
      });
      try {
        await chrome.goto(`${baseUrl}/d/p6-mobile/index.html`);
        await chrome.evalJS(`(() => {
          document.getElementById("cf-toggle").click();
        })()`);
        await chrome.waitFor(
          `document.getElementById("cf-panel").classList.contains("cf-open")`,
          Boolean,
          "panel open on mobile"
        );
        const pendingMeasure = await chrome.evalJS(`(() => {
          const r = document.getElementById("cf-panel").getBoundingClientRect();
          return { left: r.left, right: r.right, width: r.width, scrollWidth: document.documentElement.scrollWidth };
        })()`);
        assertViewportFits(pendingMeasure, 375, "Pending tab panel");

        await chrome.evalJS(`document.getElementById("cf-add-general").click()`);
        const editorMeasure = await chrome.waitFor(
          `(() => {
            const ed = document.getElementById("cf-editor");
            if (!ed.classList.contains("cf-visible")) return null;
            const r = ed.getBoundingClientRect();
            return { left: r.left, right: r.right, width: r.width, scrollWidth: document.documentElement.scrollWidth };
          })()`,
          Boolean,
          "editor visible on mobile"
        );
        assertViewportFits(editorMeasure, 375, "editor");
        await chrome.evalJS(`document.getElementById("cf-editor-cancel").click()`);

        await chrome.send("Input.dispatchKeyEvent", { type: "keyDown", key: "h", text: "h" });
        await chrome.send("Input.dispatchKeyEvent", { type: "keyUp", key: "h", text: "h" });
        await chrome.waitFor(
          `document.querySelector('.cf-tab[data-tab="history"]').classList.contains("cf-tab-active")`,
          Boolean,
          "history tab active via H key"
        );
        const histMeasure = await chrome.evalJS(`(() => {
          const r = document.getElementById("cf-panel").getBoundingClientRect();
          return { left: r.left, right: r.right, width: r.width, scrollWidth: document.documentElement.scrollWidth };
        })()`);
        assertViewportFits(histMeasure, 375, "History tab panel");
        return `panel width=${Math.round(histMeasure.width)} left=${Math.round(histMeasure.left)} right=${Math.round(histMeasure.right)} scrollWidth=${histMeasure.scrollWidth}`;
      } finally {
        await chrome.send("Emulation.setDeviceMetricsOverride", {
          width: 1440,
          height: 960,
          deviceScaleFactor: 1,
          mobile: false,
        });
      }
    });

    // -----------------------------------------------------------------------
    // P6.2 — style-lock.css Preserves pager-shell Per-Page --accent
    // -----------------------------------------------------------------------
    await runCheck("P6.2", async () => {
      const pub = publishDoc(
        args.bin,
        args.lib,
        docsWork,
        "pager-accent",
        {
          title: "Pager Accent Check",
          nav: "pager",
          root: { summary: "Pager cover" },
          nodes: [
            {
              slug: "stop-default",
              title: "1 · Default Glow",
              sections: [{ name: "Default", summary: "Uses default --glow." }],
            },
            {
              slug: "stop-purple",
              title: "2 · Custom Purple Accent",
              accent: "#a855f7",
              sections: [{ name: "Purple", summary: "Uses custom --accent #a855f7." }],
            },
          ],
        },
        ["--style", "studio-slate"]
      );
      await mountDoc(baseUrl, pub, "p6-accent");
      resetBrowserTrackers(baseUrl);

      await chrome.goto(`${baseUrl}/d/p6-accent/stop-default.html`);
      const defH1 = await chrome.evalJS(`(() => {
        const h1 = document.querySelector("h1");
        const cs = getComputedStyle(h1);
        return { bgImage: cs.backgroundImage, color: cs.color };
      })()`);

      await chrome.goto(`${baseUrl}/d/p6-accent/stop-purple.html`);
      const purpH1 = await chrome.evalJS(`(() => {
        const shell = document.querySelector(".pager-shell");
        const h1 = document.querySelector("h1");
        const cs = getComputedStyle(h1);
        return {
          shellAccent: shell ? getComputedStyle(shell).getPropertyValue("--accent").trim() : "",
          bgImage: cs.backgroundImage,
          color: cs.color,
        };
      })()`);

      assert(purpH1.shellAccent === "#a855f7", `expected .pager-shell --accent=#a855f7, got ${purpH1.shellAccent}`);
      const hasPurple =
        purpH1.bgImage.includes("168, 85, 247") ||
        purpH1.bgImage.toLowerCase().includes("#a855f7") ||
        purpH1.color.includes("168, 85, 247");
      assert(
        hasPurple && purpH1.bgImage !== defH1.bgImage,
        `style-lock.css clobbered pager-shell --accent (#a855f7 -> 168,85,247): purple=${JSON.stringify(purpH1)} default=${JSON.stringify(defH1)}`
      );
      return `h1 backgroundImage=${purpH1.bgImage}`;
    });

    // -----------------------------------------------------------------------
    // P6.3 — style-lock.js Per-Doc Origin Isolation (Zero Cross-Doc Bleed)
    // -----------------------------------------------------------------------
    await runCheck("P6.3", async () => {
      const pubA = publishDoc(
        args.bin,
        args.lib,
        docsWork,
        "iso-a",
        {
          title: "Doc A Editorial",
          root: {
            summary: "Doc A",
            blocks: [{ type: "theme-switcher", label: "Voice" }],
          },
          nodes: [{ slug: "a1", title: "A1", sections: [{ name: "S", summary: "A body" }] }],
        },
        ["--style", "editorial-ink"]
      );
      const pubB = publishDoc(
        args.bin,
        args.lib,
        docsWork,
        "iso-b",
        {
          title: "Doc B Playful",
          root: {
            summary: "Doc B",
            blocks: [{ type: "prose", text: "Doc B should stay playful." }],
          },
          nodes: [{ slug: "b1", title: "B1", sections: [{ name: "S", summary: "B body" }] }],
        },
        ["--style", "playful"]
      );
      await mountDoc(baseUrl, pubA, "p6-doc-a");
      await mountDoc(baseUrl, pubB, "p6-doc-b");
      resetBrowserTrackers(baseUrl);

      await chrome.goto(`${baseUrl}/d/p6-doc-a/index.html`);
      await chrome.evalJS(`localStorage.clear()`);
      await chrome.goto(`${baseUrl}/d/p6-doc-a/index.html`);

      // Switch Doc A via theme-switcher UI to techno-dark
      await chrome.evalJS(`(() => {
        const btn = document.querySelector('.tsw-btn[data-style-id="techno-dark"]');
        if (!btn) throw new Error("missing techno-dark button on doc-a");
        btn.click();
      })()`);
      const docAStyle = await chrome.evalJS(`document.documentElement.getAttribute("data-style")`);
      assert(docAStyle === "techno-dark", `doc-a failed to switch to techno-dark, got ${docAStyle}`);

      // Navigate to Doc B in the SAME browser profile / origin
      await chrome.goto(`${baseUrl}/d/p6-doc-b/index.html`);
      const docB = await chrome.evalJS(`(() => {
        const cs = getComputedStyle(document.body);
        return {
          dataStyle: document.documentElement.getAttribute("data-style"),
          dataStyleDefault: document.documentElement.getAttribute("data-style-default"),
          bg: cs.backgroundColor,
          bgImage: cs.backgroundImage,
          color: cs.color,
        };
      })()`);
      assert(
        docB.dataStyle === "playful",
        `cross-doc bleed: doc-b rendered data-style=${docB.dataStyle} instead of playful (default=${docB.dataStyleDefault})`
      );
      return `doc-a=${docAStyle}, doc-b=${docB.dataStyle} (bgImage=${docB.bgImage.slice(0, 60)})`;
    });

    // -----------------------------------------------------------------------
    // P6.4 — theme-switcher Works on Standalone / Frozen Doc (No /lib/style-lock.css)
    // -----------------------------------------------------------------------
    await runCheck("P6.4", async () => {
      const fzBase = path.join(docsWork, "fz-switcher-wrap");
      fs.mkdirSync(fzBase, { recursive: true });
      const pub = publishDoc(
        args.bin,
        args.lib,
        fzBase,
        "fz-theme",
        {
          title: "Frozen Theme Switcher",
          root: {
            summary: "Theme switcher standalone test",
            blocks: [
              { type: "theme-switcher", label: "Choose Voice" },
              { type: "prose", text: "Body prose that must re-theme when voice button is clicked." },
            ],
          },
          nodes: [{ slug: "p1", title: "P1", sections: [{ name: "S", summary: "More prose." }] }],
        },
        ["--style", "editorial-ink"]
      );
      execFileSync(args.bin, ["freeze", pub, "Frozen Theme Switcher"], {
        env: { ...process.env, STDDOC_LIB: args.lib },
        stdio: ["ignore", "pipe", "pipe"],
      });
      const frozenDir = path.join(path.dirname(pub), "frozen");
      assert(fs.existsSync(path.join(frozenDir, "index.html")), `missing frozen/index.html in ${frozenDir}`);

      const staticSrv = startStaticServer(frozenDir);
      const staticPort = await staticSrv.listen();
      const staticBase = `http://127.0.0.1:${staticPort}`;
      try {
        resetBrowserTrackers(staticBase);
        await chrome.goto(`${staticBase}/index.html`, false);
        const before = await chrome.evalJS(`(() => {
          const cs = getComputedStyle(document.body);
          return { bg: cs.backgroundColor, bgImg: cs.backgroundImage, color: cs.color };
        })()`);
        await chrome.evalJS(`(() => {
          const btn = document.querySelector('.tsw-btn[data-style-id="techno-dark"]');
          if (!btn) throw new Error("missing techno-dark .tsw-btn");
          btn.click();
        })()`);
        await new Promise((r) => setTimeout(r, 150));
        const after = await chrome.evalJS(`(() => {
          const cs = getComputedStyle(document.body);
          return {
            dataStyle: document.documentElement.getAttribute("data-style"),
            bg: cs.backgroundColor,
            bgImg: cs.backgroundImage,
            color: cs.color,
          };
        })()`);
        const libReqs = staticSrv.requests.filter((r) => r.path.startsWith("/lib/"));
        assert(libReqs.length === 0, `unexpected /lib/ requests on frozen doc: ${JSON.stringify(libReqs)}`);
        const changed = before.bg !== after.bg || before.bgImg !== after.bgImg || before.color !== after.color;
        assert(
          changed && after.color !== before.color,
          `theme-switcher was a no-op on frozen doc without /lib/style-lock.css: before=${JSON.stringify(before)} after=${JSON.stringify(after)}`
        );
        return `before.color=${before.color} -> after.color=${after.color}, bg=${after.bg}`;
      } finally {
        await staticSrv.close();
      }
    });

    // -----------------------------------------------------------------------
    // P6.5 — Complete Interactive Feedback Loop + startTour() Walkthrough
    // -----------------------------------------------------------------------
    await runCheck("P6.5", async () => {
      const pub = publishDoc(args.bin, args.lib, docsWork, "full-loop", {
        title: "Full Interactive Loop",
        root: {
          summary: "Exercises all 4 capture paths + startTour()",
          blocks: [
            {
              type: "prose",
              text: "First selectable sentence with enough words for range selection testing in Chrome.",
            },
            {
              type: "prose",
              text: "Second commentable element block for element picker interaction.",
            },
            {
              type: "ask",
              id: "q-radio",
              control: "radio",
              prompt: "Radio question",
              choices: [
                { value: "alpha", label: "Alpha" },
                { value: "beta", label: "Beta" },
              ],
            },
            {
              type: "ask",
              id: "q-check",
              control: "checkbox",
              prompt: "Checkbox question",
              choices: [
                { value: "one", label: "One" },
                { value: "two", label: "Two" },
              ],
            },
            {
              type: "ask",
              id: "q-select",
              control: "select",
              prompt: "Select question",
              choices: [
                { value: "fast", label: "Fast" },
                { value: "safe", label: "Safe" },
              ],
            },
            {
              type: "ask",
              id: "q-text",
              control: "text",
              prompt: "Text question",
              placeholder: "Write answer",
            },
          ],
        },
        nodes: [{ slug: "extra", title: "Extra", sections: [{ name: "Info", summary: "Extra page." }] }],
      });
      // Opt in to inline whisper box via #cf-whisper-mount
      const indexHtmlPath = path.join(pub, "index.html");
      const rawHtml = fs.readFileSync(indexHtmlPath, "utf8");
      assert(rawHtml.includes("</main>"), "published index.html missing </main>");
      fs.writeFileSync(
        indexHtmlPath,
        rawHtml.replace("</main>", "<div id='cf-whisper-mount'></div></main>"),
        "utf8"
      );

      const mountStateDir = await mountDoc(baseUrl, pub, "p6-loop");
      const fbDir = path.join(mountStateDir, "feedback");
      fs.mkdirSync(fbDir, { recursive: true });
      const inboxPath = path.join(fbDir, "inbox.jsonl");
      const historyPath = path.join(fbDir, "history.json");

      resetBrowserTrackers(baseUrl);
      await chrome.goto(`${baseUrl}/d/p6-loop/index.html`);
      await chrome.evalJS(`localStorage.clear()`);
      await chrome.goto(`${baseUrl}/d/p6-loop/index.html`);

      // 1. Text selection -> #cf-selection-popup -> #cf-popup-comment -> save
      const selOk = await chrome.evalJS(`(() => {
        const ps = Array.from(document.querySelectorAll("main p"));
        const p = ps.find(el => (el.textContent || "").includes("First selectable sentence"));
        if (!p || !p.firstChild) return false;
        const range = document.createRange();
        range.setStart(p.firstChild, 0);
        range.setEnd(p.firstChild, 24);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
        document.dispatchEvent(new Event("selectionchange"));
        return true;
      })()`);
      assert(selOk, "failed to create text selection on paragraph");
      await chrome.waitFor(
        `document.getElementById("cf-selection-popup").classList.contains("cf-visible")`,
        Boolean,
        "#cf-selection-popup visible"
      );
      await chrome.evalJS(`(() => {
        document.getElementById("cf-popup-comment").click();
      })()`);
      await chrome.waitFor(
        `document.getElementById("cf-editor").classList.contains("cf-visible")`,
        Boolean,
        "selection comment editor visible"
      );
      await chrome.evalJS(`(() => {
        document.getElementById("cf-editor-text").value = "Selection path feedback";
        document.getElementById("cf-editor-save").click();
      })()`);

      // 2. Element picker -> #cf-elem-toggle -> click paragraph -> #cf-elem-popup-comment -> save
      await chrome.evalJS(`(() => {
        document.getElementById("cf-toggle").click();
        document.getElementById("cf-elem-toggle").click();
      })()`);
      await chrome.waitFor(
        `document.body.classList.contains("cf-elem-mode")`,
        Boolean,
        "element mode active"
      );
      await chrome.evalJS(`(() => {
        const p = Array.from(document.querySelectorAll("main p")).find(el =>
          (el.textContent || "").includes("Second commentable element")
        );
        if (!p) throw new Error("missing second paragraph");
        p.click();
      })()`);
      await chrome.waitFor(
        `document.getElementById("cf-elem-popup").classList.contains("cf-visible")`,
        Boolean,
        "#cf-elem-popup visible"
      );
      await chrome.evalJS(`document.getElementById("cf-elem-popup-comment").click()`);
      await chrome.waitFor(
        `document.getElementById("cf-editor").classList.contains("cf-visible")`,
        Boolean,
        "element comment editor visible"
      );
      await chrome.evalJS(`(() => {
        document.getElementById("cf-editor-text").value = "Element path feedback";
        document.getElementById("cf-editor-save").click();
      })()`);

      // 3. All 4 structured controls (radio, checkbox, select, text)
      const ctrlAnswered = await chrome.evalJS(`(() => {
        const r = document.querySelector('[data-cf-id="q-radio"] input[value="beta"]');
        r.checked = true;
        document.querySelector('[data-cf-id="q-radio"] .cf-q-submit').click();

        const cb = document.querySelector('[data-cf-id="q-check"] input[value="two"]');
        cb.checked = true;
        document.querySelector('[data-cf-id="q-check"] .cf-q-submit').click();

        const sel = document.querySelector('[data-cf-id="q-select"] select');
        sel.value = "safe";
        document.querySelector('[data-cf-id="q-select"] .cf-q-submit').click();

        const ta = document.querySelector('[data-cf-id="q-text"] textarea.cf-q-text');
        ta.value = "Custom free-text answer";
        document.querySelector('[data-cf-id="q-text"] .cf-q-submit').click();

        return Array.from(document.querySelectorAll("[data-cf-control] .cf-q-submit.cf-answered")).length;
      })()`);
      assert(ctrlAnswered === 4, `expected 4 .cf-answered controls, got ${ctrlAnswered}`);

      // 4. Whisper box (#cf-whisper-text -> #cf-whisper-send)
      await chrome.evalJS(`(() => {
        const ta = document.getElementById("cf-whisper-text");
        if (!ta) throw new Error("missing #cf-whisper-text");
        ta.value = "Whisper general note";
        ta.dispatchEvent(new Event("input", { bubbles: true }));
        document.getElementById("cf-whisper-send").click();
      })()`);

      // Verify 7 pending items queued, then Submit
      const pendingCount = await chrome.evalJS(
        `document.querySelectorAll("#cf-pending-list .cf-comment-item").length`
      );
      assert(pendingCount === 7, `expected 7 pending items before submit, got ${pendingCount}`);
      await chrome.evalJS(`document.getElementById("cf-submit").click()`);

      const outCheck = await chrome.waitFor(
        `(() => {
          const out = document.querySelector("#cf-history-list .cf-out-section");
          const div = document.querySelector("#cf-history-list .cf-history-divider");
          const items = Array.from(document.querySelectorAll("#cf-history-list .cf-out-section .cf-bubble-awaiting"));
          const times = items.map(el => el.querySelector("time.cf-bubble-time")?.textContent || "");
          return { hasOut: !!out, hasDiv: !!div, count: items.length, times };
        })()`,
        (v) => v.hasOut && v.hasDiv && v.count === 7 && v.times.every(Boolean),
        "all 7 items in .cf-out-section with timestamps and divider"
      );
      assert(outCheck.count === 7, `expected 7 awaiting items, got ${outCheck.count}`);

      // Read all 7 comment IDs from inbox.jsonl and write history.json referencing a real anchor on the page
      const lines = fs.readFileSync(inboxPath, "utf8").trim().split(/\r?\n/).filter(Boolean).map((l) => JSON.parse(l));
      const submittedComments = lines.flatMap((entry) => entry.comments || []);
      assert(submittedComments.length === 7, `expected 7 comments in inbox.jsonl, got ${submittedComments.length}`);
      const realAnchor = await chrome.evalJS(`(() => {
        const el = document.querySelector("main [data-cf-id]") || document.querySelector("main p[id]");
        return el ? (el.getAttribute("data-cf-id") || el.id) : "";
      })()`);
      assert(realAnchor, "could not find a real anchor element on page");

      const histPayload = [
        {
          batch_id: "b-p65-1",
          timestamp: new Date().toISOString(),
          comments: submittedComments,
          changes: [
            {
              id: "ch-p65-1",
              in_response_to: submittedComments.map((c) => c.id),
              anchor: realAnchor,
              title: "Addressed all 7 feedback items",
              description: "Verified all 4 input paths + tour.",
            },
          ],
        },
      ];
      fs.writeFileSync(historyPath, JSON.stringify(histPayload, null, 2), "utf8");

      await chrome.waitFor(
        `(() => {
          const btn = document.getElementById("cf-tour");
          const awaiting = document.querySelectorAll("#cf-history-list .cf-bubble-awaiting").length;
          return !!btn && !btn.disabled && awaiting === 0;
        })()`,
        Boolean,
        "history poll enables #cf-tour"
      );

      await chrome.evalJS(`document.getElementById("cf-tour").click()`);
      const tourState = await chrome.waitFor(
        `(() => {
          const bar = document.getElementById("cf-tour-bar");
          const lbl = document.getElementById("cf-tour-label")?.textContent?.trim() || "";
          return { visible: !!(bar && bar.classList.contains("cf-visible")), label: lbl };
        })()`,
        (v) => v.visible && v.label.startsWith("1 /"),
        "#cf-tour-bar.cf-visible and 1 / ... label"
      );
      assert(pageErrors.length === 0, `pageErrors during feedback+tour: ${pageErrors.join("; ")}`);
      assert(consoleErrors.length === 0, `consoleErrors during feedback+tour: ${consoleErrors.join("; ")}`);
      assert(failedRequests.length === 0, `failedRequests: ${failedRequests.join("; ")}`);
      return `7 items submitted+graduated, tour="${tourState.label}", 0 pageErrors`;
    });

    // -----------------------------------------------------------------------
    // P6.6 — Live search.js Dropdown Interaction (Child + Root Summary)
    // -----------------------------------------------------------------------
    await runCheck("P6.6", async () => {
      const rootTok = "UniqueRootSummaryToken9981";
      const childTok = "UniqueChildContentToken7742";
      const pub = publishDoc(args.bin, args.lib, docsWork, "search-check", {
        title: "Search Index Check",
        nav: "left-nav",
        root: {
          summary: `${rootTok} explains the root landing guide.`,
          blocks: [],
        },
        nodes: [
          {
            slug: "child-guide",
            title: "Child Guide",
            sections: [
              {
                name: "Deep Section",
                summary: `${childTok} lives inside the child guide section.`,
              },
            ],
          },
        ],
      });
      await mountDoc(baseUrl, pub, "p6-search");
      resetBrowserTrackers(baseUrl);
      await chrome.goto(`${baseUrl}/d/p6-search/index.html`);

      // Search child token
      await chrome.evalJS(`(() => {
        const box = document.getElementById("cf-search");
        if (!box) throw new Error("missing #cf-search");
        box.value = "${childTok}";
        box.dispatchEvent(new Event("input", { bubbles: true }));
      })()`);
      const childHit = await chrome.waitFor(
        `(() => {
          const res = document.getElementById("cf-search-results");
          const links = Array.from(res.querySelectorAll("a.cf-sr-page")).map(a => a.getAttribute("href"));
          return { open: res.classList.contains("open"), links };
        })()`,
        (v) => v.open && v.links.some((h) => h && h.includes("child-guide.html")),
        "child search result"
      );

      // Search root summary token (root.blocks == [])
      await chrome.evalJS(`(() => {
        const box = document.getElementById("cf-search");
        box.value = "${rootTok}";
        box.dispatchEvent(new Event("input", { bubbles: true }));
      })()`);
      const rootHit = await chrome.waitFor(
        `(() => {
          const res = document.getElementById("cf-search-results");
          const links = Array.from(res.querySelectorAll("a.cf-sr-page")).map(a => a.getAttribute("href"));
          const text = res.textContent || "";
          return { open: res.classList.contains("open"), links, text };
        })()`,
        (v) => v.open,
        "root search dropdown open"
      );
      assert(
        rootHit.links.some((h) => h && h.includes("index.html")),
        `root summary missing from search index when root.blocks=[]: got=${JSON.stringify(rootHit)}`
      );
      return `childLinks=${JSON.stringify(childHit.links)} rootLinks=${JSON.stringify(rootHit.links)}`;
    });

    // -----------------------------------------------------------------------
    // P6.7 — Frozen Page Zero-Leak & Pan-Zoom Proof in Chrome
    // -----------------------------------------------------------------------
    await runCheck("P6.7", async () => {
      const fzWrap = path.join(docsWork, "fz-leak-wrap");
      fs.mkdirSync(fzWrap, { recursive: true });
      const pub = publishDoc(args.bin, args.lib, fzWrap, "fz-d2", {
        title: "Frozen D2 Proof",
        root: {
          summary: "Frozen snapshot with D2 diagram",
          blocks: [
            {
              type: "diagram",
              dtype: "flow",
              label: "Service Topology",
              d2: "direction: right\na: Client\nb: Daemon\na -> b: request",
            },
          ],
        },
        nodes: [{ slug: "sub", title: "Sub", sections: [{ name: "One", summary: "Frozen subpage." }] }],
      });
      execFileSync(args.bin, ["freeze", pub, "Frozen D2 Proof"], {
        env: { ...process.env, STDDOC_LIB: args.lib },
        stdio: ["ignore", "pipe", "pipe"],
      });
      const frozenDir = path.join(path.dirname(pub), "frozen");
      assert(fs.existsSync(path.join(frozenDir, "index.html")), "frozen/index.html missing");

      const staticSrv = startStaticServer(frozenDir);
      const staticPort = await staticSrv.listen();
      const staticBase = `http://127.0.0.1:${staticPort}`;
      try {
        resetBrowserTrackers(staticBase);
        await chrome.goto(`${staticBase}/index.html`, false);
        const state = await chrome.evalJS(`(() => {
          const root = document.getElementById("claude-feedback-root");
          const banner = document.querySelector(".frozen-banner");
          const br = banner ? banner.getBoundingClientRect() : null;
          const svg = document.querySelector(".diagram-svg svg, .diagram-card svg");
          const sr = svg ? svg.getBoundingClientRect() : null;
          return {
            hasFeedbackRoot: !!root,
            bannerVisible: !!(banner && br && br.width > 0 && br.height > 0),
            svgWidth: sr ? sr.width : 0,
            svgHeight: sr ? sr.height : 0,
          };
        })()`);

        const libReqs = staticSrv.requests.filter((r) => r.path.startsWith("/lib/"));
        const badReqs = staticSrv.requests.filter((r) => r.status >= 400 && r.path !== "/favicon.ico");
        assert(libReqs.length === 0, `requests to /lib/* on frozen page: ${JSON.stringify(libReqs)}`);
        assert(trackedExternalRequests.length === 0, `external requests: ${JSON.stringify(trackedExternalRequests)}`);
        assert(badReqs.length === 0, `non-200 static requests: ${JSON.stringify(badReqs)}`);
        assert(failedRequests.length === 0, `Chrome failed requests: ${failedRequests.join("; ")}`);
        assert(consoleErrors.length === 0, `consoleErrors: ${consoleErrors.join("; ")}`);
        assert(pageErrors.length === 0, `pageErrors: ${pageErrors.join("; ")}`);
        assert(!state.hasFeedbackRoot, "#claude-feedback-root must be absent on frozen page");
        assert(state.bannerVisible, ".frozen-banner must be visible");
        assert(state.svgWidth > 0 && state.svgHeight > 0, `expected rendered D2 SVG, got ${JSON.stringify(state)}`);
        return `0 /lib/*, 0 external, 0 errors, svg=${Math.round(state.svgWidth)}x${Math.round(state.svgHeight)}`;
      } finally {
        await staticSrv.close();
      }
    });

    // -----------------------------------------------------------------------
    // P6.8 — Delegates/Runs scripts/test-feedback-history-ux.mjs
    // -----------------------------------------------------------------------
    await runCheck("P6.8", async () => {
      const subScript = path.join(REPO, "scripts", "test-feedback-history-ux.mjs");
      assert(fs.existsSync(subScript), `missing ${subScript}`);
      const res = spawnSync(
        process.execPath,
        [subScript, "--bin", args.bin, "--lib", args.lib],
        {
          env: { ...process.env, CHROME_BIN: chromeBin },
          encoding: "utf8",
        }
      );
      if (res.status !== 0) {
        throw new Error(
          `test-feedback-history-ux.mjs exited ${res.status}: ${(res.stderr || res.stdout || "").trim().slice(-600)}`
        );
      }
      return "test-feedback-history-ux.mjs passed (7/7 stages)";
    });

    // -----------------------------------------------------------------------
    // P6.9 — Wave-2 Browser XSS, Subdir Routing & Local Pan-Zoom Verification
    // -----------------------------------------------------------------------
    await runCheck("P6.9", async () => {
      // 1. BUG-W2-3: Unescaped data-cf-id XSS in openElementCommentEditor()
      const w2XssDir = path.join(docsWork, "w2-xss");
      fs.mkdirSync(w2XssDir, { recursive: true });
      fs.writeFileSync(
        path.join(w2XssDir, "index.html"),
        `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>W2 XSS</title></head>
<body><main>
  <h1>Wave 2 XSS Probe</h1>
  <p id="w2-xss-target" data-cf-id='<img src=x onerror="window.__w2xss=1">'>Element XSS probe paragraph.</p>
</main></body></html>`,
        "utf8"
      );
      await mountDoc(baseUrl, w2XssDir, "p6-w2-xss");
      resetBrowserTrackers(baseUrl);
      await chrome.goto(`${baseUrl}/d/p6-w2-xss/index.html`);
      await chrome.evalJS(`(() => {
        document.getElementById("cf-toggle").click();
        document.getElementById("cf-elem-toggle").click();
      })()`);
      await chrome.waitFor(
        `document.body.classList.contains("cf-elem-mode")`,
        Boolean,
        "element mode active for W2 XSS probe"
      );
      await chrome.evalJS(`document.getElementById("w2-xss-target").click()`);
      await chrome.waitFor(
        `document.getElementById("cf-elem-popup").classList.contains("cf-visible")`,
        Boolean,
        "#cf-elem-popup visible for W2 XSS probe"
      );
      await chrome.evalJS(`document.getElementById("cf-elem-popup-comment").click()`);
      const xssState = await chrome.waitFor(
        `(() => {
          const ed = document.getElementById("cf-editor");
          if (!ed || !ed.classList.contains("cf-visible")) return null;
          const q = document.getElementById("cf-editor-quote");
          return {
            w2xss: window.__w2xss,
            hasImgTag: !!q.querySelector("img"),
            quoteText: q.textContent || "",
          };
        })()`,
        Boolean,
        "#cf-editor visible with quote"
      );
      assertNoW2Xss(xssState);
      assert(pageErrors.length === 0, `pageErrors during W2 XSS probe: ${pageErrors.join("; ")}`);
      await chrome.evalJS(`document.getElementById("cf-editor-cancel").click()`);

      // 2. BUG-W2-10: Recursive subdir path resolution & cross-page navigation
      const w2RecDir = path.join(docsWork, "w2-rec");
      fs.mkdirSync(path.join(w2RecDir, "sub"), { recursive: true });
      fs.writeFileSync(
        path.join(w2RecDir, "index.html"),
        `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>W2 Root</title></head><body><main><h1>Root Index</h1><p>Root page.</p></main></body></html>`,
        "utf8"
      );
      fs.writeFileSync(
        path.join(w2RecDir, "sub", "index.html"),
        `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>W2 Sub Index</title></head><body><main><h1>Sub Index</h1><p id="sub-idx-sec">Sub Index Body</p></main></body></html>`,
        "utf8"
      );
      fs.writeFileSync(
        path.join(w2RecDir, "sub", "guide.html"),
        `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>W2 Sub Guide</title></head><body><main><h1>Sub Guide</h1><p id="sub-guide-sec">Sub Guide Body</p></main></body></html>`,
        "utf8"
      );
      const recStateDir = await mountDoc(baseUrl, w2RecDir, "p6-w2-rec", { recursive: true });
      const recFbDir = path.join(recStateDir, "feedback");
      fs.mkdirSync(recFbDir, { recursive: true });
      fs.writeFileSync(
        path.join(recFbDir, "history.json"),
        JSON.stringify(
          [
            {
              batch_id: "b-w2-rec-1",
              timestamp: new Date().toISOString(),
              comments: [],
              changes: [
                {
                  id: "ch-sub-index",
                  page: "sub/index.html",
                  anchor: "sub-idx-sec",
                  title: "Sub index update",
                  description: "Should not be treated as root index.html",
                },
                {
                  id: "ch-sub-guide",
                  page: "sub/guide.html",
                  anchor: "sub-guide-sec",
                  title: "Sub guide update",
                  description: "Should navigate to /d/p6-w2-rec/sub/guide.html",
                },
              ],
            },
          ],
          null,
          2
        ),
        "utf8"
      );

      resetBrowserTrackers(baseUrl);
      await chrome.goto(`${baseUrl}/d/p6-w2-rec/index.html`);
      await chrome.evalJS(`(() => {
        document.getElementById("cf-toggle").click();
        document.querySelector('.cf-tab[data-tab="history"]').click();
      })()`);
      const histLabels = await chrome.waitFor(
        `(() => {
          const idxEl = document.querySelector('.cf-reply[data-change-id="ch-sub-index"] .cf-bubble-page');
          const guideEl = document.querySelector('.cf-reply[data-change-id="ch-sub-guide"] .cf-bubble-page');
          if (!idxEl || !guideEl) return null;
          return { idxText: idxEl.textContent || "", guideText: guideEl.textContent || "" };
        })()`,
        Boolean,
        "subdir change badges in History tab"
      );
      assert(
        histLabels.idxText.includes("↗ on sub/index.html"),
        `sub/index.html treated as index.html or mislabeled: ${histLabels.idxText}`
      );
      assert(
        histLabels.guideText.includes("↗ on sub/guide.html"),
        `sub/guide.html mislabeled: ${histLabels.guideText}`
      );
      await chrome.evalJS(`document.querySelector('.cf-reply[data-change-id="ch-sub-guide"]').click()`);
      const navResult = await chrome.waitFor(
        `({ path: location.pathname, ready: document.readyState, text: (document.body && document.body.textContent) || "" })`,
        (v) => v && v.path === "/d/p6-w2-rec/sub/guide.html" && v.ready === "complete" && v.text.includes("Sub Guide Body"),
        "navigation to /d/p6-w2-rec/sub/guide.html"
      );
      assert(failedRequests.length === 0, `subdir navigation failed requests: ${failedRequests.join("; ")}`);

      // 3. BUG-W2-9: Served mermaid page uses local /lib/vendor/svg-pan-zoom.min.js
      const w2MmdDir = path.join(docsWork, "w2-mmd");
      fs.mkdirSync(w2MmdDir, { recursive: true });
      fs.writeFileSync(
        path.join(w2MmdDir, "index.html"),
        `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>W2 Mermaid</title></head><body><main><div class="diagram-card"><span class="dc-label">Flow</span><div class="mermaid">graph TD; A--&gt;B;</div></div></main></body></html>`,
        "utf8"
      );
      await mountDoc(baseUrl, w2MmdDir, "p6-w2-mmd");
      const mmdResp = await httpReq(`${baseUrl}/d/p6-w2-mmd/index.html`);
      assertLocalSvgPanZoom(mmdResp);

      return `w2xss=undefined, sub/index.html badge ok, nav=${navResult.path}, local svg-pan-zoom ok`;
    });

    // -----------------------------------------------------------------------
    // P6.10 — WCAG AA (>= 4.5:1) Computed Contrast Across Custom Light, techno-dark, nordic-frost
    // -----------------------------------------------------------------------
    await runCheck("P6.10", async () => {
      const contrastCases = [
        {
          slug: "p6-contrast-custom-light",
          styleAttr: 'data-style-default="custom"',
          headCSS: ":root { --surface: #fff; --text: #1f2328; } body { background: #f8fafc; color: #1f2328; font-family: system-ui, sans-serif; }",
        },
        {
          slug: "p6-contrast-techno-dark",
          styleAttr: 'data-style-default="techno-dark"',
          headCSS: "body { background-color: var(--bg); color: var(--text); font-family: var(--sans); }",
        },
        {
          slug: "p6-contrast-nordic-frost",
          styleAttr: 'data-style-default="nordic-frost"',
          headCSS: "body { background-color: var(--bg); color: var(--text); font-family: var(--sans); }",
        },
      ];

      const summaries = [];
      for (const c of contrastCases) {
        const dir = path.join(docsWork, c.slug);
        fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(
          path.join(dir, "index.html"),
          `<!doctype html>
<html lang="en" ${c.styleAttr}>
<head><meta charset="utf-8"><title>${c.slug}</title><style>${c.headCSS}</style></head>
<body><main>
  <h1>${c.slug}</h1>
  <div class="cf-q" id="q-radio" data-cf-control="radio" data-cf-id="q1" data-cf-prompt="Which option works?">
    <label><input type="radio" value="a" checked> Option Alpha</label>
    <label><input type="radio" value="b"> Option Beta</label>
  </div>
  <div class="cf-q" id="q-select" data-cf-control="select" data-cf-id="q2" data-cf-prompt="Pick a mode">
    <select><option value="x">Mode X</option><option value="y">Mode Y</option></select>
  </div>
  <div class="cf-q" id="q-text" data-cf-control="text" data-cf-id="q3" data-cf-prompt="Write a note">
    <textarea class="cf-q-text" placeholder="Enter details"></textarea>
  </div>
  <div id="cf-whisper-mount"></div>
</main></body></html>`,
          "utf8"
        );
        await mountDoc(baseUrl, dir, c.slug);
        resetBrowserTrackers(baseUrl);
        await chrome.goto(`${baseUrl}/d/${c.slug}/index.html`);
        await chrome.evalJS(`(() => {
          document.getElementById("cf-toggle").click();
          document.querySelector("#q-radio .cf-q-submit").click();
        })()`);
        await chrome.waitFor(
          `document.getElementById("cf-panel").classList.contains("cf-open") && !!document.querySelector("#q-radio .cf-q-submit.cf-answered")`,
          Boolean,
          `${c.slug} panel open and answered state painted`
        );
        // Let 150ms CSS background/color transition settle before sampling computed colors.
        await new Promise((r) => setTimeout(r, 250));

        const measured = await chrome.evalJS(`(() => {
          const canvas = document.createElement("canvas");
          canvas.width = 1;
          canvas.height = 1;
          const ctx = canvas.getContext("2d", { willReadFrequently: true });

          function parseColor(cssColor) {
            if (!cssColor || cssColor === "transparent" || cssColor === "none") return [0, 0, 0, 0];
            ctx.clearRect(0, 0, 1, 1);
            ctx.fillStyle = "rgba(0, 0, 0, 0)";
            ctx.fillStyle = cssColor;
            ctx.fillRect(0, 0, 1, 1);
            const d = ctx.getImageData(0, 0, 1, 1).data;
            return [d[0], d[1], d[2], d[3] / 255];
          }

          function composite(fg, bg) {
            const a = fg[3];
            if (a >= 0.999) return [fg[0], fg[1], fg[2]];
            return [
              Math.round(fg[0] * a + bg[0] * (1 - a)),
              Math.round(fg[1] * a + bg[1] * (1 - a)),
              Math.round(fg[2] * a + bg[2] * (1 - a)),
            ];
          }

          function effectiveBg(el) {
            const stack = [];
            let cur = el;
            while (cur && cur.nodeType === 1) {
              stack.push(parseColor(getComputedStyle(cur).backgroundColor));
              cur = cur.parentElement;
            }
            let rgb = [255, 255, 255];
            for (let i = stack.length - 1; i >= 0; i--) {
              rgb = composite(stack[i], rgb);
            }
            return rgb;
          }

          function relLum([r, g, b]) {
            const lin = [r, g, b].map((v) => {
              const x = v / 255;
              return x <= 0.03928 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4);
            });
            return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
          }

          function contrast(rgb1, rgb2) {
            const l1 = relLum(rgb1);
            const l2 = relLum(rgb2);
            return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
          }

          function measure(name, el, pseudo = null) {
            if (!el) return { name, missing: true };
            const cs = getComputedStyle(el, pseudo);
            const bg = effectiveBg(el);
            const fg = composite(parseColor(cs.color), bg);
            return { name, fgRGB: fg, bgRGB: bg, ratio: Number(contrast(fg, bg).toFixed(2)) };
          }

          const bodyEl = document.body;
          const h1El = document.querySelector("h1");
          const bodyCS = bodyEl ? getComputedStyle(bodyEl) : null;
          const h1CS = h1El ? getComputedStyle(h1El) : null;
          return {
            rows: [
              measure(".cf-q::before", document.querySelector("#q-radio"), "::before"),
              measure(".cf-q label", document.querySelector("#q-radio label")),
              measure(".cf-q select", document.querySelector("#q-select select")),
              measure(".cf-q-note", document.querySelector("#q-select .cf-q-note")),
              measure(".cf-q-text", document.querySelector("#q-text .cf-q-text")),
              measure(".cf-q-submit (idle)", document.querySelector("#q-select .cf-q-submit")),
              measure(".cf-q-submit.cf-answered", document.querySelector("#q-radio .cf-q-submit.cf-answered")),
              measure(".cf-whisper-head", document.querySelector(".cf-whisper-head")),
              measure(".cf-whisper-text", document.querySelector(".cf-whisper-text")),
              measure(".cf-whisper .cf-btn-primary", document.querySelector(".cf-whisper .cf-btn-primary")),
              measure(".cf-panel-header strong", document.querySelector(".cf-panel-header strong")),
            ],
            hostCheck: {
              bodyBg: bodyCS ? bodyCS.backgroundColor : "",
              bodyBgImage: bodyCS ? bodyCS.backgroundImage : "",
              bodyBgRGBA: bodyCS ? parseColor(bodyCS.backgroundColor) : [0, 0, 0, 0],
              h1Color: h1CS ? h1CS.color : "",
              h1BgImage: h1CS ? h1CS.backgroundImage : "",
              h1ColorAlpha: h1CS ? parseColor(h1CS.color)[3] : 0,
              h1Row: measure("h1", h1El),
            },
          };
        })()`);

        const rows = measured.rows;
        assertWcagContrast(rows, c.slug, 4.5);
        assert(pageErrors.length === 0, `${c.slug} pageErrors: ${pageErrors.join("; ")}`);
        const minR = Math.min(...rows.map((r) => r.ratio));
        if (c.slug === "p6-contrast-custom-light") {
          const hc = measured.hostCheck;
          assert(
            hc &&
              hc.bodyBgImage === "none" &&
              hc.bodyBgRGBA[0] === 248 &&
              hc.bodyBgRGBA[1] === 250 &&
              hc.bodyBgRGBA[2] === 252 &&
              hc.bodyBgRGBA[3] > 0.99,
            `${c.slug} body background clobbered (expected #f8fafc / rgb(248, 250, 252), backgroundImage=none): got bg=${hc?.bodyBg} rgba=${JSON.stringify(hc?.bodyBgRGBA)} bgImage=${hc?.bodyBgImage}`
          );
          assert(
            hc && hc.h1ColorAlpha > 0.99 && hc.h1BgImage === "none",
            `${c.slug} h1 color wiped/transparent: color=${hc?.h1Color} alpha=${hc?.h1ColorAlpha} bgImage=${hc?.h1BgImage}`
          );
          assertWcagContrast([hc.h1Row], c.slug, 4.5);
          summaries.push(`${c.slug}:min=${minR}:1(11/11),h1=${hc.h1Row.ratio}:1,body=${hc.bodyBg}`);
        } else {
          summaries.push(`${c.slug}:min=${minR}:1(11/11)`);
        }
      }

      return summaries.join(" ");
    });
  } finally {
    if (chrome) await chrome.close();
    try { daemonProc.kill("SIGTERM"); } catch {}
    await new Promise((r) => setTimeout(r, 200));
    try { daemonProc.kill("SIGKILL"); } catch {}
    cleanupSignals();
  }

  const failed = checks.filter((c) => c.status === "FAIL").length;
  const passed = checks.length - failed;
  const exitCode = failed === 0 ? EXIT_PASS : EXIT_FAIL;
  const report = {
    pillar: 6,
    name: "browser-living-ux",
    status: failed === 0 ? "PASS" : "FAIL",
    exit_code: exitCode,
    duration_ms: Date.now() - t0,
    total: checks.length,
    passed,
    failed,
    checks,
  };
  writeOut(args.out, report);
  console.log(`\nPillar 6 summary: ${passed}/${checks.length} passed (${report.status})`);
  process.exit(exitCode);
}

main().catch((err) => {
  console.error("FATAL:", err?.stack || err?.message || err);
  process.exit(EXIT_FAIL);
});
