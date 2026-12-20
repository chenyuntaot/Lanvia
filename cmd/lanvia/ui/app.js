import { Browser } from "/wails/runtime.js";
import { icon } from "./icons.js";
import { mountTopology, networkGraph } from "/topology/map.js";

if (navigator.platform.startsWith("Mac")) document.documentElement.classList.add("mac-window");

const $ = (id) => document.getElementById(id);
const call = (method, ...args) => window.wails.Call.ByName(`main.DesktopService.${method}`, ...args);
for (const node of document.querySelectorAll("[data-icon]")) node.innerHTML = icon(node.dataset.icon, 17);
const permissionGuides = {
  darwin: "Lanvia 需要 macOS 授权来配置虚拟网卡。点击「继续授权」并按系统提示验证。若局域网直连受限，可打开本地网络设置检查 Lanvia 的访问权限。",
  windows: "Lanvia 需要管理员权限来配置 Windows 虚拟网卡。点击「继续授权」后，在用户账户控制窗口中确认。",
  linux: "Lanvia 使用系统服务配置虚拟网卡。点击「继续授权」允许当前用户访问该服务，完成后注销并重新登录桌面。",
};

let snapshot;
let pending = null;
let page = "overview";
let selectedKey;
let selectedRow;
let deviceFilter = "all";
let busy = false;
let firstSnapshot = true;
let authorizationMessage = "";
let authorizing = false;
let noticeTimeout;
let deviceEditor;
let lastList = "";
let lastDetail = "";
let selectedRelay;
let lastRelayList = "";
let checkingUpdates = false;
let localPairTarget;
let lastLocalList = "";
const drawTopology = mountTopology($("network-topology"), selectDevice);

function text(id, value) {
  $(id).textContent = value;
}

function optionalText(id, value) {
  text(id, value || "");
  $(id).hidden = !value;
}

function status(element, label, tone) {
  element.dataset.tone = tone;
  element.lastElementChild.textContent = label;
}

function showNotice(message, tone = "good") {
  clearTimeout(noticeTimeout);
  optionalText("notice", message);
  $("notice").dataset.tone = tone;
  if (tone === "good") {
    noticeTimeout = setTimeout(() => optionalText("notice", ""), 4000);
  }
}

function errorMessage(error) {
  return error?.message || String(error);
}

function el(tag, value, className) {
  const node = document.createElement(tag);
  if (value) node.textContent = value;
  if (className) node.className = className;
  return node;
}

function duration(seconds) {
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor(seconds % 86400 / 3600);
  const minutes = Math.floor(seconds % 3600 / 60);
  if (days) return `${days} 天 ${hours} 小时`;
  if (hours) return `${hours} 小时 ${minutes} 分`;
  if (minutes) return `${minutes} 分钟`;
  return `${Math.max(0, seconds)} 秒`;
}

function compareVersions(left, right) {
  const parts = (value) => value.replace(/^v/, "").split("-", 1)[0].split(".").map((part) => Number.parseInt(part, 10) || 0);
  const a = parts(left);
  const b = parts(right);
  for (let index = 0; index < Math.max(a.length, b.length); index += 1) {
    const leftValue = a[index] || 0;
    const rightValue = b[index] || 0;
    if (leftValue !== rightValue) return leftValue > rightValue ? 1 : -1;
  }
  return 0;
}

function isConnected(state) {
  return ["Running", "Starting", "Reconnecting", "NeedsMachineAuth"].includes(state);
}

function changeButtons() {
  const locked = snapshot?.platform !== "darwin" && Boolean(snapshot?.permission);
  $("connect").disabled = !snapshot || busy || (locked && snapshot.permission === "unavailable");
  $("pair").disabled = !snapshot || busy || locked;
  $("save-port").disabled = !snapshot || busy || locked;
  $("device-submit").disabled = busy;
  $("remove-relay").disabled = busy || !snapshot?.configured;
  $("generate-local-code").disabled = !snapshot || busy || locked || Boolean(snapshot?.lanError);
  $("activate-lan").disabled = busy || locked;
  $("activate-server").disabled = busy || locked;
  $("local-pair-submit").disabled = busy || locked;
  $("copy-local-code").disabled = !snapshot?.localPairCode;
  $("refresh").disabled = Boolean(pending);
  $("autostart").disabled = !snapshot || busy;
  $("check-updates").disabled = !snapshot || busy || checkingUpdates;
  $("mode-switch").disabled = !snapshot || busy || (!snapshot.configured && !snapshot.lanPaired);
}

