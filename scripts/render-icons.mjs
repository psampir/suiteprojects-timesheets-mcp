// Renders internal/extension/icons/icon{16,32,48,128}.png from
// assets/logo-small.svg at exact sizes (no native image tools required).
//
// Usage (from the repository root, after `cd scripts && npm install`):
//   node scripts/render-icons.mjs
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";
import { resolveBrowserExecutable } from "./browser.mjs";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const svg = fs.readFileSync(path.join(ROOT, "assets/logo-small.svg"), "utf8");
const outDir = path.join(ROOT, "internal/extension/icons");
fs.mkdirSync(outDir, { recursive: true });

const browser = await chromium.launch({ executablePath: resolveBrowserExecutable(), headless: true });
try {
  for (const size of [128, 48, 32, 16]) {
    const page = await browser.newPage({ viewport: { width: size, height: size } });
    const sized = svg.replace('width="128" height="128"', `width="${size}" height="${size}"`);
    await page.setContent(
      `<!doctype html><style>html,body{margin:0;padding:0;background:transparent}svg{display:block}</style>${sized}`,
    );
    const out = path.join(outDir, `icon${size}.png`);
    await page.screenshot({ path: out, omitBackground: true });
    console.log("wrote", path.relative(ROOT, out));
    await page.close();
  }
} finally {
  await browser.close();
}
