/* global chrome, WebSocket */

const BRIDGE_VERSION = chrome.runtime.getManifest().version;
const DEFAULT_PORT = 37421;
const RECONNECT_MS = 3000;
const KEEPALIVE_ALARM = "bridge-keepalive";

console.log(`SuiteProjects bridge background v${BRIDGE_VERSION}`);

let ws = null;
let reconnectTimer = null;
let config = { port: DEFAULT_PORT, token: "", siteOrigins: [] };

const DEFAULT_SITE_PATTERN = "https://*.netsuitesuiteprojectspro.com/*";

function sanitizeOrigin(value) {
  try {
    const url = new URL(String(value || "").trim().includes("://") ? String(value).trim() : `https://${String(value || "").trim()}`);
    return url.protocol === "https:" ? url.origin : null;
  } catch {
    return null;
  }
}

function siteUrlPatterns() {
  const patterns = new Set([DEFAULT_SITE_PATTERN]);
  for (const origin of config.siteOrigins || []) patterns.add(`${origin}/*`);
  return [...patterns];
}

async function queryTimesheetTabs() {
  const byId = new Map();
  for (const pattern of siteUrlPatterns()) {
    const tabs = await chrome.tabs.query({ url: pattern });
    for (const tab of tabs) if (tab.id !== undefined) byId.set(tab.id, tab);
  }
  return [...byId.values()];
}
let status = "disconnected";
let lastError = null;

function setStatus(next, error = null) {
  status = next;
  lastError = error;
  chrome.runtime.sendMessage({ type: "bridgeStatusChanged" }).catch(() => {});
}

async function fetchProvisionedConfig() {
  // `setup` drops provision.json (port + token) into the extracted extension
  // folder it asks the user to load. Adopt it only when storage has no token,
  // so a manually entered token always wins.
  try {
    const response = await fetch(chrome.runtime.getURL("provision.json"));
    if (!response.ok) return null;
    return await response.json();
  } catch {
    return null;
  }
}

async function loadConfig() {
  const stored = await chrome.storage.local.get(["bridgePort", "bridgeToken", "siteOrigins"]);
  config.port = Number(stored.bridgePort || DEFAULT_PORT);
  config.token = String(stored.bridgeToken || "");
  config.siteOrigins = [...new Set((Array.isArray(stored.siteOrigins) ? stored.siteOrigins : []).map(sanitizeOrigin).filter(Boolean))];
  if (!config.token) {
    const provisioned = await fetchProvisionedConfig();
    if (provisioned?.token) {
      config.token = String(provisioned.token);
      if (provisioned.port) config.port = Number(provisioned.port) || DEFAULT_PORT;
      await chrome.storage.local.set({ bridgePort: config.port, bridgeToken: config.token });
    }
  }
}

function scheduleReconnect() {
  clearTimeout(reconnectTimer);
  reconnectTimer = setTimeout(() => connect(), RECONNECT_MS);
}

function connect() {
  if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
  if (!config.token) {
    setStatus("unconfigured");
    return;
  }
  clearTimeout(reconnectTimer);
  const url = `ws://127.0.0.1:${config.port}/?token=${encodeURIComponent(config.token)}`;
  setStatus("connecting");
  let socket;
  try {
    socket = new WebSocket(url);
  } catch (error) {
    setStatus("error", error.message || String(error));
    scheduleReconnect();
    return;
  }
  ws = socket;

  socket.onopen = async () => {
    if (ws !== socket) return;
    setStatus("connected");
    let tab = null;
    try {
      const found = await findTimesheetTab();
      tab = { url: found.url, title: found.title };
    } catch {
      // No OpenAir tab open yet.
    }
    if (ws !== socket) return;
    socket.send(JSON.stringify({
      type: "hello",
      version: chrome.runtime.getManifest().version,
      url: tab?.url,
      title: tab?.title,
    }));
  };

  socket.onmessage = async (event) => {
    let message;
    try {
      message = JSON.parse(event.data);
    } catch {
      return;
    }
    if (message?.type === "ping") {
      // Server heartbeat keeps the MV3 service worker alive and lets the
      // daemon notice a dead socket. Reply so both sides see traffic.
      if (ws === socket && socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: "pong", ts: message.ts }));
      }
      return;
    }
    if (message?.type !== "request" || typeof message.id !== "string") return;
    try {
      const data = await runQueuedInTab(message.command, message.payload);
      if (ws === socket) socket.send(JSON.stringify({ type: "response", id: message.id, ok: true, data }));
    } catch (error) {
      if (ws === socket) {
        socket.send(JSON.stringify({
          type: "response",
          id: message.id,
          ok: false,
          error: error?.message || String(error),
        }));
      }
    }
  };

  socket.onclose = () => {
    if (ws !== socket) return;
    ws = null;
    setStatus("disconnected");
    scheduleReconnect();
  };

  socket.onerror = () => {
    if (ws === socket) lastError = "WebSocket error";
  };
}