function renderPermissions(data) {
  const permission = data.permission || "";
  const details = data.permissionMessage || "";
  const permitted = !permission;
  const waiting = permission === "requesting" || authorizing;
  const unavailable = permission === "unavailable";
  const current = permitted ? "网络配置权限已就绪。" : (details || "完成授权后即可配置虚拟网卡。");

  $("permission-banner").hidden = permitted;
  text("permission-banner-title", unavailable ? "后台服务不可用" : waiting ? "等待系统授权" : "需要网络权限");
  text("permission-banner-message", details);
  text("permission-description", permissionGuides[data.platform] || current);
  optionalText("permission-message", authorizationMessage || (permitted ? current : details));
  $("permission-settings").hidden = data.platform !== "darwin";
  $("authorize").hidden = permitted || unavailable || Boolean(authorizationMessage);
  $("authorize").disabled = waiting;
  text("authorize", waiting ? "等待授权…" : "继续授权");
  text("quit-message", data.platform === "linux" ? "关闭桌面应用后，Linux 后台服务会继续维持连接。" : "退出应用会关闭本机连接。");
}

function render(data) {
  const changedIdentity = !snapshot || snapshot.server !== data.server || snapshot.configured !== data.configured || snapshot.localMode !== data.localMode;
  snapshot = data;
  const isRunning = data.state === "Running";
  const joining = isConnected(data.state);
  const tone = isRunning ? "good" : joining ? "wait" : data.localError ? "bad" : "";
  const canToggle = (data.localMode ? data.lanPaired : data.configured) && data.state !== "NeedsLogin";
  status($("local-status"), data.stateLabel, tone);
  text("connect-label", canToggle ? (joining ? "断开连接" : "重新连接") : "配对设备");
  const localMode = Boolean(data.localMode);
  $("mode-switch").dataset.mode = localMode ? "local" : "server";
  $("mode-label").textContent = localMode ? "局域网" : "中继";
  $("mode-switch").setAttribute("aria-label", `当前连接模式：${localMode ? "局域网直连" : "中继服务器"}，点击切换`);
  $("mode-switch").title = `当前：${localMode ? "局域网直连" : "中继服务器"}，点击切换`;
  optionalText("local-error", data.localError);
  text("server-address", data.server || "—");
  const service = data.serviceInfo;
  const serviceLabel = service ? (service.control ? "运行中" : "服务异常") : data.service;
  status($("service-status"), serviceLabel, service?.control ? "good" : data.serviceError ? "bad" : "");
  text("server-version", service?.version ? `v${service.version}` : "—");
  text("server-relay", service ? (service.relay ? "正常" : "不可用") : "—");
  text("server-uptime", service ? duration(service.uptimeSec) : "—");
  text("server-summary", data.localMode ? (data.configured ? "服务器配对已保留" : "尚未配置服务器") :
    service?.control ? `${duration(service.uptimeSec)} · v${service.version}` : serviceLabel);
  optionalText("server-error", data.serviceError);
  text("app-version", `Lanvia v${data.version}`);
  text("about-version", `v${data.version}`);
  $("autostart").checked = Boolean(data.autostart);
  if (changedIdentity && (document.activeElement !== $("server-input") || !$("server-input").value)) {
    $("server-input").value = data.server || "";
  }
  if (changedIdentity || page !== "settings") $("ssh-port").value = data.sshPort || 22;
  if (changedIdentity && page === "device") {
    page = "overview";
    selectedKey = undefined;
  }
  if (!data.configured && page === "relay") {
    page = "overview";
    selectedRelay = undefined;
  }
  renderPermissions(data);
  renderLocal(data);
  renderRelays();
  renderDevices();
  changeButtons();

  if (firstSnapshot) {
    firstSnapshot = false;
    if (data.permission === "required" && !document.querySelector("dialog[open]")) {
      $("permission-dialog").showModal();
    }
  }
}

