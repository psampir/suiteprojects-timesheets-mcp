import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { URL } from "node:url";
import { chromium, type BrowserContext, type Page } from "playwright-core";

const EDGE = process.env.SUITEPROJECTS_EDGE ?? "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge";
const PROFILE = path.join(os.homedir(), ".suiteprojects-mcp/edge-profile");
const BASE = process.env.SUITEPROJECTS_BASE_URL;
if (!BASE) throw new Error("Set SUITEPROJECTS_BASE_URL to your SuiteProjects Pro origin, e.g. https://your-tenant.app.netsuitesuiteprojectspro.com");
const OUT = path.join(os.homedir(), ".suiteprojects-mcp/lab");
const WEEK = "21-11-2026";
const PORT = Number(process.env.SUITEPROJECTS_LAB_PORT ?? 37423);

fs.mkdirSync(OUT, { recursive: true });

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function isLoggedIn(page: Page): Promise<boolean> {
  if (/login_sso|auth\.netsuitesuiteprojectspro/i.test(page.url())) return false;
  if (/dashboard\.pl/i.test(page.url())) return true;
  if ((await page.locator('input[type="password"]').count().catch(() => 0)) > 0) return false;
  if ((await page.locator("a.item-creation").count().catch(() => 0)) > 0) return true;
  return false;
}

async function waitForLogin(context: BrowserContext, timeoutMs = 30 * 60 * 1000): Promise<Page> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    for (const page of context.pages()) {
      try {
        if (await isLoggedIn(page)) return page;
      } catch {
        // Ignore navigation.
      }
    }
    await sleep(2000);
  }
  throw new Error("Timed out waiting for login.");
}

async function openTimesheet(page: Page): Promise<Page> {
  let target = page;
  const grid = () => target.locator('select[id^="ts_c1_r"]');
  if ((await grid().count()) > 0) return target;

  // Prefer a direct link from the dashboard: the href contains the session
  // token and the exact timesheet action, so navigation cannot be intercepted
  // by the nav overlay.
  const links = target.locator('a[href*="timesheet.pl"]');
  const linkCount = await links.count();
  for (let i = 0; i < linkCount; i++) {
    const link = links.nth(i);
    const href = await link.getAttribute("href");
    const text = ((await link.innerText().catch(() => "")) || "").trim();
    if (!href) continue;
    if (/Open Timesheet|Timesheet for/i.test(text) || /timesheet_id=/i.test(href)) {
      await target.goto(new URL(href, target.url()).toString(), { waitUntil: "domcontentloaded" });
      await target.waitForTimeout(1500);
      if ((await grid().count()) > 0) return target;
    }
  }

  await target.getByRole("link", { name: "Timesheets", exact: true }).first().click().catch(() => undefined);
  await target.waitForTimeout(1200);
  const open = target.locator("a:visible", { hasText: /^Open$/ }).last();
  if ((await open.count()) > 0) {
    await open.click();
    await target.waitForTimeout(1500);
  }
  const link = target.locator("a", { hasText: `Timesheet for ${WEEK}` }).first();
  if ((await link.count()) > 0) {
    const href = await link.getAttribute("href");
    if (href) {
      await target.goto(new URL(href, target.url()).toString(), { waitUntil: "domcontentloaded" });
      await target.waitForTimeout(1500);
    }
  }
  return target;
}

async function selectRow(page: Page, row: number) {
  const select = page.locator(`#ts_c1_r${row}`);
  const project = await select.evaluate((element) => {
    const el = element as HTMLSelectElement;
    return el.options[el.selectedIndex]?.text?.trim() ?? "";
  });
  const phaseSelect = page.locator(`#ts_c2_r${row}`);
  const phase = (await phaseSelect.count()) > 0
    ? await phaseSelect.evaluate((element) => {
        const el = element as HTMLSelectElement;
        return el.options[el.selectedIndex]?.text?.trim() ?? "";
      })
    : "";
  let hours = 0;
  for (let column = 3; column <= 9; column++) {
    const value = await page.locator(`#ts_c${column}_r${row}`).inputValue().catch(() => "0");
    hours += Number(value) || 0;
  }
  return { row, project, phase, hours };
}

