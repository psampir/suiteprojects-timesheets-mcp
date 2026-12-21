// Generic demo screenshots (no account, no network): the real extension in
// an isolated browser profile against a polished fixture page at a fake
// tenant hostname. Captures docs/images/grid-before.png,
// grid-filled.png (banner + highlighted cells) and grid-dialog.png (notes
// dialog). Popup captures come from the real-login script
// (screenshots.mjs); see scripts/README.md.
//
// Usage (from the repository root):
//   make build
//   cd scripts && npm install
//   node screenshots-fixture.mjs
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
const BRIDGE_PORT = 37431;
const DAEMON_PORT = 37432;
const SITE = "https://acme.app.netsuitesuiteprojectspro.com";
const IMAGES_DIR = path.join(ROOT, "docs/images");

// Current Saturday-start week (matches the site week the extension reads).
function currentWeek() {
  const now = new Date();
  const offset = (now.getDay() + 1) % 7; // days since Saturday
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate() - offset);
  const fmt = (d) =>
    `${String(d.getDate()).padStart(2, "0")}-${String(d.getMonth() + 1).padStart(2, "0")}-${d.getFullYear()}`;
  const iso = (d) =>
    `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  const days = [];
  for (let i = 0; i < 7; i++) {
    const d = new Date(start.getFullYear(), start.getMonth(), start.getDate() + i);
    days.push({ label: d.toLocaleDateString("en-US", { weekday: "short" }) + " " + d.getDate(), iso: iso(d) });
  }
  const end = new Date(start.getFullYear(), start.getMonth(), start.getDate() + 6);
  return {
    startISO: iso(start),
    endISO: iso(end),
    periodText: `Timesheet for ${fmt(start)} to ${fmt(end)}`,
    days,
    mondayISO: iso(new Date(start.getFullYear(), start.getMonth(), start.getDate() + 2)),
  };
}

const week = currentWeek();

function rowHTML(n) {
  const projOpts =
    '<option value=":">Select...</option>' +
    '<option value="Acme : Acme - Platform 2026">Acme : Acme - Platform 2026</option>' +
    '<option value="Globex : Globex - Internal">Globex : Globex - Internal</option>';
  const phaseOpts =
    '<option value=":">Select...</option>' +
    '<option value="Platform Engineer">Platform Engineer</option>' +
    '<option value="Internal activities">Internal activities</option>';
  let cells = "";
  for (let col = 3; col <= 9; col++) {
    cells +=
      '<td class="daycell"><input id="ts_c' + col + "_r" + n + '" value="">' +
      '<button type="button" class="notesbtn" id="ts_notes_c' + col + "_r" + n + '" title="Notes">✎</button></td>';
  }
  return (
    "<tr>" +
    '<td><select id="ts_c1_r' + n + '">' + projOpts + "</select></td>" +
    '<td><select id="ts_c2_r' + n + '">' + phaseOpts + "</select></td>" +
    cells +
    '<td class="delcell"><i class="timesheetDeleteRowsLink"><span>✕</span></i></td>' +
    "</tr>"
  );
}

const dayHeaders = week.days.map((d) => "<th>" + d.label + "</th>").join("");
const mockHTML = [
  "<!doctype html><html><head><meta charset=\"utf-8\"><title>Timesheets - Open</title><style>",
  "body{margin:0;font-family:system-ui,-apple-system,'Segoe UI',sans-serif;background:#f1f5f9;color:#1e293b}",
  ".topbar{background:#0f172a;color:#fff;display:flex;align-items:center;gap:16px;padding:10px 18px}",
  ".topbar .brand{display:flex;align-items:center;gap:9px;font-weight:700}",
  ".topbar nav{display:flex;gap:16px;font-size:13px;opacity:.92}",
  ".topbar nav .on{border-bottom:3px solid #2dd4bf;padding-bottom:2px;font-weight:700}",
  ".avatar{margin-left:auto;width:32px;height:32px;border-radius:50%;background:#0f766e;display:flex;align-items:center;justify-content:center;font-weight:700;font-size:13px;color:#fff}",
  ".tabs{display:flex;gap:22px;padding:14px 22px 0;font-size:14px;color:#475569}",
  ".tabs .active{color:#0f172a;font-weight:700;border-bottom:3px solid #0f766e;padding-bottom:6px}",
  ".wrap{padding:14px 22px 22px}",
  "h1{font-size:19px;margin:4px 0 12px;display:flex;align-items:center;gap:10px}",
  ".openpill{background:#dcfce7;color:#15803d;font-size:12px;font-weight:700;border-radius:999px;padding:3px 10px}",
  "table{border-collapse:collapse;background:#fff;width:100%;font-size:13px;box-shadow:0 1px 3px rgba(15,23,42,.12)}",
  "th{background:#334155;color:#fff;text-align:left;padding:9px;border:1px solid #475569;font-size:12px}",
  "td{border:1px solid #cbd5e1;padding:6px;vertical-align:middle}",
  "select,input{width:100%;padding:6px;border:1px solid #94a3b8;border-radius:6px;font:inherit;background:#fff}",
  ".daycell{position:relative}",
  ".daycell input{padding-right:30px}",
  ".notesbtn{position:absolute;right:10px;top:50%;transform:translateY(-50%);border:1px solid #cbd5e1;background:#f8fafc;border-radius:6px;width:24px;height:24px;cursor:pointer;color:#475569;font-size:12px;line-height:1}",
  ".delcell{text-align:center}",
  ".timesheetDeleteRowsLink{cursor:pointer;color:#94a3b8;font-style:normal}",
  ".dialog{position:fixed;left:50%;top:120px;transform:translateX(-50%);width:440px;background:#fff;border:1px solid #94a3b8;border-radius:12px;box-shadow:0 18px 50px rgba(15,23,42,.35);padding:16px;display:none;z-index:50}",
  ".dialog label{display:block;font-size:12px;font-weight:700;color:#475569;margin:8px 0 4px}",
  ".dialog textarea{width:100%;height:70px;border:1px solid #94a3b8;border-radius:6px;padding:7px;font:inherit}",
  ".dialogOkButton{margin-top:12px;background:#0f766e;color:#fff;border:0;border-radius:8px;padding:8px 18px;font-weight:700;cursor:pointer}",
  ".tooltip{position:fixed;top:90px;right:30px;background:#0f172a;border-radius:8px;padding:6px 10px;z-index:60}",
  ".tooltip a{color:#fff;text-decoration:none;font-size:13px}",
  "</style></head><body>",
  '<div class="topbar"><span class="brand"><svg width="26" height="26" viewBox="0 0 96 96"><rect x="8" y="8" width="80" height="80" rx="20" fill="#2563eb"/><circle cx="55" cy="48" r="27" fill="none" stroke="#fff" stroke-width="8"/><path d="M55 34v14l10 6" fill="none" stroke="#f59e0b" stroke-width="7" stroke-linecap="round" stroke-linejoin="round"/><path d="M14 30h14M14 48h10M14 66h14" stroke="#bfdbfe" stroke-width="7" stroke-linecap="round"/></svg>Acme Enterprise</span>',
  "<nav><span>Home</span><span class=\"on\">Timesheets</span><span>Reports</span><span>Admin</span></nav>",
  '<span class="avatar">DU</span></div>',
  '<div class="tabs"><span class="active">Open</span><span>Submitted</span><span>To Approve</span><span>Approved</span><span>Rejected</span><span>Archived</span><span>All</span></div>',
  '<div class="wrap">',
  "<h1>" + week.periodText + '<span class="openpill">Open</span></h1>',
  '<table><colgroup><col style="width:21%"><col style="width:16%">' +
  week.days.map(() => '<col style="width:8.2%">').join("") +
  '<col style="width:3.6%"></colgroup><thead><tr><th>Project</th><th>Phase</th>' + dayHeaders + "<th></th></tr></thead><tbody>",
  rowHTML(1) + rowHTML(2) + rowHTML(3),
  "</tbody></table>",
  "</div>",
  '<div id="fixture-dialog" class="dialog" role="dialog">',
  "<label>JIRA ID</label><input id=\"tm_jira_id\" type=\"text\">",
  "<label>Notes</label><textarea id=\"tm_notes\"></textarea>",
  '<button type="button" class="dialogOkButton">OK</button>',
  "</div>",
  "<script>",
  "document.addEventListener('click', function (e) {",
  "  var del = e.target.closest('.timesheetDeleteRowsLink');",
  "  if (del) {",
  "    var tr = del.closest('tr');",
  "    var tip = document.createElement('div'); tip.className = 'tooltip';",
  "    tip.innerHTML = '<a class=\"timesheetDeleteYes\" href=\"#\">Delete</a>';",
  "    document.body.appendChild(tip);",
  "    tip.querySelector('a').addEventListener('click', function (ev) { ev.preventDefault(); tr.remove(); tip.remove(); });",
  "    return;",
  "  }",
  "  var notes = e.target.closest('[id^=\"ts_notes_\"]');",
  "  if (notes) { document.getElementById('fixture-dialog').style.display = 'block'; }",
  "});",
  "document.querySelector('.dialogOkButton').addEventListener('click', function () {",
  "  window.__lastJira = document.getElementById('tm_jira_id').value;",
  "  window.__lastNotes = document.getElementById('tm_notes').value;",
  "  document.getElementById('fixture-dialog').style.display = 'none';",
  "});",
  "</script>",
  "</body></html>",
].join("\n");

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "ext-shots-fixture-"));
const dataDir = path.join(tmp, "data");
const profileDir = path.join(tmp, "profile");
fs.mkdirSync(dataDir, { recursive: true });
fs.mkdirSync(profileDir, { recursive: true });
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
  const daemonStatus = async () => (await fetch(base + "/status", { headers: dheaders })).json();
  const daemonRequest = async (command, payload) => {
    const r = await fetch(base + "/request", {
      method: "POST",
      headers: dheaders,
      body: JSON.stringify({ command, payload, timeoutMs: 60000 }),
    });
    return r.json();
  };
  await waitFor(async () => (await daemonStatus()).port === BRIDGE_PORT, 10000, "daemon status");

  context = await chromium.launchPersistentContext(profileDir, {
    executablePath: resolveBrowserExecutable(),
    headless: true,
    viewport: { width: 1440, height: 900 },
    args: [
      "--no-first-run",
      "--disable-extensions-except=" + EXT_DIR,
      "--load-extension=" + EXT_DIR,
    ],
  });
  await context.route(SITE + "/**", (route) =>
    route.fulfill({ status: 200, contentType: "text/html; charset=utf-8", body: mockHTML }),
  );
  await waitFor(async () => {
    const s = await daemonStatus();
    return s.connected ? s : null;
  }, 15000, "extension connect (auto-provisioned)");

  const page = await context.newPage();
  await page.goto(SITE + "/timesheet.pl?app=ta;layout=open;action=grid;timesheet_id=455159", { waitUntil: "domcontentloaded" });
  await page.locator('select[id^="ts_c1_r"]').first().waitFor({ state: "visible", timeout: 15000 });
  await page.waitForTimeout(600);

  const readResp = await daemonRequest("read", {});
  if (!readResp.ok || !readResp.data?.found) {
    throw new Error("bridge read failed on fixture grid: " + JSON.stringify(readResp.error ?? readResp.data).slice(0, 300));
  }
  await page.locator('table:has(select[id^="ts_c1_r"])').first().screenshot({
    path: path.join(IMAGES_DIR, "grid-before.png"),
  });
  console.log("grid-before saved");

  const fillResp = await daemonRequest("fill", {
    weekStart: week.startISO,
    entries: [{
      date: week.mondayISO,
      clientProject: "Acme : Acme - Platform 2026",
      phase: "Platform Engineer",
      hours: 3,
      jiraId: "ACME-DEMO-1",
      notes: "Demo entry — not saved",
    }],
    overwrite: false,
  });
  if (!fillResp.ok) {
    throw new Error("fill failed: " + JSON.stringify(fillResp.error ?? fillResp.data).slice(0, 300));
  }
  await page.waitForTimeout(700);
  await page.screenshot({ path: path.join(IMAGES_DIR, "grid-filled.png") });
  console.log("grid-filled saved");

  const notesTarget = await page.evaluate(() => {
    const input = document.querySelector(".ai-timesheet-filled");
    if (!input) return null;
    const match = /ts_c(\d+)_r(\d+)/.exec(input.id || "");
    return match ? { col: match[1], row: match[2] } : null;
  });
  if (!notesTarget) throw new Error("filled cell not found for dialog screenshot");
  await page.click(`#ts_notes_c${notesTarget.col}_r${notesTarget.row}`);
  await page.waitForTimeout(600);
  await page.locator("#fixture-dialog").screenshot({ path: path.join(IMAGES_DIR, "grid-dialog.png") });
  console.log("grid-dialog saved");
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
