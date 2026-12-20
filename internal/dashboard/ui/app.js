import { mountTopology, networkGraph } from "/topology/map.js";

const $ = (id) => document.getElementById(id);
const pages = { overview: "概览", devices: "设备", pairing: "设备配对", downloads: "客户端下载", docs: "使用文档", account: "账号设置" };
const transports = { direct: "直连", vps: "VPS 中继", idle: "待测量" };
let view = null;
let polling = false;
let accountChanged = false;
let generating = false;
let recoveryDevice = null;
let revoking = null;
let editingDevice = null;
let expiryTimer;
let graph;
let selectedDevice = "";
let topologyAvailable = true;
const topology = $("network-topology");
const drawTopology = mountTopology(topology, (id) => {
  selectedDevice = selectedDevice === id ? "" : id;
  renderTopology();
});
const lastSeenFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "short", timeStyle: "medium" });

function element(tag, text, className) {
  const node = document.createElement(tag);
  node.textContent = text;
  if (className) node.className = className;
  return node;
}

function editIcon() {
  const node = document.createElement("span");
  node.className = "edit-icon";
  node.setAttribute("aria-hidden", "true");
  node.innerHTML = '<svg viewBox="0 0 16 16" focusable="false"><path d="m11.7 1.3 3 3L5 14H2v-3zM10.3 2.7l-1 1 3 3 1-1zM8.6 4.4 3.5 9.5V12h2.5l5.1-5.1z"/></svg>';
  return node;
}

function message(id, text) {
  $(id).textContent = text;
  $(id).hidden = !text;
}

