const SVG = "http://www.w3.org/2000/svg";
const nodeHeight = 68;
const icons = {
  server: "M3 3h18v7H3zM3 14h18v7H3zM7 6.5h.1m0 11h-.1m7-11h3m-3 11h3",
  device: "M3 4h18v12H3zM8 20h8m-4-4v4",
  local: "M4 4h16v12H4zm0 12-2 4h20l-2-4",
};

export function networkGraph(devices, local = "") {
  const nodes = devices.map((device) => ({
    id: String(device.id),
    name: device.name,
    ips: device.ips,
    online: Boolean(device.online),
    status: device.status,
  }));
  const byIP = new Map(nodes.flatMap((device) => device.ips.map((ip) => [ip, device])));
  const byID = new Map(nodes.map((node) => [node.id, node]));
  const pairs = new Map();
  for (const device of devices) {
    const source = byID.get(String(device.id));
    if (!source.online) continue;
    for (const link of device.links ?? []) {
      const target = byIP.get(link.target);
      if (!target?.online || target === source || !["direct", "vps"].includes(link.path)) continue;
      const [a, b] = [source.id, target.id].sort();
      const key = JSON.stringify([a, b]);
      const latency = Number.isFinite(link.latencyMs) && link.latencyMs >= 0 ? link.latencyMs : null;
      // A local report describes the client’s outbound route. Else prefer a reported direct path.
      const rank = (source.id === local ? 4 : 0) + (link.path === "direct" ? 2 : 0) + (latency !== null ? 1 : 0);
      if (!pairs.has(key) || rank > pairs.get(key).rank) {
        pairs.set(key, {
          a, b, path: link.path, latency, rank,
          // Relay RTT is measured from source to target. Keep the target so
          // its label stays on that device's VPS branch when several peers
          // share the same relay edge.
          labelTarget: link.path === "vps" ? target.id : "",
        });
      }
    }
  }
  const links = [...pairs.values()].map(({ rank, ...link }) => link);
  const latencies = links.flatMap(({ latency }) => latency === null ? [] : [latency]);
  return {
    nodes, links, local,
    online: nodes.filter((node) => node.online).length,
    direct: links.filter((link) => link.path === "direct").length,
    relay: links.filter((link) => link.path === "vps").length,
    minimum: latencies.length ? Math.min(...latencies) : null,
  };
}

function svg(tag, attrs = {}, text) {
  const element = document.createElementNS(SVG, tag);
  for (const [name, value] of Object.entries(attrs)) element.setAttribute(name, value);
  if (text !== undefined) element.textContent = text;
  return element;
}

function positions(nodes, available, hasServer) {
  const width = Math.max(290, available);
  const nodeWidth = width < 500 ? Math.min(155, Math.floor((width - 45) / 2)) : width < 680 ? 144 : 166;
  const middle = width / 2;
  if (!hasServer && nodes.length === 1) {
    const center = { x: middle, y: 175 };
    return { width, height: 350, nodeWidth, server: center, devices: [center] };
  }
  if (nodes.length <= 8 && width >= 575) {
    const rows = Math.ceil(nodes.length / 2);
    const height = Math.max(350, rows * 104 + 38);
    const center = height / 2;
    return {
      width, height, nodeWidth, server: { x: middle, y: center },
      devices: nodes.map((_, i) => {
        const count = i % 2 ? Math.floor(nodes.length / 2) : rows;
        return {
          x: i % 2 ? width - nodeWidth / 2 - 24 : nodeWidth / 2 + 24,
          y: center + (Math.floor(i / 2) - (count - 1) / 2) * 104,
        };
      }),
    };
  }
  const columns = Math.max(2, Math.floor((width - 18) / (nodeWidth + 16)));
  const rows = Math.ceil(nodes.length / columns);
  return {
    width, height: Math.max(350, 132 + rows * 108), nodeWidth,
    server: { x: middle, y: nodes.length ? 56 : 170 },
    devices: nodes.map((_, i) => {
      const row = Math.floor(i / columns);
      const count = Math.min(columns, nodes.length - row * columns);
      return { x: (i % columns + .5 + (columns - count) / 2) * width / columns, y: 177 + row * 108 };
    }),
  };
}