function isGridUrl(url) {
  return Boolean(url && /timesheet\.pl/.test(url) && /(?:action=grid|timesheet_id=)/.test(url));
}

async function findTimesheetTabs() {
  const tabs = await queryTimesheetTabs();
  return tabs.sort((a, b) => {
    const grid = Number(isGridUrl(b.url)) - Number(isGridUrl(a.url));
    if (grid) return grid;
    const active = Number(Boolean(b.active)) - Number(Boolean(a.active));
    if (active) return active;
    return Number(b.lastAccessed || 0) - Number(a.lastAccessed || 0);
  });
}

async function findTimesheetTab() {
  const tabs = await findTimesheetTabs();
  const grid = tabs[0];
  if (!grid || typeof grid.id !== "number") {
    throw new Error("Open the SuiteProjects Pro weekly timesheet tab in your browser.");
  }
  return grid;
}

async function sendToTab(tab, message) {
  try {
    return await chrome.tabs.sendMessage(tab.id, message);
  } catch (error) {
    // A tab that stayed open across an extension reload has an orphaned
    // content script. Inject a fresh one and retry once.
    try {
      await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ["content.js"] });
    } catch {
      throw error;
    }
    return await chrome.tabs.sendMessage(tab.id, message);
  }
}

let commandChain = Promise.resolve();

function runQueuedInTab(command, payload) {
  const next = commandChain.then(
    () => runInTab(command, payload),
    () => runInTab(command, payload),
  );
  commandChain = next.catch(() => {});
  return next;
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function sendTabCommandOnce(tabId, message, timeoutMs) {
  let timer = null;
  try {
    return await Promise.race([
      chrome.tabs.sendMessage(tabId, message),
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error("Tab command timed out.")), timeoutMs);
      }),
    ]);
  } finally {
    if (timer) clearTimeout(timer);
  }
}

async function tabCommand(tabId, command, payload = {}) {
  const message = { type: "bridgeCommand", command, payload };
  let response;
  try {
    response = await sendTabCommandOnce(tabId, message, 4000);
  } catch (firstError) {
    // A tab that stayed open across an extension reload has an orphaned
    // content script that may not reply; inject a fresh one and retry once.
    try {
      await chrome.scripting.executeScript({ target: { tabId }, files: ["content.js"] });
    } catch {
      throw firstError;
    }
    response = await sendTabCommandOnce(tabId, message, 6000);
  }
  if (!response) throw new Error("The SuiteProjects tab returned an empty response.");
  if (!response.ok) throw new Error(response.error || "Timesheet command failed.");
  return response.data;
}

async function waitForTabCommand(tabId, command, payload, predicate, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  let lastError = null;
  let lastValue = null;
  while (Date.now() < deadline) {
    try {
      const value = await tabCommand(tabId, command, payload);
      lastValue = value;
      if (predicate(value)) return value;
    } catch (error) {
      lastError = error;
    }
    await sleep(250);
  }
  const detail = lastError?.message || (lastValue ? JSON.stringify(lastValue).slice(0, 200) : "no response");
  throw new Error(`Timed out waiting for ${label} (${detail}).`);
}

