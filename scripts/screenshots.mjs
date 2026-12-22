// Product screenshots against the REAL SuiteProjects page with genericized
// data. Opens a headed browser in an isolated persistent profile
// (~/.suiteprojects-mcp/screenshot-profile, NOT your normal profile): sign
// in there yourself (SSO), and the script then replaces visible company/
// user/project/phase names in the DOM with generic demo values, fills one
// demo entry into an empty Open week (never saved), and captures:
//   docs/images/popup-light.png  popup-dark.png
//   docs/images/grid-before.png  grid-filled.png  grid-dialog.png
//
// Usage:
//   make build
//   cd scripts && npm install
//   SUITEPROJECTS_BASE_URL=https://your-tenant.example.com node screenshots.mjs
//
// The profile keeps your login between runs; delete
// ~/.suiteprojects-mcp/screenshot-profile to discard it.
import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";
import { resolveBrowserExecutable } from "./browser.mjs";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const BIN = path.join(ROOT, "suiteprojects-timesheets");
if (!fs.existsSync(BIN)) {
  console.error(`Binary not found at ${BIN}. Run "make build" in the repository root first.`);
  process.exit(2);
}
const BASE = process.env.SUITEPROJECTS_BASE_URL;
if (!BASE) {
  console.error("Set SUITEPROJECTS_BASE_URL to your tenant origin, e.g. https://your-tenant.app.netsuitesuiteprojectspro.com");
  process.exit(2);
}
const BASE_ORIGIN = new URL(BASE).origin;
const BRIDGE_PORT = 37431;
const DAEMON_PORT = 37432;
const IMAGES_DIR = path.join(ROOT, "docs/images");
const PROFILE =
  process.env.SUITEPROJECTS_SCREENSHOT_PROFILE ||
  path.join(os.homedir(), ".suiteprojects-mcp/screenshot-profile");

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "ext-shots-"));
const dataDir = path.join(tmp, "data");
fs.mkdirSync(dataDir, { recursive: true });
fs.mkdirSync(IMAGES_DIR, { recursive: true });

const env = {
  ...process.env,
  HOME: tmp,
  SUITEPROJECTS_DATA_DIR: dataDir,
  SUITEPROJECTS_BRIDGE_PORT: String(BRIDGE_PORT),
  SUITEPROJECTS_DAEMON_PORT: String(DAEMON_PORT),
  SUITEPROJECTS_DAEMON_IDLE_MINUTES: "0",
};

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitFor(fn, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  let lastErr = null;
  while (Date.now() < deadline) {
    try {
      const v = await fn();
      if (v) return v;
    } catch (e) {
      lastErr = e;
    }
    await sleep(250);
  }
  throw new Error("timeout waiting for " + label + (lastErr ? ": " + lastErr.message : ""));
}

async function isLoggedIn(page) {
  try {
    if (/login_sso|auth\.netsuitesuiteprojectspro/i.test(page.url())) return false;
    if (/dashboard\.pl/i.test(page.url())) return true;
    if ((await page.locator('input[type="password"]').count().catch(() => 0)) > 0) return false;
    if ((await page.locator('[data-name="sheetname"], a.item-creation').count().catch(() => 0)) > 0) return true;
    return false;
  } catch {
    return false;
  }
}

