// Unit tests for the history row logic in internal/extension/historyrows.js
// (the same file the service worker loads via importScripts). The paging
// collector is exercised with fake list pages, so containment, overlap,
// split-week duplicates, and break conditions are covered without a browser.
//
// Usage: node scripts/history-unit.mjs
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { isoAddDays, rowWeekEnd, rowContainsDate, rowOverlapsRange, collectHistoryRowsFromPages } =
  require("../internal/extension/historyrows.js");

let passed = 0;
async function check(name, fn) {
  await fn();
  passed += 1;
  console.log("PASS", name);
}

await check("isoAddDays rolls over month and year", () => {
  assert.equal(isoAddDays("2026-12-30", 6), "2027-01-05");
  assert.equal(isoAddDays("2026-12-16", -21), "2026-11-25");
});

await check("rowWeekEnd falls back to start + 6 days", () => {
  assert.equal(rowWeekEnd({ start: "2026-12-14", end: "2026-12-20" }), "2026-12-20");
  assert.equal(rowWeekEnd({ start: "2026-12-14", end: "" }), "2026-12-20");
  assert.equal(rowWeekEnd({ start: "2026-12-14" }), "2026-12-20");
});

await check("rowContainsDate is inclusive on both ends", () => {
  const row = { start: "2026-12-14", end: "2026-12-20" };
  assert.equal(rowContainsDate(row, "2026-12-14"), true);
  assert.equal(rowContainsDate(row, "2026-12-16"), true);
  assert.equal(rowContainsDate(row, "2026-12-20"), true);
  assert.equal(rowContainsDate(row, "2026-12-13"), false);
  assert.equal(rowContainsDate(row, "2026-12-21"), false);
});

await check("rowOverlapsRange uses interval overlap", () => {
  const row = { start: "2026-12-14", end: "2026-12-20" };
  assert.equal(rowOverlapsRange(row, "2026-12-17", "2026-12-18"), true);
  assert.equal(rowOverlapsRange(row, "2026-12-20", "2026-12-20"), true);
  assert.equal(rowOverlapsRange(row, "2026-12-21", "2026-12-22"), false);
  assert.equal(rowOverlapsRange(row, "2026-12-01", "2026-12-13"), false);
  assert.equal(rowOverlapsRange(row, null, null), true);
});

function mkRow(start, end, id, status = "Approved") {
  return { timesheetId: id, start, end, status, title: `Timesheet for ${start} to ${end}` };
}

// Fake list pages in chronological page order: page 1 is the oldest page,
// the "last" page holds the newest weeks. The collector jumps to the last
// page first, then walks prev towards older weeks.
function fakePages() {
  const byNumber = {
    1: {
      rows: [mkRow("2026-11-28", "2026-12-04", "111"), mkRow("2026-12-05", "2026-12-11", "222")],
      pager: { page: 1, totalPages: 3 },
    },
    2: {
      rows: [
        mkRow("2026-12-12", "2026-12-18", "452930"),
        mkRow("2026-12-14", "2026-12-20", "999002"),
      ],
      pager: { page: 2, totalPages: 3 },
    },
    3: {
      rows: [
        mkRow("2026-12-14", "2026-12-20", "999003"),
        mkRow("2027-01-02", "2027-01-08", "333"),
      ],
      pager: { page: 3, totalPages: 3 },
    },
  };
  const calls = [];
  const gotoPage = async (direction, expectedPage) => {
    calls.push([direction, expectedPage]);
    return byNumber[expectedPage];
  };
  return { byNumber, calls, gotoPage, initial: byNumber[1] };
}

await check("collect within finds Monday week by a date inside it (split pair both collected)", async () => {
  const f = fakePages();
  const rows = await collectHistoryRowsFromPages({ within: "2026-12-16" }, f.initial, f.gotoPage);
  const ids = rows.map((r) => r.timesheetId);
  assert.ok(ids.includes("999002"), "split part A on page 2");
  assert.ok(ids.includes("999003"), "split part B on page 3");
});

await check("collect within returns empty for a date no week contains", async () => {
  const f = fakePages();
  const rows = await collectHistoryRowsFromPages({ within: "2026-11-20" }, f.initial, f.gotoPage);
  assert.equal(rows.length, 0);
});

await check("collect overlap range Thu-Fri includes weeks starting before the range", async () => {
  const f = fakePages();
  const rows = await collectHistoryRowsFromPages({ from: "2026-12-17", to: "2026-12-18" }, f.initial, f.gotoPage);
  const starts = rows.map((r) => r.start);
  assert.ok(starts.includes("2026-12-14"), "Monday week overlaps");
  assert.ok(starts.includes("2026-12-12"), "Saturday week overlaps");
  assert.ok(!starts.includes("2026-12-05"), "older week does not overlap");
  assert.ok(!starts.includes("2027-01-02"), "newer week does not overlap");
});

await check("collect with limit stops at the newest page", async () => {
  const f = fakePages();
  const rows = await collectHistoryRowsFromPages({ limit: 2 }, f.initial, f.gotoPage);
  assert.equal(rows.length, 2);
  assert.deepEqual(f.calls, [["last", 3]]);
});

console.log(`\n=== ${passed} checks passed ===`);
