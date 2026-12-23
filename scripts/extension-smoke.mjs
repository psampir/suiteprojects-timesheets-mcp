// Offline extension smoke test: spawns the Go bridge daemon on alternate
// ports, loads the real extension into an isolated Edge/Chromium profile,
// connects it through the popup, and exercises read/projects/phases/fill
// against a fixture timesheet grid served (via route interception) at a
// real SuiteProjects tenant hostname. No account, network, or real
// timesheet is involved.
//
// Usage (from the repository root):
//   make build
//   cd scripts && npm install
//   node extension-smoke.mjs
// Override the browser with SUITEPROJECTS_BROWSER=/path/to/browser.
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
let EXT_DIR = path.join(ROOT, "internal/extension"); // replaced by the setup-extracted copy below
const BRIDGE_PORT = 37431;
const DAEMON_PORT = 37432;
const EDGE = resolveBrowserExecutable();
const SITE = "https://acme.app.netsuitesuiteprojectspro.com";

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "ext-test-"));
const dataDir = path.join(tmp, "data");
const profileDir = path.join(tmp, "profile");
fs.mkdirSync(dataDir, { recursive: true });
fs.mkdirSync(profileDir, { recursive: true });

const env = {
  ...process.env,
  HOME: tmp,
  SUITEPROJECTS_DATA_DIR: dataDir,
  SUITEPROJECTS_BRIDGE_PORT: String(BRIDGE_PORT),
  SUITEPROJECTS_DAEMON_PORT: String(DAEMON_PORT),
  SUITEPROJECTS_DAEMON_IDLE_MINUTES: "0",
};

function rowHTML(n, project, hoursByCol) {
  const projOpts =
    '<option value=":">Select...</option>' +
    '<option value="Acme : Acme - Platform 2026"' + (project ? " selected" : "") + ">Acme : Acme - Platform 2026</option>" +
    '<option value="Globex : Globex - Internal">Globex : Globex - Internal</option>';
  const phaseOpts =
    '<option value=":">Select...</option>' +
    '<option value="Platform Engineer"' + (project ? " selected" : "") + ">4: Platform Engineer</option>" +
    '<option value="Internal activities">Internal activities</option>';
  let cells = "";
  for (let col = 3; col <= 9; col++) {
    const v = hoursByCol[col] ?? "";
    cells += '<td><input id="ts_c' + col + "_r" + n + '" value="' + v + '"></td>';
    cells += '<td><button type="button" id="ts_notes_c' + col + "_r" + n + '">notes</button></td>';
  }
  return (
    "<tr>" +
    '<td><select id="ts_c1_r' + n + '">' + projOpts + "</select></td>" +
    '<td><select id="ts_c2_r' + n + '">' + phaseOpts + "</select></td>" +
    cells +
    '<td><i class="timesheetDeleteRowsLink"><span>trash</span></i></td>' +
    "</tr>"
  );
}

