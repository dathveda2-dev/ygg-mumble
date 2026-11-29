async function invoke(method, payload = null) {
  if (typeof window.goInvoke === "function") {
    const resStr = await window.goInvoke(method, payload ? JSON.stringify(payload) : "");
    return resStr ? JSON.parse(resStr) : null;
  }
  const resp = await fetch("/api/invoke", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ method, payload }),
  });
  const data = await resp.json();
  if (!resp.ok) {
    throw new Error(data.error || "Request failed");
  }
  return data;
}

function showToast(msg, isError = false) {
  const el = document.getElementById("toast");
  el.textContent = msg;
  el.style.borderColor = isError ? "var(--oc-red)" : "var(--oc-ok)";
  el.classList.remove("hidden");
  clearTimeout(showToast._timer);
  showToast._timer = setTimeout(() => el.classList.add("hidden"), 4500);
}

function setTile(dotId, valId, state, text) {
  document.getElementById(dotId).className = "dot " + state;
  document.getElementById(valId).textContent = text;
}

const formInputIds = [
  "simpleUsername", "simpleHost", "simplePassword",
  "advPort", "advChannel", "advAllowedIPv6",
  "hostName", "hostPort", "hostMaxUsers", "hostPassword", "hostSuperPw"
];

formInputIds.forEach(id => {
  const el = document.getElementById(id);
  if (el) {
    el.addEventListener("input", () => { el.dataset.dirty = "1"; });
  }
});

function clearDirtyInputs() {
  formInputIds.forEach(id => {
    const el = document.getElementById(id);
    if (el) delete el.dataset.dirty;
  });
}

let currentConfig = {};