// Replace everything identifying in the rendered page with generic demo
// values (visible layer only; nothing is typed back to the server).
function genericizePage() {
  const replaceText = (value) =>
    value
      .replace(/WPP Enterprise Solutions/gi, "Acme Enterprise")
      .replace(/\bWPP\b/g, "Acme");
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const textNodes = [];
  let node;
  let guard = 0;
  while ((node = walker.nextNode()) && guard++ < 10000) textNodes.push(node);
  for (const t of textNodes) {
    const replaced = replaceText(t.nodeValue);
    if (replaced !== t.nodeValue) t.nodeValue = replaced;
  }

  const logoSvg =
    "<svg xmlns='http://www.w3.org/2000/svg' width='180' height='36'>" +
    "<rect width='180' height='36' rx='8' fill='#264759'/>" +
    "<text x='14' y='24' font-family='Arial' font-size='15' font-weight='bold' fill='white'>Acme Enterprise</text></svg>";
  const logoUri = "data:image/svg+xml," + encodeURIComponent(logoSvg);
  for (const img of document.querySelectorAll("img")) {
    const rect = img.getBoundingClientRect();
    if (rect.top < 100 && rect.width >= 40) {
      img.src = logoUri;
      img.alt = "Acme Enterprise";
      img.removeAttribute("srcset");
    }
  }

  // Avatar initials in the header.
  for (const el of document.querySelectorAll("div, span, a")) {
    const rect = el.getBoundingClientRect();
    const text = (el.textContent || "").trim();
    if (rect.top < 100 && rect.left > window.innerWidth - 260 && /^[A-Z]{1,3}$/.test(text) && el.children.length === 0) {
      el.textContent = "DU";
      el.title = "Demo User";
    }
  }

  const projectNames = [
    "Acme : Acme - Platform 2026",
    "Globex : Globex - Internal",
    "Initech : Initech - Support 2026",
  ];
  const phaseNames = ["Platform Engineer", "Internal activities", "Project management", "Support"];
  const projectMap = new Map();
  const phaseMap = new Map();
  let pi = 0;
  let phi = 0;
  for (const sel of document.querySelectorAll('select[id^="ts_c1_r"]')) {
    for (const opt of [...sel.options]) {
      const label = opt.text.trim();
      if (!label || /^select/i.test(label) || opt.value === "_FIND") continue;
      if (!projectMap.has(label)) projectMap.set(label, projectNames[pi++ % projectNames.length]);
      opt.textContent = projectMap.get(label);
    }
  }
  for (const sel of document.querySelectorAll('select[id^="ts_c2_r"]')) {
    for (const opt of [...sel.options]) {
      const label = opt.text.trim();
      if (!label || /^select/i.test(label)) continue;
      if (!phaseMap.has(label)) phaseMap.set(label, phaseNames[phi++ % phaseNames.length]);
      opt.textContent = phaseMap.get(label);
    }
  }
  return { projects: [...projectMap.values()], phases: [...phaseMap.values()] };
}

const setupRes = spawnSync(BIN, ["setup", "--source", "none"], { env, encoding: "utf8" });
if (setupRes.status !== 0) {
  console.error("setup failed:", setupRes.stderr || setupRes.stdout);
  process.exit(1);
}
const EXT_DIR = path.join(dataDir, "extension");

const daemon = spawn(BIN, ["__bridge-daemon"], { env, stdio: ["ignore", "ignore", "pipe"] });
daemon.stderr.on("data", (d) => process.stderr.write("[daemon] " + d));
let context = null;