async function historyAnchorTab() {
  // Prefer an open weekly grid tab; fall back to the timesheets list tab,
  // whose own URL is the list URL history commands start from.
  const tabs = await findTimesheetTabs();
  const byRecency = (a, b) =>
    Number(Boolean(b.active)) - Number(Boolean(a.active)) ||
    Number(b.lastAccessed || 0) - Number(a.lastAccessed || 0);
  const grid = tabs
    .filter((tab) => /timesheet\.pl/i.test(tab.url || "") && /action=grid/i.test(tab.url || ""))
    .sort(byRecency);
  if (grid[0] && typeof grid[0].id === "number") return grid[0];
  const list = tabs
    .filter((tab) => /timesheet\.pl/i.test(tab.url || "") && /action=paint/i.test(tab.url || ""))
    .sort(byRecency);
  if (list[0] && typeof list[0].id === "number") return list[0];
  throw new Error("Open the SuiteProjects Pro weekly timesheet or timesheets list tab in your browser first.");
}

async function openTempTab(url) {
  const active = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
  const windowId = active[0]?.windowId;
  const created = await chrome.tabs.create({
    url,
    active: false,
    ...(typeof windowId === "number" ? { windowId } : {}),
  });
  if (typeof created.id !== "number") throw new Error("Could not open a temporary timesheet tab.");
  return created.id;
}

async function closeTempTab(tabId) {
  try {
    await chrome.tabs.remove(tabId);
  } catch {
    // Already closed.
  }
}

const HISTORY_LAYOUT_LABELS = {
  all: "All",
  submitted: "Submitted",
  submit: "Submitted",
  "to_approve": "To approve",
  approved: "Approved",
  rejected: "Rejected",
  archived: "Archived",
  open: "Open",
};

function historyLayoutLabel(status) {
  const key = String(status || "all").trim().toLowerCase().replace(/[\s-]+/g, "_");
  return HISTORY_LAYOUT_LABELS[key] || "All";
}

function sameUrl(a, b) {
  return String(a || "").replace(/&amp;/g, "&") === String(b || "").replace(/&amp;/g, "&");
}

async function openTimesheetListTab() {
  const anchor = await historyAnchorTab();
  const info = await tabCommand(anchor.id, "listUrl");
  const listUrl = info?.listUrl;
  if (!listUrl) throw new Error("The timesheet list URL was not found on the open timesheet tab.");
  const tabId = await openTempTab(listUrl);
  try {
    await waitForTabCommand(
      tabId,
      "listRead",
      {},
      (state) => Boolean(state?.tabs && Object.keys(state.tabs).length > 0),
      25000,
      "the timesheet list",
    );
    return { tabId, listUrl };
  } catch (error) {
    await closeTempTab(tabId);
    throw error;
  }
}

async function prepareHistoryLayout(tabId, status) {
  const label = historyLayoutLabel(status);
  const initial = await tabCommand(tabId, "listRead");
  const tabs = initial?.tabs || {};
  const targetLabel = Object.keys(tabs).find((key) => key.toLowerCase() === label.toLowerCase());
  if (!targetLabel) {
    throw new Error(`Timesheet list tab "${label}" was not found. Available: ${Object.keys(tabs).join(", ")}.`);
  }
  const targetHref = tabs[targetLabel];
  if (!sameUrl(initial.url, targetHref)) {
    await chrome.tabs.update(tabId, { url: targetHref });
    await waitForTabCommand(
      tabId,
      "listRead",
      {},
      (state) =>
        sameUrl(state?.url, targetHref) &&
        (state.rows.length > 0 ||
          /no .*(records|data|results|entries)|nothing found/i.test(state.bodyText || "")),
      25000,
      `the ${label} timesheet list`,
    );
    await sleep(200);
  } else if (!initial.rows.length) {
    await waitForTabCommand(
      tabId,
      "listRead",
      {},
      (state) =>
        Boolean(state?.url) &&
        (state.rows.length > 0 ||
          /no .*(records|data|results|entries)|nothing found/i.test(state.bodyText || "")),
      15000,
      `rows on the ${label} timesheet list`,
    );
  }
  return await tabCommand(tabId, "listRead");
}

