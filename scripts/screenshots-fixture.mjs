// Generic demo screenshots (no account, no network): the real extension in
// an isolated browser profile against a polished fixture page at a fake
// tenant hostname. The fixture recreates the SuiteProjects weekly grid
// layout (sidebar, header tabs, dark project/phase header, light day boxes,
// per-day hour inputs with a separate notes-icon column, total row) with
// generic demo data. Captures docs/images/grid-before.png,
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
    days.push({
      num: String(d.getDate()),
      dow: d.toLocaleDateString("en-US", { weekday: "short" }),
      iso: iso(d),
    });
  }
  const end = new Date(start.getFullYear(), start.getMonth(), start.getDate() + 6);
  const monday = new Date(start.getFullYear(), start.getMonth(), start.getDate() + 2);
  return {
    startISO: iso(start),
    endISO: iso(end),
    periodText: `Timesheet for ${fmt(start)} to ${fmt(end)}`,
    rangeLabel: `${start.toLocaleDateString("en-US", { month: "long" })} ${start.getDate()}-${end.getDate()}, ${end.getFullYear()}`,
    lastUpdate: `Last update on ${fmt(monday)} 09:40`,
    days,
    mondayISO: iso(monday),
  };
}

const week = currentWeek();

const ICONS = {
  pin: '<svg viewBox="0 0 24 24" width="15" height="15"><path d="M15.5 3a1 1 0 0 1 .9.5l4 6a1 1 0 0 1-.9 1.5h-3.2l-2 6.2a1 1 0 0 1-1.7.4l-1.3-1.6-4.2 4.2a1 1 0 0 1-1.4-1.4l4.2-4.2-1.6-1.3a1 1 0 0 1 .4-1.7l6.2-2H9.5a1 1 0 0 1-.9-1.5l4-6a1 1 0 0 1 .9-.5Z" fill="#7d99a8"/></svg>',
  trash: '<svg viewBox="0 0 24 24" width="15" height="15"><path d="M6 7h12l-1 13H7L6 7Zm-1.5-3h5l1 2h3l1-2h5v2h-16V4Z" fill="#7d99a8"/></svg>',
  search: '<svg viewBox="0 0 24 24" width="16" height="16"><circle cx="10.5" cy="10.5" r="6" fill="none" stroke="#5b7a8a" stroke-width="2.2"/><path d="M15 15l5.5 5.5" stroke="#5b7a8a" stroke-width="2.2" stroke-linecap="round"/></svg>',
  note: '<svg viewBox="0 0 24 24" width="17" height="17"><path d="M4 3h16a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H9l-5 4V4a1 1 0 0 1 1-1Z" fill="#9db8c6"/></svg>',
  noteOn: '<svg viewBox="0 0 24 24" width="17" height="17"><path d="M4 3h16a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H9l-5 4V4a1 1 0 0 1 1-1Z" fill="#264759"/></svg>',
  bulb: '<svg viewBox="0 0 24 24" width="20" height="20"><path d="M12 3a6 6 0 0 1 3.5 10.9c-.8.6-1.5 1.3-1.5 2.1H10c0-.8-.7-1.5-1.5-2.1A6 6 0 0 1 12 3Zm-2 15h4v1.5H10V18Zm1 3h2v1h-2v-1Z" fill="none" stroke="#33505f" stroke-width="1.8" stroke-linejoin="round"/></svg>',
  logo: '<svg width="34" height="34" viewBox="0 0 96 96"><rect x="8" y="8" width="80" height="80" rx="20" fill="#264759"/><g fill="none" stroke-linecap="round" stroke-width="6"><path d="M14 32c10-8 20 8 30 0s18-7 27-2" stroke="#94bfce"/><path d="M14 48c10-8 20 8 30 0s18-7 28 0" stroke="#dcebf2"/><path d="M14 64c10-8 20 8 30 0s18-7 27-2" stroke="#94bfce"/></g><circle cx="63" cy="48" r="23" fill="#264759" stroke="#fff" stroke-width="7"/><path d="M63 36v12l9 5" fill="none" stroke="#e2c06b" stroke-width="7" stroke-linecap="round" stroke-linejoin="round"/></svg>',
};

