/* global chrome */

const statusEl = document.getElementById("status");
const tabTitleEl = document.getElementById("tabTitle");
const tabHostEl = document.getElementById("tabHost");
const tabErrorEl = document.getElementById("tabError");
const originsEl = document.getElementById("origins");
const portEl = document.getElementById("port");
const tokenEl = document.getElementById("token");
const siteUrlEl = document.getElementById("siteUrl");
const extUpdateEl = document.getElementById("extUpdate");
const versionsEl = document.getElementById("versions");
const reloadExtBtn = document.getElementById("reloadExt");

function renderVersions(status) {
  versionsEl.textContent = "";
  const parts = [];
  if (typeof status.version === "string" && status.version) {
    parts.push({ label: "Extension ", value: status.version });
  }
  if (typeof status.serverVersion === "string" && status.serverVersion) {
    parts.push({ label: "Server ", value: status.serverVersion });
  }
  if (!parts.length) {
    versionsEl.hidden = true;
    return;
  }
  parts.forEach((part, index) => {
    if (index > 0) versionsEl.appendChild(document.createTextNode(" · "));
    versionsEl.appendChild(document.createTextNode(part.label));
    const strong = document.createElement("strong");
    strong.textContent = part.value;
    versionsEl.appendChild(strong);
  });
  versionsEl.hidden = false;
}

function render(status) {
  statusEl.textContent = status.status;
  statusEl.className = `status ${status.status}`;
  let host = "";
  if (status.tab?.url) {
    try {
      host = new URL(status.tab.url).host;
    } catch {
      host = status.tab.url;
    }
  }
  tabTitleEl.textContent = status.tab ? status.tab.title || host || status.tab.url : "No SuiteProjects Pro tab found.";
  tabHostEl.textContent = host;
  tabErrorEl.textContent = status.lastError || "";
  originsEl.textContent = status.siteOrigins?.length ? `Allowed sites: ${status.siteOrigins.join(", ")}` : "";
  portEl.value = String(status.port || 37421);
  if (status.token && !tokenEl.value) tokenEl.value = status.token;
  renderVersions(status);
}

async function refresh() {
  const status = await chrome.runtime.sendMessage({ type: "getStatus" });
  if (status) render(status);
}

async function checkExtensionUpdate() {
  try {
    const response = await fetch(chrome.runtime.getURL("manifest.json"));
    if (!response.ok) return;
    const folderManifest = await response.json();
    const loadedVersion = chrome.runtime.getManifest()?.version;
    const folderVersion = folderManifest?.version;
    if (folderVersion && loadedVersion && folderVersion !== loadedVersion) {
      extUpdateEl.textContent = `Extension files ${folderVersion} are on disk, loaded ${loadedVersion}. Reload to apply.`;
      extUpdateEl.hidden = false;
      reloadExtBtn.classList.add("reload-pending");
    } else {
      extUpdateEl.hidden = true;
      reloadExtBtn.classList.remove("reload-pending");
    }
  } catch {
    // The on-disk manifest is not readable; no update note to show.
  }
}

async function suggestSiteFromActiveTab() {
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (!tab?.url || siteUrlEl.value) return;
    const url = new URL(tab.url);
    if (url.hostname.endsWith("netsuitesuiteprojectspro.com") || url.hostname.includes("suiteprojects")) {
      siteUrlEl.value = url.origin;
    }
  } catch {
    // No active tab URL available; the field stays manual.
  }
}

chrome.runtime.onMessage.addListener((message) => {
  if (message?.type === "bridgeStatusChanged") refresh();
  return false;
});

document.getElementById("save").addEventListener("click", async () => {
  const siteOrigins = [];
  const rawSite = siteUrlEl.value.trim();
  if (rawSite) {
    let origin;
    try {
      origin = new URL(rawSite.includes("://") ? rawSite : `https://${rawSite}`).origin;
    } catch {
      statusEl.textContent = "error";
      statusEl.className = "status error";
      tabErrorEl.textContent = "Site URL is not valid. Paste the full timesheet URL or its host.";
      return;
    }
    let granted = false;
    try {
      granted = await chrome.permissions.request({ origins: [`${origin}/*`] });
    } catch {
      granted = false;
    }
    if (!granted) {
      statusEl.textContent = "error";
      statusEl.className = "status error";
      tabErrorEl.textContent = `Access to ${origin} was not granted, so that tenant cannot be used.`;
      return;
    }
    siteOrigins.push(origin);
  }
  await chrome.runtime.sendMessage({
    type: "saveConfig",
    port: Number(portEl.value) || 37421,
    token: tokenEl.value.trim(),
    siteOrigins,
  });
  setTimeout(refresh, 300);
});

document.getElementById("reconnect").addEventListener("click", async () => {
  await chrome.runtime.sendMessage({ type: "reconnect" });
  setTimeout(refresh, 300);
});

reloadExtBtn.addEventListener("click", () => {
  chrome.runtime.reload();
});

refresh();
checkExtensionUpdate();
suggestSiteFromActiveTab();