async function gotoHistoryListPage(tabId, direction, expectedPage) {
  const before = await tabCommand(tabId, "listRead");
  const beforeIds = (before.rows || []).map((row) => row.timesheetId).join(",");
  await tabCommand(tabId, "listGoto", { page: direction });
  const state = await waitForTabCommand(
    tabId,
    "listRead",
    {},
    (value) =>
      value?.pager &&
      value.pager.page === expectedPage &&
      Array.isArray(value.rows) &&
      value.rows.length > 0 &&
      value.rows.map((row) => row.timesheetId).join(",") !== beforeIds,
    20000,
    `timesheet list page ${expectedPage}`,
  );
  return state;
}

function isoAddDays(iso, days) {
  const d = new Date(iso + "T00:00:00Z");
  if (Number.isNaN(d.getTime())) return iso;
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

function rowWeekEnd(row) {
  return row?.end && /^\d{4}-\d{2}-\d{2}$/.test(row.end) ? row.end : isoAddDays(row?.start || "", 6);
}

function rowContainsDate(row, iso) {
  return Boolean(row?.start && iso && row.start <= iso && iso <= rowWeekEnd(row));
}

function rowOverlapsRange(row, from, to) {
  if (!row?.start) return false;
  if (from && rowWeekEnd(row) < from) return false;
  if (to && row.start > to) return false;
  return true;
}

async function collectHistoryRows(tabId, options) {
  const status = options.status || "all";
  const from = options.from || null;
  const to = options.to || null;
  const limit = Number(options.limit) > 0 ? Number(options.limit) : null;
  const findStart = options.findStart || null;
  const within = options.within || null;

  await prepareHistoryLayout(tabId, status);
  let state = await tabCommand(tabId, "listRead");
  let pager = state.pager || { page: 1, totalPages: 1 };
  if ((pager.totalPages || 1) > 1 && (pager.page || 1) !== pager.totalPages) {
    state = await gotoHistoryListPage(tabId, "last", pager.totalPages);
  }

  const collected = new Map();
  while (true) {
    const pageRows = Array.isArray(state.rows) ? state.rows : [];
    for (const row of pageRows) {
      if (!row.timesheetId || collected.has(row.timesheetId)) continue;
      if (within) {
        if (rowContainsDate(row, within)) collected.set(row.timesheetId, row);
      } else if (findStart) {
        if (row.start === findStart) collected.set(row.timesheetId, row);
      } else {
        if (!rowOverlapsRange(row, from, to)) continue;
        collected.set(row.timesheetId, row);
      }
    }
    if (!within && findStart && collected.size > 0) break;
    if (!within && !findStart && limit && collected.size >= limit) break;

    const currentPage = state.pager?.page || 1;
    const starts = pageRows.map((row) => row.start).filter(Boolean).sort();
    const minStart = starts[0] || null;
    const maxStart = starts[starts.length - 1] || null;
    if (within) {
      // Paging walks newest to oldest; once this page's oldest week ends
      // before the target date, older pages cannot contain it either.
      if (minStart && isoAddDays(minStart, 6) < within) break;
    } else if (findStart) {
      if ((minStart && minStart < findStart) || (maxStart && maxStart < findStart)) break;
    } else if (from && minStart && isoAddDays(minStart, 6) < from) {
      break;
    }
    if (currentPage <= 1) break;
    state = await gotoHistoryListPage(tabId, "prev", currentPage - 1);
  }

  const rows = [...collected.values()].sort((a, b) =>
    a.start < b.start ? 1 : a.start > b.start ? -1 : String(b.timesheetId).localeCompare(String(a.timesheetId)),
  );
  return limit ? rows.slice(0, limit) : rows;
}

async function readHistoryReport(tabId, row) {
  await chrome.tabs.update(tabId, { url: row.reportUrl });
  const report = await waitForTabCommand(
    tabId,
    "reportRead",
    {},
    (value) =>
      Boolean(
        value &&
          value.status &&
          value.timesheetId &&
          Array.isArray(value.entries) &&
          (!row.timesheetId || String(value.timesheetId) === String(row.timesheetId)),
      ),
    30000,
    `the report for ${row.start || row.timesheetId}`,
  );
  return report;
}

function mergeWeekReports(rows, reports) {
  if (reports.length === 1) {
    return { ...reports[0], listRow: rows[0] };
  }
  const entries = reports.flatMap((report) => report.entries || []);
  entries.sort((a, b) => String(a.date || "").localeCompare(String(b.date || "")));
  const statuses = [...new Set(reports.map((report) => report.status).filter(Boolean))];
  const totalHours = entries.reduce((sum, entry) => sum + entry.hours, 0);
  return {
    url: reports[0]?.url || rows[0]?.reportUrl || "",
    timesheetId: reports.map((report) => report.timesheetId).filter(Boolean).join(","),
    periodStart: reports.find((report) => report.periodStart)?.periodStart || rows[0]?.start || null,
    periodEnd: reports.find((report) => report.periodEnd)?.periodEnd || rows[0]?.end || null,
    status: statuses.join(" / "),
    totalHours: totalHours > 0 ? totalHours : reports.reduce((sum, report) => sum + (report.totalHours || 0), 0),
    entries,
    dayTotals: reports.flatMap((report) => report.dayTotals || []),
    parts: reports.map((report, index) => ({
      timesheetId: report.timesheetId,
      status: report.status,
      totalHours: report.totalHours,
      title: rows[index]?.title || "",
    })),
    listRow: rows[0],
  };
}

async function readHistoryWeek(tabId, candidates) {
  const openRow = candidates.find(
    (row) => /open/i.test(row.status || "") || !/action=report/i.test(row.reportUrl || ""),
  );
  const readable = candidates.filter(
    (row) => !/open/i.test(row.status || "") && /action=report/i.test(row.reportUrl || ""),
  );
  if (!readable.length) {
    throw new Error(
      `The timesheet is still ${openRow?.status || "Open"} (not submitted yet). Use timesheet_status to read the open draft.`,
    );
  }
  readable.sort((a, b) => String(a.timesheetId).localeCompare(String(b.timesheetId)));
  const reports = [];
  for (const row of readable) {
    reports.push(await readHistoryReport(tabId, row));
  }
  return mergeWeekReports(readable, reports);
}

async function historyList(payload = {}) {
  const status = payload?.status || "all";
  const from = payload?.from || null;
  const to = payload?.to || null;
  const limit =
    Number(payload?.limit) > 0 ? Number(payload.limit) : payload?.from || payload?.to ? 100 : 12;
  const { tabId } = await openTimesheetListTab();
  try {
    const rows = await collectHistoryRows(tabId, { status, from, to, limit });
    return { status, from, to, rows };
  } finally {
    await closeTempTab(tabId);
  }
}

function statusPriority(status) {
  const value = String(status || "").toLowerCase();
  if (value.includes("approved")) return 0;
  if (value.includes("submitted")) return 1;
  if (value.includes("open")) return 2;
  if (value.includes("approve")) return 3;
  if (value.includes("rejected")) return 4;
  if (value.includes("archived")) return 5;
  return 6;
}

async function historyRead(payload = {}) {
  const week = String(payload?.week || "").trim();
  const withinRaw = String(payload?.within || "").trim();
  const within = /^\d{4}-\d{2}-\d{2}$/.test(withinRaw) ? withinRaw : week;
  if (!/^\d{4}-\d{2}-\d{2}$/.test(within)) {
    throw new Error(`Invalid week date "${payload?.within || week}". Use YYYY-MM-DD.`);
  }
  const { tabId } = await openTimesheetListTab();
  try {
    const rows = await collectHistoryRows(tabId, { status: "all", within, findStart: week });
    if (!rows.length) {
      let hint = "";
      try {
        const probe = await collectHistoryRows(tabId, {
          status: "all",
          from: isoAddDays(within, -21),
          to: isoAddDays(within, 21),
          limit: 6,
        });
        probe.sort((a, b) => Math.abs(Date.parse(a.start) - Date.parse(within)) - Math.abs(Date.parse(b.start) - Date.parse(within)));
        if (probe.length) {
          hint = ` Nearest saved weeks: ${probe.slice(0, 3).map((r) => `${r.start}${r.end ? " to " + r.end : ""} (${r.status || "?"})`).join(", ")}. Call timesheet_history to list available weeks.`;
        }
      } catch {}
      throw new Error(`No timesheet found for the week containing ${within}.${hint}`);
    }
    const report = await readHistoryWeek(tabId, rows);
    return { ...report, listRow: rows[0] };
  } finally {
    await closeTempTab(tabId);
  }
}

async function historyReadMany(payload = {}) {
  const weeks = (Array.isArray(payload?.weeks) ? payload.weeks : [])
    .map((week) => String(week || "").trim())
    .filter((week) => /^\d{4}-\d{2}-\d{2}$/.test(week))
    .sort();
  if (!weeks.length) throw new Error("Missing weeks for historyReadMany.");
  const { tabId } = await openTimesheetListTab();
  try {
    const rows = await collectHistoryRows(tabId, {
      status: "all",
      from: weeks[0],
      to: weeks[weeks.length - 1],
      limit: 100,
    });
    const reports = [];
    for (const week of weeks) {
      const candidates = rows.filter((row) => rowContainsDate(row, week));
      if (!candidates.length) {
        reports.push({ week, error: "No saved timesheet found." });
        continue;
      }
      try {
        const report = await readHistoryWeek(tabId, candidates);
        reports.push({ week, report });
      } catch (error) {
        reports.push({ week, error: error instanceof Error ? error.message : String(error) });
      }
    }
    return { reports };
  } finally {
    await closeTempTab(tabId);
  }
}

async function historySearch(payload = {}) {
  const query = String(payload?.query || "").trim();
  if (!query) throw new Error("Missing history search query.");
  const from = payload?.from || null;
  const to = payload?.to || null;
  const limit =
    Number(payload?.limit) > 0 ? Number(payload.limit) : payload?.from || payload?.to ? 52 : 12;
  const needle = query.toLowerCase().replace(/\s+/g, " ");
  const { tabId } = await openTimesheetListTab();
  try {
    const rows = await collectHistoryRows(tabId, { status: "all", from, to, limit });
    const readable = rows.filter((row) => !/open/i.test(row.status || "") && /action=report/i.test(row.reportUrl || ""));
    const skippedOpen = rows.length - readable.length;
    const matches = [];
    for (const row of readable) {
      const report = await readHistoryReport(tabId, row);
      for (const entry of report.entries || []) {
        const haystack = [
          entry.clientProject,
          entry.client,
          entry.project,
          entry.phaseGroup,
          entry.phase,
          entry.jiraId,
          entry.description,
          entry.notes,
        ]
          .map((value) => String(value || "").toLowerCase().replace(/\s+/g, " "))
          .join(" ");
        if (haystack.includes(needle)) {
          matches.push({
            weekStart: row.start || report.periodStart,
            timesheetId: report.timesheetId || row.timesheetId,
            status: report.status,
            ...entry,
          });
        }
      }
    }
    return { query, scanned: rows.length, skippedOpen, matches };
  } finally {
    await closeTempTab(tabId);
  }
}

async function runInTab(command, payload) {
  if (command === "historyList") return await historyList(payload);
  if (command === "historyRead") return await historyRead(payload);
  if (command === "historyReadMany") return await historyReadMany(payload);
  if (command === "historySearch") return await historySearch(payload);
  const tabs = await findTimesheetTabs();
  if (!tabs.length) throw new Error("Open the SuiteProjects Pro weekly timesheet tab in your browser.");
  let lastError = null;
  for (const tab of tabs) {
    if (typeof tab.id !== "number") continue;
    let response;
    try {
      response = await sendToTab(tab, {
        type: "bridgeCommand",
        command,
        payload,
      });
    } catch (error) {
      lastError = new Error("The timesheet tab did not respond. Reload the SuiteProjects Pro tab, then retry.");
      continue;
    }
    if (!response) {
      lastError = new Error("The timesheet tab returned an empty response.");
      continue;
    }
    if (!response.ok) throw new Error(response.error || "Timesheet command failed.");
    if (
      command === "read" &&
      response.data?.pageKind === "list" &&
      !(response.data.openWeeks || []).length &&
      response.data.tabs?.Open
    ) {
      // The visible list page may be paging through older weeks (no Open rows
      // on it). Enrich from a temporary tab on the Open layout, like history
      // does, and close it afterwards. Best-effort: keep the plain list
      // response when anything goes wrong.
      try {
        const tempTabId = await openTempTab(response.data.tabs.Open);
        try {
          const state = await waitForTabCommand(
            tempTabId,
            "listRead",
            {},
            (s) => Boolean(s?.tabs && Object.keys(s.tabs).length > 0),
            25000,
            "the timesheet list",
          );
          const openWeeks = (state?.rows || [])
            .filter((row) => /^open$/i.test(row.status || ""))
            .map((row) => ({
              timesheetId: row.timesheetId,
              start: row.start,
              end: row.end,
              hours: row.hours,
              title: row.title,
              url: row.reportUrl,
            }));
          if (openWeeks.length) response.data = { ...response.data, openWeeks };
        } finally {
          await closeTempTab(tempTabId);
        }
      } catch {}
    }
    return response.data;
  }
  throw lastError || new Error("No SuiteProjects Pro tab responded. Reload the timesheet tab.");
}

async function getStatus() {
  let tab = null;
  try {
    const found = await findTimesheetTab();
    tab = { url: found.url, title: found.title };
  } catch {
    // No OpenAir tab open.
  }
  return {
    status,
    port: config.port,
    token: config.token,
    siteOrigins: config.siteOrigins || [],
    version: BRIDGE_VERSION,
    lastError,
    tab,
  };
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type === "getStatus") {
    getStatus().then(sendResponse);
    return true;
  }
  if (message?.type === "saveConfig") {
    const incomingOrigins = (Array.isArray(message.siteOrigins) ? message.siteOrigins : []).map(sanitizeOrigin).filter(Boolean);
    const mergedOrigins = [...new Set([...(config.siteOrigins || []), ...incomingOrigins])];
    chrome.storage.local
      .set({
        bridgePort: Number(message.port) || DEFAULT_PORT,
        bridgeToken: String(message.token || "").trim(),
        siteOrigins: mergedOrigins,
      })
      .then(async () => {
        await loadConfig();
        if (ws) {
          try { ws.close(); } catch {}
          ws = null;
        }
        connect();
        sendResponse({ ok: true });
      });
    return true;
  }
  if (message?.type === "reconnect") {
    if (ws) {
      try { ws.close(); } catch {}
      ws = null;
    }
    connect();
    sendResponse({ ok: true });
    return false;
  }
  return false;
});

