/* global module */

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

// Core paging collector for the timesheet list. Page access is injected so
// the same code runs in the service worker (chrome.tabs) and in Node unit
// tests (fake pages). Pages are walked from the oldest page to the newest:
// initialState is the first list read, gotoPage(direction, expectedPage)
// returns the next page state ("last" jumps to the final page, "prev"
// steps one page towards the newest).
async function collectHistoryRowsFromPages(options, initialState, gotoPage) {
  const from = options.from || null;
  const to = options.to || null;
  const limit = Number(options.limit) > 0 ? Number(options.limit) : null;
  const findStart = options.findStart || null;
  const within = options.within || null;

  let state = initialState;
  let pager = state.pager || { page: 1, totalPages: 1 };
  if ((pager.totalPages || 1) > 1 && (pager.page || 1) !== pager.totalPages) {
    state = await gotoPage("last", pager.totalPages);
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
    state = await gotoPage("prev", currentPage - 1);
  }

  const rows = [...collected.values()].sort((a, b) =>
    a.start < b.start ? 1 : a.start > b.start ? -1 : String(b.timesheetId).localeCompare(String(a.timesheetId)),
  );
  return limit ? rows.slice(0, limit) : rows;
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = { isoAddDays, rowWeekEnd, rowContainsDate, rowOverlapsRange, collectHistoryRowsFromPages };
}