try {
  const token = await waitFor(() => {
    const f = path.join(dataDir, "bridge-token");
    return fs.existsSync(f) ? fs.readFileSync(f, "utf8").trim() : null;
  }, 10000, "bridge token");
  const base = "http://127.0.0.1:" + DAEMON_PORT;
  const dheaders = { "x-bridge-token": token, "content-type": "application/json" };
  const daemonStatus = async () => {
    const r = await fetch(base + "/status", { headers: dheaders });
    return r.json();
  };
  const daemonRequest = async (command, payload) => {
    const r = await fetch(base + "/request", {
      method: "POST",
      headers: dheaders,
      body: JSON.stringify({ command, payload, timeoutMs: 120000 }),
    });
    return r.json();
  };
  await waitFor(async () => (await daemonStatus()).port === BRIDGE_PORT, 10000, "daemon status");

  context = await chromium.launchPersistentContext(PROFILE, {
    executablePath: resolveBrowserExecutable(),
    headless: false,
    viewport: { width: 1440, height: 900 },
    args: [
      "--no-first-run",
      "--no-default-browser-check",
      "--disable-extensions-except=" + EXT_DIR,
      "--load-extension=" + EXT_DIR,
    ],
  });
  await context.setDefaultTimeout(30000);

  let page = context.pages()[0] ?? (await context.newPage());
  await page.goto(BASE, { waitUntil: "domcontentloaded" }).catch(() => {});
  console.log("Browser opened. Sign in to SuiteProjects Pro in it — waiting up to 5 minutes for the session…");
  page = await waitFor(async () => {
    for (const p of context.pages()) {
      if (await isLoggedIn(p)) return p;
    }
    return null;
  }, 5 * 60 * 1000, "login");
  console.log("Signed in. Preparing generic demo data…");

  // Popup screenshots (auto-provisioned token from setup).
  let worker = context.serviceWorkers()[0];
  if (!worker) worker = await context.waitForEvent("serviceworker", { timeout: 15000 });
  const extId = new URL(worker.url()).hostname;
  const popup = await context.newPage();
  await popup.goto("chrome-extension://" + extId + "/popup.html");
  await popup.waitForSelector("#save");
  await waitFor(async () => {
    const s = await daemonStatus();
    return s.connected ? s : null;
  }, 15000, "extension connect");
  await popup.waitForTimeout(400);
  // Visual-only genericization for the captures: the real tab URL carries the
  // tenant hostname (and session params), and the harness uses test ports.
  const genericizePopup = async () => {
    await popup.evaluate(() => {
      document.getElementById("tabTitle").textContent =
        "SuiteProjects Pro : Timesheets : Acme";
      document.getElementById("tabHost").textContent =
        "acme.app.netsuitesuiteprojectspro.com";
      document.getElementById("tabError").textContent = "";
      document.getElementById("port").value = "37421";
    }).catch(() => {});
  };
  await genericizePopup();
  await popup.locator("body").screenshot({ path: path.join(IMAGES_DIR, "popup-light.png") });
  await popup.emulateMedia({ colorScheme: "dark" });
  await popup.waitForTimeout(300);
  await genericizePopup();
  await popup.locator("body").screenshot({ path: path.join(IMAGES_DIR, "popup-dark.png") });
  await popup.close();
  console.log("popup screenshots saved");

  // Go to the timesheets list and pick an empty Open week.
  const listLink = page.locator('a[href*="action=paint"]').first();
  if ((await listLink.count()) > 0) {
    const href = await listLink.getAttribute("href");
    if (href) await page.goto(new URL(href, page.url()).toString(), { waitUntil: "domcontentloaded" });
  }
  await page.waitForTimeout(1500);
  // The default list view pages from the oldest weeks; switch to the Open
  // layout tab first so the currently open week is in the parsed rows.
  const openTabHref = await page.evaluate(() => {
    const anchor = [...document.querySelectorAll('a[href*="action=paint"]')].find(
      (a) => (a.textContent || "").trim() === "Open",
    );
    return anchor ? new URL(anchor.getAttribute("href"), location.href).toString() : null;
  });
  if (openTabHref) {
    await page.goto(openTabHref, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(1500);
  }
  const target = await page.evaluate(() => {
    const rows = [...document.querySelectorAll("tr.list-row")];
    for (let i = 0; i < rows.length; i++) {
      const tr = rows[i];
      const status = (tr.querySelector("td[data-name='sheetstat']")?.textContent || "").trim();
      const hours = Number((tr.querySelector("td[data-name='sheettotal']")?.textContent || "").replace(/[^0-9.]/g, ""));
      const anchor = tr.querySelector("td[data-name='sheetname'] a[href]");
      if (anchor && /^open$/i.test(status) && (!Number.isFinite(hours) || hours === 0)) {
        return { index: i, href: new URL(anchor.getAttribute("href"), location.href).toString() };
      }
    }
    return null;
  });
  if (!target) {
    console.log("No empty Open week found on the visible list page — capturing the list view only and stopping.");
    await page.evaluate(genericizePage);
    await page.screenshot({ path: path.join(IMAGES_DIR, "list-generic.png") });
    throw new Error("no empty open week to fill for screenshots");
  }
  await page.goto(target.href, { waitUntil: "domcontentloaded" });
  await page.locator('select[id^="ts_c1_r"]').first().waitFor({ state: "visible", timeout: 30000 });
  await page.waitForTimeout(1000);

  // Bridge read first (also the period the fill must match).
  const readResp = await daemonRequest("read", {});
  if (!readResp.ok || !readResp.data?.found) {
    throw new Error("bridge read failed on the real grid: " + JSON.stringify(readResp.error ?? readResp.data).slice(0, 300));
  }
  const periodStart = readResp.data.periodStart;
  // Capture the REAL project/phase names before genericizing: fill must use
  // them (the site reloads phase options after project selection, undoing
  // any renamed option texts). Generic names are re-applied after the fill,
  // purely for the screenshots.
  const realNames = await page.evaluate(() => {
    const texts = (sel) =>
      [...new Set(
        [...document.querySelectorAll(sel)].flatMap((s) =>
          [...s.options].map((o) => o.text.trim()).filter((t) => t && !/^select/i.test(t)),
        ),
      )];
    return { projects: texts('select[id^="ts_c1_r"]'), phases: texts('select[id^="ts_c2_r"]') };
  });
  const realProject = realNames.projects[0];
  const phasesResp = await daemonRequest("phases", { project: realProject });
  const realPhase = phasesResp.data?.phases?.[0] ?? realNames.phases[0];
  if (!realProject || !realPhase) {
    throw new Error("could not resolve a real project/phase for the demo fill: " + JSON.stringify(realNames).slice(0, 200));
  }
  const maps = await page.evaluate(genericizePage);
  await page.locator('table:has(select[id^="ts_c1_r"])').first().screenshot({ path: path.join(IMAGES_DIR, "grid-before.png") });
  console.log("grid-before saved; generic projects:", maps.projects.slice(0, 2).join(" | "));

  const monday = new Date(periodStart + "T00:00:00Z");
  monday.setUTCDate(monday.getUTCDate() + 2); // Saturday-start week -> Monday
  const entryDate = monday.toISOString().slice(0, 10);
  const fillResp = await daemonRequest("fill", {
    weekStart: periodStart,
    entries: [{
      date: entryDate,
      clientProject: realProject,
      phase: realPhase,
      hours: 1,
      jiraId: "ACME-DEMO-1",
      notes: "Demo entry — not saved",
    }],
    overwrite: false,
  });
  if (!fillResp.ok) {
    throw new Error("fill failed: " + JSON.stringify(fillResp.error ?? fillResp.data).slice(0, 300));
  }
  await page.evaluate(genericizePage).catch(() => {});
  await page.waitForTimeout(700);
  await page.screenshot({ path: path.join(IMAGES_DIR, "grid-filled.png") });
  console.log("grid-filled saved");

  // Notes dialog for the filled cell.
  const notesTarget = await page.evaluate(() => {
    const input = document.querySelector(".ai-timesheet-filled");
    if (!input) return null;
    const match = /ts_c(\d+)_r(\d+)/.exec(input.id || "");
    if (!match) return null;
    return { col: match[1], row: match[2] };
  });
  if (notesTarget) {
    await page.click(`#ts_notes_c${notesTarget.col}_r${notesTarget.row}`, { timeout: 10000 }).catch(() => {});
    await page.waitForTimeout(800);
    const dialogBox = await page.evaluate(() => {
      const ta = document.getElementById("tm_notes");
      if (!ta || !ta.offsetParent) return null;
      let el = ta;
      for (let i = 0; i < 6 && el; i++) {
        el = el.parentElement;
        if (el && el.offsetParent !== null && el.getBoundingClientRect().width > 200) {
          const r = el.getBoundingClientRect();
          return { x: Math.max(0, r.x - 8), y: Math.max(0, r.y - 8), width: r.width + 16, height: r.height + 16 };
        }
      }
      const r = ta.getBoundingClientRect();
      return { x: Math.max(0, r.x - 160), y: Math.max(0, r.y - 60), width: 440, height: 220 };
    });
    if (dialogBox) {
      await page.screenshot({ path: path.join(IMAGES_DIR, "grid-dialog.png"), clip: dialogBox });
      console.log("grid-dialog saved");
    }
  }

  console.log("DONE", IMAGES_DIR);
} finally {
  try {
    const tokenFile = path.join(dataDir, "bridge-token");
    if (fs.existsSync(tokenFile)) {
      const t = fs.readFileSync(tokenFile, "utf8").trim();
      await fetch("http://127.0.0.1:" + DAEMON_PORT + "/shutdown", { headers: { "x-bridge-token": t } }).catch(() => {});
    }
  } catch {}
  try { daemon.kill("SIGTERM"); } catch {}
  if (context) await context.close().catch(() => {});
}