function navIcon(kind) {
  const common = 'width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"';
  switch (kind) {
    case "plus":
      return `<svg ${common}><path d="M12 4v16M4 12h16"/></svg>`;
    case "check":
      return `<svg ${common}><circle cx="12" cy="12" r="9"/><path d="m8.5 12.5 2.5 2.5 4.5-5"/></svg>`;
    case "home":
      return `<svg ${common}><path d="M4 11 12 4l8 7M6 10v9h12v-9"/></svg>`;
    case "clock":
      return `<svg ${common}><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/></svg>`;
    case "chart":
      return `<svg ${common}><path d="M5 20V10M12 20V4M19 20v-7"/></svg>`;
    case "sliders":
      return `<svg ${common}><path d="M5 7h9M18 7h1M5 12h3M12 12h7M5 17h11M20 17h-1"/><circle cx="16" cy="7" r="2"/><circle cx="10" cy="12" r="2"/><circle cx="18" cy="17" r="2"/></svg>`;
    default:
      return "";
  }
}

function rowHTML(n, preselectedProject, preselectedPhase, hoursByCol = {}) {
  const projOpts =
    '<option value=":">Select...</option>' +
    '<option value="Acme : Acme - Platform 2026"' + (preselectedProject === "acme" ? " selected" : "") + ">Acme : Acme - Platform 2026</option>" +
    '<option value="Globex : Globex - Internal"' + (preselectedProject === "globex" ? " selected" : "") + ">Globex : Globex - Internal</option>" +
    '<option value="Initech : Initech - Support 2026"' + (preselectedProject === "initech" ? " selected" : "") + ">Initech : Initech - Support 2026</option>" +
    '<option value="Umbrella : Umbrella - Cloud 2026"' + (preselectedProject === "umbrella" ? " selected" : "") + ">Umbrella : Umbrella - Cloud 2026</option>" +
    '<option value="Hooli : Hooli - Search 2026"' + (preselectedProject === "hooli" ? " selected" : "") + ">Hooli : Hooli - Search 2026</option>" +
    '<option value="Stark : Stark - Industries 2026"' + (preselectedProject === "stark" ? " selected" : "") + ">Stark : Stark - Industries 2026</option>" +
    '<option value="Wayne : Wayne - R&D 2026"' + (preselectedProject === "wayne" ? " selected" : "") + ">Wayne : Wayne - R&amp;D 2026</option>";
  const phaseOpts =
    '<option value=":">Select...</option>' +
    '<option value="Platform Engineer"' + (preselectedPhase === "Platform Engineer" ? " selected" : "") + ">Platform Engineer</option>" +
    '<option value="Internal activities"' + (preselectedPhase === "Internal activities" ? " selected" : "") + ">Internal activities</option>" +
    '<option value="Support"' + (preselectedPhase === "Support" ? " selected" : "") + ">Support</option>" +
    '<option value="Project management"' + (preselectedPhase === "Project management" ? " selected" : "") + ">Project management</option>";
  let cells = "";
  for (let col = 3; col <= 9; col++) {
    cells += '<td><input id="ts_c' + col + "_r" + n + '" value="' + (hoursByCol[col] ?? "") + '"></td>';
    cells +=
      '<td class="notecell"><button type="button" class="notesbtn" id="ts_notes_c' + col + "_r" + n + '" title="Notes" aria-label="Notes">' +
      ICONS.note +
      "</button></td>";
  }
  const empty = preselectedProject ? "" : ' class="empty-row"';
  return (
    "<tr" + empty + ">" +
    '<td class="gutter">' + ICONS.pin + "</td>" +
    '<td class="gutter"><i class="timesheetDeleteRowsLink"><span>' + ICONS.trash + "</span></i></td>" +
    '<td><select id="ts_c1_r' + n + '">' + projOpts + "</select></td>" +
    '<td class="searchcell"><button type="button" class="searchbtn" title="Search projects">' + ICONS.search + "</button></td>" +
    '<td><select id="ts_c2_r' + n + '">' + phaseOpts + "</select></td>" +
    cells +
    "</tr>"
  );
}

const dayHeaders = week.days
  .map((d) => '<th class="dayh"><span class="dn">' + d.num + '</span><span class="dw">' + d.dow + "</span></th><th class=\"noth\"></th>")
  .join("");
const navItem = (icon, label, active) =>
  '<div class="navitem' + (active ? " active" : "") + '">' + navIcon(icon) + "<span>" + label + "</span></div>";

