const root = document.querySelector("#prototype");
const switcher = document.querySelector("#prototype-switcher");
const toast = document.querySelector("#toast");

const devices = [
  { id: "mac", name: "Studio Mac", os: "macOS", ip: "100.72.0.2", path: "direct", latency: 12, version: "0.5.4", seen: "当前在线", color: "", icon: "laptop", current: true },
  { id: "windows", name: "Dev Workstation", os: "Windows", ip: "100.72.0.3", path: "relay", latency: 38, version: "0.5.4", seen: "当前在线", color: "blue", icon: "desktop" },
  { id: "linux", name: "Home Lab", os: "Linux", ip: "100.72.0.4", path: "direct", latency: 8, version: "0.5.4", seen: "当前在线", color: "green", icon: "server" },
  { id: "office", name: "Office Laptop", os: "Windows", ip: "100.72.0.5", path: "offline", latency: null, version: "0.5.1", seen: "12 月 18 日 21:36", color: "gray", icon: "laptop" }
];

const paths = {
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  devices: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8m-4-4v4"/>',
  laptop: '<rect x="4" y="4" width="16" height="12" rx="2"/><path d="m4 16-2 3h20l-2-3"/>',
  desktop: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8m-4-4v4"/>',
  server: '<rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.1M7 17.5h.1M13 6.5h4m-4 11h4"/>',
  refresh: '<path d="M20 7v5h-5M4 17v-5h5"/><path d="M6 8a7 7 0 0 1 11-2l3 6M4 12l3 6a7 7 0 0 0 11-2"/>',
  serverSmall: '<rect x="3" y="4" width="18" height="6" rx="2"/><rect x="3" y="14" width="18" height="6" rx="2"/><path d="M7 7h.1M7 17h.1"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M12 2v3m0 14v3M2 12h3m14 0h3"/>',
};
function icon(name, size = 17) {
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths[name] || paths.devices}</svg>`;
}
function safe(value) {
  return String(value).replace(/[&<>"']/g, char => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[char]));
}
function statusLabel(path) { return { direct: "直连", relay: "VPS 中继", offline: "离线" }[path]; }
function statusPill(path) { return `<span class="status-pill ${path}"><i class="status-dot"></i>${statusLabel(path)}</span>`; }
function mark(device, size = 17) { return `<span class="device-mark ${device.color}">${icon(device.icon, size)}</span>`; }

let view = new URLSearchParams(location.search).get("view") === "admin" ? "admin" : "client";
let selected = "mac";
let scale = 1;
let clientPage = "overview";
let devicesExpanded = true;

function deviceRows() {
  return devices.map(device => `<button class="device-row ${device.id === selected ? "selected" : ""} ${device.path} ${device.current ? "current" : ""}" data-device="${device.id}" type="button">
    ${mark(device)}<span class="device-label"><strong>${safe(device.name)}${device.current ? " · 本机" : ""}</strong><small class="mono">${device.ip}</small></span>
    <span class="device-route ${device.path}"><i></i>${device.path === "offline" ? "离线" : `${device.latency} ms`}</span>
  </button>`).join("");
}

function svgNode(device, x, y, width = 170) {
  const selectedClass = device.id === selected ? " selected" : "";
  const offlineClass = device.path === "offline" ? " offline" : "";
  const currentClass = device.current ? " current" : "";
  const selectedRing = device.id === selected ? `<rect class="selection-ring" x="-10" y="-10" width="${width + 20}" height="96" rx="23"/>` : "";
  const nodeStatus = device.path === "offline" ? "离线" : device.path === "relay" ? "VPS 中继" : `直连 · ${device.latency} ms`;
  return `<g class="node ${device.path}${selectedClass}${offlineClass}${currentClass}" data-device="${device.id}" transform="translate(${x} ${y})">
    ${device.current ? `<rect class="current-ring" x="-6" y="-6" width="${width + 12}" height="88" rx="20"/>` : ""}
    ${selectedRing}
    <rect x="0" y="0" width="${width}" height="76" rx="15"/>
    ${device.current ? `<rect class="current-badge-bg" x="${width - 64}" y="-12" width="58" height="20" rx="7"/><text class="current-badge" x="${width - 35}" y="2" text-anchor="middle">当前机器</text>` : ""}
    <g class="node-icon" transform="translate(14 18)">${paths[device.icon] || paths.devices}</g>
    <text class="node-name" x="48" y="29">${safe(device.name)}</text>
    <text class="node-ip" x="48" y="46">${device.ip}</text>
    <text class="node-status" x="48" y="63">${nodeStatus}</text>
  </g>`;
}

function topologySvg() {
  const transform = `translate(0 0) scale(${scale})`;
  const windowsSelected = selected === "windows" ? " route-active" : "";
  const linuxSelected = selected === "linux" ? " route-active" : "";
  return `<svg class="topology-map" viewBox="0 0 820 420" role="img" aria-label="Lanvia 网络拓扑图">
    <g transform="${transform}">
      <path class="edge relay${windowsSelected}" d="M410 174 C350 143 278 119 220 108"/>
      <path class="edge relay${windowsSelected}" d="M490 174 C542 142 578 119 600 108"/>
      <path class="edge relay" d="M370 250 C304 276 259 302 220 320"/>
      <path class="edge offline" d="M450 250 C515 276 566 302 600 320"/>
      <path class="edge direct${linuxSelected}" d="M135 146 C101 190 101 239 135 282"/>
      <g class="edge-label" transform="translate(72 199)"><text class="low" x="27" y="16" text-anchor="middle">8 ms</text></g>
      <g class="edge-label" transform="translate(290 123)"><text class="low" x="29" y="16" text-anchor="middle">12 ms</text></g>
      <g class="edge-label" transform="translate(538 123)"><text class="high" x="29" y="16" text-anchor="middle">38 ms</text></g>
      <g class="edge-label" transform="translate(280 288)"><text class="medium" x="29" y="16" text-anchor="middle">18 ms</text></g>
      <g class="node server-node" data-device="server" transform="translate(330 174)">
        <rect x="0" y="0" width="160" height="76" rx="16"/>
        <g class="node-icon" transform="translate(15 19)">${paths.server}</g>
        <text class="node-name" x="49" y="29">Lanvia VPS</text>
        <text class="node-ip" x="49" y="46">lanvia.example.com</text>
        <text class="node-status" x="49" y="63">服务正常 · v0.5.4</text>
      </g>
      ${svgNode(devices[0], 50, 70)}
      ${svgNode(devices[1], 600, 70)}
      ${svgNode(devices[2], 50, 282)}
      ${svgNode(devices[3], 600, 282)}
    </g>
  </svg>`;
}

function selectedDevice() { return devices.find(device => device.id === selected) || devices[0]; }
function topologyCanvas() {
  return `<div class="map-area">
    ${topologySvg()}
    <div class="map-zoom">
      <button type="button" data-action="zoom-in" aria-label="放大">+</button>
      <button type="button" data-action="zoom-out" aria-label="缩小">−</button>
    </div>
  </div>`;
}

function detailPanel() {
  const device = selectedDevice();
  const routeText = device.path === "relay" ? "本机 → Lanvia VPS → 目标设备" : device.path === "direct" ? "本机 ↔ 目标设备，设备间直连" : "设备当前没有可用连接";
  return `<aside class="detail-panel">
    <header>${mark(device, 18)}<div><h2>${safe(device.name)}</h2><p>${device.os} · ${device.id === "mac" ? "本机" : "已配对设备"}</p></div>${statusPill(device.path)}</header>
    <div class="detail-grid">
      <div class="detail-item"><span>固定 IP</span><strong class="mono">${device.ip}</strong></div>
      <div class="detail-item"><span>SSH 端口</span><strong class="mono">22</strong></div>
      <div class="detail-item"><span>客户端版本</span><strong class="mono">v${device.version}</strong></div>
      <div class="detail-item"><span>最后在线</span><strong>${device.seen}</strong></div>
    </div>
    <div class="route-summary"><h3>当前连接路径</h3><div class="route-line ${device.path}"><b></b><span>${routeText}</span><strong class="mono">${device.latency ? `${device.latency} ms` : "—"}</strong></div></div>
  </aside>`;
}

function clientSidebar() {
  return `<aside class="sidebar">
    <nav class="client-nav">
      <button class="client-nav-item ${clientPage === "overview" ? "active" : ""}" data-client-page="overview">${icon("grid", 16)}<span>总览</span></button>
      <button class="client-nav-item ${clientPage === "device" ? "active" : ""}" data-action="toggle-devices">${icon("devices", 16)}<span>网络设备</span><b class="nav-chevron">${devicesExpanded ? "⌄" : "›"}</b></button>
    </nav>
    ${devicesExpanded ? `<div class="device-list">${deviceRows()}</div>` : ""}
    <div class="sidebar-spacer"></div>
    <button class="client-nav-item ${clientPage === "pairing" ? "active" : ""}" data-client-page="pairing">${icon("plus", 16)}<span>配对设置</span></button>
    <button class="sidebar-server-button ${clientPage === "server" ? "active" : ""}" data-client-page="server">${mark({ color: "", icon: "server" }, 17)}<span><strong>服务器</strong><small>lanvia.example.com · v0.5.4</small></span><span class="status-pill">在线</span></button>
  </aside>`;
}

function clientShell(content) {
  return `<div class="prototype-shell">
    <header class="appbar"><div class="traffic"><i></i><i></i><i></i></div><div class="brand"><img src="../ui/lanvia-icon.png" alt="">Lanvia</div><div class="appbar-spacer"></div><span class="server-state"><i></i>服务器已连接</span><button class="icon-button" data-action="refresh" title="刷新状态">${icon("refresh")}</button><button class="icon-button" title="连接设置">${icon("settings")}</button></header>
    <div class="workspace">${clientSidebar()}<section class="content">${content}</section></div>
  </div>`;
}

function clientOverviewPage() {
  return `<header class="content-heading"><h1>连接概览</h1><div class="heading-actions"><button class="button primary" data-client-page="pairing">+ 配对设备</button></div></header>
    <div class="stats"><article class="stat accent"><span>在线设备</span><p><strong>3</strong><small>/ 4 台</small></p></article><article class="stat green"><span>直连链路</span><p><strong>2</strong><small>条</small></p></article><article class="stat"><span>VPS 中继</span><p><strong>1</strong><small>条</small></p></article><article class="stat"><span>最低延迟</span><p><strong>8</strong><small>ms</small></p></article></div>
    <div class="topology-card">${topologyCanvas()}</div>`;
}

function clientDevicePage() {
  const device = selectedDevice();
  return `<header class="content-heading"><h1>${safe(device.name)}</h1><div class="heading-actions"><button class="button" data-client-page="overview">返回总览</button></div></header>
    <div class="topology-card">${topologyCanvas()}${detailPanel()}</div>`;
}

function clientPairingPage() {
  return `<header class="content-heading"><div><h1>配对设置</h1><p>管理服务器地址和新设备的配对流程。</p></div></header><section class="simple-card"><div class="simple-card-head"><span class="device-mark">${icon("plus", 18)}</span><div><h2>添加新设备</h2><p>从管理后台复制配对码，然后在设备上完成连接。</p></div></div><div class="form-row"><label>服务器地址<input value="https://lanvia.example.com" readonly></label><button class="button primary">开始配对</button></div></section>`;
}

function clientServerPage() {
  return `<header class="content-heading"><div><h1>服务器</h1><p>查看 Lanvia 服务端的运行状态和网络信息。</p></div></header><section class="server-info-grid"><article class="simple-card"><div class="simple-card-head"><span class="device-mark">${icon("server", 18)}</span><div><h2>Lanvia VPS</h2><p>服务端运行正常</p></div><span class="status-pill">在线</span></div><dl class="server-info-list"><div><dt>服务器地址</dt><dd class="mono">lanvia.example.com</dd></div><div><dt>服务端版本</dt><dd class="mono">v0.5.4</dd></div><div><dt>运行时间</dt><dd>12 天 4 小时</dd></div><div><dt>中继状态</dt><dd>可用</dd></div></dl></article></section>`;
}

function clientView() {
  const pages = { overview: clientOverviewPage, device: clientDevicePage, pairing: clientPairingPage, server: clientServerPage };
  return clientShell(pages[clientPage]());
}

function adminView() {
  return `<div class="admin-shell">
    <aside class="admin-rail"><div class="brand"><img src="../ui/lanvia-icon.png" alt="">Lanvia</div><nav class="admin-nav"><button class="active">${icon("grid", 16)}概览</button><button>${icon("devices", 16)}设备管理</button><button>${icon("serverSmall", 16)}服务状态</button><button>${icon("settings", 16)}系统设置</button></nav><div class="admin-rail-bottom"><strong>Lanvia 服务端</strong><span>v0.5.4 · 运行正常</span></div></aside>
    <div class="admin-content"><header class="admin-topbar"><div class="admin-breadcrumb"><span>管理后台</span><b>/</b><strong>网络概览</strong></div><div class="admin-actions"><span class="server-state"><i></i>服务正常</span><button class="icon-button" data-action="refresh" title="刷新数据">${icon("refresh")}</button><button class="button">管理员</button></div></header>
      <section class="admin-page"><header class="admin-page-head"><h1>网络概览</h1><button class="button primary">+ 生成配对码</button></header>
        <section class="admin-topology">
          <header class="card-head"><h2>全网设备拓扑</h2><p>共 4 台设备 · 2 条直连 · 1 条 VPS 中继</p></header>
          ${topologyCanvas()}
        </section>
        <div class="admin-lower"><div class="admin-lower-main"><div class="admin-stats"><article class="admin-stat"><span>已配对设备</span><strong class="accent">4</strong></article><article class="admin-stat"><span>当前在线</span><strong class="green">3</strong></article><article class="admin-stat"><span>直连率</span><strong>66.7%</strong></article><article class="admin-stat"><span>服务端延迟</span><strong>18 ms</strong></article></div><section class="side-card"><header><h3>服务状态</h3><span>刚刚更新</span></header><div class="health-row"><i class="status-dot" style="color: var(--green)"></i><span>API 服务</span><strong class="green-text">正常</strong></div><div class="health-row"><i class="status-dot" style="color: var(--green)"></i><span>中继服务</span><strong class="green-text">可用</strong></div><div class="health-row"><i class="status-dot" style="color: var(--relay)"></i><span>在线连接</span><strong class="purple-text">3 台</strong></div></section></div><section class="side-card"><header><h3>设备状态</h3><span>全部设备</span></header>${devices.map(device => `<div class="side-device">${mark(device, 15)}<div><strong>${safe(device.name)}</strong><small class="mono">${device.ip}</small></div>${statusPill(device.path)}</div>`).join("")}</section></div>
      </section>
    </div>
  </div>`;
}

function draw() {
  document.title = `Lanvia · ${view === "admin" ? "管理后台拓扑" : "客户端拓扑"}`;
  root.innerHTML = view === "admin" ? adminView() : clientView();
  switcher.innerHTML = `<span class="draft-label">设计稿</span><button type="button" data-view="client" aria-pressed="${view === "client"}">客户端主页</button><button type="button" data-view="admin" aria-pressed="${view === "admin"}">管理后台主页</button>`;
}
function notify(message) {
  toast.textContent = message;
  toast.classList.add("visible");
  clearTimeout(notify.timer);
  notify.timer = setTimeout(() => toast.classList.remove("visible"), 1800);
}

switcher.addEventListener("click", event => {
  const button = event.target.closest("[data-view]");
  if (!button) return;
  view = button.dataset.view;
  if (view === "client") clientPage = "overview";
  const url = new URL(location.href);
  url.searchParams.set("view", view);
  history.replaceState(null, "", url);
  draw();
});
document.addEventListener("click", event => {
  const pageButton = event.target.closest("[data-client-page]");
  if (pageButton) {
    clientPage = pageButton.dataset.clientPage;
    draw();
    return;
  }
  const deviceButton = event.target.closest("[data-device]");
  if (deviceButton && deviceButton.dataset.device !== "server") {
    selected = deviceButton.dataset.device;
    clientPage = "device";
    draw();
    return;
  }
  const action = event.target.closest("[data-action]")?.dataset.action;
  if (!action) return;
  if (action === "toggle-devices") {
    devicesExpanded = !devicesExpanded;
    draw();
    return;
  }
  if (action === "zoom-in") scale = Math.min(1.18, scale + .06);
  if (action === "zoom-out") scale = Math.max(.88, scale - .06);
  if (action === "refresh") notify("设备状态已刷新");
  draw();
});
draw();