function renderLocal(data) {
  const code = data.localPairCode || "点击生成配对码";
  text("local-pair-code", code);
  status($("local-status-pill"), data.localMode ? data.stateLabel : "待配对", data.state === "Running" && data.localMode ? "good" : "");
  $("activate-lan").hidden = !data.lanPaired || data.localMode;
  $("lan-switch-note").hidden = $("activate-lan").hidden || !data.configured;
  $("activate-server").hidden = !data.configured || !data.localMode;
  optionalText("lan-error", data.lanError);
  const listKey = JSON.stringify([data.localDevices || [], data.lanError || ""]);
  if (listKey === lastLocalList) return;
  lastLocalList = listKey;
  const list = $("local-device-list");
  const focusedID = list.contains(document.activeElement) ? document.activeElement.dataset.localId : undefined;
  list.replaceChildren(...(data.localDevices || []).map((device) => {
    const row = el("div", "", "local-device-row");
    const tile = el("span", "", "device-icon");
    tile.innerHTML = icon("devices", 17);
    const label = el("span", "", "local-device-label");
    label.append(el("strong", device.name || "Lanvia 设备"), el("code", `${device.address} · v${device.version || "—"}`));
    const online = el("span", "", "row-status");
    online.dataset.tone = "good";
    online.append(el("i"), el("span", "在线"));
    const button = el("button", device.codeReady ? (device.paired ? "重新配对" : "配对") :
      device.paired ? "已配对" : "等待配对码", "button");
    button.classList.toggle("primary", device.codeReady);
    button.type = "button";
    button.disabled = !device.codeReady;
    button.dataset.localId = device.id;
    button.dataset.localAddress = device.address;
    const actions = el("div", "", "local-device-actions");
    actions.append(button);
    if (device.paired) {
      const remove = el("button", "", "button icon-button");
      remove.type = "button";
      remove.dataset.localRemove = device.id;
      remove.dataset.localId = device.id;
      remove.setAttribute("aria-label", `删除 ${device.name || "局域网设备"}`);
      remove.title = "删除已配对设备";
      remove.innerHTML = icon("trash", 15);
      actions.append(remove);
    }
    row.append(tile, label, online, actions);
    return row;
  }));
  if (focusedID) [...list.querySelectorAll("[data-local-id]")]
    .find((button) => button.dataset.localId === focusedID)?.focus({ preventScroll: true });
  optionalText("local-device-empty", data.localDevices?.length || data.lanError ? "" :
    "尚未发现设备。请确认对方已打开 Lanvia，且在同一局域网。");
}

function refresh() {
  if (pending) return pending;
  pending = call("Snapshot").then(render).catch((error) => showNotice(errorMessage(error), "bad")).finally(() => {
    pending = null;
    changeButtons();
  });
  changeButtons();
  return pending;
}

async function update(request, success) {
  if (busy) return false;
  busy = true;
  changeButtons();
  try {
    await call("Apply", request);
    if (pending) await pending;
    await refresh();
    if (success) showNotice(success);
    return true;
  } catch (error) {
    if (["rename", "remove", "local-rename", "local-remove"].includes(request.action)) {
      optionalText("device-message", errorMessage(error));
    } else if (page === "settings") {
      optionalText("settings-error", errorMessage(error));
    } else {
      showNotice(errorMessage(error), "bad");
    }
    return false;
  } finally {
    busy = false;
    changeButtons();
  }
}

async function copy(value, message) {
  if (!value) return;
  try {
    await call("CopyText", value);
    showNotice(message);
  } catch (error) {
    showNotice(errorMessage(error), "bad");
  }
}

function rowKey(row) {
  return row.local ? "local" : String(row.lanId || row.id || row.address);
}

function deviceTone(row) {
  if (!row.online) return "idle";
  if (row.local) return "local";
  if (row.path === "通过 VPS" || row.path === "其他中继") return "relay";
  return "good";
}

function deviceButton(row) {
  const control = el("button", "", "device-row");
  const key = rowKey(row);
  control.type = "button";
  control.dataset.device = key;
  control.setAttribute("aria-pressed", String(page === "device" && key === selectedKey));
  const tone = deviceTone(row);
  const tile = el("span", "", "device-icon");
  tile.dataset.tone = tone;
  tile.innerHTML = icon(row.local ? "laptop" : "devices", 18);
  const label = el("span", "", "device-label");
  label.append(el("strong", row.name), el("code", row.address || "—"));
  const connection = el("span", "", "row-status");
  connection.dataset.tone = tone;
  connection.append(el("i"), el("span", row.local ? "本机" : row.online && row.path !== "待测量" && row.path !== "离线" ? row.path : row.state));
  control.append(tile, label, connection);
  return control;
}

