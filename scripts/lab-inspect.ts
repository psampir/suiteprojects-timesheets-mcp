import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { chromium, type BrowserContext, type Page } from "playwright-core";

const EDGE = process.env.SUITEPROJECTS_EDGE ?? "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge";
const PROFILE = path.join(os.homedir(), ".suiteprojects-mcp/edge-profile");
const BASE = process.env.SUITEPROJECTS_BASE_URL;
if (!BASE) throw new Error("Set SUITEPROJECTS_BASE_URL to your SuiteProjects Pro origin, e.g. https://your-tenant.app.netsuitesuiteprojectspro.com");
const OUT = path.join(os.homedir(), ".suiteprojects-mcp/lab");
const WEEK = "21-11-2026";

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

async function waitForLogin(context: BrowserContext, timeoutMs = 15 * 60 * 1000): Promise<Page> {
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

  const openTimesheet = target.getByRole("link", { name: "Open Timesheet" }).first();
  if ((await openTimesheet.count()) > 0) {
    const href = await openTimesheet.getAttribute("href");
    if (href) {
      await target.goto(new URL(href, target.url()).toString(), { waitUntil: "domcontentloaded" });
      await target.waitForTimeout(1500);
    }
  }
  if ((await grid().count()) > 0) return target;

  await target.getByRole("link", { name: "Timesheets", exact: true }).first().click().catch(() => undefined);
  await target.waitForTimeout(400);
  const open = target.locator("a:visible", { hasText: /^Open$/ }).last();
  if ((await open.count()) > 0) {
    await open.click();
    await target.waitForTimeout(1200);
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

async function checkDelete(page: Page, label: string): Promise<{ count: number; clicked: boolean; still: boolean }> {
  await page.waitForTimeout(700);
  const deleteTexts = page.getByText("DELETE", { exact: true });
  const count = await deleteTexts.count();
  await page.screenshot({ path: path.join(OUT, `inspect-${label}.png`) });
  let clicked = false;
  if (count > 0) {
    for (let i = 0; i < count; i++) {
      const element = deleteTexts.nth(i);
      if (await element.isVisible().catch(() => false)) {
        console.log(`[${label}] visible DELETE:`, await element.evaluate((node) => node.outerHTML));
        await element.click();
        clicked = true;
        break;
      }
    }
  }
  await page.waitForTimeout(700);
  const still = (await page.locator('select[id^="ts_c1_r"]').count()) > 0;
  return { count, clicked, still };
}

async function main() {
  const context = await chromium.launchPersistentContext(PROFILE, {
    executablePath: EDGE,
    headless: false,
    viewport: { width: 1440, height: 1000 },
    args: ["--no-first-run", "--no-default-browser-check"],
    timeout: 60_000,
  });
  context.setDefaultTimeout(30_000);
  let page = context.pages()[0] ?? (await context.newPage());
  try {
    await page.goto(BASE, { waitUntil: "domcontentloaded" });
    await sleep(1500);
    if (!(await isLoggedIn(page))) {
      console.log("Sign in to SuiteProjects Pro in the lab Edge window. Waiting...");
      page = await waitForLogin(context);
    }
    console.log("logged in:", page.url());
    page = await openTimesheet(page);
    const grid = page.locator('select[id^="ts_c1_r"]');
    await grid.first().waitFor({ state: "visible", timeout: 20_000 });
    console.log("grid:", page.url());
    fs.writeFileSync(path.join(OUT, "inspect-grid.html"), await page.locator("table").first().innerHTML(), "utf8");

    const rows = page.locator('select[id^="ts_c1_r"]');
    const count = await rows.count();
    let target: { row: number; project: string } | null = null;
    for (let i = 0; i < count; i++) {
      const select = rows.nth(i);
      const id = await select.getAttribute("id");
      const row = Number(new RegExp(/ts_c1_r(\d+)/).exec(id ?? "")?.[1] ?? 0);
      if (!row) continue;
      const className = (await select.getAttribute("class")) ?? "";
      if (className.includes("timesheetEmptyRowControl")) continue;
      const project = await select.evaluate((element) => {
        const el = element as HTMLSelectElement;
        return el.options[el.selectedIndex]?.text?.trim() ?? "";
      });
      if (!project || /^select/i.test(project)) continue;
      let hours = 0;
      for (let column = 3; column <= 9; column++) {
        const value = await page.locator(`#ts_c${column}_r${row}`).inputValue().catch(() => "0");
        hours += Number(value) || 0;
      }
      if (hours > 0) continue;
      target = { row, project };
      break;
    }
    if (!target) throw new Error("No empty row found.");
    console.log("target:", target);

    const rowSelect = page.locator(`#ts_c1_r${target.row}`);
    const container = rowSelect.locator("xpath=ancestor::tr[1]");
    const rowHtml = await container.evaluate((element) => element.outerHTML);
    fs.writeFileSync(path.join(OUT, "inspect-row.html"), rowHtml, "utf8");

    const eventInfo = await page.evaluate(() => {
      const jq = (window as unknown as { jQuery?: any; $?: any }).jQuery ?? (window as unknown as { $?: any }).$;
      if (!jq?._data) return { jquery: false };
      const row = document.querySelector("tr[data-row-index='0']") as HTMLElement | null;
      const anchor = row?.querySelector('a[aria-label="Delete row"]') as HTMLElement | null;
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
            handler: String(handler.handler ?? "").slice(0, 1000),
          }));
        }
        return result;
      };
      return {
        jquery: true,
        anchor: read(anchor),
        icon: read(icon),
        span: read(span),
        row: read(row),
        document: read(document.documentElement),
        body: read(document.body),
      };
    });
    console.log("jquery events:", JSON.stringify(eventInfo, null, 2));
    fs.writeFileSync(path.join(OUT, "inspect-events.json"), JSON.stringify(eventInfo, null, 2), "utf8");

    const anchor = container.locator('a[aria-label="Delete row"]').first();
    const icon = container.locator("i.timesheetDeleteRowsLink").first();
    const span = container.locator("span.binSmall").first();

    await anchor.hover({ force: true });
    let result = await checkDelete(page, "hover-anchor");
    console.log("hover anchor:", result);
    if (result.clicked) {
      console.log("DELETE after hover-anchor:", result);
    } else {
      await anchor.click({ force: true });
      result = await checkDelete(page, "click-anchor");
      console.log("click anchor:", result);
      if (!result.clicked) {
        await icon.click({ force: true });
        result = await checkDelete(page, "click-icon");
        console.log("click icon:", result);
      }
      if (!result.clicked) {
        await span.click({ force: true });
        result = await checkDelete(page, "click-span");
        console.log("click span:", result);
      }
      if (!result.clicked) {
        await anchor.click({ button: "right", force: true });
        result = await checkDelete(page, "right-click-anchor");
        console.log("right-click anchor:", result);
      }
      if (!result.clicked) {
        await anchor.dblclick({ force: true });
        result = await checkDelete(page, "dblclick-anchor");
        console.log("dblclick anchor:", result);
      }
    }
    fs.writeFileSync(path.join(OUT, "inspect-full.html"), await page.locator("html").evaluate((element) => element.outerHTML), "utf8");
    console.log("lab output:", OUT);
  } finally {
    await sleep(1000);
    await context.close();
  }
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : String(error));
  process.exitCode = 1;
});
