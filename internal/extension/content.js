/* global chrome */

(() => {
  const GRID = 'select[id^="ts_c1_r"]';
  const STYLE_ID = "ai-timesheet-style";
  const BANNER_ID = "ai-timesheet-banner";

  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message?.type !== "bridgeCommand") return false;
    handleCommand(message.command, message.payload)
      .then((data) => sendResponse({ ok: true, data }))
      .catch((error) => sendResponse({ ok: false, error: error?.message || String(error) }));
    return true;
  });

  // Keep the MV3 service worker alive while this tab is open. The background
  // owns the WebSocket; this port is only a heartbeat. Reconnect the port if
  // the service worker restarts.
  let keepaliveTimer = null;
  function connectKeepalive() {
    try {
      const port = chrome.runtime.connect({ name: "keepalive" });
      port.onMessage.addListener(() => {});
      port.onDisconnect.addListener(() => {
        if (keepaliveTimer) clearInterval(keepaliveTimer);
        setTimeout(connectKeepalive, 2000);
      });
      if (keepaliveTimer) clearInterval(keepaliveTimer);
      keepaliveTimer = setInterval(() => {
        try {
          port.postMessage({ type: "ping" });
        } catch {
          // The worker may have restarted; reconnect via onDisconnect.
        }
      }, 20_000);
    } catch {
      // Extension context invalidated; the tab needs a reload after an update.
    }
  }
  connectKeepalive();

  async function handleCommand(command, payload) {
    if (command === "ping") return ping();
    if (command === "read") return readTimesheet();
    if (command === "fill") return fillTimesheet(payload);
    if (command === "projects") return listProjects(payload);
    if (command === "phases") return phasesForProject(payload?.project);
    if (command === "listUrl") return timesheetListUrl();
    if (command === "listRead") return readTimesheetList();
    if (command === "listGoto") return listGoto(payload);
    if (command === "reportRead") return readTimesheetReport();
    if (command === "debugRows") return debugRows();
    if (command === "debugDelete") return debugDelete();
    if (command === "debugDeleteProbe") return debugDeleteProbe(payload?.row);
    if (command === "debugDialog") return debugDialog();
    throw new Error(`Unknown command: ${command}`);
  }

  function ping() {
    return {
      url: location.href,
      title: document.title,
      ready: Boolean(document.querySelector(GRID)),
    };
  }

  function selectedText(select) {
    const option = select && select.options ? select.options[select.selectedIndex] : null;
    return (option?.text || "").trim();
  }

  function isBlankSelect(select) {
    if (!select) return true;
    const value = select.value;
    const text = selectedText(select);
    return !value || value === ":" || !text || /^select\b/i.test(text);
  }

  function rowOf(select) {
    const match = /ts_c1_r(\d+)/.exec(select?.id || "");
    return match ? Number(match[1]) : 0;
  }

  function addDays(iso, days) {
    const [year, month, day] = iso.split("-").map(Number);
    const date = new Date(year, month - 1, day);
    date.setDate(date.getDate() + days);
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  }

  function diffDays(fromIso, toIso) {
    const [fy, fm, fd] = fromIso.split("-").map(Number);
    const [ty, tm, td] = toIso.split("-").map(Number);
    const from = new Date(fy, fm - 1, fd).getTime();
    const to = new Date(ty, tm - 1, td).getTime();
    return Math.round((to - from) / 86_400_000);
  }

  function parsePeriod() {
    const text = document.body.innerText || "";
    const match = /Timesheet for (\d{1,2})-(\d{1,2})-(\d{4}) to (\d{1,2})-(\d{1,2})-(\d{4})/.exec(text);
    if (match) {
      return {
        start: `${match[3]}-${match[2].padStart(2, "0")}-${match[1].padStart(2, "0")}`,
        end: `${match[6]}-${match[5].padStart(2, "0")}-${match[4].padStart(2, "0")}`,
      };
    }
    throw new Error("Open the weekly timesheet grid (a page that says 'Timesheet for ...').");
  }

  function readGridEntries(periodStart) {
    const entries = [];
    for (const select of document.querySelectorAll(GRID)) {
      const row = rowOf(select);
      if (!row) continue;
      const container = rowContainer(select);
      if (container && container.getClientRects().length === 0) continue;
      const project = selectedText(select);
      if (isBlankSelect(select)) continue;
      const phaseSelect = document.getElementById(`ts_c2_r${row}`);
      const phase = phaseSelect ? selectedText(phaseSelect) : "";
      for (let col = 3; col <= 9; col++) {
        const input = document.getElementById(`ts_c${col}_r${row}`);
        if (!input) continue;
        const hours = Number(input.value);
        if (!Number.isFinite(hours) || hours <= 0) continue;
        entries.push({
          date: addDays(periodStart, col - 3),
          clientProject: project,
          phase,
          hours,
          row,
          col,
        });
      }
    }
    return entries;
  }

  async function phasesForProject(project) {
    if (!project) throw new Error("Missing project name.");
    const allRows = () => [...document.querySelectorAll(GRID)];
    const existing = allRows().find(
      (select) => !isBlankSelect(select) && norm(selectedText(select)) === norm(project),
    );
    if (existing) {
      const row = rowOf(existing);
      const phaseSelect = document.getElementById(`ts_c2_r${row}`);
      if (phaseSelect) {
        return {
          project,
          phases: [...phaseSelect.options]
            .map((option) => option.text.trim())
            .filter((text) => text && !/^select\b/i.test(text)),
        };
      }
    }

    const blankRows = allRows().filter((select) => isRendered(select) && isBlankSelect(select) && rowOf(select));
    const classEmpty = [...document.querySelectorAll("select.timesheetEmptyRowControl")]
      .filter((select) => rowOf(select) && isRendered(select))
      .pop();
    const reusableBlank = blankRows.find((select) => !select.classList.contains("timesheetEmptyRowControl"));
    const empty = reusableBlank || classEmpty || blankRows[blankRows.length - 1];
    if (!empty) throw new Error("No empty timesheet row found.");
    const row = rowOf(empty);
    const before = allRows().length;
    await selectProject(empty, project);
    const phaseSelect = await waitForPhaseOptions(row, project);
    const phases = [...phaseSelect.options]
      .map((option) => option.text.trim())
      .filter((text) => text && !/^select\b/i.test(text));

    // Reset the temporary row to blank; the page remains unsaved either way.
    const blank = [...empty.options].find((option) => option.value === ":") ?? [...empty.options].find((option) => !option.value);
    if (blank) {
      empty.value = blank.value;
      empty.dispatchEvent(new Event("input", { bubbles: true }));
      empty.dispatchEvent(new Event("change", { bubbles: true }));
    }
    await sleep(300);
    return { project, phases, row, before };
  }

  async function listProjects(payload) {
    const query = typeof payload?.query === "string" ? payload.query.trim() : "";
    if (query) {
      const projects = await searchProjectOptions(query);
      return { query, projects, source: "search" };
    }
    const rows = [];
    for (const select of document.querySelectorAll(GRID)) {
      if (isBlankSelect(select)) continue;
      const row = rowOf(select);
      const phaseSelect = document.getElementById(`ts_c2_r${row}`);
      rows.push({
        project: selectedText(select),
        phase: phaseSelect ? selectedText(phaseSelect) : "",
        phases: phaseSelect
          ? [...phaseSelect.options]
              .map((option) => option.text.trim())
              .filter((text) => text && !/^select\b/i.test(text))
          : [],
      });
    }
    const first = document.querySelector(GRID);
    const projects = first
      ? [...first.options]
          .filter((option) => option.value && option.value !== ":" && option.value !== "_FIND")
          .map((option) => option.text.trim())
          .filter(Boolean)
      : [];
    return { rows, projects, searchable: true };
  }

  function readTimesheet() {
    if (!document.querySelector(GRID)) {
      // No grid on this page. If we are on the timesheets list, report that
      // structurally (with the open weeks parsed from the list) instead of
      // throwing, so callers can tell the user exactly what to open.
      const isListPage =
        /action=paint/i.test(location.href) ||
        Boolean(document.querySelector("tr.list-row td[data-name='sheetname']"));
      if (isListPage) {
        const list = readTimesheetList();
        const openWeeks = list.rows
          .filter((row) => /^open$/i.test(row.status || ""))
          .map((row) => ({
            timesheetId: row.timesheetId,
            start: row.start,
            end: row.end,
            hours: row.hours,
            title: row.title,
            url: row.reportUrl,
          }));
        return {
          found: false,
          pageKind: "list",
          url: location.href,
          title: document.title,
          entries: [],
          openWeeks,
          totalRows: list.rows.length,
          tabs: list.tabs,
        };
      }
      return {
        found: false,
        pageKind: "other",
        url: location.href,
        title: document.title,
        entries: [],
      };
    }
    const period = parsePeriod();
    const entries = readGridEntries(period.start);
    const idMatch = /timesheet_id=(\d+)/.exec(location.href);
    return {
      found: true,
      timesheetId: idMatch ? idMatch[1] : null,
      periodStart: period.start,
      periodEnd: period.end,
      status: "Open",
      totalHours: entries.reduce((sum, entry) => sum + entry.hours, 0),
      entries,
      url: location.href,
    };
  }

  function norm(value) {
    return String(value || "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, " ")
      .trim();
  }

  function phaseKey(value) {
    return norm(String(value || "").replace(/^\s*\d+(?:\.\d+)?\s*[:.)-]?\s*/, ""));
  }

  function setValue(element, value) {
    const descriptor = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), "value");
    if (descriptor && descriptor.set) descriptor.set.call(element, String(value));
    else element.value = String(value);
    element.dispatchEvent(new Event("input", { bubbles: true }));
    element.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function findOptionByText(select, text, exactNorm = false) {
    const wanted = String(text || "").trim().toLowerCase();
    const wantedNorm = norm(text);
    const options = [...select.options].filter(
      (option) => option.value && option.value !== ":" && option.value !== "_FIND",
    );
    if (exactNorm) return options.find((option) => norm(option.text) === wantedNorm) || null;
    return (
      options.find((option) => option.text.trim().toLowerCase() === wanted) ||
      options.find((option) => option.text.trim().toLowerCase().includes(wanted)) ||
      options.find((option) => wanted.includes(option.text.trim().toLowerCase())) ||
      null
    );
  }

  function applyOption(select, option) {
    select.value = option.value;
    select.dispatchEvent(new Event("input", { bubbles: true }));
    select.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function selectByText(select, text) {
    const match = findOptionByText(select, text);
    if (!match) {
      const options = [...select.options].filter(
        (option) => option.value && option.value !== ":" && option.value !== "_FIND",
      );
      const sample = options.slice(0, 15).map((option) => option.text.trim()).join(" | ");
      throw new Error(`Option "${text}" not found. Available: ${sample}`);
    }
    applyOption(select, match);
    return match;
  }

  function clickWithoutDefault(element) {
    if (!element) return;
    const event = new MouseEvent("click", { bubbles: true, cancelable: true, view: window, button: 0 });
    event.preventDefault();
    element.dispatchEvent(event);
  }

  function sleep(ms) {
    return new Promise((resolve) => setTimeout(resolve, ms));
  }

  async function waitFor(fn, timeoutMs, label) {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
      try {
        const value = fn();
        if (value) return value;
      } catch {
        // Keep polling.
      }
      await sleep(150);
    }
    throw new Error(`Timed out waiting for ${label}.`);
  }

  function findPhaseOption(select, phase) {
    if (!select || !select.options) return null;
    const wanted = String(phase || "").trim().toLowerCase();
    if (!wanted) return null;
    const options = [...select.options].filter(
      (option) => option.value && option.value !== ":" && option.value !== "_FIND",
    );
    const exact = options.find((option) => option.text.trim().toLowerCase() === wanted);
    if (exact) return exact;
    const wantedKey = phaseKey(phase);
    if (wantedKey) {
      const stripped = options.filter((option) => phaseKey(option.text) === wantedKey);
      if (stripped.length === 1) return stripped[0];
      if (stripped.length > 1) return null;
    }
    const includesWanted = options.filter((option) => option.text.trim().toLowerCase().includes(wanted));
    if (includesWanted.length === 1) return includesWanted[0];
    if (includesWanted.length > 1) return null;
    const wantedIncludes = options.filter((option) => {
      const text = option.text.trim().toLowerCase();
      return text && wanted.includes(text);
    });
    return wantedIncludes.length === 1 ? wantedIncludes[0] : null;
  }

  async function waitForPhase(select, phase, timeoutMs = 12_000) {
    await waitFor(() => {
      if (!select) return null;
      return findPhaseOption(select, phase);
    }, timeoutMs, `phase "${phase}"`);
  }

  async function waitForPhaseOptions(row, project) {
    return await waitFor(
      () => {
        const select = document.getElementById(`ts_c2_r${row}`);
        if (!select) return null;
        const options = [...select.options].filter((option) => option.value && option.value !== ":");
        return options.length > 1 ? select : null;
      },
      12_000,
      `phase options for ${project}`,
    );
  }

  function panelIsOpen(panel) {
    return Boolean(panel) && (panel.classList.contains("panelShown") || isRendered(panel));
  }

  function pickProjectSearchRow() {
    const rows = [...document.querySelectorAll(GRID)].filter(
      (select) => rowOf(select) > 0 && isRendered(select),
    );
    if (!rows.length) throw new Error("Open the weekly timesheet grid before searching projects.");
    const select = rows.find((item) => !item.classList.contains("timesheetEmptyRowControl")) || rows[0];
    return rowOf(select);
  }

  async function ensureProjectSearchPanel(row) {
    const select = document.getElementById(`ts_c1_r${row}`);
    if (!select) throw new Error(`Timesheet row ${row} was not found.`);
    const container = rowContainer(select);
    const panel = document.getElementById(`search_cp__c1_r${row}`);
    const input = document.getElementById(`search_string__c1_r${row}`);
    if (!container || !panel || !input) {
      throw new Error(`Project search panel for row ${row} was not found.`);
    }
    const link =
      container.querySelector("a.timesheetAdvancedSearchLink") ||
      document.getElementById(`toggle_panel_imagesearch_cp__c1_r${row}`);
    if (!link) throw new Error(`Project search button for row ${row} was not found.`);
    const ready = () =>
      Boolean(container.querySelector("ul.ui-autocomplete")) ||
      input.getAttribute("aria-autocomplete") === "list";
    if (!panelIsOpen(panel)) {
      clickWithoutDefault(link);
      await sleep(250);
      if (!panelIsOpen(panel)) {
        clickWithoutDefault(link);
        await sleep(250);
      }
    }
    await waitFor(() => panelIsOpen(panel) && ready(), 6000, `project search panel for row ${row}`);
    return { panel, input, link, container };
  }

  async function closeProjectSearchPanel(row) {
    const panel = document.getElementById(`search_cp__c1_r${row}`);
    if (!panelIsOpen(panel)) return;
    const link = document.getElementById(`toggle_panel_imagesearch_cp__c1_r${row}`);
    if (!link) return;
    clickWithoutDefault(link);
    await sleep(100);
  }

  function autocompleteItems(menu) {
    if (!menu || getComputedStyle(menu).display === "none" || !isRendered(menu)) return [];
    return [...menu.querySelectorAll("li.ui-menu-item")].map((li) => {
      const wrapper = li.querySelector(".ui-menu-item-wrapper") || li;
      return {
        text: (wrapper.textContent || "").trim(),
        disabled: li.classList.contains("ui-state-disabled"),
        element: wrapper,
      };
    });
  }

  function clickAutocompleteItem(item) {
    const element = item.element;
    const rect = element.getBoundingClientRect();
    const options = {
      bubbles: true,
      cancelable: true,
      view: window,
      button: 0,
      clientX: rect.left + rect.width / 2,
      clientY: rect.top + rect.height / 2,
    };
    for (const type of ["mouseover", "mousemove", "mousedown", "mouseup", "click"]) {
      element.dispatchEvent(new MouseEvent(type, options));
    }
  }

  async function runProjectSearch(row, query) {
    const { input, container } = await ensureProjectSearchPanel(row);
    const menu = await waitFor(
      () => container.querySelector("ul.ui-autocomplete"),
      6000,
      `project autocomplete for row ${row}`,
    );
    input.focus();
    const escape = new KeyboardEvent("keydown", {
      key: "Escape",
      code: "Escape",
      keyCode: 27,
      which: 27,
      bubbles: true,
      cancelable: true,
    });
    input.dispatchEvent(escape);
    await sleep(120);
    setValue(input, "");
    await sleep(40);
    setValue(input, String(query));
    const started = Date.now();
    let sawLoading = false;
    const success = (items) => ({
      row,
      query,
      menu,
      items: items.filter((item) => !item.disabled && !/^no results/i.test(item.text)),
    });
    while (Date.now() - started < 8000) {
      await sleep(50);
      const items = autocompleteItems(menu);
      if (items.length) {
        if (items.every((item) => item.disabled || /^no results/i.test(item.text))) return success([]);
        return success(items);
      }
      if (input.classList.contains("ui-autocomplete-loading")) {
        sawLoading = true;
        continue;
      }
      if (sawLoading) {
        await sleep(80);
        return success(autocompleteItems(menu));
      }
      // Cached or synchronous responses can add and remove the loading class
      // between polls; after the debounce delay with no request, treat as empty.
      if (Date.now() - started > 900) {
        await sleep(80);
        return success(autocompleteItems(menu));
      }
    }
    throw new Error(`Timed out waiting for project search results for "${query}".`);
  }

  async function searchProjectOptions(query, rowNumber) {
    const text = String(query || "").trim();
    if (!text) throw new Error("Missing project search query.");
    const row = rowNumber || pickProjectSearchRow();
    try {
      const result = await runProjectSearch(row, text);
      return result.items.map((item) => item.text);
    } finally {
      await closeProjectSearchPanel(row).catch(() => {});
    }
  }

  function projectSearchQueries(clientProject) {
    const text = String(clientProject || "").trim();
    const separator = text.indexOf(" : ");
    const project = separator >= 0 ? text.slice(separator + 3).trim() : text;
    const words = project.split(/\s+/).filter((word) => word && word !== "-");
    const queries = [];
    const seen = new Set();
    const add = (value) => {
      const query = String(value || "").trim().replace(/\s+/g, " ");
      if (query.length < 2) return;
      const key = query.toLowerCase();
      if (seen.has(key)) return;
      seen.add(key);
      queries.push(query);
    };
    add(project);
    add(words.slice(0, Math.min(words.length, 3)).join(" "));
    add(words.slice(0, Math.min(words.length, 2)).join(" "));
    add(words[0]);
    add(text);
    return queries;
  }

  async function selectProjectViaSearch(select, clientProject) {
    const row = rowOf(select);
    if (!row) throw new Error(`Row for project "${clientProject}" was not found.`);
    const targetNorm = norm(clientProject);
    const tried = [];
    try {
      for (const query of projectSearchQueries(clientProject)) {
        tried.push(query);
        let result;
        try {
          result = await runProjectSearch(row, query);
        } catch {
          continue;
        }
        const match = result.items.find((item) => norm(item.text) === targetNorm);
        if (!match) continue;
        clickAutocompleteItem(match);
        const option = await waitFor(
          () => {
            for (const item of document.querySelectorAll(GRID)) {
              for (const candidate of item.options) {
                if (norm(candidate.text) === targetNorm) return candidate;
              }
            }
            return null;
          },
          8000,
          `the option "${clientProject}" after choosing a search result`,
        );
        await waitFor(
          () => norm(selectedText(select)) === targetNorm,
          5000,
          `row ${row} to select "${clientProject}"`,
        );
        await sleep(150);
        return option;
      }
    } finally {
      await closeProjectSearchPanel(row).catch(() => {});
    }
    throw new Error(
      `Project "${clientProject}" was not found in the SuiteProjects search popup (tried: ${tried.join(", ")}).`,
    );
  }

  async function selectProject(select, clientProject) {
    const existing = findOptionByText(select, clientProject, true) || findOptionByText(select, clientProject);
    if (existing) {
      applyOption(select, existing);
      return existing;
    }
    return await selectProjectViaSearch(select, clientProject);
  }

  async function ensureRow(clientProject, phase) {
    const allRows = () => [...document.querySelectorAll(GRID)];

    for (const select of allRows()) {
      if (!isRendered(select)) continue;
      if (isBlankSelect(select)) continue;
      if (norm(selectedText(select)) !== norm(clientProject)) continue;
      const row = rowOf(select);
      const phaseSelect = document.getElementById(`ts_c2_r${row}`);
      if (!phaseSelect) continue;
      const currentPhase = selectedText(phaseSelect);
      if (currentPhase && phaseKey(currentPhase) === phaseKey(phase)) return row;
      if (!currentPhase) {
        await waitForPhase(phaseSelect, phase);
        selectByText(phaseSelect, phase);
        return row;
      }
    }

    const blankRows = allRows().filter((select) => isRendered(select) && isBlankSelect(select) && rowOf(select));
    const classEmpty = [...document.querySelectorAll("select.timesheetEmptyRowControl")]
      .filter((select) => rowOf(select) && isRendered(select))
      .pop();
    const empty = classEmpty || blankRows[blankRows.length - 1];
    if (!empty) {
      const details = allRows()
        .map((select) => `${select.id || "(no id)"}=${selectedText(select) || "(blank)"}`)
        .join(" | ");
      throw new Error(`No empty timesheet row found. Rows: ${details}`);
    }
    await selectProject(empty, clientProject);
    const selected = await waitFor(
      () =>
        allRows()
          .filter(
            (select) =>
              isRendered(select) &&
              !isBlankSelect(select) &&
              norm(selectedText(select)) === norm(clientProject),
          )
          .pop(),
      12_000,
      `the new row for ${clientProject}`,
    );
    const row = rowOf(selected) || rowOf(empty);
    if (!row) {
      const details = allRows()
        .map((select) => `${select.id || "(no id)"}=${selectedText(select) || "(blank)"}`)
        .join(" | ");
      throw new Error(`Could not determine the row for ${clientProject}. Rows: ${details}`);
    }
    const phaseSelect = document.getElementById(`ts_c2_r${row}`);
    if (!phaseSelect) throw new Error(`Phase select for row ${row} was not created.`);
    await waitForPhase(phaseSelect, phase);
    selectByText(phaseSelect, phase);
    return row;
  }

  function rowTotalHours(row) {
    let total = 0;
    for (let col = 3; col <= 9; col++) {
      const input = document.getElementById(`ts_c${col}_r${row}`);
      if (input) total += Number(input.value) || 0;
    }
    return total;
  }

  async function allocateRow(clientProject, phase, usedRows) {
    const allRows = () => [...document.querySelectorAll(GRID)];

    // Reuse an unused, still-empty row with the same project. This keeps the
    // pre-populated rows from the previous week and avoids duplicates on a
    // clean grid.
    for (const select of allRows()) {
      if (!isRendered(select)) continue;
      if (isBlankSelect(select)) continue;
      const row = rowOf(select);
      if (!row || usedRows.has(row)) continue;
      if (norm(selectedText(select)) !== norm(clientProject)) continue;
      if (rowTotalHours(row) > 0) continue;
      const phaseSelect = document.getElementById(`ts_c2_r${row}`);
      if (!phaseSelect) continue;
      const currentPhase = selectedText(phaseSelect);
      if (currentPhase && phaseKey(currentPhase) !== phaseKey(phase)) continue;
      if (!currentPhase) {
        await waitForPhase(phaseSelect, phase);
        selectByText(phaseSelect, phase);
      }
      return row;
    }

    const blankRows = allRows().filter((select) => isRendered(select) && isBlankSelect(select) && rowOf(select));
    const classEmpty = [...document.querySelectorAll("select.timesheetEmptyRowControl")]
      .filter((select) => rowOf(select) && isRendered(select))
      .pop();
    const empty = classEmpty || blankRows[blankRows.length - 1];
    if (!empty) {
      const details = allRows()
        .map((select) => `${select.id || "(no id)"}=${selectedText(select) || "(blank)"}`)
        .join(" | ");
      throw new Error(`No empty timesheet row found. Rows: ${details}`);
    }
    await selectProject(empty, clientProject);
    const selected = await waitFor(
      () =>
        allRows()
          .filter(
            (select) =>
              isRendered(select) &&
              !isBlankSelect(select) &&
              norm(selectedText(select)) === norm(clientProject),
          )
          .pop(),
      12_000,
      `the new row for ${clientProject}`,
    );
    const row = rowOf(selected) || rowOf(empty);
    if (!row) {
      const details = allRows()
        .map((select) => `${select.id || "(no id)"}=${selectedText(select) || "(blank)"}`)
        .join(" | ");
      throw new Error(`Could not determine the row for ${clientProject}. Rows: ${details}`);
    }
    const phaseSelect = document.getElementById(`ts_c2_r${row}`);
    if (!phaseSelect) throw new Error(`Phase select for row ${row} was not created.`);
    await waitForPhase(phaseSelect, phase);
    selectByText(phaseSelect, phase);
    return row;
  }

  function rowContainer(select) {
    return (
      select.closest("tr") ||
      select.closest('[class*="timesheet-row" i]') ||
      select.closest('[class*="row" i]') ||
      select.parentElement?.parentElement ||
      null
    );
  }

  function findDeleteControl(container, row) {
    if (!container) return null;
    // The actual click handler is bound to the inner <i>, not the wrapping
    // <a href="javascript:void(0)">. Prefer it explicitly.
    const explicit = container.querySelector(".timesheetDeleteRowsLink");
    if (explicit) return explicit;
    const selectors = [
      'a[title*="delete" i]',
      'button[title*="delete" i]',
      'a[aria-label*="delete" i]',
      'button[aria-label*="delete" i]',
      'a[class*="delete" i]',
      'button[class*="delete" i]',
      'a[class*="trash" i]',
      'button[class*="trash" i]',
      'a[onclick*="delete" i]',
      'a[onclick*="remove" i]',
      'button[onclick*="delete" i]',
      'img[src*="delete" i]',
      'img[src*="trash" i]',
      'i[class*="trash" i]',
      'i[class*="delete" i]',
    ];
    for (const selector of selectors) {
      const element = container.querySelector(selector);
      if (!element) continue;
      // The click handler is usually on the <i class="timesheetDeleteRowsLink">
      // itself, not on the wrapping <a>. Click the matched element directly.
      return element;
    }
    const byId = document.querySelector(
      `[id*="delete" i][id*="${row}"], [id*="trash" i][id*="${row}"], [id*="remove" i][id*="${row}"]`,
    );
    return byId ? byId.closest("a,button") || byId : null;
  }

  function visibleDialog() {
    return [...document.querySelectorAll(".dialog, .modal, [role='dialog']")].find(
      (element) => element.offsetParent !== null,
    );
  }

  function findVisibleDeleteControl() {
    const candidates = [...document.querySelectorAll("a, button, div, span, li")]
      .filter((element) => element.offsetParent !== null && /^delete$/i.test((element.textContent || "").trim()))
      .sort((a, b) => (a.textContent || "").trim().length - (b.textContent || "").trim().length);
    const element = candidates[0];
    if (!element) return null;
    return element.closest("a,button") || element;
  }

  async function confirmDeleteDialog() {
    const dialog = visibleDialog();
    if (dialog) {
      const text = (dialog.textContent || "").toLowerCase();
      if (/delete|remove|usun/.test(text)) {
        const ok =
          dialog.querySelector(".dialogOkButton, [class*='ok' i], input[value='OK'], input[value='Yes']") ||
          [...dialog.querySelectorAll("button, input[type='button']")].find((button) =>
            /^(ok|yes|delete|remove)$/i.test((button.textContent || button.value || "").trim()),
          );
        if (ok) {
          ok.click();
          await sleep(300);
          return true;
        }
      }
    }
    const deleteControl = findVisibleDeleteControl();
    if (deleteControl) {
      deleteControl.click();
      await sleep(350);
      return true;
    }
    return false;
  }

  async function waitUntilGone(select, timeoutMs = 4000) {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
      if (!select.isConnected) return true;
      await sleep(120);
    }
    return !select.isConnected;
  }

  function rowDeleteConfirmed(select, project) {
    if (!select || !select.isConnected) return true;
    if (!isRendered(select)) return true;
    if (isBlankSelect(select)) return true;
    return selectedText(select) !== project;
  }

  let lastDeleteTrace = null;

  function isRendered(element) {
    return Boolean(element) && element.getClientRects().length > 0;
  }

  async function deleteRow(select) {
    const trace = {
      row: select ? rowOf(select) : null,
      rowIndex: null,
      hasControl: false,
      hasSpan: false,
      yesLinks: [],
      yesClicked: false,
      cleared: false,
      error: null,
    };
    lastDeleteTrace = trace;
    if (!select || !select.isConnected) return true;
    const row = rowOf(select);
    const container = rowContainer(select);
    trace.rowIndex = container?.getAttribute("data-row-index") ?? null;
    const control = findDeleteControl(container, row);
    trace.hasControl = Boolean(control);
    if (!control) return false;
    const trigger = control.querySelector("span") || control;
    trace.hasSpan = Boolean(control.querySelector("span"));
    const project = selectedText(select);

    // SuiteProjects' delete flow: clicking the icon's inner span opens a
    // Bootstrap tooltip with a.timesheetDeleteYes / a.timesheetDeleteNo. The
    // Delete handler clears the row, hides it and adds a _deleted_row_N shadow
    // field; the row stays in the DOM until the form is saved.
    trigger.click();
    const findLink = (selector) => {
      const all = [...document.querySelectorAll(selector)];
      trace[selector === "a.timesheetDeleteYes" ? "yesLinks" : "cancelLinks"] = all.map((element) => ({
        dataIndex: element.getAttribute("data-index"),
        rects: element.getClientRects().length,
        offsetParent: Boolean(element.offsetParent),
        display: getComputedStyle(element).display,
        html: element.outerHTML.slice(0, 220),
      }));
      trace.tooltips = [...document.querySelectorAll(".tooltip")].map((element) => ({
        rects: element.getClientRects().length,
        offsetParent: Boolean(element.offsetParent),
        display: getComputedStyle(element).display,
        html: element.outerHTML.slice(0, 500),
      }));
      const visible = all.filter(isRendered);
      return (
        visible.find((element) => trace.rowIndex == null || element.getAttribute("data-index") === trace.rowIndex) ||
        visible[0] ||
        null
      );
    };

    let yes = null;
    try {
      yes = await waitFor(() => findLink("a.timesheetDeleteYes"), 4000, `delete confirmation for row ${row}`);
    } catch {
      return false;
    }
    yes.click();
    trace.yesClicked = true;
    try {
      await waitFor(() => rowDeleteConfirmed(select, project), 4000, `row ${row} deletion`);
      trace.cleared = true;
    } catch {
      trace.after = {
        connected: select.isConnected,
        rendered: Boolean(select.offsetParent),
        blank: isBlankSelect(select),
        project: selectedText(select),
      };
      return false;
    }
    const cancel = findLink("a.timesheetDeleteNo");
    if (cancel) {
      try {
        cancel.click();
      } catch {
        // Tooltip already closed.
      }
    }
    return rowDeleteConfirmed(select, project);
  }

  function dataRowSelects() {
    return [...document.querySelectorAll(GRID)].filter((select) => {
      const row = rowOf(select);
      if (!row) return false;
      if (!isRendered(select)) return false;
      if (select.classList.contains("timesheetEmptyRowControl")) return false;
      return !isBlankSelect(select);
    });
  }

  async function removeAllExistingRows() {
    let cleared = 0;
    for (let guard = 0; guard < 200; guard++) {
      const rows = dataRowSelects();
      if (!rows.length) break;
      const target = rows[0];
      const project = selectedText(target);
      const removed = await deleteRow(target);
      if (!removed) {
        throw new Error(`Could not clear existing row ${rowOf(target)} (${project}). Nothing was added.`);
      }
      cleared++;
    }
    const remaining = dataRowSelects();
    if (remaining.length) {
      throw new Error(`Could not clear ${remaining.length} existing row(s). Nothing was added.`);
    }
    return cleared;
  }

  async function removeEmptyRows() {
    let removed = 0;
    for (let guard = 0; guard < 100; guard++) {
      const empty = [...document.querySelectorAll(GRID)].find((select) => {
        const row = rowOf(select);
        if (!row) return false;
        if (!isRendered(select)) return false;
        if (select.classList.contains("timesheetEmptyRowControl")) return false;
        if (isBlankSelect(select)) return false;
        return rowTotalHours(row) === 0;
      });
      if (!empty) break;
      const ok = await deleteRow(empty);
      if (!ok) break;
      removed++;
    }
    return removed;
  }

  function visibleDeleteCandidates() {
    return [...document.querySelectorAll("a, button, div, span, li")]
      .filter(
        (element) =>
          element.offsetParent !== null &&
          /delete/i.test((element.textContent || "").trim()) &&
          (element.textContent || "").trim().length < 40,
      )
      .map((element) => ({
        tag: element.tagName.toLowerCase(),
        className: String(element.className || ""),
        text: (element.textContent || "").trim().slice(0, 80),
        outerHTML: element.outerHTML.slice(0, 600),
      }));
  }

  function debugScriptMap() {
    const sources = [...document.querySelectorAll("script:not([src])")].map((script) => script.textContent || "");
    const all = sources.join("\n");
    const pairs = [];
    const pattern = /["']([^"']*timesheet[^"']*)["']\s*:\s*["']([^"']+)["']/gi;
    let match;
    while ((match = pattern.exec(all))) pairs.push({ module: match[1], url: match[2] });
    const requireCall = sources.find((text) => /require\.config\s*\(/.test(text)) || "";
    return {
      pairs,
      requireCallLength: requireCall.length,
      requireTail: requireCall.slice(-600),
    };
  }

  function visibleDialogCandidates() {
    const candidates = [];
    for (const element of document.querySelectorAll("div, section, aside, form, dialog")) {
      if (!element.offsetParent) continue;
      const text = (element.textContent || "").trim();
      if (!text || text.length > 800) continue;
      if (/delete|remove|confirm|are you sure|yes|no\b/i.test(text)) {
        const className = String(element.className || "");
        if (/timesheet/i.test(className)) continue;
        candidates.push({
          tag: element.tagName,
          id: element.id,
          className: className.slice(0, 120),
          text: text.slice(0, 300),
        });
      }
      if (candidates.length >= 8) break;
    }
    return candidates;
  }

  async function debugDeleteProbe(rowNumber) {
    const select = rowNumber ? document.getElementById(`ts_c1_r${rowNumber}`) : dataRowSelects()[0];
    if (!select) throw new Error("No row found to probe.");
    let deleted = false;
    let error = null;
    try {
      deleted = await deleteRow(select);
    } catch (caught) {
      error = caught instanceof Error ? caught.message : String(caught);
    }
    await sleep(300);
    const ancestors = [];
    for (let node = select; node && node !== document.documentElement && ancestors.length < 8; node = node.parentElement) {
      const rect = node.getBoundingClientRect();
      ancestors.push({
        tag: node.tagName,
        id: node.id,
        className: String(node.className || "").slice(0, 80),
        display: getComputedStyle(node).display,
        visibility: getComputedStyle(node).visibility,
        rect: [Math.round(rect.width), Math.round(rect.height)],
        clientRects: node.getClientRects().length,
      });
    }
    const tooltipEl = document.querySelector(".tooltip");
    return {
      deleted,
      error,
      rowStillThere: select.isConnected,
      rendered: isRendered(select),
      blank: isBlankSelect(select),
      projectAfter: selectedText(select),
      dataRowsLeft: dataRowSelects().length,
      hiddenDeletedFields: [...document.querySelectorAll('input[name^="_deleted_row_"]')].map((el) => el.outerHTML.slice(0, 200)),
      trace: lastDeleteTrace,
      dom: {
        visibilityState: document.visibilityState,
        hidden: document.hidden,
        bodyRects: document.body?.getClientRects().length ?? 0,
        ancestors,
        tooltipParent: tooltipEl?.parentElement ? `${tooltipEl.parentElement.tagName}.${String(tooltipEl.parentElement.className || "").slice(0, 80)}` : null,
        tooltipParentRect: tooltipEl?.parentElement ? tooltipEl.parentElement.getClientRects().length : null,
      },
    };
  }

  async function debugDelete() {
    const allRows = () => [...document.querySelectorAll(GRID)];
    const empty = allRows().find((select) => {
      const row = rowOf(select);
      return (
        row &&
        !select.classList.contains("timesheetEmptyRowControl") &&
        !isBlankSelect(select) &&
        rowTotalHours(row) === 0
      );
    });
    if (!empty) return { error: "No empty row found.", rows: allRows().length };
    const row = rowOf(empty);
    const container = rowContainer(empty);
    const control = findDeleteControl(container, row);
    const before = {
      row,
      project: selectedText(empty),
      count: allRows().length,
      control: control
        ? {
            tag: control.tagName,
            id: control.id,
            className: String(control.className || ""),
            outerHTML: control.outerHTML.slice(0, 1200),
            parentOuterHTML: control.parentElement?.outerHTML.slice(0, 2400),
          }
        : null,
    };
    if (control) {
      control.click();
      await sleep(1000);
    }
    const dialog = visibleDialog();
    const after = {
      count: allRows().length,
      connected: empty.isConnected,
      visible: Boolean(empty.offsetParent),
      project: selectedText(empty),
      dialogText: dialog ? (dialog.textContent || "").trim().slice(0, 1200) : null,
      dialogHTML: dialog ? dialog.outerHTML.slice(0, 2400) : null,
      deleteControl: findVisibleDeleteControl()?.outerHTML.slice(0, 800) ?? null,
      deleteCandidates: visibleDeleteCandidates(),
    };
    let afterParent = null;
    if (control && empty.isConnected) {
      const parent = control.closest("a,button");
      if (parent && parent !== control) {
        parent.click();
        await sleep(1000);
        const parentDialog = visibleDialog();
        afterParent = {
          count: allRows().length,
          connected: empty.isConnected,
          visible: Boolean(empty.offsetParent),
          project: selectedText(empty),
          dialogText: parentDialog ? (parentDialog.textContent || "").trim().slice(0, 1200) : null,
          dialogHTML: parentDialog ? parentDialog.outerHTML.slice(0, 2400) : null,
        };
      }
    }
    return { before, after, afterParent };
  }

  function debugRows() {
    return [...document.querySelectorAll(GRID)].map((select) => {
      const row = rowOf(select);
      const container = row ? rowContainer(select) : null;
      const candidates = container
        ? [...container.querySelectorAll("a, button, img, i")]
            .filter((element) => {
              const text = `${element.className || ""} ${element.id || ""} ${element.getAttribute("title") || ""} ${element.getAttribute("onclick") || ""} ${element.getAttribute("aria-label") || ""}`;
              return /delete|trash|remove|copy|duplicate/i.test(text);
            })
            .map((element) => ({
              tag: element.tagName.toLowerCase(),
              id: element.id,
              className: String(element.className || ""),
              title: element.getAttribute("title"),
              onclick: element.getAttribute("onclick"),
              text: (element.textContent || "").trim().slice(0, 80),
            }))
        : [];
      return {
        row,
        project: selectedText(select),
        blank: isBlankSelect(select),
        emptyControl: select.classList.contains("timesheetEmptyRowControl"),
        className: String(select.className || ""),
        hours: row ? rowTotalHours(row) : 0,
        candidates,
      };
    });
  }

  function findJiraInput() {
    const direct = document.querySelector('input[id*="jira" i], input[name*="jira" i]');
    if (direct) return direct;

    const labelled = [...document.querySelectorAll("label[for]")].find(
      (label) => /^JIRA ID$/i.test((label.textContent || "").trim()),
    );
    if (labelled) {
      const input = document.getElementById(labelled.getAttribute("for"));
      if (input) return input;
    }

    const labels = [...document.querySelectorAll("label, td, th, div, span")].filter(
      (element) => element.children.length === 0 && /^JIRA ID$/i.test((element.textContent || "").trim()),
    );
    for (const label of labels) {
      let node = label;
      for (let i = 0; i < 5 && node; i++) {
        node = node.nextElementSibling;
        if (!node) break;
        if (node.matches?.("input, textarea")) return node;
        const nested = node.querySelector?.("input, textarea");
        if (nested) return nested;
      }
      const parent = label.parentElement;
      if (parent) {
        const input = parent.querySelector("input, textarea");
        if (input) return input;
        const next = parent.nextElementSibling;
        if (next) {
          if (next.matches?.("input, textarea")) return next;
          const nested = next.querySelector?.("input, textarea");
          if (nested) return nested;
        }
      }
    }
    return null;
  }

  async function setNotesDialog(col, row, jiraId, notes) {
    const icon = document.getElementById(`ts_notes_c${col}_r${row}`);
    if (!icon) throw new Error(`Notes button not found for row ${row}, column ${col}.`);
    icon.click();
    const textarea = await waitFor(
      () => {
        const element = document.getElementById("tm_notes");
        return element && element.offsetParent !== null ? element : null;
      },
      8_000,
      "the time-entry dialog",
    );
    const input = findJiraInput();
    if (!input) throw new Error("JIRA ID input was not found in the time-entry dialog.");
    setValue(textarea, notes ?? "");
    setValue(input, jiraId ?? "");
    const ok =
      document.querySelector(".dialogOkButton") ||
      [...document.querySelectorAll("button, input[type='button']")].find((button) =>
        /^ok$/i.test((button.textContent || button.value || "").trim()),
      );
    if (ok) ok.click();
    else document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await sleep(300);
  }

  function ensureStyle() {
    if (document.getElementById(STYLE_ID)) return;
    const style = document.createElement("style");
    style.id = STYLE_ID;
    style.textContent = `
      .ai-timesheet-filled {
        outline: 2px solid #36677d !important;
        outline-offset: 1px !important;
        background-color: rgba(38, 71, 89, 0.12) !important;
      }
      #${BANNER_ID} {
        position: fixed; bottom: 12px; right: 12px;
        z-index: 2147483647; background: #eef4f7; color: #17303f;
        border: 1px solid #94bfce; border-left: 6px solid #264759; border-radius: 12px;
        padding: 12px 38px 12px 46px; font: 13px/1.45 system-ui, sans-serif;
        box-shadow: 0 10px 30px rgba(6, 60, 50, 0.18); max-width: min(420px, 90vw);
      }
      #${BANNER_ID} .ai-banner-icon {
        position: absolute; left: 12px; top: 12px; width: 24px; height: 24px;
        border-radius: 50%; background: #264759; color: #ffffff;
        display: flex; align-items: center; justify-content: center;
        font-size: 14px; font-weight: 700; line-height: 1;
      }
      #${BANNER_ID} button {
        position: absolute; right: 6px; top: 4px; border: 0; background: transparent;
        font-size: 18px; line-height: 1; padding: 4px; cursor: pointer; color: #264759;
      }
    `;
    document.head.appendChild(style);
  }

  function ensureBanner() {
    ensureStyle();
    if (document.getElementById(BANNER_ID)) return;
    const banner = document.createElement("div");
    banner.id = BANNER_ID;
    banner.innerHTML =
      '<span class="ai-banner-icon" aria-hidden="true">✓</span>' +
      "<span><strong>Your agent filled this draft.</strong><br>" +
      "Review the highlighted cells, then click Save &amp; Submit yourself. Nothing has been saved yet.</span>";
    const close = document.createElement("button");
    close.type = "button";
    close.textContent = "×";
    close.title = "Hide";
    close.addEventListener("click", () => banner.remove());
    banner.appendChild(close);
    document.body.appendChild(banner);
  }

  async function fillTimesheet(payload) {
    if (!document.querySelector(GRID)) {
      throw new Error("Open the weekly timesheet grid before filling.");
    }
    const period = parsePeriod();
    if (payload?.weekStart && payload.weekStart !== period.start) {
      throw new Error(
        `The open timesheet is ${period.start} to ${period.end}, not ${payload.weekStart}. Open the correct week first.`,
      );
    }
    const entries = Array.isArray(payload?.entries) ? payload.entries : [];
    if (!entries.length) throw new Error("No entries to fill.");

    const groups = new Map();
    for (const entry of entries) {
      if (!entry.date || !entry.clientProject || !entry.phase || !(Number(entry.hours) > 0)) continue;
      const jiraId = String(entry.jiraId || "").trim();
      const notes = String(entry.notes || "").trim();
      const key = `${norm(entry.clientProject)}|${norm(entry.phase)}|${jiraId}|${notes}`;
      let group = groups.get(key);
      if (!group) {
        group = {
          clientProject: entry.clientProject,
          phase: entry.phase,
          jiraId,
          notes,
          days: new Map(),
        };
        groups.set(key, group);
      }
      group.days.set(entry.date, (group.days.get(entry.date) || 0) + Number(entry.hours));
    }

    // The fill owns the draft grid: clear every existing data row first so the
    // result matches the note and a changed mapping never leaves stale rows.
    const clearedRows = await removeAllExistingRows();

    const usedRows = new Set();
    const conflicts = [];
    let filled = 0;
    let skipped = 0;
    let rows = 0;
    for (const group of groups.values()) {
      const row = await allocateRow(group.clientProject, group.phase, usedRows);
      usedRows.add(row);
      rows++;
      for (const [date, hours] of group.days) {
        const col = 3 + diffDays(period.start, date);
        if (col < 3 || col > 9) {
          conflicts.push(`${date}: date is outside the visible timesheet week.`);
          skipped++;
          continue;
        }
        const input = document.getElementById(`ts_c${col}_r${row}`);
        if (!input) {
          conflicts.push(`${date}: cell not found (row ${row}, column ${col}).`);
          skipped++;
          continue;
        }
        if (input.disabled) {
          conflicts.push(`${date}: cell is disabled (possibly another month).`);
          skipped++;
          continue;
        }
        const current = Number(input.value) || 0;
        const sameHours = current > 0 && Math.abs(current - hours) < 0.001;
        if (current > 0 && !sameHours && !payload.overwrite) {
          conflicts.push(
            `${date} ${group.clientProject} / ${group.phase} / ${group.jiraId}: OpenAir already has ${current}h, the note says ${hours}h.`,
          );
          skipped++;
          continue;
        }
        if (!sameHours) {
          setValue(input, hours);
          await sleep(80);
        }
        await setNotesDialog(col, row, group.jiraId, group.notes);
        ensureStyle();
        input.classList.add("ai-timesheet-filled");
        filled++;
      }
    }

    ensureBanner();
    const removedRows = await removeEmptyRows();
    const currentEntries = readGridEntries(period.start);

    const expectedSlots = new Map();
    for (const group of groups.values()) {
      for (const [date, hours] of group.days) {
        const key = `${date}|${norm(group.clientProject)}|${phaseKey(group.phase)}`;
        const slot = expectedSlots.get(key);
        if (slot) slot.hours += hours;
        else expectedSlots.set(key, { date, clientProject: group.clientProject, phase: group.phase, hours });
      }
    }
    const actualSlots = new Map();
    for (const entry of currentEntries) {
      const key = `${entry.date}|${norm(entry.clientProject)}|${phaseKey(entry.phase)}`;
      const slot = actualSlots.get(key);
      if (slot) slot.hours += entry.hours;
      else actualSlots.set(key, { date: entry.date, clientProject: entry.clientProject, phase: entry.phase, hours: entry.hours });
    }
    const verification = [];
    for (const [key, want] of expectedSlots) {
      const got = actualSlots.get(key)?.hours ?? 0;
      if (Math.abs(got - want.hours) > 0.001) {
        verification.push(
          `Expected ${want.hours}h for ${want.date} ${want.clientProject} / ${want.phase}, grid has ${got}h.`,
        );
      }
    }
    for (const [key, got] of actualSlots) {
      if (!expectedSlots.has(key)) {
        verification.push(
          `Grid has ${got.hours}h not in the plan: ${got.date} ${got.clientProject} / ${got.phase}.`,
        );
      }
    }

    return {
      clearedRows,
      filled,
      skipped,
      rows,
      removedRows,
      conflicts,
      verification,
      totalHours: currentEntries.reduce((sum, entry) => sum + entry.hours, 0),
      url: location.href,
    };
  }

  function cleanReportText(value) {
    return String(value || "")
      .replace(/\u00a0/g, " ")
      .replace(/\s+/g, " ")
      .trim();
  }

  function parseReportDateText(raw) {
    const text = cleanReportText(raw).replace(/(\d)(st|nd|rd|th)\b/gi, "$1");
    const match =
      /(January|February|March|April|May|June|July|August|September|October|November|December)\s+(\d{1,2}),?\s+(\d{4})/i.exec(
        text,
      );
    if (!match) return null;
    const months = [
      "january",
      "february",
      "march",
      "april",
      "may",
      "june",
      "july",
      "august",
      "september",
      "october",
      "november",
      "december",
    ];
    const month = months.indexOf(match[1].toLowerCase());
    const day = Number(match[2]);
    const year = Number(match[3]);
    if (month < 0) return null;
    const date = new Date(year, month, day);
    if (date.getFullYear() !== year || date.getMonth() !== month || date.getDate() !== day) return null;
    return `${year}-${String(month + 1).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
  }

  function parseReportShortDate(raw) {
    const match = /^(\d{1,2})-(\d{1,2})-(\d{4})$/.exec(cleanReportText(raw));
    if (!match) return null;
    const day = Number(match[1]);
    const month = Number(match[2]);
    const year = Number(match[3]);
    const date = new Date(year, month - 1, day);
    if (date.getFullYear() !== year || date.getMonth() !== month - 1 || date.getDate() !== day) return null;
    return `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
  }

  function parseReportWeekRange(text) {
    const match =
      /(\d{2})-(\d{2})-(\d{4})\s+to\s+(\d{2})-(\d{2})-(\d{4})/i.exec(cleanReportText(text));
    if (!match) return null;
    return {
      start: `${match[3]}-${match[2]}-${match[1]}`,
      end: `${match[6]}-${match[5]}-${match[4]}`,
    };
  }

  function timesheetListUrl() {
    if (/action=paint/i.test(location.href)) return { listUrl: location.href };
    const link = [...document.querySelectorAll("a[href]")].find((anchor) =>
      /action=paint/i.test(anchor.getAttribute("href") || ""),
    );
    if (!link) throw new Error("The timesheets list link was not found on the timesheet page.");
    return { listUrl: new URL(link.getAttribute("href"), location.href).toString() };
  }

  function readTimesheetList() {
    const tabs = {};
    for (const anchor of document.querySelectorAll("a[href*='action=paint']")) {
      const label = cleanReportText(anchor.textContent);
      const href = anchor.getAttribute("href");
      if (!label || !href) continue;
      if (!tabs[label]) tabs[label] = new URL(href, location.href).toString();
    }
    const rows = [];
    for (const tr of document.querySelectorAll("tr.list-row")) {
      if (!tr.querySelector("td[data-name='sheetname']")) continue;
      const cell = (name) => cleanReportText(tr.querySelector(`td[data-name="${name}"]`)?.textContent);
      const link =
        tr.querySelector("td[data-name='sheetname'] a[href]") || tr.querySelector("a.rc-link[href]");
      if (!link) continue;
      const title = cell("sheetname") || cleanReportText(link.textContent);
      let period = parseReportWeekRange(title);
      if (!period) {
        const fallbackStart = parseReportShortDate(cell("sheetdate")) || parseReportDateText(title);
        if (fallbackStart) {
          const endDate = new Date(fallbackStart + "T00:00:00Z");
          endDate.setUTCDate(endDate.getUTCDate() + 6);
          period = { start: fallbackStart, end: endDate.toISOString().slice(0, 10) };
        }
      }
      const href = new URL(link.getAttribute("href"), location.href).toString();
      const idMatch = /timesheet_id=(\d+)/i.exec(href);
      const layoutMatch = /layout=([^;]+)/i.exec(href);
      const hours = Number(cleanReportText(tr.querySelector("td[data-name='sheettotal']")?.textContent));
      rows.push({
        timesheetId: idMatch ? idMatch[1] : "",
        title,
        start: period ? period.start : "",
        end: period ? period.end : "",
        dateLabel: cell("sheetdate"),
        user: cell("sheetuser"),
        hours: Number.isFinite(hours) ? hours : 0,
        status: cell("sheetstat"),
        reportUrl: href,
        layout: layoutMatch ? layoutMatch[1] : "",
      });
    }
    let page = 1;
    let totalPages = 1;
    const pagerInput = document.querySelector(".paging-section-number-input");
    if (pagerInput) {
      const descriptor = /(\d+)\s+of\s+(\d+)/i.exec(
        `${pagerInput.getAttribute("placeholder") || ""} ${pagerInput.value || ""}`,
      );
      if (descriptor) {
        page = Number(descriptor[1]);
        totalPages = Number(descriptor[2]);
      }
      const max = Number(pagerInput.getAttribute("max"));
      if (Number.isFinite(max) && max > 0) totalPages = Math.max(totalPages, max);
    }
    return {
      url: location.href,
      tabs,
      rows,
      pager: { page, totalPages },
      pagerPresent: Boolean(pagerInput),
      bodyText: cleanReportText(document.body.textContent || "").slice(0, 2000),
    };
  }

  function listGoto(payload) {
    const page = String(payload?.page || "");
    const icons = {
      last: ".paging-section-button .lastSmall",
      prev: ".paging-section-button .prevSmall",
      next: ".paging-section-button .nextSmall",
      first: ".paging-section-button .firstSmall",
    };
    const icon = icons[page] ? document.querySelector(icons[page]) : null;
    const control = icon ? icon.closest("a, button, span") : null;
    if (!control) return { clicked: false, page };
    control.click();
    return { clicked: true, page };
  }

  function readTimesheetReport() {
    const pageText = cleanReportText(document.body.textContent || "");
    if (!/Timesheet Report/i.test(pageText)) {
      throw new Error("The open page is not a timesheet report.");
    }
    const main = [...document.querySelectorAll("table.noBorder")].sort(
      (a, b) => b.querySelectorAll("tr").length - a.querySelectorAll("tr").length,
    )[0];
    if (!main) throw new Error("Timesheet report table was not found.");
    const topRows = [...main.querySelectorAll(":scope > tbody > tr, :scope > tr")];
    const rowCells = (tr) =>
      [...tr.children]
        .filter((td) => td.querySelector("table.displayList"))
        .map((td) => cleanReportText(td.textContent));
    const rows = topRows.map(rowCells).filter((cells) => cells.length > 0);
    const header = rows.find(
      (cells) => cells.some((cell) => /^date$/i.test(cell)) && cells.some((cell) => /^hours$/i.test(cell)),
    );
    if (!header) throw new Error("Timesheet report columns were not found.");
    const col = {};
    header.forEach((text, index) => {
      const key = text.toLowerCase();
      if (key === "date") col.date = index;
      else if (key === "time type") col.timeType = index;
      else if (key === "client") col.client = index;
      else if (key === "project") col.project = index;
      else if (key === "phase group") col.phaseGroup = index;
      else if (key === "phase") col.phase = index;
      else if (key.includes("jira")) col.jiraId = index;
      else if (key.includes("availability")) col.availability = index;
      else if (key === "description") col.description = index;
      else if (key === "notes") col.notes = index;
      else if (key.includes("overtime")) col.overtime = index;
      else if (key === "hours") col.hours = index;
      else if (key.includes("%")) col.percent = index;
    });

    const entries = [];
    const dayTotals = [];
    let currentDate = null;
    for (const cells of rows) {
      if (cells === header) continue;
      if (/^Day Total$/i.test(cells[0] || "")) {
        const total = Number(cells[1] || "");
        if (Number.isFinite(total)) dayTotals.push({ date: currentDate, hours: total });
        continue;
      }
      const parsedDate = parseReportDateText(cells[0] || "") || parseReportShortDate(cells[0] || "");
      if (parsedDate) currentDate = parsedDate;
      if (col.hours == null || cells.length <= col.hours) continue;
      const hours = Number(String(cells[col.hours] || "").replace(",", "."));
      if (!Number.isFinite(hours) || hours <= 0) continue;
      const value = (index) => (index != null && index < cells.length ? cells[index] || "" : "");
      const client = value(col.client);
      const project = value(col.project);
      const phase = value(col.phase);
      if (!client && !project && !phase) continue;
      entries.push({
        date: currentDate,
        client,
        project,
        clientProject: client && project ? `${client} : ${project}` : project || client,
        phaseGroup: value(col.phaseGroup),
        phase,
        jiraId: value(col.jiraId),
        availability: value(col.availability),
        description: value(col.description),
        notes: value(col.notes),
        overtime: value(col.overtime),
        hours,
      });
    }

    const text = document.body.innerText || "";
    const statusMatch = /Status:\s*(Open|Submitted|Approved|Rejected|Declined|Archived|Not Submitted)/i.exec(text);
    const periodMatch = /Time period:\s*([^\n]+)/i.exec(text);
    let periodStart = null;
    let periodEnd = null;
    if (periodMatch) {
      const parts = periodMatch[1].split(/\s+to\s+/i);
      if (parts.length === 2) {
        periodStart = parseReportDateText(parts[0]);
        periodEnd = parseReportDateText(parts[1]);
      }
    }
    const idMatch = /timesheet_id=(\d+)/i.exec(location.href);
    return {
      url: location.href,
      timesheetId: idMatch ? idMatch[1] : null,
      periodStart,
      periodEnd,
      status: statusMatch ? statusMatch[1] : null,
      totalHours: entries.reduce((sum, entry) => sum + entry.hours, 0),
      entries,
      dayTotals,
    };
  }

  async function debugDialog() {
    const icon = document.querySelector('[id^="ts_notes_c"]');
    if (!icon) throw new Error("No notes button found on this page.");
    icon.click();
    const textarea = await waitFor(
      () => {
        const element = document.getElementById("tm_notes");
        return element && element.offsetParent !== null ? element : null;
      },
      8_000,
      "the time-entry dialog",
    );
    const visible = (element) => element && element.offsetParent !== null;
    const controls = [...document.querySelectorAll("input, textarea, select, button")]
      .filter(visible)
      .map((element) => ({
        tag: element.tagName.toLowerCase(),
        id: element.id,
        name: element.name || "",
        type: element.type || "",
        value: element.value || "",
        text: (element.textContent || "").trim().slice(0, 120),
      }));
    const labels = [...document.querySelectorAll("label, td, th, div, span")]
      .filter((element) => element.children.length === 0 && /JIRA|Notes|Availability|Overtime/i.test(element.textContent || ""))
      .map((element) => (element.textContent || "").trim())
      .slice(0, 40);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    return { controls, labels, hasTextarea: Boolean(textarea) };
  }
})();