function relayServers() {
  if (!snapshot?.server) return [];
  return [{
    id: snapshot.server,
    address: snapshot.server,
    name: new URL(snapshot.server).hostname,
    online: Boolean(snapshot.serviceInfo?.control && !snapshot.serviceError),
  }];
}

function relayButton(row) {
  const control = el("button", "", "relay-row");
  control.type = "button";
  control.dataset.relay = row.id;
  control.setAttribute("aria-pressed", String(page === "relay" && selectedRelay === row.id));
  const tile = el("span", "", "device-icon");
  tile.dataset.tone = row.online ? "relay" : "idle";
  tile.innerHTML = icon("server", 16);
  const label = el("span", "", "relay-label");
  label.append(el("strong", row.name), el("code", row.address));
  const connection = el("span", "", "row-status");
  connection.dataset.tone = row.online ? "relay" : "idle";
  connection.append(el("i"), el("span", snapshot.localMode ? "未使用" : row.online ? "在线" : "离线"));
  control.append(tile, label, connection);
  return control;
}

function renderRelays() {
  const rows = relayServers();
  const renderKey = JSON.stringify([page === "relay" ? selectedRelay : null, rows]);
  if (renderKey !== lastRelayList) {
    lastRelayList = renderKey;
    $("relay-list").replaceChildren(...rows.map(relayButton));
  }
  optionalText("relay-empty", rows.length ? "" : "尚未配置中继服务器");
}

function deviceRows() {
  const rows = (snapshot?.rows || []).map((row) => row.local ? {
    ...row, reportedOnline: row.online, online: snapshot.state === "Running", state: snapshot.stateLabel,
  } : row);
  if (snapshot && !rows.some((row) => row.local)) {
    rows.unshift({
      local: true, online: snapshot.state === "Running", name: "本机",
      address: (snapshot.ips || []).join("  "), port: String(snapshot.sshPort), version: snapshot.version,
      lastSeen: "—", state: snapshot.stateLabel, path: "—", latency: "—",
    });
  }
  return rows;
}

function topologyData(rows) {
  const local = rows.find((row) => row.local);
  const devices = rows.map((row) => ({
    id: rowKey(row), name: row.name, online: row.online, status: row.state,
    ips: (row.address || "").split(/\s+/).filter(Boolean),
    links: row.topologyLinks || [],
  }));
  // An older Linux background agent supplies only the measured local paths.
  if (local && !devices.some((device) => device.links.length)) {
    const source = devices.find((device) => device.id === rowKey(local));
    for (const [index, row] of rows.entries()) {
      const path = { "直连": "direct", "通过 VPS": "vps" }[row.path];
      const target = devices[index].ips[0];
      if (row.local || !row.online || !target || !path) continue;
      const measurement = /^(\d+) ms$/.exec(row.latency);
      source.links.push({ target, path, latencyMs: measurement ? Number(measurement[1]) : null });
    }
  }
  return networkGraph(devices, local ? rowKey(local) : "");
}