function curve(start, end, bend = 0) {
  const { x: x1, y: y1 } = start;
  const { x: x2, y: y2 } = end;
  const distance = Math.hypot(x2 - x1, y2 - y1) || 1;
  const cx = (x1 + x2) / 2 - bend * (y2 - y1) / distance;
  const cy = (y1 + y2) / 2 + bend * (x2 - x1) / distance;
  return {
    path: `M${x1} ${y1} Q${cx} ${cy} ${x2} ${y2}`,
    point(t) {
      return {
        x: (1 - t) ** 2 * x1 + 2 * t * (1 - t) * cx + t ** 2 * x2,
        y: (1 - t) ** 2 * y1 + 2 * t * (1 - t) * cy + t ** 2 * y2,
      };
    },
  };
}

function edge(layer, line, type, active = false, reverse = false) {
  layer.append(svg("path", { d: line.path, class: `topology-edge ${type}` }));
  if (active) layer.append(svg("path", { d: line.path, class: `topology-flow ${type}${reverse ? " reverse" : ""}` }));
}

function label(layer, { latency, line }, occupied, layout) {
  if (latency === null) return;
  const halfWidth = (String(latency).length + 3) * 3.8;
  for (const t of [.5, .4, .6, .33, .67]) {
    const { x, y } = line.point(t);
    if (x < halfWidth || x > layout.width - halfWidth) continue;
    if (occupied.some((box) => Math.abs(x - box.x) < halfWidth + box.halfWidth + 4 &&
      Math.abs(y - box.y) < box.halfHeight + 9)) continue;
    const tone = latency < 15 ? "low" : latency < 35 ? "medium" : "high";
    layer.append(svg("text", { x, y, class: `topology-latency ${tone}` }, `${latency} ms`));
    occupied.push({ x, y, halfWidth, halfHeight: 8 });
    break;
  }
}

function graphNode(device, position, width, { local, selected, server, select }) {
  const current = !server && device.id === local;
  const active = !server && device.id === selected;
  const state = device.status || (device.online ? "在线" : "离线");
  const address = device.ips.join(" · ") || "—";
  const description = [device.name, address, state, current ? "当前机器" : ""].filter(Boolean).join("，");
  const node = svg("g", {
    transform: `translate(${position.x - width / 2} ${position.y - nodeHeight / 2})`,
    class: ["topology-node", server && "server", current && "current", active && "selected", !device.online && "offline"].filter(Boolean).join(" "),
    role: select ? "button" : "img",
    "aria-label": description,
  });
  if (select) {
    node.dataset.topologyNode = device.id;
    node.setAttribute("tabindex", "0");
    node.setAttribute("aria-pressed", String(device.id === selected));
    node.addEventListener("click", () => select(device.id));
    node.addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      select(device.id);
    });
  }
  node.append(svg("title", {}, description));
  if (active || current) {
    node.append(svg("rect", { class: "topology-ring", x: -5, y: -5, width: width + 10, height: nodeHeight + 10, rx: 18 }));
  }
  node.append(
    svg("rect", { class: "topology-node-card", width, height: nodeHeight, rx: 13 }),
    svg("path", { class: "topology-glyph", d: icons[server ? "server" : current ? "local" : "device"], transform: "translate(10 13) scale(.78)" }),
  );
  const available = width - 46;
  for (const [value, y, style] of [
    [device.name, 22, "name"], [address, 40, "ip"], [current ? "当前机器 · " + state : state, 56, "status"],
  ]) {
    const text = svg("text", { x: 36, y, class: `topology-node-${style}` }, value);
    node.append(text);
    // Clip long names without reducing the font size.
    text.dataset.maxWidth = available;
  }
  return node;
}