async function listRows(page: Page) {
  const rows = page.locator('select[id^="ts_c1_r"]');
  const count = await rows.count();
  const result = [];
  for (let i = 0; i < count; i++) {
    const id = await rows.nth(i).getAttribute("id");
    const row = Number(new RegExp(/ts_c1_r(\d+)/).exec(id ?? "")?.[1] ?? 0);
    if (!row) continue;
    result.push(await selectRow(page, row));
  }
  return result;
}

async function findTarget(page: Page, preferredRow?: number) {
  if (preferredRow) {
    const info = await selectRow(page, preferredRow);
    if (info.project && info.hours === 0) return info;
  }
  const rows = await listRows(page);
  return rows.find((row) => row.project && row.hours === 0) ?? null;
}

async function inspectDeleteEvents(page: Page, row: number) {
  return page.evaluate((rowNumber) => {
    const jq = (window as unknown as { jQuery?: any; $?: any }).jQuery ?? (window as unknown as { $?: any }).$;
    if (!jq?._data) return { jquery: false };
    const select = document.getElementById(`ts_c1_r${rowNumber}`) as HTMLElement | null;
    const container = select?.closest("tr") ?? null;
    const anchor = container?.querySelector('a[aria-label="Delete row"]') as HTMLElement | null;
    const icon = anchor?.querySelector("i.timesheetDeleteRowsLink") as HTMLElement | null;
    const span = icon?.querySelector("span.binSmall") as HTMLElement | null;
    const read = (element: Element | null) => {
      if (!element) return null;
      const data = jq._data(element, "events");
      if (!data) return null;
      const result: Record<string, unknown> = {};
      for (const [type, handlers] of Object.entries(data)) {
        result[type] = (handlers as Array<{ selector?: string; handler?: (...args: unknown[]) => unknown }>).map((handler) => ({
          selector: handler.selector ?? null,
          handler: String(handler.handler ?? "").slice(0, 1200),
        }));
      }
      return result;
    };
    return {
      jquery: true,
      anchor: read(anchor),
      icon: read(icon),
      span: read(span),
      row: read(container),
      document: read(document.documentElement),
      body: read(document.body),
    };
  }, row);
}

async function checkDelete(page: Page, label: string) {
  await page.waitForTimeout(700);
  const texts = page.getByText("DELETE", { exact: true });
  const count = await texts.count();
  const visible: string[] = [];
  let clicked = false;
  for (let i = 0; i < count; i++) {
    const element = texts.nth(i);
    if (await element.isVisible().catch(() => false)) {
      visible.push(await element.evaluate((node) => node.outerHTML));
      await element.click().catch(() => undefined);
      clicked = true;
      break;
    }
  }
  if (clicked) await page.waitForTimeout(700);
  const screenshot = path.join(OUT, `server-${label}-${Date.now()}.png`);
  await page.screenshot({ path: screenshot });
  return { count, visible, clicked, screenshot };
}

let page: Page;
let context: BrowserContext;
let ready = false;
let readyError: string | null = null;

async function init() {
  context = await chromium.launchPersistentContext(PROFILE, {
    executablePath: EDGE,
    headless: false,
    viewport: { width: 1440, height: 1000 },
    args: ["--no-first-run", "--no-default-browser-check"],
    timeout: 60_000,
  });
  context.setDefaultTimeout(30_000);
  page = context.pages()[0] ?? (await context.newPage());
  await page.goto(BASE, { waitUntil: "domcontentloaded" });
  await sleep(1500);
  if (!(await isLoggedIn(page))) {
    console.log("Sign in to SuiteProjects Pro in the lab Edge window. Waiting...");
    page = await waitForLogin(context);
  }
  await openTimesheet(page);
  await page.locator('select[id^="ts_c1_r"]').first().waitFor({ state: "visible", timeout: 20_000 });
  ready = true;
  console.log("Lab ready:", page.url());
  console.log("Lab server: http://127.0.0.1:" + PORT);
}

function send(res: http.ServerResponse, status: number, data: unknown) {
  const body = JSON.stringify(data, null, 2);
  res.writeHead(status, { "content-type": "application/json", "content-length": Buffer.byteLength(body) });
  res.end(body);
}