function renderDevices() {
  const rows = deviceRows();
  selectedRow = rows.find((row) => rowKey(row) === selectedKey);
  if (page === "device" && !selectedRow) {
    page = "overview";
    selectedKey = undefined;
  }
  const matching = rows.filter((row) => {
    if (deviceFilter !== "all" && row.online !== (deviceFilter === "online")) return false;
    return true;
  });
  optionalText("device-empty", matching.length ? "" : rows.length ? "没有匹配的设备" :
    snapshot?.serviceError ? "暂时无法读取设备" : snapshot?.configured ? "暂无设备" : "等待设备配对");
  const renderKey = JSON.stringify([page === "device" ? selectedKey : null, matching]);
  if (renderKey !== lastList) {
    lastList = renderKey;
    const list = $("device-list");
    const focusedKey = list.contains(document.activeElement) ? document.activeElement.dataset.device : undefined;
    list.replaceChildren(...matching.map(deviceButton));
    if (focusedKey) [...list.children].find((node) => node.dataset.device === focusedKey)?.focus({ preventScroll: true });
  }

  $("overview").hidden = page !== "overview";
  $("detail").hidden = page !== "device";
  $("settings-page").hidden = page !== "settings";
  $("server-page").hidden = page !== "server";
  $("relay-page").hidden = page !== "relay";
  $("about-page").hidden = page !== "about";
  $("local-page").hidden = page !== "local";
  for (const [id, target] of [["show-overview", "overview"], ["show-pairing", "settings"], ["show-about", "about"], ["show-server", "server"], ["show-local", "local"], ["toggle-relays", "relay"]]) {
    if (page === target) $(id).setAttribute("aria-current", "page");
    else $(id).removeAttribute("aria-current");
  }
  const hasLocalDevice = rows.some((row) => row.local);
  const topologyPage = ["overview", "device"].includes(page) || (page === "relay" && !snapshot?.localMode);
  $("network-topology").hidden = !topologyPage || !snapshot || !hasLocalDevice;
  const noDevices = page === "overview" && !rows.length;
  $("detail-empty").hidden = !noDevices;
  text("detail-empty-message", !snapshot ? "正在读取设备…" : snapshot.serviceError ? "暂时无法读取设备" :
    snapshot.configured ? "暂无设备" : "配对后可查看网络设备");

  if (!$("network-topology").hidden) {
    const graph = topologyData(rows);
    text("online-count", graph.online);
    text("total-count", `/ ${rows.length} 台`);
    text("direct-count", graph.direct);
    text("relay-count", graph.relay);
    text("minimum-latency", graph.minimum ?? "—");
    $("latency-unit").hidden = graph.minimum === null;
    const server = !snapshot.localMode && snapshot.state === "Running" && snapshot.serviceInfo?.control ? {
      name: page === "relay" ? (relayServers()[0]?.name || "中继服务器") : "Lanvia VPS",
      ips: snapshot.server ? [snapshot.server.replace(/^https?:\/\//, "")] : [],
      online: true,
      status: "在线",
    } : null;
    drawTopology(graph, server, page === "device" ? selectedKey : "");
  }
  if (page === "device") {
    const detailKey = JSON.stringify([snapshot.state, selectedRow]);
    if (detailKey !== lastDetail) {
      lastDetail = detailKey;
      renderDetail(selectedRow);
    }
  }
  if (page === "relay") {
    const relay = relayServers().find((item) => item.id === selectedRelay) || relayServers()[0];
    if (relay) {
      selectedRelay = relay.id;
      const service = snapshot.serviceInfo;
      text("relay-title", relay.name);
      text("relay-address", relay.address);
      status($("relay-status"), snapshot.localMode ? "未使用" : relay.online ? "在线" :
        snapshot.serviceError ? "不可用" : "离线", snapshot.localMode ? "" : relay.online ? "good" : "bad");
      text("relay-version", service?.version ? `v${service.version}` : "—");
      text("relay-control", service?.control ? "正常" : "不可用");
      text("relay-uptime", service ? duration(service.uptimeSec) : "—");
      optionalText("relay-error", snapshot.serviceError);
    }
  }
}

function showPage(next) {
  if (page === "settings" && next !== page) {
    $("pair-code").value = "";
    optionalText("settings-error", "");
  }
  const changed = page !== next;
  page = next;
  if (changed && next === "settings") $("ssh-port").value = snapshot?.sshPort || 22;
  renderDevices();
  if (changed) document.querySelector("main").scrollTop = 0;
}

function selectDevice(key) {
  selectedKey = key;
  showPage("device");
}

function selectRelay(key) {
  selectedRelay = key;
  showPage("relay");
}

function routeNode(name, glyph) {
  const node = el("span", "", "route-node");
  node.innerHTML = icon(glyph, 16);
  node.append(el("span", name));
  return node;
}

function renderDetail(row) {
  const tone = deviceTone(row);
  $("detail-icon").dataset.tone = tone;
  $("detail-icon").innerHTML = icon(row.local ? "laptop" : "devices", 24);
  text("detail-title", row.name);
  $("detail-local").hidden = !row.local || row.name === "本机";
  status($("detail-status"), row.state, row.online ? "good" : "");
  text("detail-ip", row.address || "—");
  text("detail-port", row.port);
  text("detail-version", row.version === "—" ? "—" : `v${row.version}`);
  text("detail-last-seen", row.lastSeen);
  $("copy-ip").disabled = !row.address;

  const direct = row.online && ["直连", "局域网直连"].includes(row.path);
  const relay = row.online && (row.path === "通过 VPS" || row.path === "其他中继");
  const measured = !row.local && snapshot.state === "Running" && (direct || relay);
  status($("detail-path"), row.local ? "本机" : !row.online ? "离线" :
    snapshot.state !== "Running" ? "本机未连接" : row.path, measured ? direct ? "good" : "relay" : "");
  optionalText("detail-latency", measured && row.latency !== "—" ? row.latency : "");
  const route = $("route-map");
  route.replaceChildren();
  if (measured) {
    route.append(routeNode("本机", "laptop"), el("i"));
    if (relay) route.append(routeNode(row.path === "通过 VPS" ? "VPS" : "中继", "server"), el("i"));
    route.append(routeNode(row.name, "devices"));
  } else {
    route.textContent = row.local ? `本机 · ${row.state}` : !row.online ? "此设备当前离线" :
      snapshot.state !== "Running" ? "本机未连接" : "等待测量连接路径";
  }
  const links = $("detail-links");
  if (links.dataset.device !== rowKey(row)) links.open = false;
  links.dataset.device = rowKey(row);
  links.hidden = !row.links;
  text("links-list", row.links || "");

  const ip = row.address.trim().split(/\s+/)[0];
  const port = Number(row.port);
  const ssh = ip && Number.isInteger(port) && port > 0 && port <= 65535 ?
    `ssh ${port === 22 ? "" : `-p ${port} `}user@${ip}` : "";
  text("ssh-command", ssh);
  $("ssh-box").hidden = !ssh;
  $("rename-device").hidden = !row.lanId && (!row.id || !row.revision);
  $("remove-device").hidden = $("rename-device").hidden || (row.reportedOnline ?? row.online);
}

function editDevice(action, row) {
  deviceEditor = { action, row };
  const rename = action === "rename";
  const confirm = !rename && !row.lanId;
  text("device-dialog-title", rename ? "修改设备名称" : "删除离线设备");
  text("selected-device", rename ? `${row.name} · ${row.address || "—"}` :
    `删除 ${row.name} 的记录后，该设备需要重新配对。`);
  $("rename-fields").hidden = !rename;
  $("device-name").required = rename;
  $("device-name").value = rename ? row.name : "";
  $("auth-fields").hidden = !confirm;
  $("admin-name").required = confirm;
  $("admin-password").required = confirm;
  $("admin-name").value = confirm ? "admin" : "";
  $("admin-password").value = "";
  $("device-submit").classList.toggle("danger", !rename);
  text("device-submit", rename ? "保存名称" : "删除设备");
  optionalText("device-message", "");
  $("device-dialog").showModal();
  if (rename) $("device-name").select();
}

for (const control of document.querySelectorAll("[data-close]")) {
  control.addEventListener("click", () => control.closest("dialog").close());
}
for (const control of document.querySelectorAll("[data-open-permission]")) {
  control.addEventListener("click", () => {
    if (snapshot && !$("permission-dialog").open) $("permission-dialog").showModal();
  });
}
for (const control of document.querySelectorAll("[data-filter]")) {
  control.addEventListener("click", () => {
    deviceFilter = control.dataset.filter;
    document.querySelectorAll("[data-filter]").forEach((item) =>
      item.setAttribute("aria-pressed", String(item === control)));
    renderDevices();
  });
}
$("refresh").addEventListener("click", refresh);
$("device-list").addEventListener("click", (event) => {
  const control = event.target.closest("[data-device]");
  if (!control) return;
  selectDevice(control.dataset.device);
});
$("relay-list").addEventListener("click", (event) => {
  const control = event.target.closest("[data-relay]");
  if (control) selectRelay(control.dataset.relay);
});
$("copy-ip").addEventListener("click", () => copy(selectedRow?.address.trim().split(/\s+/)[0], "已复制固定 IP"));
$("copy-ssh").addEventListener("click", () => copy($("ssh-command").textContent, "已复制 SSH 命令"));
$("rename-device").addEventListener("click", () => editDevice("rename", selectedRow));
$("remove-device").addEventListener("click", () => editDevice("remove", selectedRow));
$("show-overview").addEventListener("click", () => showPage("overview"));
$("show-server").addEventListener("click", () => showPage("server"));
$("show-pairing").addEventListener("click", () => showPage("settings"));
$("show-about").addEventListener("click", () => showPage("about"));
$("show-local").addEventListener("click", () => {
  showPage("local");
  refresh();
});
$("activate-lan").addEventListener("click", async () => {
  if (await update({ action: "local-connect" }, "正在连接局域网设备")) showPage("overview");
});
$("activate-server").addEventListener("click", async () => {
  if (await update({ action: "server-connect" }, "正在连接服务器")) showPage("overview");
});
$("mode-switch").addEventListener("click", async () => {
  if (!snapshot || busy) return;
  if (snapshot.localMode) {
    if (!snapshot.configured) {
      showPage("settings");
      return;
    }
    if (await update({ action: "server-connect" }, "正在切换到中继服务器")) showPage("overview");
    return;
  }
  if (!snapshot.lanPaired) {
    showPage("local");
    return;
  }
  if (await update({ action: "local-connect" }, "正在切换到局域网直连")) showPage("overview");
});
$("settings").addEventListener("click", () => showPage("settings"));
$("toggle-devices").addEventListener("click", () => {
  const inventory = $("device-inventory");
  inventory.hidden = !inventory.hidden;
  $("toggle-devices").setAttribute("aria-expanded", String(!inventory.hidden));
});
$("toggle-relays").addEventListener("click", () => {
  const inventory = $("relay-inventory");
  inventory.hidden = !inventory.hidden;
  $("toggle-relays").setAttribute("aria-expanded", String(!inventory.hidden));
});
$("generate-local-code").addEventListener("click", async () => {
  if (await update({ action: "local-code" }, "局域网配对码已生成")) showPage("local");
});
$("copy-local-code").addEventListener("click", () => copy(snapshot?.localPairCode, "已复制局域网配对码"));
$("local-device-list").addEventListener("click", (event) => {
  const remove = event.target.closest("[data-local-remove]");
  if (remove && !busy) {
    update({ action: "local-remove", localId: remove.dataset.localRemove }, "局域网设备已删除");
    return;
  }
  const button = event.target.closest("[data-local-address]");
  if (!button || button.disabled || busy) return;
  localPairTarget = {
    name: button.closest(".local-device-row")?.querySelector("strong")?.textContent || "局域网设备",
    address: button.dataset.localAddress,
    id: button.dataset.localId,
  };
  text("local-pair-device", `${localPairTarget.name} · ${localPairTarget.address}`);
  $("local-code-input").value = "";
  optionalText("local-pair-message", "");
  $("local-pair-dialog").showModal();
  $("local-code-input").focus();
});
$("local-paste").addEventListener("click", async () => {
  try {
    $("local-code-input").value = (await call("ReadClipboard")).trim();
    $("local-code-input").focus();
  } catch (error) {
    optionalText("local-pair-message", errorMessage(error));
  }
});
$("local-pair-dialog").addEventListener("close", () => {
  $("local-code-input").value = "";
  localPairTarget = undefined;
});
$("local-pair-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!localPairTarget || busy) return;
  if (snapshot?.permission) {
    optionalText("local-pair-message", "请先完成网络权限引导。");
    return;
  }
  optionalText("local-pair-message", "");
  busy = true;
  changeButtons();
  try {
    await call("Apply", {
      action: "local-pair", localAddress: localPairTarget.address,
      localId: localPairTarget.id, localCode: $("local-code-input").value.trim(),
    });
    $("local-pair-dialog").close();
    if (pending) await pending;
    await refresh();
    showPage("overview");
    showNotice("局域网设备已配对");
  } catch (error) {
    optionalText("local-pair-message", errorMessage(error));
  } finally {
    busy = false;
    changeButtons();
  }
});
$("connect").addEventListener("click", () => {
  if (snapshot?.permission && snapshot.platform !== "darwin") {
    $("permission-dialog").showModal();
  } else if (snapshot?.localMode && !snapshot.lanPaired) {
    showPage("local");
  } else if (!(snapshot?.configured || snapshot?.localMode) || snapshot.state === "NeedsLogin") {
    showPage("settings");
    $("pair-code").focus();
  } else {
    const connect = !isConnected(snapshot.state);
    update({ action: connect ? "connect" : "disconnect" }, connect ? "正在连接" : "已断开");
  }
});
$("pair-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  optionalText("settings-error", "");
  const success = await update({
    action: "join", server: $("server-input").value.trim(), key: $("pair-code").value.trim(),
    sshPort: Number($("ssh-port").value),
  }, "已保存配对，正在连接");
  if (success && page === "settings") showPage("overview");
});
$("save-port").addEventListener("click", async () => {
  if (!$("ssh-port").reportValidity()) return;
  optionalText("settings-error", "");
  if (await update({ action: "ssh-port", sshPort: Number($("ssh-port").value) }, "SSH 端口已保存")) {
    if (page === "settings") showPage("overview");
  }
});
$("autostart").addEventListener("change", async () => {
  const enabled = $("autostart").checked;
  if (!(await update({ action: "autostart", enabled }, enabled ? "已开启开机自启动" : "已关闭开机自启动"))) {
    $("autostart").checked = Boolean(snapshot?.autostart);
  }
});
$("paste").addEventListener("click", async () => {
  try {
    $("pair-code").value = (await call("ReadClipboard")).trim();
    $("pair-code").focus();
  } catch (error) {
    optionalText("settings-error", errorMessage(error));
  }
});
$("permission-settings").addEventListener("click", async () => {
  try {
    await call("OpenNetworkSettings");
  } catch (error) {
    optionalText("permission-message", errorMessage(error));
  }
});
$("authorize").addEventListener("click", async () => {
  authorizing = true;
  renderPermissions(snapshot);
  try {
    const result = await call("Authorize");
    if (result === "relaunch") {
      await call("Quit");
      return;
    }
    authorizationMessage = result || "";
  } catch (error) {
    optionalText("permission-message", errorMessage(error));
    $("authorize").disabled = false;
    text("authorize", "继续授权");
    return;
  } finally {
    authorizing = false;
  }
  await refresh();
});
$("device-dialog").addEventListener("close", () => { $("admin-password").value = ""; });
$("device-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const { action, row } = deviceEditor;
  optionalText("device-message", "");
  const success = await update({
    action: row.lanId ? `local-${action}` : action, localId: row.lanId,
    deviceId: row.id, revision: row.revision, name: $("device-name").value.trim(),
    username: $("admin-name").value, password: $("admin-password").value,
  }, action === "rename" ? "设备名称已保存" : "已删除设备记录");
  if (success) $("device-dialog").close();
});
$("remove-relay").addEventListener("click", () => {
  if (snapshot?.configured) $("relay-dialog").showModal();
});
$("confirm-remove-relay").addEventListener("click", async () => {
  if (await update({ action: "remove-relay" }, "中继服务器已删除")) {
    $("relay-dialog").close();
    showPage("overview");
  }
});
async function checkForUpdates() {
  if (checkingUpdates) return;
  checkingUpdates = true;
  changeButtons();
  text("update-status", "正在检查最新版本…");
  $("open-release").hidden = true;
  try {
    const response = await fetch("https://api.github.com/repos/chenyuntaot/Lanvia/releases/latest", {
      headers: { Accept: "application/vnd.github+json" },
    });
    if (!response.ok) throw new Error(`GitHub 返回 ${response.status}`);
    const release = await response.json();
    const latest = release.tag_name || "";
    const current = `v${snapshot.version}`;
    if (!latest) throw new Error("没有可用的正式版本");
    if (compareVersions(latest, current) > 0) {
      $("open-release").href = release.html_url || "https://github.com/chenyuntaot/Lanvia/releases/latest";
      text("update-status", `发现新版本 ${latest}，当前版本为 ${current}`);
      $("open-release").hidden = false;
    } else {
      text("update-status", `当前已是最新版本 ${current}`);
    }
  } catch (error) {
    text("update-status", `检查更新失败：${errorMessage(error)}`);
  } finally {
    checkingUpdates = false;
    changeButtons();
  }
}
$("check-updates").addEventListener("click", checkForUpdates);
for (const link of [$("open-github"), $("open-release")]) {
  link.addEventListener("click", async (event) => {
    event.preventDefault();
    const url = link.href;
    if (!url) return;
    try {
      await Browser.OpenURL(url);
    } catch (error) {
      showNotice(`无法打开链接：${errorMessage(error)}`, "bad");
    }
  });
}
$("quit").addEventListener("click", () => $("quit-dialog").showModal());
$("confirm-quit").addEventListener("click", () => call("Quit"));
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) refresh();
});
refresh();
setInterval(() => {
  if (!document.hidden && !busy) refresh();
}, 5000);
