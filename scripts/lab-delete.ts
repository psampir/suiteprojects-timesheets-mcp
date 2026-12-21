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

async function openTimesheet(page: Page, context: BrowserContext): Promise<Page> {
  let target = page;
  const grid = () => target.locator('select[id^="ts_c1_r"]');
  if ((await grid().count()) > 0) return target;

  const openTimesheet = target.getByRole("link", { name: "Open Timesheet" }).first();
  if ((await openTimesheet.count()) > 0) {
    const href = await openTimesheet.getAttribute("href");
    if (href) {
      await target.goto(new URL(href, target.url()).toString(), { waitUntil: "domcontentloaded" });
      await target.waitForTimeout(1500);
    } else {
      const before = context.pages().length;
      await openTimesheet.click();
      await target.waitForTimeout(1500);
      if (context.pages().length > before) target = context.pages().at(-1) ?? target;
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
    } else {
      const before = context.pages().length;
      await link.click();
      await target.waitForTimeout(1500);
      if (context.pages().length > before) target = context.pages().at(-1) ?? target;
    }
  }
  return target;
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

    page = await openTimesheet(page, context);
    const grid = page.locator('select[id^="ts_c1_r"]');
    await grid.first().waitFor({ state: "visible", timeout: 20_000 });
    console.log("grid:", page.url());
    fs.writeFileSync(path.join(OUT, "grid.html"), await page.locator("table").first().innerHTML(), "utf8");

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
    if (!target) throw new Error("No empty row found in the grid.");
    console.log("target row:", target);

    const rowSelect = page.locator(`#ts_c1_r${target.row}`);
    const container = rowSelect.locator("xpath=ancestor::tr[1]");
    fs.writeFileSync(path.join(OUT, "row.html"), await container.evaluate((element) => element.outerHTML), "utf8");
    await page.screenshot({ path: path.join(OUT, "before.png") });

    const trash = container.locator("i.timesheetDeleteRowsLink").first();
    console.log("trash icons in row:", await trash.count());

    await trash.hover({ force: true });
    await sleep(1200);
    await page.screenshot({ path: path.join(OUT, "after-hover.png") });
    let deleteTexts = page.getByText("DELETE", { exact: true });
    let deleteCount = await deleteTexts.count();
    console.log("DELETE text nodes after hover:", deleteCount);

    if (deleteCount === 0) {
      await trash.click({ force: true });
      await sleep(800);
      await page.screenshot({ path: path.join(OUT, "after-trash.png") });
      deleteTexts = page.getByText("DELETE", { exact: true });
      deleteCount = await deleteTexts.count();
      console.log("DELETE text nodes after click:", deleteCount);
    }

    for (let i = 0; i < deleteCount; i++) {
      const element = deleteTexts.nth(i);
      if (await element.isVisible().catch(() => false)) {
        console.log("visible DELETE:", await element.evaluate((node) => node.outerHTML));
      }
    }
    fs.writeFileSync(path.join(OUT, "body-after-hover.html"), await page.locator("body").innerHTML(), "utf8");

    let clicked = false;
    for (let i = 0; i < deleteCount; i++) {
      const element = deleteTexts.nth(i);
      if (await element.isVisible().catch(() => false)) {
        await element.click();
        clicked = true;
        break;
      }
    }
    console.log("clicked DELETE:", clicked);
    await sleep(1000);
    const afterCount = await page.locator('select[id^="ts_c1_r"]').count();
    const rowStillThere = (await page.locator(`#ts_c1_r${target.row}`).count()) > 0;
    console.log("row count before/after:", count, afterCount, "row still there:", rowStillThere);
    await page.screenshot({ path: path.join(OUT, "after-delete.png") });
    fs.writeFileSync(path.join(OUT, "body-after-delete.html"), await page.locator("body").innerHTML(), "utf8");
    console.log("lab output:", OUT);
  } finally {
    await sleep(1500);
    await context.close();
  }
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : String(error));
  process.exitCode = 1;
});