async function body(req: http.IncomingMessage): Promise<any> {
  const chunks: Buffer[] = [];
  for await (const chunk of req) chunks.push(Buffer.from(chunk));
  if (!chunks.length) return {};
  try {
    return JSON.parse(Buffer.concat(chunks).toString("utf8"));
  } catch {
    return {};
  }
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url ?? "/", `http://127.0.0.1:${PORT}`);
  try {
    if (url.pathname === "/status") {
      send(res, 200, {
        ready,
        error: readyError,
        loggedIn: page ? await isLoggedIn(page).catch(() => false) : false,
        url: page?.url() ?? null,
        title: page ? await page.title().catch(() => "") : "",
        rows: page ? await listRows(page).catch(() => []) : [],
      });
      return;
    }
    if (url.pathname === "/rows") {
      send(res, 200, await listRows(page));
      return;
    }
    if (url.pathname === "/open") {
      page = await openTimesheet(page);
      send(res, 200, { url: page.url(), rows: await listRows(page) });
      return;
    }
    if (url.pathname === "/inspect-trash") {
      const preferred = url.searchParams.get("row");
      const target = await findTarget(page, preferred ? Number(preferred) : undefined);
      if (!target) {
        send(res, 404, { error: "No empty row found." });
        return;
      }
      const container = page.locator(`#ts_c1_r${target.row}`).locator("xpath=ancestor::tr[1]");
      const events = await inspectDeleteEvents(page, target.row);
      const anchor = container.locator('a[aria-label="Delete row"]').first();
      const icon = container.locator("i.timesheetDeleteRowsLink").first();
      const span = container.locator("span.binSmall").first();
      const attempts: Record<string, unknown> = {};
      const run = async (label: string, action: () => Promise<void>) => {
        try {
          await action();
          const result = await checkDelete(page, label);
          attempts[label] = result;
          if (result.clicked) return true;
        } catch (error) {
          attempts[label] = { error: error instanceof Error ? error.message : String(error) };
        }
        return false;
      };
      if (await run("hover-anchor", () => anchor.hover({ force: true }))) {
        send(res, 200, { target, events, attempts });
        return;
      }
      if (await run("click-anchor", () => anchor.click({ force: true }))) {
        send(res, 200, { target, events, attempts });
        return;
      }
      if (await run("click-icon", () => icon.click({ force: true }))) {
        send(res, 200, { target, events, attempts });
        return;
      }
      if (await run("click-span", () => span.click({ force: true }))) {
        send(res, 200, { target, events, attempts });
        return;
      }
      if (await run("right-click-anchor", () => anchor.click({ button: "right", force: true }))) {
        send(res, 200, { target, events, attempts });
        return;
      }
      await run("dblclick-anchor", () => anchor.dblclick({ force: true }));
      send(res, 200, { target, events, attempts });
      return;
    }
    if (url.pathname === "/click") {
      const data = await body(req);
      if (!data.selector) {
        send(res, 400, { error: "Missing selector." });
        return;
      }
      const locator = page.locator(String(data.selector));
      const index = Number(data.index ?? 0) || 0;
      await locator.nth(index).click({ force: Boolean(data.force) });
      send(res, 200, { clicked: true, selector: data.selector, index });
      return;
    }
    if (url.pathname === "/eval") {
      const data = await body(req);
      if (!data.expression) {
        send(res, 400, { error: "Missing expression." });
        return;
      }
      const result = await page.evaluate(String(data.expression));
      send(res, 200, { result });
      return;
    }
    if (url.pathname === "/screenshot") {
      const file = path.join(OUT, `server-${Date.now()}.png`);
      await page.screenshot({ path: file });
      send(res, 200, { file });
      return;
    }
    if (url.pathname === "/shutdown") {
      send(res, 200, { ok: true });
      setTimeout(() => {
        void context.close().finally(() => process.exit(0));
      }, 300);
      return;
    }
    send(res, 404, { error: "Unknown endpoint." });
  } catch (error) {
    send(res, 500, { error: error instanceof Error ? error.message : String(error) });
  }
});

init().catch((error) => {
  readyError = error instanceof Error ? error.message : String(error);
  console.error("Lab init failed:", readyError);
});

server.listen(PORT, "127.0.0.1", () => {
  console.log(`Lab server listening on http://127.0.0.1:${PORT}`);
});

process.on("SIGINT", () => {
  void context?.close().finally(() => process.exit(0));
});