function renderStatus(st) {
  if (!st) return;
  currentConfig = st.config || {};

  // Action badge
  const badge = document.getElementById("actionBadge");
  const action = st.currentAction || "Idle";
  badge.textContent = action;
  badge.className = action === "Idle" ? "action-badge" : "action-badge busy";

  // Admin banner (only needed on Windows if Mumble isn't installed yet)
  const banner = document.getElementById("adminBanner");
  if (!st.isAdmin && st.os === "windows" && (!st.mumbleInstalled || !st.serverInstalled)) {
    banner.classList.remove("hidden");
  } else {
    banner.classList.add("hidden");
  }

  // 8-tile Status Grid
  setTile("dotAdmin", "valAdmin", st.isAdmin ? "ok" : "warn", st.isAdmin ? "Administrator" : "Standard");
  setTile(
    "dotYggInst",
    "valYggInst",
    st.yggInstalled ? "ok" : "err",
    st.yggInstalled ? (st.yggVersion ? `Installed (${st.yggVersion})` : "Installed") : "Missing"
  );
  if (!st.yggInstalled) {
    setTile("dotYggSvc", "valYggSvc", "err", "Missing");
  } else if (st.yggStatus === "running") {
    setTile("dotYggSvc", "valYggSvc", "ok", "Running");
  } else {
    setTile("dotYggSvc", "valYggSvc", "warn", "Stopped");
  }

  const upPeers = st.connectedPeers || 0;
  setTile("dotPeers", "valPeers", upPeers > 0 ? "ok" : (st.yggStatus === "running" ? "warn" : "neutral"), `${upPeers} Up`);
  setTile("dotShield", "valShield", "ok", "Built-In · Active");
  setTile("dotMumbleInst", "valMumbleInst", st.mumbleInstalled ? "ok" : "err", st.mumbleInstalled ? "Installed" : "Missing");
  setTile("dotMumbleRun", "valMumbleRun", st.mumbleRunning ? "ok" : "neutral", st.mumbleRunning ? "Running" : "Stopped");

  const hasHost = !!(currentConfig.serverHost && currentConfig.serverHost.trim());
  if (!hasHost) {
    setTile("dotServer", "valServer", "neutral", "Not Set");
  } else if (st.serverPingMs > 0) {
    setTile("dotServer", "valServer", "ok", `Online · ${st.serverPingMs} ms`);
  } else if (st.yggStatus === "running") {
    setTile("dotServer", "valServer", "err", "Unreachable");
  } else {
    setTile("dotServer", "valServer", "warn", "Yggdrasil Off");
  }

  // Setup card
  const setupCard = document.getElementById("setupCard");
  if (!st.yggInstalled || !st.mumbleInstalled) {
    setupCard.classList.remove("hidden");
  } else {
    setupCard.classList.add("hidden");
  }

  // Simple fields
  const setIfUnfocused = (id, val) => {
    const el = document.getElementById(id);
    if (document.activeElement !== el && el.dataset.dirty !== "1") el.value = val || "";
  };
  setIfUnfocused("simpleUsername", currentConfig.username);
  setIfUnfocused("simpleHost", currentConfig.serverHost);
  setIfUnfocused("simplePassword", currentConfig.serverPassword);

  // Advanced fields
  setIfUnfocused("advPort", currentConfig.serverPort || "64738");
  setIfUnfocused("advChannel", currentConfig.channel);
  setIfUnfocused("advAllowedIPv6", (currentConfig.allowedFriendsIPv6 || []).join(", "));
  document.getElementById("fwCounters").textContent = `Allowed: ${st.firewallAllowed || 0} · Blocked: ${st.firewallBlocked || 0}`;

  document.getElementById("advIPv6").textContent = (st.self && st.self.address) || "Not running";
  document.getElementById("advPubKey").textContent = (st.self && st.self.key) || "—";

  // Host Server tab
  setTile("dotSrvInst", "valSrvInst", st.serverInstalled ? "ok" : "err", st.serverInstalled ? "Installed" : "Missing");
  setTile("dotSrvRun", "valSrvRun", st.serverRunning ? "ok" : "neutral", st.serverRunning ? "Running" : "Stopped");
  setTile("dotSrvPort", "valSrvPort", st.serverRunning ? "ok" : "neutral", currentConfig.hostPort || "64738");
  setTile("dotSrvFw", "valSrvFw", st.firewallShield ? "ok" : "warn", st.firewallShield ? (st.serverRunning ? "Port Open" : "All Blocked") : "Off");

  const hostInstallCard = document.getElementById("hostInstallCard");
  if (!st.serverInstalled) {
    hostInstallCard.classList.remove("hidden");
  } else {
    hostInstallCard.classList.add("hidden");
  }

  document.getElementById("pwGenMethod").textContent = st.passwordGenMethod || "CSPRNG";
  setIfUnfocused("hostName", currentConfig.hostServerName || "Obsidian Voice");
  setIfUnfocused("hostPort", currentConfig.hostPort || "64738");
  setIfUnfocused("hostMaxUsers", String(currentConfig.hostMaxUsers || 20));
  setIfUnfocused("hostPassword", currentConfig.hostPassword || "");
  setIfUnfocused("hostSuperPw", currentConfig.hostSuperUserPass || "");

  const ipv6 = (st.self && st.self.address) || "Start Yggdrasil to get IPv6";
  document.getElementById("hostShareIPv6").textContent = ipv6;
  document.getElementById("hostSharePass").textContent = `Port: ${currentConfig.hostPort || "64738"}  |  Password: ${currentConfig.hostPassword || "(none)"}`;

  // Peers table
  const tbody = document.getElementById("peerTableBody");
  const peers = st.peers && st.peers.length > 0 ? st.peers : (currentConfig.customPeers || []).map(u => ({ uri: u, up: false, latencyMs: 0 }));
  if (peers.length === 0) {
    tbody.innerHTML = `<tr><td colspan="4" class="muted">No peers configured</td></tr>`;
  } else {
    tbody.innerHTML = peers.map(p => `
      <tr>
        <td><code>${escapeHtml(p.uri)}</code></td>
        <td><span class="pill ${p.up ? "ok" : "neutral"}">${p.up ? "Connected" : "Configured"}</span></td>
        <td>${p.up ? p.latencyMs + " ms" : "—"}</td>
        <td><button class="btn btn-sm btn-danger" onclick="removePeer('${escapeAttr(p.uri)}')">Remove</button></td>
      </tr>
    `).join("");
  }

  // Logs
  const logBox = document.getElementById("logBox");
  const wasAtBottom = logBox.scrollTop + logBox.clientHeight >= logBox.scrollHeight - 20;
  logBox.textContent = (st.logs || []).join("\n");
  if (wasAtBottom) logBox.scrollTop = logBox.scrollHeight;
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}
function escapeAttr(s) {
  return String(s).replace(/'/g, "\\'");
}

function gatherConfig() {
  return {
    ...currentConfig,
    username: document.getElementById("simpleUsername").value.trim(),
    serverHost: document.getElementById("simpleHost").value.trim(),
    serverPassword: document.getElementById("simplePassword").value,
    serverPort: document.getElementById("advPort").value.trim() || "64738",
    channel: document.getElementById("advChannel").value.trim(),
    hostServerName: document.getElementById("hostName").value.trim() || "Obsidian Voice",
    hostPort: document.getElementById("hostPort").value.trim() || "64738",
    hostMaxUsers: parseInt(document.getElementById("hostMaxUsers").value.trim(), 10) || 20,
    hostPassword: document.getElementById("hostPassword").value,
    hostSuperUserPass: document.getElementById("hostSuperPw").value,
    allowedFriendsIPv6: document.getElementById("advAllowedIPv6").value.split(",").map(s => s.trim()).filter(Boolean),
  };
}

async function refreshStatus() {
  try {
    const st = await invoke("getStatus");
    renderStatus(st);
  } catch (e) {
    console.error(e);
  }
}

async function withBusy(btn, fn) {
  const orig = btn.textContent;
  btn.disabled = true;
  btn.textContent = "Working...";
  try {
    const st = await fn();
    if (st) renderStatus(st);
  } catch (e) {
    showToast(e.message || String(e), true);
  } finally {
    btn.disabled = false;
    btn.textContent = orig;
  }
}

window.removePeer = async (uri) => {
  try {
    const st = await invoke("removePeer", { uri });
    renderStatus(st);
  } catch (e) {
    showToast(e.message, true);
  }
};

document.querySelectorAll(".tab").forEach(btn => {
  btn.addEventListener("click", () => {
    document.querySelectorAll(".tab").forEach(b => b.classList.remove("active"));
    document.querySelectorAll(".tab-panel").forEach(p => p.classList.remove("active"));
    btn.classList.add("active");
    document.getElementById("tab-" + btn.dataset.tab).classList.add("active");
  });
});

document.querySelectorAll("[data-copy]").forEach(btn => {
  btn.addEventListener("click", async () => {
    const text = document.getElementById(btn.dataset.copy).textContent;
    await navigator.clipboard.writeText(text);
    showToast("Copied to clipboard");
  });
});

document.getElementById("btnElevate").addEventListener("click", () => invoke("requestElevation"));
document.getElementById("btnInstallAll").addEventListener("click", e => withBusy(e.target, () => invoke("installAll", { directDownload: false })));
document.getElementById("btnInstallDirect").addEventListener("click", e => withBusy(e.target, () => invoke("installAll", { directDownload: true })));
document.getElementById("btnConnectJoin").addEventListener("click", e => withBusy(e.target, async () => {
  const st = await invoke("connectAndJoin", gatherConfig());
  clearDirtyInputs();
  return st;
}));
document.getElementById("btnDisconnectAll").addEventListener("click", e => withBusy(e.target, async () => {
  const st = await invoke("disconnectAll");
  showToast("Disconnected Mumble & stopped Yggdrasil");
  return st;
}));
document.getElementById("btnShutdownTop").addEventListener("click", e => withBusy(e.target, async () => {
  const st = await invoke("cleanShutdown");
  showToast("Shutting down cleanly...");
  return st;
}));
document.getElementById("btnToggleYgg").addEventListener("click", e => withBusy(e.target, () => invoke("toggleYggdrasil")));
document.getElementById("btnAutoPeers").addEventListener("click", e => withBusy(e.target, () => invoke("autoSelectPeers")));
document.getElementById("btnSaveAdv").addEventListener("click", e => withBusy(e.target, async () => {
  const st = await invoke("saveConfig", gatherConfig());
  clearDirtyInputs();
  showToast("Settings saved");
  return st;
}));
document.getElementById("btnAddPeer").addEventListener("click", async () => {
  const input = document.getElementById("inputNewPeer");
  if (!input.value.trim()) return;
  try {
    renderStatus(await invoke("addPeer", { uri: input.value.trim() }));
    input.value = "";
  } catch (e) {
    showToast(e.message, true);
  }
});
document.getElementById("btnRestartYgg").addEventListener("click", e => withBusy(e.target, () => invoke("restartYggdrasil")));
document.getElementById("btnReinstallMumble").addEventListener("click", e => withBusy(e.target, () => invoke("reinstallMumble")));
document.getElementById("btnReinstallServer").addEventListener("click", e => withBusy(e.target, () => invoke("installServer")));
document.getElementById("btnInstallServer").addEventListener("click", e => withBusy(e.target, () => invoke("installServer")));
document.getElementById("btnInstallServerDirect").addEventListener("click", e => withBusy(e.target, () => invoke("installServerDirect")));
document.getElementById("btnStartServer").addEventListener("click", e => withBusy(e.target, async () => {
  const st = await invoke("startServer", gatherConfig());
  clearDirtyInputs();
  return st;
}));
document.getElementById("btnStopServer").addEventListener("click", e => withBusy(e.target, () => invoke("stopServer")));
document.getElementById("btnJoinLocal").addEventListener("click", e => withBusy(e.target, () => invoke("joinLocalServer")));
document.getElementById("btnGenHostPw").addEventListener("click", async () => {
  try {
    const res = await invoke("generatePassword");
    const el = document.getElementById("hostPassword");
    el.value = res.password;
    el.dataset.dirty = "1";
    showToast(`Generated via ${res.method}`);
  } catch (e) { showToast(e.message, true); }
});
document.getElementById("btnGenSuperPw").addEventListener("click", async () => {
  try {
    const res = await invoke("generatePassword");
    const el = document.getElementById("hostSuperPw");
    el.value = res.password;
    el.dataset.dirty = "1";
    showToast(`Generated via ${res.method}`);
  } catch (e) { showToast(e.message, true); }
});
document.getElementById("btnCopyInvite").addEventListener("click", async () => {
  const ip = document.getElementById("hostShareIPv6").textContent;
  const info = document.getElementById("hostSharePass").textContent;
  await navigator.clipboard.writeText(`Mumble Server: ${ip}\n${info}`);
  showToast("Invite details copied");
});
document.getElementById("btnResetYgg").addEventListener("click", e => withBusy(e.target, () => invoke("resetYggConfig")));
document.getElementById("btnOpenFolder").addEventListener("click", () => invoke("openConfigFolder"));
document.getElementById("btnCopyLogs").addEventListener("click", async () => {
  await navigator.clipboard.writeText(document.getElementById("logBox").textContent);
  showToast("Logs copied");
});

document.getElementById("btnUninstallPrompt").addEventListener("click", () => {
  document.getElementById("uninstallStep1").classList.add("hidden");
  document.getElementById("uninstallStep2").classList.remove("hidden");
});
document.getElementById("btnUninstallCancel").addEventListener("click", () => {
  document.getElementById("uninstallStep2").classList.add("hidden");
  document.getElementById("uninstallStep1").classList.remove("hidden");
});
document.getElementById("btnUninstallConfirm").addEventListener("click", e => withBusy(e.target, async () => {
  const payload = {
    removeAppData: document.getElementById("chkUnAppData").checked,
    removePackages: document.getElementById("chkUnPackages").checked,
    removeMumbleData: document.getElementById("chkUnMumbleData").checked,
    selfDelete: document.getElementById("chkUnSelfDelete").checked,
  };
  const st = await invoke("uninstallAll", payload);
  showToast("Uninstall complete.");
  document.getElementById("uninstallStep2").classList.add("hidden");
  document.getElementById("uninstallStep1").classList.remove("hidden");
  return st;
}));

refreshStatus();
setInterval(refreshStatus, 4000);