const mockHTML = [
  "<!doctype html><html><head><meta charset=\"utf-8\"><title>Timesheets - Open</title><style>",
  "*{box-sizing:border-box}",
  "body{margin:0;font-family:system-ui,-apple-system,'Segoe UI',sans-serif;background:#eef3f6;color:#17303f;font-size:13px}",
  ".layout{display:flex;min-height:100vh}",
  ".sidebar{width:108px;flex:none;background:linear-gradient(180deg,#36677d,#264759);color:#e6f4f6;display:flex;flex-direction:column;padding:14px 0}",
  ".navitem{display:flex;flex-direction:column;align-items:center;gap:5px;padding:12px 4px;font-size:11.5px;text-align:center}",
  ".navitem.active{background:rgba(255,255,255,.16)}",
  ".mainwrap{flex:1;min-width:0}",
  ".topbar{background:#fff;border-bottom:1px solid #d7e3ea;display:flex;align-items:center;gap:14px;padding:8px 16px}",
  ".brand{display:flex;align-items:center;gap:9px;font-weight:800;font-size:17px;color:#264759;white-space:nowrap}",
  ".brand .sub{display:block;font-size:10px;font-weight:600;color:#36677d;letter-spacing:.02em}",
  ".back{color:#5b7a8a;font-size:17px}",
  ".ttitle{font-size:13.5px;color:#33505f;white-space:nowrap}",
  ".ttitle b{color:#12262f}",
  ".topnav{display:flex;gap:20px;font-size:13px;color:#4a6b7c}",
  ".topnav .on{color:#12262f;font-weight:700;border-bottom:3px solid #264759;padding-bottom:7px}",
  ".topright{margin-left:auto;display:flex;align-items:center;gap:12px}",
  ".avatar{width:34px;height:34px;border-radius:7px;background:#264759;color:#fff;display:flex;align-items:center;justify-content:center;font-weight:700;font-size:13px}",
  ".searchsq{width:36px;height:36px;background:#36677d;border-radius:4px;display:flex;align-items:center;justify-content:center}",
  ".content{padding:14px 22px 18px}",
  ".actionrow{display:flex;justify-content:flex-end;gap:8px;align-items:center}",
  ".btnsave{background:#e2c06b;color:#264759;border:0;border-radius:4px;padding:7px 16px;font-weight:800;font-size:13px;box-shadow:0 1px 2px rgba(0,0,0,.2)}",
  ".btnsave2{background:#264759;color:#fff;border:0;border-radius:4px;padding:7px 16px;font-weight:700;font-size:13px}",
  ".range{font-weight:700;font-size:13.5px;margin:6px 2px 10px;text-align:right;color:#17303f}",
  "table{border-collapse:separate;border-spacing:0 4px;background:transparent;width:100%}",
  "th{background:#264759;color:#fff;text-align:left;padding:16px 12px;font-size:13px}",
  "th.dayh{background:#e3eef3;color:#33505f;text-align:left;padding:10px 8px;white-space:nowrap;border-left:6px solid #eef3f6}",
  "th.dayh .dn{font-size:15px;font-weight:800}",
  "th.dayh .dw{font-size:11px;color:#5b7a8a;margin-left:5px}",
  "th.noth{background:transparent}",
  "td{padding:5px 4px;vertical-align:middle}",
  "td.gutter{text-align:center;color:#7d99a8}",
  "td.searchcell{text-align:center}",
  ".searchbtn{border:0;background:transparent;cursor:pointer;padding:4px;line-height:0}",
  "td.notecell{text-align:center;width:34px}",
  ".notesbtn{border:0;background:transparent;cursor:pointer;padding:3px;line-height:0}",
  "select,input{width:100%;height:31px;padding:4px 8px;border:1px solid #b9cbd4;border-radius:3px;font:inherit;font-size:13px;background:#fff;color:#17303f}",
  "tr.empty-row select,tr.empty-row input{background:#e6eff3}",
  "tr.total-row td{background:#e3eef3;border-top:2px solid #d7e3ea;font-weight:700;padding:9px 12px}",
  ".timesheetDeleteRowsLink{cursor:pointer;line-height:0;display:inline-block}",
  ".lastupdate{color:#5b7a8a;font-size:11.5px;margin:12px 2px 0}",
  ".dialog{position:fixed;left:50%;top:110px;transform:translateX(-50%);width:440px;background:#fff;border:1px solid #9db8c6;border-radius:12px;box-shadow:0 18px 50px rgba(18,38,47,.35);padding:16px;display:none;z-index:50}",
  ".dialog label{display:block;font-size:12px;font-weight:700;color:#4a6b7c;margin:8px 0 4px}",
  ".dialog textarea{width:100%;height:70px;border:1px solid #9db8c6;border-radius:6px;padding:7px;font:inherit}",
  ".dialogOkButton{margin-top:12px;background:#264759;color:#fff;border:0;border-radius:8px;padding:8px 18px;font-weight:700;cursor:pointer}",
  ".tooltip{position:fixed;top:200px;right:120px;background:#264759;border-radius:8px;padding:6px 10px;z-index:60}",
  ".tooltip a{color:#fff;text-decoration:none;font-size:13px}",
  "</style></head><body>",
  '<div class="layout">',
  '<aside class="sidebar">' +
    navItem("plus", "Create") +
    navItem("check", "To-do") +
    navItem("home", "Home") +
    navItem("clock", "Timesheets", true) +
    navItem("chart", "Reports") +
    navItem("sliders", "Administration") +
    "</aside>",
  '<div class="mainwrap">',
  '<div class="topbar">' +
    '<span class="brand">' + ICONS.logo + '<span>Acme<span class="sub">Enterprise</span></span></span>' +
    '<span class="back">←</span>' +
    '<span class="ttitle"><b>Timesheet:</b> ' + week.periodText + "</span>" +
    '<span class="topnav"><span class="on">Edit</span><span>Report</span><span>Properties</span><span>Submit/Approve</span></span>' +
    '<span class="topright">' + ICONS.bulb + '<span class="avatar">DU</span>' +
    '<span class="searchsq"><svg viewBox="0 0 24 24" width="18" height="18"><circle cx="10.5" cy="10.5" r="6" fill="none" stroke="#fff" stroke-width="2.2"/><path d="M15 15l5.5 5.5" stroke="#fff" stroke-width="2.2" stroke-linecap="round"/></svg></span></span>' +
    "</div>",
  '<div class="content" id="main-content">',
  '<div class="actionrow"><span class="btnsave">Save &amp; Submit</span><span class="btnsave2">Save</span></div>',
  '<div class="range">' + week.rangeLabel + "</div>",
  '<table><colgroup><col style="width:26px"><col style="width:26px"><col style="width:24%"><col style="width:30px"><col style="width:19%">' +
    week.days.map(() => '<col style="width:5%"><col style="width:2.4%">').join("") +
    '</colgroup><thead><tr><th></th><th></th><th>Client : Project</th><th></th><th>Phase</th>' + dayHeaders + "</tr></thead><tbody>",
  // Exactly seven pre-populated rows and no template rows: the fixture's
  // delete handler blanks rows in place (like the site returning them to the
  // blank pool), so the fill reallocates the same seven row positions.
  [
    rowHTML(1, "acme", "Platform Engineer"),
    rowHTML(2, "globex", "Internal activities"),
    rowHTML(3, "initech", "Support"),
    rowHTML(4, "umbrella", "Project management"),
    rowHTML(5, "hooli", "Platform Engineer"),
    rowHTML(6, "stark", "Internal activities"),
    rowHTML(7, "wayne", "Support"),
  ].join(""),
  '<tr class="total-row"><td colspan="5">Total</td><td colspan="14"></td></tr>',
  "</tbody></table>",
  '<div class="lastupdate">' + week.lastUpdate + "</div>",
  "</div>",
  "</div>",
  "</div>",
  '<div id="fixture-dialog" class="dialog" role="dialog">',
  "<label>JIRA ID</label><input id=\"tm_jira_id\" type=\"text\">",
  "<label>Notes</label><textarea id=\"tm_notes\"></textarea>",
  '<button type="button" class="dialogOkButton">OK</button>',
  "</div>",
  "<script>",
  "document.addEventListener('change', function (e) {",
  "  var sel = e.target.closest && e.target.closest('select[id^=\"ts_c1_r\"]');",
  "  if (sel) { var row = sel.closest('tr'); if (row) row.classList.remove('empty-row'); }",
  "});",
  "document.addEventListener('click', function (e) {",
  "  var del = e.target.closest('.timesheetDeleteRowsLink');",
  "  if (del) {",
  "    var tr = del.closest('tr');",
  "    var tip = document.createElement('div'); tip.className = 'tooltip';",
  "    tip.innerHTML = '<a class=\"timesheetDeleteYes\" href=\"#\">Delete</a>';",
  "    document.body.appendChild(tip);",
  "    tip.querySelector('a').addEventListener('click', function (ev) { ev.preventDefault(); tr.querySelectorAll('select').forEach(function (s) { s.selectedIndex = 0; }); tr.querySelectorAll('input').forEach(function (i) { i.value = ''; }); tr.classList.remove('empty-row'); tip.remove(); });",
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
    viewport: { width: 1600, height: 1000 },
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

  // Popup captures (the harness runs on test ports; the tab/port shown are
  // genericized visually, token stays masked).
  {
    let worker = context.serviceWorkers()[0];
    if (!worker) worker = await context.waitForEvent("serviceworker", { timeout: 15000 });
    const extId = new URL(worker.url()).hostname;
    const popup = await context.newPage();
    await popup.goto("chrome-extension://" + extId + "/popup.html");
    await popup.waitForSelector("#save");
    // The token field sits inside the collapsed Connection settings
    // details; read its value via evaluate (inputValue visibility waits
    // fail on collapsed content) and keep the details closed so the
    // capture shows the collapsed main view.
    await waitFor(async () => {
      const v = await popup
        .evaluate(() => document.getElementById("token")?.value ?? "")
        .catch(() => "");
      return v === token ? v : null;
    }, 10000, "auto-provisioned token in popup");
    const genericizePopup = async () => {
      await popup.evaluate(() => {
        document.getElementById("tabTitle").textContent =
          "SuiteProjects Pro : Timesheets : Acme";
        document.getElementById("tabHost").textContent =
          "acme.app.netsuitesuiteprojectspro.com";
        document.getElementById("tabError").textContent = "";
        document.getElementById("port").value = "37421";
        const details = document.getElementById("connSettings");
        if (details) details.open = false;
      }).catch(() => {});
    };
    // The background worker learns the server version from the bridge
    // heartbeat; wait for the Server segment before each capture so a
    // worker restart does not leave the version line Extension-only.
    const waitForServerVersion = () =>
      waitFor(async () => {
        const v = await popup
          .evaluate(() => {
            const el = document.getElementById("versions");
            return el ? { hidden: el.hidden, text: el.textContent || "" } : null;
          })
          .catch(() => null);
        return v && !v.hidden && v.text.includes("Server") ? v.text : null;
      }, 20000, "server version in popup");
    await genericizePopup();
    await waitForServerVersion();
    await popup.locator("body").screenshot({ path: path.join(IMAGES_DIR, "popup-light.png") });
    await popup.emulateMedia({ colorScheme: "dark" });
    await popup.waitForTimeout(300);
    await genericizePopup();
    await waitForServerVersion();
    await popup.locator("body").screenshot({ path: path.join(IMAGES_DIR, "popup-dark.png") });
    await popup.close();
    console.log("popup screenshots saved");
  }

  const page = await context.newPage();
  await page.goto(SITE + "/timesheet.pl?app=ta;layout=open;action=grid;timesheet_id=455159", { waitUntil: "domcontentloaded" });
  await page.locator('select[id^="ts_c1_r"]').first().waitFor({ state: "visible", timeout: 15000 });
  await page.waitForTimeout(600);

  const readResp = await daemonRequest("read", {});
  if (!readResp.ok || !readResp.data?.found) {
    throw new Error("bridge read failed on fixture grid: " + JSON.stringify(readResp.error ?? readResp.data).slice(0, 300));
  }
  await page.screenshot({ path: path.join(IMAGES_DIR, "grid-before.png") });
  console.log("grid-before saved");

  // Demo entries recreating the seven preselected rows above, one unique
  // project per row. Groups are listed bottom-row-first because the
  // extension allocates blank rows from the last one upwards.
  const demoEntries = [
    { date: week.days[4].iso, clientProject: "Wayne : Wayne - R&D 2026", phase: "Support", hours: 2, jiraId: "WAY-DEMO-7", notes: "" },
    { date: week.days[1].iso, clientProject: "Stark : Stark - Industries 2026", phase: "Internal activities", hours: 1, jiraId: "STA-DEMO-6", notes: "" },
    { date: week.days[6].iso, clientProject: "Hooli : Hooli - Search 2026", phase: "Platform Engineer", hours: 2, jiraId: "HOO-DEMO-5", notes: "" },
    { date: week.days[3].iso, clientProject: "Umbrella : Umbrella - Cloud 2026", phase: "Project management", hours: 1, jiraId: "UMB-DEMO-4", notes: "" },
    { date: week.days[5].iso, clientProject: "Initech : Initech - Support 2026", phase: "Support", hours: 1, jiraId: "INI-DEMO-3", notes: "" },
    { date: week.days[4].iso, clientProject: "Globex : Globex - Internal", phase: "Internal activities", hours: 4, jiraId: "GLO-DEMO-2", notes: "" },
    { date: week.days[6].iso, clientProject: "Globex : Globex - Internal", phase: "Internal activities", hours: 2, jiraId: "GLO-DEMO-2", notes: "" },
    { date: week.days[2].iso, clientProject: "Acme : Acme - Platform 2026", phase: "Platform Engineer", hours: 3, jiraId: "ACME-DEMO-1", notes: "Demo entry — not saved" },
    { date: week.days[3].iso, clientProject: "Acme : Acme - Platform 2026", phase: "Platform Engineer", hours: 2, jiraId: "ACME-DEMO-1", notes: "Demo entry — not saved" },
  ];
  const fillResp = await daemonRequest("fill", {
    weekStart: week.startISO,
    entries: demoEntries,
    overwrite: false,
  });
  if (!fillResp.ok) {
    throw new Error("fill failed: " + JSON.stringify(fillResp.error ?? fillResp.data).slice(0, 300));
  }
  await page.waitForTimeout(700);
  // Every demo entry carries a JIRA ID, so mark each filled cell's notes
  // icon green, matching the real grid's has-note indicator.
  await page.evaluate((noteOnIcon) => {
    for (const input of document.querySelectorAll(".ai-timesheet-filled")) {
      const match = /ts_c(\d+)_r(\d+)/.exec(input.id || "");
      if (!match) continue;
      const btn = document.getElementById(`ts_notes_c${match[1]}_r${match[2]}`);
      if (btn) btn.innerHTML = noteOnIcon;
    }
  }, ICONS.noteOn);
  const clip = await page.evaluate(() => {
    const banner = document.getElementById("ai-timesheet-banner");
    const main = document.getElementById("main-content");
    const b = banner ? banner.getBoundingClientRect() : null;
    const m = main ? main.getBoundingClientRect() : null;
    const bottom = Math.max(b ? b.bottom : 0, m ? m.bottom : 0) + 16;
    return {
      x: 0,
      y: 0,
      width: window.innerWidth,
      height: Math.min(Math.ceil(bottom), window.innerHeight),
    };
  });
  await page.screenshot({ path: path.join(IMAGES_DIR, "grid-filled.png"), clip });
  console.log("grid-filled saved");

  const notesTarget = await page.evaluate(() => {
    // The Monday Acme cell (the entry carrying demo notes).
    for (const input of document.querySelectorAll(".ai-timesheet-filled")) {
      const match = /ts_c5_r(\d+)/.exec(input.id || "");
      if (!match) continue;
      const tr = input.closest("tr");
      const project = tr?.querySelector('select[id^="ts_c1_r"]')?.selectedOptions?.[0]?.text || "";
      if (project.includes("Acme")) return { col: "5", row: match[1] };
    }
    const input = document.querySelector(".ai-timesheet-filled");
    if (!input) return null;
    const match = /ts_c(\d+)_r(\d+)/.exec(input.id || "");
    return match ? { col: match[1], row: match[2] } : null;
  });
  if (!notesTarget) throw new Error("filled cell not found for dialog screenshot");
  await page.click(`#ts_notes_c${notesTarget.col}_r${notesTarget.row}`);
  await page.waitForTimeout(600);
  // The fixture dialog is a single shared dialog; populate it with the demo
  // entry's values (the real dialog loads them per cell from the site).
  await page.evaluate(() => {
    document.getElementById("tm_jira_id").value = "ACME-DEMO-1";
    document.getElementById("tm_notes").value = "Demo entry — not saved";
  });
  await page.screenshot({ path: path.join(IMAGES_DIR, "grid-dialog.png") });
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
