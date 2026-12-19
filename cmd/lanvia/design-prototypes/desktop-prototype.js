// Disposable desktop design prototype. Three layouts selectable via ?variant=a|b|c.
const app = document.querySelector("#app");
const dialog = document.querySelector("#dialog");
const switcher = document.querySelector("#switcher");
const toast = document.querySelector("#toast");
const designs = { a: "雾蓝概览", b: "浅沙设备库", c: "夜色连接台" };
const initialDesign = document.documentElement.dataset.design;
const requestedDesign = new URLSearchParams(location.search).get("variant");
let variant = Object.hasOwn(designs, requestedDesign) ? requestedDesign : initialDesign;

const paths = {
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  devices: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8m-4-4v4"/>',
  laptop: '<rect x="4" y="4" width="16" height="12" rx="2"/><path d="m4 16-2 3h20l-2-3"/>',
  server: '<rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.1M7 17.5h.1M13 6.5h4m-4 11h4"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.6v.2a2 2 0 1 1-4 0V21a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9A1.7 1.7 0 0 0 3 14h-.2a2 2 0 1 1 0-4H3a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3A1.7 1.7 0 0 0 10 3v-.2a2 2 0 1 1 4 0V3a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9A1.7 1.7 0 0 0 21 10h.2a2 2 0 1 1 0 4H21a1.7 1.7 0 0 0-1.6 1Z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>',
  chevron: '<path d="m9 6 6 6-6 6"/>',
  search: '<circle cx="10.5" cy="10.5" r="5.5"/><path d="m15 15 4 4"/>',
  shield: '<path d="M12 3 4 6v5c0 5 3.5 8 8 10 4.5-2 8-5 8-10V6l-8-3Z"/><path d="m9 12 2 2 4-4"/>',
  bolt: '<path d="m13 2-9 12h7l-1 8 10-12h-7l1-8Z"/>',
  terminal: '<path d="m5 7 5 5-5 5m8 0h6"/>',
  edit: '<path d="m15 5 4 4M4 20l4-.5L20 7a2.8 2.8 0 0 0-4-4L4.5 15Z"/>',
  close: '<path d="m6 6 12 12M18 6 6 18"/>',
  refresh: '<path d="M20 7v5h-5M4 17v-5h5"/><path d="M6 8a7 7 0 0 1 11-2l3 6M4 12l3 6a7 7 0 0 0 11-2"/>'
};
function icon(name, size = 18) {
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths[name]}</svg>`;
}

const devices = [
  { id: "local", name: "Studio Mac", os: "macOS", icon: "laptop", color: "iris", ip: "100.72.0.2", port: 22, status: "local", version: "0.5.0", seen: "当前在线" },
  { id: "work", name: "Dev Workstation", os: "Windows", icon: "devices", color: "blue", ip: "100.72.0.3", port: 22, status: "direct", latency: 18, version: "0.5.0", seen: "当前在线" },
  { id: "lab", name: "Home Lab", os: "Linux", icon: "server", color: "mint", ip: "100.72.0.4", port: 2222, status: "relay", latency: 86, version: "0.5.0", seen: "当前在线" },
  { id: "old", name: "Travel Laptop", os: "Windows", icon: "laptop", color: "neutral", ip: "100.72.0.5", port: 22, status: "offline", version: "0.4.5", seen: "昨天 21:36" }
];
const labels = { local: "本机", direct: "直连", relay: "VPS 中继", offline: "离线" };
let selected = "work";
let filter = "all";
let query = "";
let toastTimer;

function safe(value) {
  const replacements = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
  return String(value).replace(/[&<>"']/g, (char) => replacements[char]);
}
function chip(status, label = labels[status]) {
  return `<span class="chip ${status}"><i></i>${label}</span>`;
}
function tile(device, extra = "") {
  return `<span class="device-icon ${device.color} ${extra}">${icon(device.icon, 21)}</span>`;
}
function command(device) {
  const port = device.port === 22 ? "" : `-p ${device.port} `;
  return `ssh ${port}user@${device.ip}`;
}
function copyButton(value, label) {
  return `<button type="button" class="button icon-button" data-copy="${safe(value)}" title="${safe(label)}" aria-label="${safe(label)}">${icon("copy", 15)}</button>`;
}
function brand() {
  return '<div class="brand"><img src="../ui/lanvia-icon.png" width="34" height="34" alt=""><strong>Lanvia</strong></div>';
}
function trafficLights() {
  return '<div class="traffic-lights" aria-hidden="true"><i></i><i></i><i></i></div>';
}
function pairButton() {
  return `<button class="button primary" type="button" data-action="pair">${icon("plus", 16)} 配对设备</button>`;
}
function settingsButton() {
  return `<button class="button icon-button" type="button" data-action="settings" title="连接设置" aria-label="连接设置">${icon("settings", 17)}</button>`;
}
function health() {
  return chip("direct", "服务正常");
}
function onlineCount() {
  return devices.filter((device) => device.status !== "offline").length;
}
function matchingDevices() {
  const search = query.trim().toLowerCase();
  return devices.filter((device) => {
    const matchesFilter = filter === "all" || (filter === "online" && device.status !== "offline") || device.status === filter;
    return matchesFilter && `${device.name} ${device.os} ${device.ip}`.toLowerCase().includes(search);
  });
}
function searchField() {
  return `<label class="search">${icon("search", 16)}<input type="search" placeholder="搜索设备或 IP" aria-label="搜索设备或 IP" value="${safe(query)}"></label>`;
}
function filterButtons() {
  const options = { all: "全部", online: "在线", offline: "离线" };
  return `<div class="segments" role="group" aria-label="设备状态">${Object.entries(options).map(([value, label]) =>
    `<button type="button" data-filter="${value}" aria-pressed="${filter === value}">${label}</button>`
  ).join("")}</div>`;
}

function lightOverview() {
  return `
    <div class="window overview-window">
      <aside class="a-rail">
        ${trafficLights()}
        ${brand()}
        <nav aria-label="主导航">
          <button type="button" aria-current="page" data-action="overview">${icon("grid")}<span>网络概览</span></button>
          <button type="button" data-action="devices">${icon("devices")}<span>网络设备</span></button>
          <button type="button" data-action="settings">${icon("settings")}<span>连接设置</span></button>
        </nav>
        <div class="a-rail-bottom">
          <button class="rail-permission" type="button" data-action="permission">${icon("shield", 17)}<span>网络权限</span></button>
          <div class="a-version"><i></i><span>Lanvia v0.5.0</span></div>
        </div>
      </aside>
      <div class="a-content">
        <header class="a-heading">
          <div><h1>网络概览</h1><p>查看本机地址、服务器状态与设备连接。</p></div>
          ${pairButton()}
        </header>
        <div class="a-summary">
          <section class="local-hero">
            <div class="orbit" aria-hidden="true"><i></i><i></i><i></i><b></b><b></b><b></b></div>
            <div class="hero-caption"><span class="hero-icon">${icon("laptop", 18)}</span><span>本机连接</span>${chip("direct", "已连接")}</div>
            <div class="hero-address"><span>固定 IP</span><strong class="mono">100.72.0.2</strong></div>
            <div class="hero-footer"><span>SSH <b class="mono">22</b></span><button type="button" class="button" data-copy="100.72.0.2">${icon("copy", 15)} 复制 IP</button></div>
          </section>
          <section class="a-server panel">
            <header><span class="device-icon blue">${icon("server", 20)}</span><div><h2>服务器</h2><span>lanvia.example.com</span></div>${health()}</header>
            <dl class="server-metrics"><div><dt>运行时长</dt><dd>12 天 4 小时</dd></div><div><dt>服务端</dt><dd class="mono">v0.5.0</dd></div><div><dt>中继</dt><dd>可用</dd></div></dl>
          </section>
        </div>
        <section class="a-devices panel">
          <header class="section-header"><div><h2>网络设备</h2><p data-count></p></div>${searchField()}</header>
          <div class="table-wrap">
            <table><thead><tr><th scope="col">设备</th><th scope="col">固定 IP / SSH</th><th scope="col">连接 / 延迟</th><th scope="col">客户端 / 最后在线</th><th scope="col"><span class="sr-only">详情</span></th></tr></thead>
            <tbody id="results"></tbody></table>
          </div>
        </section>
      </div>
    </div>`;
}

function deviceGallery() {
  return `
    <div class="window gallery-window">
      <header class="b-header">${trafficLights()}${brand()}
        <nav aria-label="主导航"><button type="button" aria-current="page" data-action="devices">${icon("devices", 17)}设备</button><button type="button" data-action="service">${icon("server", 17)}服务器</button></nav>
        <div class="b-actions">${settingsButton()} ${pairButton()}</div>
      </header>
      <div class="b-content">
        <header class="b-heading"><div><h1>我的设备</h1><p data-count></p></div><div class="b-search">${filterButtons()} ${searchField()}</div></header>
        <div class="b-gallery" id="results"></div>
        <button class="b-statusbar" type="button" data-action="service">
          <span class="b-server-icon">${icon("server", 18)}</span>
          <span class="b-service-name"><strong>服务器</strong><span>lanvia.example.com</span></span>
          <span class="b-meta">${health()}<span>已运行 12 天 4 小时</span><span>中继可用</span><code>v0.5.0</code></span>
          ${icon("chevron", 16)}
        </button>
      </div>
    </div>`;
}

function connectConsole() {
  return `
    <div class="window console-window">
      <header class="c-header">${trafficLights()}${brand()}<div class="c-actions">${health()}${settingsButton()}${pairButton()}</div></header>
      <div class="c-body">
        <aside class="c-inventory">
          <div class="c-list-header"><div><h1>网络设备</h1><p data-count></p></div></div>
          <div class="c-controls">${searchField()}${filterButtons()}</div>
          <div id="results" class="c-list"></div>
          <button type="button" class="c-server" data-action="service"><span class="device-icon iris">${icon("server", 18)}</span><span><strong>服务器</strong><small>12 天 4 小时 · v0.5.0</small></span>${icon("chevron", 15)}</button>
        </aside>
        <div id="detail" class="c-detail"></div>
      </div>
    </div>`;
}

function tableRow(device) {
  return `<tr>
    <td><button type="button" class="device-title" data-device="${device.id}">${tile(device)}<span><strong>${safe(device.name)}</strong><small>${device.os}${device.id === "local" ? " · 本机" : ""}</small></span></button></td>
    <td><span class="mono table-address">${device.ip}</span><small>端口 ${device.port}</small></td>
    <td><div class="table-connection">${chip(device.status)}<span class="latency mono">${device.latency ? `${device.latency} ms` : "—"}</span></div></td>
    <td><span class="mono">v${device.version}</span><small>${device.seen}</small></td>
    <td><button type="button" class="button icon-button table-detail" data-device="${device.id}" aria-label="${safe(device.name)}的详情">${icon("chevron", 16)}</button></td>
  </tr>`;
}
function galleryCard(device) {
  return `<article class="device-card ${device.status}">
    <header>${tile(device)}<div class="card-name"><h2>${safe(device.name)}</h2><p>${device.os}${device.id === "local" ? " · 本机" : ""}</p></div>${chip(device.status, device.status === "local" ? "已连接" : labels[device.status])}</header>
    <div class="address-strip"><code>${device.ip}</code><span>SSH <b class="mono">${device.port}</b></span>${copyButton(device.ip, "复制固定 IP")}</div>
    <footer><div><span>${device.latency ? `${device.latency} ms` : device.seen}</span><span class="mono">v${device.version}</span></div><button class="card-link" type="button" data-device="${device.id}">详情 ${icon("chevron", 14)}</button></footer>
  </article>`;
}
function listDevice(device) {
  return `<button class="c-list-item" type="button" data-device="${device.id}" aria-pressed="${selected === device.id}">
    ${tile(device)}<span class="list-device-label"><strong>${safe(device.name)}</strong><small class="mono">${device.ip}</small></span>
    <span class="list-connection ${device.status}"><i></i>${labels[device.status]}</span>
  </button>`;
}
function deviceMetrics(device) {
  return `<dl class="detail-metrics"><div><dt>固定 IP</dt><dd class="mono">${device.ip}</dd></div><div><dt>SSH 端口</dt><dd class="mono">${device.port}</dd></div><div><dt>客户端版本</dt><dd class="mono">v${device.version}</dd></div><div><dt>最后在线</dt><dd>${device.seen}</dd></div></dl>`;
}
function consoleDetail(device) {
  if (!device) return '<div class="no-results">请选择一台设备</div>';
  let route = `<span class="route-node">${icon("laptop", 17)} 本机</span>`;
  if (device.status === "relay") route += `<i></i><span class="route-node">${icon("server", 17)} VPS</span>`;
  route += `<i></i><span class="route-node">${icon(device.icon, 17)} ${safe(device.name)}</span>`;
  if (device.status === "local") route = "本机是当前连接的来源。";
  if (device.status === "offline") route = "此设备当前离线。";
  const edit = `<button class="button" type="button" data-rename="${device.id}">${icon("edit", 15)} 重命名</button>`;
  const remove = device.status === "offline" ? `<button class="button danger" type="button" data-remove="${device.id}">删除设备</button>` : "";
  return `
    <header class="c-detail-heading">${tile(device, "large-tile")}<div><h2>${safe(device.name)}</h2><p>${device.os}</p></div>${chip(device.status, device.status === "local" ? "本机在线" : device.status === "offline" ? "离线" : "在线")}</header>
    ${deviceMetrics(device)}
    <section class="c-route panel">
      <header><h3>连接路径</h3><div>${chip(device.status)}${device.latency ? `<span class="mono route-time">${device.latency} ms</span>` : ""}</div></header>
      <div class="route-map ${device.status}">${route}</div>
    </section>
    <section class="ssh-box">
      <div class="ssh-label">${icon("terminal", 17)}<h3>SSH 命令</h3></div>
      <div class="ssh-command"><span aria-hidden="true">$</span><code>${command(device)}</code>${copyButton(command(device), "复制 SSH 命令")}</div>
    </section>
    <footer class="c-detail-actions">${edit}${remove}</footer>`;
}

function refreshResults() {
  const matches = matchingDevices();
  const container = document.querySelector("#results");
  const resultRenderers = { a: tableRow, b: galleryCard, c: listDevice };
  if (variant === "c" && !matches.some((device) => device.id === selected)) selected = matches[0]?.id;
  const noResults = '<p class="no-results">没有符合条件的设备</p>';
  container.innerHTML = matches.length ? matches.map(resultRenderers[variant]).join("") :
    variant === "a" ? `<tr><td colspan="5">${noResults}</td></tr>` : noResults;
  document.querySelector("[data-count]").textContent = `${onlineCount()} 台在线 · 共 ${devices.length} 台设备`;
  if (variant === "c") document.querySelector("#detail").innerHTML = consoleDetail(matches.find((device) => device.id === selected));
}
function draw() {
  document.documentElement.dataset.design = variant;
  document.title = `Lanvia · ${designs[variant]}`;
  app.innerHTML = { a: lightOverview, b: deviceGallery, c: connectConsole }[variant]();
  switcher.innerHTML = `
    <button type="button" data-cycle="-1" class="cycle previous" aria-label="上一版">${icon("chevron", 15)}</button>
    <span class="draft-label">设计稿</span>
    ${Object.entries(designs).map(([key, name]) => `<button type="button" data-variant="${key}" aria-pressed="${variant === key}"><span>${key.toUpperCase()}</span> ${name}</button>`).join("")}
    <button type="button" data-cycle="1" class="cycle" aria-label="下一版">${icon("chevron", 15)}</button>`;
  refreshResults();
}
function changeVariant(next, focus) {
  if (next === variant) return;
  variant = next;
  filter = "all";
  query = "";
  selected = "work";
  const url = new URL(location.href);
  url.searchParams.set("variant", variant);
  history.replaceState(null, "", url);
  draw();
  if (focus) switcher.querySelector(`[data-variant="${variant}"]`).focus();
}
function cycleDesign(offset, focus = false) {
  const keys = Object.keys(designs);
  changeVariant(keys[(keys.indexOf(variant) + offset + keys.length) % keys.length], focus);
}

function notify(message) {
  clearTimeout(toastTimer);
  toast.textContent = message;
  toast.classList.add("visible");
  toastTimer = setTimeout(() => toast.classList.remove("visible"), 2100);
}
async function copy(value) {
  try {
    await navigator.clipboard.writeText(value);
    notify("已复制到剪贴板");
  } catch {
    const field = document.createElement("textarea");
    field.value = value;
    field.className = "clipboard-field";
    (dialog.open ? dialog : document.body).append(field);
    field.select();
    const copied = document.execCommand("copy");
    field.remove();
    notify(copied ? "已复制到剪贴板" : value);
  }
}
function openDialog(title, content) {
  dialog.innerHTML = `<header class="dialog-header"><h2 id="dialog-title">${title}</h2><button class="button icon-button" type="button" data-action="close" aria-label="关闭">${icon("close", 17)}</button></header>${content}`;
  dialog.setAttribute("aria-labelledby", "dialog-title");
  if (!dialog.open) dialog.showModal();
}
function openDevice(device) {
  openDialog(safe(device.name), `<div class="dialog-subtitle">${device.os} ${chip(device.status)}${device.latency ? `<span class="mono">${device.latency} ms</span>` : ""}</div>
    ${deviceMetrics(device)}<div class="ssh-command"><code>${command(device)}</code>${copyButton(command(device), "复制 SSH 命令")}</div>
    <div class="dialog-actions"><button class="button" type="button" data-rename="${device.id}">重命名</button>${device.status === "offline" ? `<button class="button danger" type="button" data-remove="${device.id}">删除设备</button>` : ""}</div>`);
}
function connectionForm(pairing = false) {
  openDialog(pairing ? "配对设备" : "连接设置", `<form id="connection-form">
    <label>服务器地址<input type="url" value="${pairing ? "" : "https://lanvia.example.com"}" placeholder="https://lanvia.example.com" required></label>
    <label>配对码<input type="password" placeholder="从管理后台复制配对码" ${pairing ? "required" : ""}></label>
    <label>SSH 端口<input type="number" min="1" max="65535" value="22" required></label>
    <div class="dialog-actions">${pairing ? "" : '<button class="button" type="button" data-action="permission">网络权限</button>'}<button class="button primary" type="submit">${pairing ? "配对并连接" : "保存设置"}</button></div>
  </form>`);
}

switcher.addEventListener("click", (event) => {
  const button = event.target.closest("button");
  if (!button) return;
  if (button.dataset.variant) changeVariant(button.dataset.variant, true);
  if (button.dataset.cycle) cycleDesign(Number(button.dataset.cycle), true);
});
document.addEventListener("keydown", (event) => {
  if (dialog.open || event.target.closest("input, textarea, [contenteditable]") || event.ctrlKey || event.metaKey || event.altKey) return;
  if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
    event.preventDefault();
    cycleDesign(event.key === "ArrowLeft" ? -1 : 1, switcher.contains(event.target));
  }
});
app.addEventListener("input", (event) => {
  if (event.target.type !== "search") return;
  query = event.target.value;
  refreshResults();
});
document.addEventListener("click", (event) => {
  const button = event.target.closest("button");
  if (!button || switcher.contains(button)) return;
  const { action, device, copy: value, rename, remove } = button.dataset;
  if (button.dataset.filter) {
    filter = button.dataset.filter;
    app.querySelectorAll("[data-filter]").forEach((item) => item.setAttribute("aria-pressed", String(item.dataset.filter === filter)));
    refreshResults();
  }
  if (value) copy(value);
  if (device) {
    selected = device;
    if (variant === "c") {
      refreshResults();
      app.querySelector(`[data-device="${device}"]`)?.focus({ preventScroll: true });
    } else openDevice(devices.find((item) => item.id === device));
  }
  if (rename) {
    const entry = devices.find((item) => item.id === rename);
    openDialog("重命名设备", `<form id="rename-form" data-id="${entry.id}"><label>设备名称<input name="name" value="${safe(entry.name)}" maxlength="40" required autofocus></label><div class="dialog-actions"><button class="button primary" type="submit">保存名称</button></div></form>`);
    dialog.querySelector("input").select();
  }
  if (remove) {
    const entry = devices.find((item) => item.id === remove);
    openDialog("删除离线设备", `<p>从设备列表移除 ${safe(entry.name)}？</p><form id="remove-form" data-id="${entry.id}"><div class="dialog-actions"><button class="button" type="button" data-action="close">取消</button><button class="button danger" type="submit">删除设备</button></div></form>`);
  }
  if (action === "pair" || action === "settings") connectionForm(action === "pair");
  if (action === "permission") openDialog("网络权限", `<p>${chip("direct", "权限已就绪")}</p><p>Lanvia 需要操作系统授权以配置虚拟网卡。系统授权入口在正式客户端内提供。</p>`);
  if (action === "service") openDialog("服务器状态", `<div class="dialog-subtitle">lanvia.example.com ${health()}</div><dl class="detail-metrics"><div><dt>运行时长</dt><dd>12 天 4 小时</dd></div><div><dt>服务端版本</dt><dd class="mono">v0.5.0</dd></div><div><dt>VPS 中继</dt><dd>可用</dd></div></dl>`);
  if (action === "close") dialog.close();
  if (action === "devices") app.querySelector('input[type="search"]')?.focus();
  if (action === "overview") app.scrollIntoView({ block: "start" });
});
dialog.addEventListener("submit", (event) => {
  event.preventDefault();
  const form = event.target;
  if (form.id === "rename-form") {
    const name = new FormData(form).get("name").trim();
    if (!name) return;
    devices.find((device) => device.id === form.dataset.id).name = name;
    refreshResults();
    notify("设备名称已更新");
  } else if (form.id === "remove-form") {
    devices.splice(devices.findIndex((device) => device.id === form.dataset.id), 1);
    refreshResults();
    notify("已移除离线设备");
  } else {
    notify("设计稿使用演示数据");
  }
  dialog.close();
});

draw();