export function mountTopology(host, select) {
  const scroll = document.createElement("div");
  scroll.className = "topology-scroll";
  scroll.tabIndex = 0;
  scroll.setAttribute("aria-label", "拓扑画布");
  const tools = document.createElement("div");
  tools.className = "topology-zoom";
  let zoom = 1;
  let data;
  let renderKey = "";

  for (const [name, symbol, step] of [["缩小", "−", -.2], ["放大", "+", .2]]) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = symbol;
    button.setAttribute("aria-label", name);
    button.title = name;
    button.addEventListener("click", () => {
      const x = (scroll.scrollLeft + scroll.clientWidth / 2) / zoom;
      const y = (scroll.scrollTop + scroll.clientHeight / 2) / zoom;
      zoom = Math.max(.8, Math.min(2.4, Math.round((zoom + step) * 10) / 10));
      render();
      scroll.scrollLeft = x * zoom - scroll.clientWidth / 2;
      scroll.scrollTop = y * zoom - scroll.clientHeight / 2;
    });
    tools.append(button);
  }
  host.append(scroll, tools);

  function render() {
    if (!data || !scroll.clientWidth) return;
    const key = JSON.stringify([scroll.clientWidth, zoom, data]);
    if (key === renderKey) return;
    renderKey = key;
    const { graph, server, selected } = data;
    const { nodes, links, local } = graph;
    const layout = positions(nodes, scroll.clientWidth, Boolean(server));
    const { width, height, nodeWidth, server: center, devices } = layout;
    const art = svg("svg", {
      width: Math.round(width * zoom), height: Math.round(height * zoom), viewBox: `0 0 ${width} ${height}`,
      class: nodes.length > 12 ? "topology-graph dense" : "topology-graph", role: "group", "aria-label": "网络拓扑",
    });
    const controlLayer = svg("g", { "aria-hidden": "true" });
    const connectionLayer = svg("g", { "aria-hidden": "true" });
    const labels = svg("g", { "aria-hidden": "true" });
    const byID = new Map(nodes.map((device, i) => [device.id, devices[i]]));
    const control = new Map();
    for (const device of nodes) {
      if (!server?.online || !device.online) continue;
      const line = curve(center, byID.get(device.id), device.id === local ? -14 : 14);
      control.set(device.id, line);
      edge(controlLayer, line, "control");
    }
    const emphasized = (link) => Boolean(selected) && selected !== local &&
      (link.a === selected || link.b === selected) && (!local || link.a === local || link.b === local);
    const relayed = new Map();
    const latencyLabels = [];
    const showAllLabels = !selected && links.length <= 8;
    for (const link of links) {
      const active = emphasized(link);
      if (link.path === "direct") {
        const [start, end] = [byID.get(link.a), byID.get(link.b)];
        const y = (start.y + end.y) / 2;
        const bend = Math.abs(start.x - end.x) > nodeWidth ? (y < center.y ? -1 : 1) * Math.min(145, 2 * Math.min(y - 15, height - y - 15)) : 47;
        const line = curve(start, end, start.x > end.x ? -bend : bend);
        edge(connectionLayer, line, active ? "direct active" : "direct", active, link.a === local);
        if (active || showAllLabels) latencyLabels.push({ ...link, active, line });
      } else if (control.has(link.a) && control.has(link.b)) {
        for (const id of [link.a, link.b]) relayed.set(id, active || relayed.get(id));
        const target = link.labelTarget || (link.a === (local || selected) ? link.b : link.a);
        if (active || showAllLabels) latencyLabels.push({ ...link, active, line: control.get(target) });
      }
    }
    for (const [id, active] of relayed) {
      edge(connectionLayer, control.get(id), active ? "relay active" : "relay", active, Boolean(local && id !== local));
    }
    const occupied = (server ? [center] : []).concat(devices).map(({ x, y }) => ({ x, y, halfWidth: nodeWidth / 2, halfHeight: nodeHeight / 2 + 4 }));
    for (const entry of latencyLabels.sort((a, b) => Number(b.active) - Number(a.active))) label(labels, entry, occupied, layout);
    art.append(controlLayer, connectionLayer, labels);
    if (server) art.append(graphNode(server, center, nodeWidth, { server: true }));
    art.append(...nodes.map((node, i) => graphNode(node, devices[i], nodeWidth, { local, selected, select })));

    const focused = document.activeElement?.dataset.topologyNode;
    scroll.replaceChildren(art);
    for (const text of art.querySelectorAll("[data-max-width]")) {
      const max = Number(text.dataset.maxWidth);
      if (text.getComputedTextLength() <= max) continue;
      const characters = Array.from(text.textContent);
      let low = 0, high = characters.length;
      while (low < high) {
        const mid = Math.ceil((low + high) / 2);
        text.textContent = characters.slice(0, mid).join("") + "…";
        if (text.getComputedTextLength() <= max) low = mid;
        else high = mid - 1;
      }
      text.textContent = characters.slice(0, low).join("") + "…";
    }
    // Retain keyboard position across polling and resize.
    if (focused) [...art.querySelectorAll("[data-topology-node]")].find((node) => node.dataset.topologyNode === focused)?.focus({ preventScroll: true });
    tools.firstElementChild.disabled = zoom <= .8;
    tools.lastElementChild.disabled = zoom >= 2.4;
  }

  new ResizeObserver(render).observe(scroll);
  return (graph, server, selected = "") => {
    data = { graph, server, selected };
    render();
  };
}
