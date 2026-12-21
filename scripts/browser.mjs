// Shared browser-executable resolution for the lab scripts and the
// extension smoke test. Order: SUITEPROJECTS_BROWSER (or legacy
// SUITEPROJECTS_EDGE) env override, then PATH lookup, then the standard
// per-OS install locations. Nothing about a specific machine is assumed.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

export function resolveBrowserExecutable() {
  const fromEnv = process.env.SUITEPROJECTS_BROWSER || process.env.SUITEPROJECTS_EDGE;
  if (fromEnv) return fromEnv;

  const tried = [];
  const isWindows = process.platform === "win32";
  const names = isWindows
    ? ["msedge.exe", "chrome.exe", "chromium.exe"]
    : ["microsoft-edge", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"];
  for (const name of names) {
    try {
      const out = execFileSync(isWindows ? "where" : "which", [name], {
        encoding: "utf8",
        stdio: ["ignore", "pipe", "ignore"],
      }).trim().split(/\r?\n/)[0];
      if (out) return out;
    } catch {
      tried.push(name + " (not on PATH)");
    }
  }

  const candidates = [];
  if (process.platform === "darwin") {
    candidates.push(
      "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
      "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
      path.join(os.homedir(), "Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
      path.join(os.homedir(), "Applications/Google Chrome.app/Contents/MacOS/Google Chrome"),
    );
  } else if (isWindows) {
    for (const base of [process.env.ProgramFiles, process.env["ProgramFiles(x86)"]]) {
      if (!base) continue;
      candidates.push(
        path.join(base, "Microsoft/Edge/Application/msedge.exe"),
        path.join(base, "Google/Chrome/Application/chrome.exe"),
      );
    }
  } else {
    candidates.push(
      "/usr/bin/microsoft-edge",
      "/usr/bin/google-chrome",
      "/usr/bin/chromium",
      "/snap/bin/chromium",
    );
  }
  for (const candidate of candidates) {
    tried.push(candidate);
    if (fs.existsSync(candidate)) return candidate;
  }

  throw new Error(
    "No Chromium browser (Edge/Chrome/Chromium) found. Tried: " + tried.join(", ") +
      ". Set SUITEPROJECTS_BROWSER=/path/to/browser.",
  );
}