const fixtureHTML = [
  "<!doctype html><html><head><title>Timesheet</title></head><body>",
  "<div>Timesheet for 05-12-2026 to 11-12-2026</div>",
  "<div>Status: Open</div>",
  "<table>",
  rowHTML(1, "Acme : Acme - Platform 2026", { 5: 3 }),
  rowHTML(2, null, {}),
  rowHTML(3, null, {}),
  "</table>",
  '<div id="fixture-dialog" class="dialog" style="display:none; position:fixed; top:10px; left:10px; background:#fff; border:1px solid #333; padding:10px;">',
  '<label>JIRA ID</label><input id="tm_jira_id" type="text">',
  '<textarea id="tm_notes"></textarea>',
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

const listHTML = [
  "<!doctype html><html><head><title>Timesheets - Open</title></head><body>",
  '<a href="' + SITE + '/timesheet.pl?app=ta;action=paint;_timesheet_layout=open">Open</a>',
  '<a href="' + SITE + '/timesheet.pl?app=ta;action=paint;_timesheet_layout=submitted">Submitted</a>',
  '<a href="' + SITE + '/timesheet.pl?app=ta;action=paint;_timesheet_layout=all">All</a>',
  "<table>",
  '<tr class="list-row">' +
    '<td data-name="sheetname"><a href="' + SITE + '/timesheet.pl?app=ta;layout=approved;action=grid;timesheet_id=452930">Timesheet for 12-12-2026 to 18-12-2026</a></td>' +
    '<td data-name="sheetdate">12-12-2026</td><td data-name="sheetuser">Smoke</td>' +
    '<td data-name="sheettotal">32</td><td data-name="sheetstat">Submitted</td></tr>',
  '<tr class="list-row">' +
    '<td data-name="sheetname"><a href="' + SITE + '/timesheet.pl?app=ta;layout=approved;action=grid;timesheet_id=100001">Timesheet for 26-08-2023 to 01-09-2023</a></td>' +
    '<td data-name="sheetdate">26-08-2023</td><td data-name="sheetuser">Smoke</td>' +
    '<td data-name="sheettotal">8</td><td data-name="sheetstat">Approved</td></tr>',
  "</table>",
  "</body></html>",
].join("\n");

// The Open-layout view (what the background opens in a temp tab to enrich
// openWeeks when the visible list page has none on it).
const listOpenHTML = [
  "<!doctype html><html><head><title>Timesheets - Open</title></head><body>",
  '<a href="' + SITE + '/timesheet.pl?app=ta;action=paint;_timesheet_layout=open">Open</a>',
  '<a href="' + SITE + '/timesheet.pl?app=ta;action=paint;_timesheet_layout=all">All</a>',
  "<table>",
  '<tr class="list-row">' +
    '<td data-name="sheetname"><a href="' + SITE + '/timesheet.pl?app=ta;layout=open;action=grid;timesheet_id=455159">Timesheet for 19-12-2026 to 25-12-2026</a></td>' +
    '<td data-name="sheetdate">19-12-2026</td><td data-name="sheetuser">Smoke</td>' +
    '<td data-name="sheettotal">0</td><td data-name="sheetstat">Open</td></tr>',
  "</table>",
  "</body></html>",
].join("\n");

let daemon = null;
let context = null;
const results = [];
function check(name, cond, detail) {
  results.push({ name, pass: Boolean(cond), detail: String(detail ?? "") });
  console.log((cond ? "PASS " : "FAIL ") + name + (detail ? " — " + detail : ""));
}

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
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error("timeout waiting for " + label + (lastErr ? ": " + lastErr.message : ""));
}