chrome.runtime.onConnect.addListener((port) => {
  if (port.name !== "keepalive") return;
  port.onMessage.addListener(() => {
    // The content script pings every 20s; reply so the message round-trip
    // counts as activity and keeps the MV3 worker awake while the tab is open.
    try {
      port.postMessage({ type: "pong" });
    } catch {
      // Port closed.
    }
  });
});

async function ensureKeepaliveAlarm() {
  try {
    const existing = await chrome.alarms.get(KEEPALIVE_ALARM);
    if (!existing) {
      await chrome.alarms.create(KEEPALIVE_ALARM, { periodInMinutes: 0.5 });
    }
  } catch (error) {
    console.warn("Could not create keepalive alarm", error);
  }
}

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name !== KEEPALIVE_ALARM) return;
  if (ws && ws.readyState === WebSocket.OPEN) {
    try {
      ws.send(JSON.stringify({ type: "ping" }));
    } catch {
      // Socket is stale; reconnect below.
      try { ws.close(); } catch {}
      ws = null;
      scheduleReconnect();
    }
  } else {
    loadConfig().then(connect).catch(() => setStatus("error", "Could not load bridge configuration."));
  }
});

chrome.runtime.onInstalled.addListener(() => {
  void ensureKeepaliveAlarm();
  loadConfig().then(connect).catch(() => {});
});

chrome.runtime.onStartup.addListener(() => {
  void ensureKeepaliveAlarm();
  loadConfig().then(connect).catch(() => {});
});

loadConfig()
  .then(async () => {
    await ensureKeepaliveAlarm();
    connect();
  })
  .catch(() => setStatus("error", "Could not load bridge configuration."));