function navigate() {
  const [hashPage, hashSection] = location.hash.slice(1).split("&");
  const page = Object.hasOwn(pages, hashPage) ? hashPage : "overview";
  const section = hashSection?.startsWith("section=") ? decodeURIComponent(hashSection.slice(8)) : "";
  for (const entry of document.querySelectorAll("[data-page]")) entry.hidden = entry.dataset.page !== page;
  for (const link of document.querySelectorAll("[data-route]")) {
    if (link.dataset.route === page) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  $("breadcrumb").textContent = pages[page];
  document.title = pages[page] + " · Lanvia";
  $("refresh").hidden = page === "docs";
  message("notice", "");
  if (page === "account") loadAccount();
  if (page === "pairing") loadPairing();
  if (page === "docs" && section) {
    requestAnimationFrame(() => document.getElementById(section)?.scrollIntoView({ behavior: "smooth", block: "start" }));
  }
}

function initDocsToc() {
  const body = document.querySelector(".docs-body");
  const list = $("docs-toc-list");
  const current = $("docs-toc-current");
  if (!body || !list) return;
  const headings = [...body.querySelectorAll("h2, h3")];
  const links = new Map();
  list.replaceChildren(...headings.map((heading, index) => {
    heading.id = "docs-section-" + (index + 1);
    const item = element("li", "", heading.tagName === "H3" ? "docs-toc-subitem" : "");
    const link = element("a", heading.textContent, "");
    link.href = "#docs&section=" + heading.id;
    link.dataset.section = heading.id;
    item.append(link);
    links.set(heading.id, link);
    return item;
  }));
  const activate = (heading) => {
    if (!heading) return;
    for (const link of links.values()) {
      const active = link.dataset.section === heading.id;
      link.classList.toggle("active", active);
      if (active) link.setAttribute("aria-current", "location");
      else link.removeAttribute("aria-current");
    }
    current.textContent = heading.textContent;
  };
  activate(headings[0]);
  const observer = new IntersectionObserver((entries) => {
    const visible = entries.filter((entry) => entry.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
    if (visible[0]) activate(visible[0].target);
  }, { rootMargin: "-92px 0px -62% 0px", threshold: [0, 1] });
  headings.forEach((heading) => observer.observe(heading));
}

async function api(path, options = {}) {
  const response = await fetch("/api/abilo/" + path, {
    cache: "no-store", credentials: "same-origin", ...options,
  });
  if (!response.ok) {
    if (response.status === 401) {
      accountChanged = true;
      location.reload();
      throw new Error("请重新登录管理后台。");
    }
    throw new Error((await response.text()).trim() || "请求失败，HTTP " + response.status);
  }
  if (response.status === 204) return null;
  return response.json();
}

function pill(text, className = "") {
  return element("span", text, ("pill " + className).trim());
}

function status(online) {
  return pill(online ? "在线" : "离线", online ? "online" : "");
}

function health(id, available) {
  $(id).replaceChildren(pill(available ? "正常" : "不可用", available ? "online" : ""));
}

function uptime(seconds) {
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor(seconds % 86400 / 3600);
  const minutes = Math.floor(seconds % 3600 / 60);
  return [days && days + " 天", hours && hours + " 小时", minutes && minutes + " 分钟"].filter(Boolean).slice(0, 2).join(" ") || "不足 1 分钟";
}

function renderTopology() {
  if (!graph) return;
  topology.hidden = false;
  drawTopology(graph, {
    name: "Lanvia VPS", ips: [topology.dataset.server.replace(/^https?:\/\//, "")],
    online: topologyAvailable && Boolean(view?.service.control),
  }, topologyAvailable ? selectedDevice : "");
}

function renderOverview(data) {
  const devices = data.devices ?? [];
  graph = networkGraph(devices);
  topologyAvailable = true;
  if (!graph.nodes.some((device) => device.id === selectedDevice)) selectedDevice = "";
  renderTopology();
  $("paired-count").textContent = devices.length;
  $("online-count").textContent = graph.online;
  $("direct-count").textContent = graph.direct;
  $("relay-count").textContent = graph.relay;
  $("uptime").textContent = uptime(data.service.uptimeSec);
  $("server-health").className = "pill online";
  $("server-health").textContent = "运行中";
  const version = data.service.version;
  $("server-version").textContent = "Lanvia " + version;
  $("sidebar-version").textContent = "v" + version;
  $("sidebar-version").setAttribute("aria-label", "服务端版本 " + version);
  $("sidebar-dot").classList.add("ok");
  $("sidebar-status").textContent = "Lanvia 服务正常";
  health("control-health", data.service.control);
  health("relay-health", data.service.relay);
  health("discovery-health", data.service.discovery);
  const recent = $("recent");
  const sorted = [...devices].sort((a, b) => Number(b.online) - Number(a.online) || (b.lastSeen ?? "").localeCompare(a.lastSeen ?? ""));
  recent.replaceChildren(...sorted.map((device) => {
    const row = element("li", "");
    const info = element("div", "");
    info.append(element("span", device.name, "device-title"), element("span", device.ips.join(" · "), "mono"));
    row.append(info, status(device.online));
    return row;
  }));
  if (!devices.length) recent.append(element("li", "还没有设备。", "empty"));
}

function renderDevices(devices) {
  const tbody = $("devices");
  const names = new Map(devices.flatMap((device) => device.ips.map((ip) => [ip, device.name])));
  const rows = devices.map((device) => {
    const row = element("tr", "");
    const address = element("td", "");
    for (const ip of device.ips) {
      const copy = element("button", ip, "address");
      copy.type = "button";
      copy.title = "复制 " + ip;
      copy.onclick = async () => {
        try {
          await navigator.clipboard.writeText(ip);
          message("notice", "已复制 " + ip);
        } catch { message("notice", "请手动复制 " + ip); }
      };
      address.append(copy);
    }
    const state = element("td", "");
    state.append(status(device.online));
    const paths = element("td", "");
    if (device.links?.length) {
      const list = element("ul", "", "paths");
      for (const link of device.links) {
        const item = element("li", "");
        item.append(element("span", names.get(link.target) ?? link.target),
          pill(transports[link.path] ?? "待测量", link.path),
          element("span", link.latencyMs == null ? "—" : link.latencyMs + " ms", "mono hint"));
        list.append(item);
      }
      paths.append(list);
    } else {
      paths.append(element("span", device.online ? "暂无测量" : "—", "hint"));
    }
    const action = element("td", "");
    const lastSeen = element("td", "", "mono");
    if (device.lastSeen) {
      const time = element("time", lastSeenFormat.format(new Date(device.lastSeen)));
      time.dateTime = device.lastSeen;
      lastSeen.append(time);
    } else {
      lastSeen.textContent = "—";
    }
    const rename = element("button", "", "button icon-button");
    rename.type = "button";
    rename.setAttribute("aria-label", "修改名称 " + device.name);
    rename.title = "修改名称";
    rename.append(editIcon());
    rename.disabled = accountChanged || !device.revision;
    rename.onclick = () => {
      editingDevice = device;
      $("device-name").value = device.name;
      message("device-editor-status", "");
      $("device-editor").showModal();
      $("device-name").select();
    };
    const remove = element("button", "删除", "button danger");
    remove.type = "button";
    remove.setAttribute("aria-label", "移除 " + device.name);
    remove.disabled = revoking !== null || accountChanged || device.online || !device.revision;
    if (device.online) remove.title = "设备离线后可以删除";
    remove.onclick = () => revoke(device, remove);
    const recover = element("button", "恢复配对", "button");
    recover.type = "button";
    recover.setAttribute("aria-label", "恢复配对 " + device.name);
    recover.disabled = accountChanged;
    recover.onclick = () => selectPairing(device);
    const actions = element("div", "", "device-actions");
    actions.append(recover, remove);
    action.append(actions);
    const identity = element("div", "", "device-name-cell");
    identity.append(element("span", device.name, "device-title"), rename);
    const nameCell = element("td", "");
    nameCell.append(identity);
    row.append(nameCell, address, element("td", String(device.sshPort ?? "—"), "mono"),
      state, paths, element("td", device.version ?? "—", "mono"), lastSeen, action);
    return row;
  });
  if (!rows.length) {
    const row = element("tr", "");
    const empty = element("td", "还没有设备。", "empty");
    empty.colSpan = 8;
    row.append(empty);
    rows.push(row);
  }
  tbody.replaceChildren(...rows);
}

async function revoke(device, button) {
  if (revoking !== null || !window.confirm("删除「" + device.name + "」？此设备需要重新配对才能连接。")) return;
  revoking = device.id;
  button.disabled = true;
  try {
    await changeDevice(device, "DELETE");
    message("notice", "已删除 " + device.name);
    view.devices = view.devices?.filter((item) => item.id !== device.id);
  } catch (error) {
    message("notice", error.message);
  } finally {
    revoking = null;
    if (view) render(view);
  }
}

function changeDevice(device, method, name) {
  return api("device-records/" + device.id, {
    method, headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ revision: device.revision, name }),
  });
}

$("device-name-form").onsubmit = async (event) => {
  event.preventDefault();
  const save = $("save-device-name");
  if (save.disabled || !editingDevice) return;
  const name = $("device-name").value.trim();
  if (!name || new TextEncoder().encode(name).length > 128) {
    message("device-editor-status", "设备名称不能为空，且最多 128 字节。");
    return;
  }
  const device = editingDevice;
  save.disabled = true;
  $("cancel-device-name").disabled = true;
  try {
    await changeDevice(device, "PATCH", name);
    $("device-editor").close();
    message("notice", "设备名称已更新");
    if (view) {
      view.devices = view.devices.map((row) => row.id === device.id ? { ...row, name } : row);
      render(view);
    }
  } catch (error) {
    message("device-editor-status", error.message);
  } finally {
    save.disabled = false;
    $("cancel-device-name").disabled = false;
  }
};
$("cancel-device-name").onclick = () => $("device-editor").close();
$("device-editor").addEventListener("cancel", (event) => {
  if ($("save-device-name").disabled) event.preventDefault();
});

const packageGroups = [
  ["macOS", "DMG", "Apple 芯片与 Intel", [["Lanvia-macOS.dmg", "通用版"]]],
  ["Windows", "EXE", "运行安装向导后从开始菜单打开 Lanvia", [["Lanvia-windows-amd64-setup.exe", "x64"], ["Lanvia-windows-arm64-setup.exe", "ARM64"]]],
  ["Ubuntu / Debian 系", "DEB", "Ubuntu 24.04 或提供 GTK 4 和 WebKitGTK 6 的 Debian 系统", [["lanvia-desktop-linux-amd64.deb", "x64"], ["lanvia-desktop-linux-arm64.deb", "ARM64"]]],
  ["Fedora / openSUSE", "RPM", "Fedora 44、openSUSE Tumbleweed", [["lanvia-desktop-linux-amd64.rpm", "x86_64"], ["lanvia-desktop-linux-arm64.rpm", "aarch64"]]],
  ["Arch Linux", "PKG.TAR.ZST", "桌面版 · pacman 安装", [["lanvia-desktop-linux-amd64.pkg.tar.zst", "x86_64"]]],
  ["Linux 命令行", "TAR.GZ", "适用于无图形界面的主机", [["lanvia-linux-amd64.tar.gz", "x64"], ["lanvia-linux-arm64.tar.gz", "ARM64"]]],
];

function renderDownloads() {
  const releaseDownloads = "https://github.com/chenyuntaot/Lanvia/releases/latest/download/";
  const packages = $("packages");
  for (const [platform, format, description, files] of packageGroups) {
    const article = element("article", "", "card package");
    const header = element("header", "");
    header.append(element("h2", platform), element("code", format, "package-format"));
    article.append(header, element("p", description, "hint"));
    const list = element("ul", "");
    for (const [file, label] of files) {
      const anchor = element("a", label, "button");
      anchor.href = releaseDownloads + file;
      anchor.referrerPolicy = "no-referrer";
      anchor.setAttribute("aria-label", "下载 " + platform + " " + label);
      const arrow = element("span", "↓");
      arrow.setAttribute("aria-hidden", "true");
      anchor.append(arrow);
      const item = element("li", "");
      item.append(anchor);
      list.append(item);
    }
    article.append(list);
    packages.append(article);
  }
}

function render(data) {
  renderOverview(data);
  renderDevices(data.devices ?? []);
}

async function refresh(showError = false) {
  if (polling || accountChanged || revoking !== null || $("device-editor").open) return;
  polling = true;
  $("refresh").disabled = true;
  try {
    view = await api("view");
    render(view);
  } catch (error) {
    topologyAvailable = false;
    renderTopology();
    $("sidebar-dot").classList.remove("ok");
    $("sidebar-status").textContent = "服务暂不可用";
    $("server-health").className = "pill";
    $("server-health").textContent = "未能刷新";
    if (showError) message("notice", error.message);
  } finally {
    polling = false;
    $("refresh").disabled = accountChanged;
  }
}

function clearPairing() {
  clearTimeout(expiryTimer);
  $("pairing-code").value = "";
  $("pairing-result").hidden = true;
}

function selectPairing(device) {
  if (generating) return;
  recoveryDevice = device;
  clearPairing();
  message("pairing-status", "");
  $("pairing-title").textContent = device ? "恢复设备配对" : "设备配对";
  $("pairing-description").textContent = device
    ? "为「" + device.name + "」恢复凭据，沿用固定 IP " + device.ips[0] + "。"
    : "在 Lanvia 客户端中填入服务器地址和 6 位数字配对码。";
  $("pairing-help").textContent = device
    ? "用新版客户端输入 6 位数字恢复配对码。成功后旧设备凭据失效，配对码 15 分钟后失效。"
    : "每个 6 位数字配对码可配对一台设备，15 分钟后失效。";
  $("pairing-new").hidden = !device;
  $("generate-pairing").textContent = device ? "生成恢复配对码" : "生成配对码";
  location.hash = "pairing";
}

async function loadPairing() {
  if ($("pairing-server").value || accountChanged) return;
  try {
    const { server } = await api("pairing");
    $("pairing-server").value = server;
    $("copy-server").disabled = false;
    $("generate-pairing").disabled = generating;
  } catch (error) { message("pairing-status", error.message); }
}

$("generate-pairing").onclick = async () => {
  if (generating || accountChanged) return;
  generating = true;
  $("generate-pairing").disabled = true;
  message("pairing-status", "正在生成配对码…");
  try {
    const path = recoveryDevice ? "pairing/" + recoveryDevice.id : "pairing";
    const { code, expiresAt } = await api(path, { method: "POST" });
    clearPairing();
    const expiry = new Date(expiresAt);
    $("pairing-code").value = code;
    $("pairing-expiry").dateTime = expiresAt;
    $("pairing-expiry").textContent = expiry.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) + " 到期";
    $("pairing-result").hidden = false;
    message("pairing-status", "");
    expiryTimer = setTimeout(() => {
      clearPairing();
      message("pairing-status", "配对码已过期，请重新生成。");
    }, Math.max(0, expiry.getTime() - Date.now()));
  } catch (error) {
    message("pairing-status", error.message);
  } finally {
    generating = false;
    $("generate-pairing").disabled = accountChanged;
  }
};

async function copyInput(id, label) {
  const input = $(id);
  if (!input.value) return;
  try {
    await navigator.clipboard.writeText(input.value);
    message("pairing-status", "已复制" + label);
  } catch {
    input.focus();
    input.select();
    message("pairing-status", "已选中" + label + "，请手动复制。");
  }
}

function addDocsCopyButtons() {
  const status = $("docs-copy-status");
  // In the Markdown, bold inline code marks runnable commands.
  for (const code of document.querySelectorAll(".docs-card :is(pre, strong) > code")) {
    const snippet = code.parentElement;
    const block = snippet.tagName === "PRE";
    const wrapper = element(block ? "div" : "span", "", block ? "docs-snippet docs-snippet-block" : "docs-snippet");
    const button = element("button", "复制", "button small docs-copy");
    button.type = "button";
    button.setAttribute("aria-label", "复制命令");
    let resetTimer;
    button.onclick = async () => {
      window.clearTimeout(resetTimer);
      status.textContent = "";
      try {
        await navigator.clipboard.writeText(code.textContent.replace(/\n$/, ""));
        button.textContent = "已复制";
        status.textContent = "已复制命令";
      } catch {
        const range = document.createRange();
        range.selectNodeContents(code);
        const selection = window.getSelection();
        selection.removeAllRanges();
        selection.addRange(range);
        button.textContent = "请手动复制";
        status.textContent = "已选中命令，请手动复制";
      }
      resetTimer = window.setTimeout(() => { button.textContent = "复制"; }, 1800);
    };
    snippet.replaceWith(wrapper);
    wrapper.append(snippet, button);
  }
}

async function loadAccount() {
  if ($("account-username").value || accountChanged) return;
  try {
    const { username } = await api("account");
    $("account-username").value = username;
    $("save-account").disabled = false;
  } catch (error) { message("account-status", error.message); }
}

$("account-form").onsubmit = async (event) => {
  event.preventDefault();
  if (accountChanged || $("save-account").disabled) return;
  if ($("new-password").value !== $("confirm-password").value) {
    message("account-status", "两次输入的新密码不一致。");
    $("confirm-password").focus();
    return;
  }
  $("save-account").disabled = true;
  message("account-status", "正在保存…");
  try {
    await api("account", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        username: $("account-username").value,
        password: $("new-password").value,
        currentPassword: $("current-password").value,
      }),
    });
    accountChanged = true;
    for (const id of ["current-password", "new-password", "confirm-password"]) $(id).value = "";
    clearPairing();
    $("generate-pairing").disabled = true;
    $("refresh").disabled = true;
    $("login-again").hidden = false;
    message("account-status", "账号已更新，请使用新凭据重新登录。");
    $("login-again").focus();
  } catch (error) {
    message("account-status", error.message);
  } finally { $("save-account").disabled = accountChanged; }
};

$("refresh").onclick = () => {
  refresh(true);
  navigate();
};
$("pairing-new").onclick = () => selectPairing(null);
for (const link of document.querySelectorAll('a[href="#pairing"]')) {
  link.addEventListener("click", () => {
    if (recoveryDevice) selectPairing(null);
  });
}
$("login-again").onclick = () => location.reload();
$("logout").onclick = async () => {
  $("logout").disabled = true;
  try {
    await api("logout", { method: "POST" });
    location.reload();
  } catch (error) {
    message("notice", error.message);
    $("logout").disabled = false;
  }
};
$("copy-server").onclick = () => copyInput("pairing-server", "服务器地址");
$("copy-code").onclick = () => copyInput("pairing-code", "配对码");
addDocsCopyButtons();
initDocsToc();
renderDownloads();
window.addEventListener("hashchange", navigate);
window.addEventListener("pagehide", clearPairing);
navigate();
refresh(true);
setInterval(refresh, 10000);