try {
  const setupRes = spawnSync(BIN, ["setup", "--source", "none"], { env, encoding: "utf8" });
  EXT_DIR = path.join(dataDir, "extension");
  check(
    "setup extracts extension + provision.json",
    setupRes.status === 0 &&
      fs.existsSync(path.join(EXT_DIR, "provision.json")) &&
      fs.existsSync(path.join(EXT_DIR, "manifest.json")),
    (setupRes.stderr || "").slice(0, 200),
  );
  daemon = spawn(BIN, ["__bridge-daemon"], { env, stdio: ["ignore", "pipe", "pipe"] });
  daemon.stderr.on("data", (d) => process.stderr.write("[daemon] " + d));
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
      body: JSON.stringify({ command, payload, timeoutMs: 30000 }),
    });
    return r.json();
  };
  await waitFor(async () => (await daemonStatus()).port === BRIDGE_PORT, 10000, "daemon status");
  console.log("daemon up, token len", token.length);

  context = await chromium.launchPersistentContext(profileDir, {
    executablePath: EDGE,
    headless: true,
    args: [
      "--no-first-run",
      "--disable-extensions-except=" + EXT_DIR,
      "--load-extension=" + EXT_DIR,
    ],
  });
  const handleSiteRoute = (route) => {
    const url = route.request().url();
    const body = url.includes("_timesheet_layout=open")
      ? listOpenHTML
      : url.includes("action=paint")
        ? listHTML
        : fixtureHTML;
    return route.fulfill({ status: 200, contentType: "text/html", body });
  };
  await context.route(SITE + "/**", handleSiteRoute);
  // Tabs the extension itself creates (history temp tabs) are not covered by
  // the context route; attach the same handler per page as targets appear.
  context.on("page", (p) => {
    p.route(SITE + "/**", handleSiteRoute).catch(() => {});
  });

  let worker = context.serviceWorkers()[0];
  if (!worker) {
    worker = await context.waitForEvent("serviceworker", { timeout: 15000 });
  }
  const extId = new URL(worker.url()).hostname;
  console.log("extension id", extId);

  const popup = await context.newPage();
  await popup.goto("chrome-extension://" + extId + "/popup.html");
  await popup.waitForSelector("#save");
  const connState = await popup
    .evaluate(() => {
      const details = document.getElementById("connSettings");
      return {
        reloadExists: Boolean(document.getElementById("reloadExt")),
        connOpen: details ? details.open : null,
      };
    })
    .catch(() => ({ reloadExists: false, connOpen: null }));
  check(
    "popup: #reloadExt exists and #connSettings starts closed",
    connState.reloadExists === true && connState.connOpen === false,
    JSON.stringify(connState),
  );
  // No manual port/token entry: setup provisioned them into the extracted
  // extension folder and the background adopts them at startup. Read the
  // token value via evaluate: the field sits inside the collapsed
  // Connection settings details, where inputValue visibility waits fail.
  let autoToken = null;
  try {
    autoToken = await waitFor(async () => {
      const v = await popup
        .evaluate(() => document.getElementById("token")?.value ?? "")
        .catch(() => "");
      return v === token ? v : null;
    }, 10000, "auto-provisioned token in popup");
  } catch {}
  check("popup token auto-provisioned by setup", autoToken === token);
  let connected = null;
  try {
    connected = await waitFor(async () => {
      const s = await daemonStatus();
      return s.connected ? s : null;
    }, 15000, "extension connect");
  } catch {}
  check("extension connects to bridge daemon (auto-provisioned)", connected?.connected === true);
  // Version line: extension version from the loaded manifest, server
  // version from the welcome the real daemon sent (the built binary
  // carries the serverVersion constant from mcp.go).
  const extManifest = JSON.parse(fs.readFileSync(path.join(EXT_DIR, "manifest.json"), "utf8"));
  const serverVersionMatch = fs
    .readFileSync(path.join(ROOT, "internal/app/mcp.go"), "utf8")
    .match(/const serverVersion = "([^"]+)"/);
  const expectedServerVersion = serverVersionMatch ? serverVersionMatch[1] : null;
  let versionLine = null;
  try {
    versionLine = await waitFor(async () => {
      const state = await popup
        .evaluate(() => {
          const el = document.getElementById("versions");
          return el ? { hidden: el.hidden, text: el.textContent } : null;
        })
        .catch(() => null);
      return state &&
        !state.hidden &&
        extManifest.version &&
        state.text.includes("Extension " + extManifest.version) &&
        expectedServerVersion &&
        state.text.includes("Server " + expectedServerVersion)
        ? state.text
        : null;
    }, 10000, "popup version line");
  } catch {}
  check(
    "popup version line shows Extension and Server versions",
    Boolean(versionLine),
    versionLine || `expected Extension ${extManifest.version} and Server ${expectedServerVersion}`,
  );
  await popup.click("#save").catch(() => {});
  await popup.close();

  const page = await context.newPage();
  // List-page awareness first (no grid tab open yet): read reports the list
  // page with its open weeks, and history works anchored on the list tab.
  await page.goto(SITE + "/timesheet.pl?app=ta;action=paint", { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(800);
  const listReadResp = await daemonRequest("read", {});
  check("list page: read ok, found=false", listReadResp.ok === true && listReadResp.data?.found === false, JSON.stringify(listReadResp.data).slice(0, 200));
  // First list page has no Open rows; the background enriches openWeeks from
  // a temp tab on the Open layout in a real browser. Playwright cannot
  // intercept service-worker-created tabs, so here we assert the contract
  // that enables enrichment: pageKind=list plus tabs.Open in the response.
  // (The first check above may take a while when enrichment times out
  // against the unintercepted temp tab.)
  check(
    "list page: pageKind=list with Open-layout tab link",
    listReadResp.data?.pageKind === "list" &&
      String(listReadResp.data?.tabs?.Open ?? "").includes("_timesheet_layout=open"),
    JSON.stringify(listReadResp.data?.tabs),
  );
  // History commands anchor on this list tab: listUrl resolves to itself
  // (the temp-tab continuation is pre-existing flow, covered live; Playwright
  // cannot intercept tabs the service worker itself creates).
  const listUrlResp = await daemonRequest("listUrl", {});
  check(
    "listUrl resolves from list tab (history anchor)",
    listUrlResp.ok === true && String(listUrlResp.data?.listUrl).includes("action=paint"),
    String(JSON.stringify(listUrlResp.data ?? listUrlResp.error ?? listUrlResp)).slice(0, 300),
  );

  await page.goto(SITE + "/timesheet.pl?action=grid&timesheet_id=451604", { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(800);

  const readResp = await daemonRequest("read", {});
  check("read command ok", readResp.ok === true, JSON.stringify(readResp).slice(0, 200));
  const info = readResp.data ?? {};
  check("read: found grid", info.found === true, "period=" + info.periodStart + ".." + info.periodEnd);
  check("read: period parsed", info.periodStart === "2026-12-05" && info.periodEnd === "2026-12-11");
  check("read: existing entry parsed", Array.isArray(info.entries) && info.entries.length === 1 && info.entries[0].hours === 3 && info.entries[0].clientProject.includes("Acme"), JSON.stringify(info.entries));

  const projResp = await daemonRequest("projects", {});
  check("projects command ok", projResp.ok === true && (projResp.data?.projects ?? []).some((p) => p.includes("Acme")), JSON.stringify(projResp.data).slice(0, 200));

  const phasesResp = await daemonRequest("phases", { project: "Acme : Acme - Platform 2026" });
  check("phases command ok", phasesResp.ok === true && (phasesResp.data?.phases ?? []).includes("4: Platform Engineer"), JSON.stringify(phasesResp.data).slice(0, 200));

  const fillResp = await daemonRequest("fill", {
    weekStart: "2026-12-05",
    entries: [{ date: "2026-12-07", clientProject: "Acme : Acme - Platform 2026", phase: "Platform Engineer", hours: 3, jiraId: "ACME-1795", notes: "hello notes" }],
    overwrite: false,
  });
  check("fill command ok", fillResp.ok === true, JSON.stringify(fillResp).slice(0, 300));
  const fill = fillResp.data ?? {};
  check("fill: cleared 1 existing row", fill.clearedRows === 1, "clearedRows=" + fill.clearedRows);
  check("fill: total hours 3", fill.totalHours === 3, "totalHours=" + fill.totalHours);
  check("fill: no verification warnings", !fill.verification || fill.verification.length === 0, JSON.stringify(fill.verification));

  const cellValue = await page.evaluate(() =>
    [...document.querySelectorAll('input[id^="ts_c5_r"]')].map((i) => i.id + "=" + i.value).join(","),
  );
  check("fill: a Dec-07 cell = 3", cellValue.split(",").some((p) => p.endsWith("=3")), cellValue);
  const dialogState = await page.evaluate(() => ({ jira: window.__lastJira, notes: window.__lastNotes }));
  check("fill: notes dialog set JIRA ID + notes", dialogState.jira === "ACME-1795" && dialogState.notes === "hello notes", JSON.stringify(dialogState));
  const banner = await page.evaluate(() => Boolean(document.querySelector("[id*='banner' i], .ai-timesheet-banner") || [...document.querySelectorAll("div")].some((d) => d.textContent?.includes("Nothing has been saved"))));
  check("fill: unsaved banner shown", banner === true);

  const read2 = await daemonRequest("read", {});
  check("read-after-fill: entry present", read2.ok === true && (read2.data?.entries ?? []).some((e) => e.hours === 3 && e.date === "2026-12-07"), JSON.stringify(read2.data?.entries));

  // Mismatch note: rewrite the on-disk manifest in the loaded copy, then
  // reopen the popup. popup.js fetches the folder manifest and compares
  // it with the loaded version.
  try {
    const manifestPath = path.join(EXT_DIR, "manifest.json");
    const originalManifest = fs.readFileSync(manifestPath, "utf8");
    const previous = JSON.parse(originalManifest);
    const expectedNote = `Extension files 9.9.9 are on disk, loaded ${previous.version}. Reload to apply.`;
    fs.writeFileSync(manifestPath, JSON.stringify({ ...previous, version: "9.9.9" }, null, 2));
    const popup2 = await context.newPage();
    await popup2.goto("chrome-extension://" + extId + "/popup.html");
    await popup2.waitForSelector("#extUpdate");
    let mismatch = null;
    try {
      mismatch = await waitFor(async () => {
        const state = await popup2
          .evaluate(() => {
            const note = document.getElementById("extUpdate");
            const btn = document.getElementById("reloadExt");
            return note
              ? { hidden: note.hidden, text: note.textContent, pending: btn ? btn.classList.contains("reload-pending") : false }
              : null;
          })
          .catch(() => null);
        return state && !state.hidden && state.pending && state.text === expectedNote ? state : null;
      }, 8000, "extUpdate mismatch note");
    } catch {}
    check(
      "popup mismatch note shows folder/loaded versions and marks Reload",
      Boolean(mismatch),
      mismatch ? mismatch.text : `expected: ${expectedNote}`,
    );
    fs.writeFileSync(manifestPath, originalManifest);
    await popup2.close().catch(() => {});
  } catch (err) {
    check("popup mismatch note shows folder/loaded versions and marks Reload", false, err.message);
  }
} catch (err) {
  check("harness completed without exception", false, err.stack || err.message);
} finally {
  try {
    if (context) await context.close();
  } catch {}
  try {
    const tokenFile = path.join(dataDir, "bridge-token");
    if (fs.existsSync(tokenFile)) {
      const t = fs.readFileSync(tokenFile, "utf8").trim();
      await fetch("http://127.0.0.1:" + DAEMON_PORT + "/shutdown", { headers: { "x-bridge-token": t } });
    }
  } catch {}
  if (daemon) {
    try { daemon.kill("SIGTERM"); } catch {}
  }
}

const failed = results.filter((r) => !r.pass);
console.log("\n=== " + (results.length - failed.length) + "/" + results.length + " checks passed ===");
process.exit(failed.length ? 1 : 0);
