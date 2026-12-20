import assert from "node:assert/strict";
import { test } from "node:test";
import { mountTopology, networkGraph } from "./map.js";

class Element {
  children = [];
  attributes = {};
  dataset = {};
  clientWidth = 1180;
  textContent = "";
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.children = children; }
  setAttribute(name, value) { this.attributes[name] = value; }
  addEventListener() {}
  getComputedTextLength() { return this.textContent.length * 6; }
  get firstElementChild() { return this.children[0]; }
  get lastElementChild() { return this.children.at(-1); }
  querySelectorAll(selector) {
    assert.equal(selector, "[data-max-width]");
    return descendants(this).filter((node) => node.dataset.maxWidth);
  }
}
globalThis.document = {
  createElement: () => new Element(),
  createElementNS: () => new Element(),
};
globalThis.ResizeObserver = class { observe() {} };

function descendants(root) {
  return root.children.flatMap((node) => [node, ...descendants(node)]);
}

const devices = [
  { id: "1", name: "Windows11", ips: ["10.0.0.1"], online: true, links: [
    { target: "10.0.0.3", path: "vps", latencyMs: 33 },
    { target: "10.0.0.4", path: "vps", latencyMs: 35 },
  ] },
  { id: "2", name: "MacBook", ips: ["10.0.0.2"], online: false },
  { id: "3", name: "Windows11-SWDN", ips: ["10.0.0.3"], online: true, links: [
    { target: "10.0.0.4", path: "direct", latencyMs: 1 },
  ] },
  { id: "4", name: "Ubuntu-WSL", ips: ["10.0.0.4"], online: true },
];
const server = { name: "Lanvia VPS", ips: ["example.test"], online: true };

function render({ local = "", selected = "", width = 1180, peers = devices } = {}) {
  const host = new Element();
  const draw = mountTopology(host);
  host.firstElementChild.clientWidth = width;
  draw(networkGraph(peers, local), server, selected);
  const all = descendants(host);
  return {
    labels: all.filter((node) => node.attributes.class?.includes("topology-latency")),
    flows: all.filter((node) => node.attributes.class?.includes("topology-flow")),
  };
}
const values = (labels) => labels.map((label) => label.textContent).sort();

test("dashboard overview puts the two relay RTTs on their separate peer branches", () => {
  const { labels } = render();
  const left = labels.find((label) => label.textContent === "33 ms");
  const right = labels.find((label) => label.textContent === "35 ms");
  assert.ok(left?.attributes.x < 590);
  assert.ok(right?.attributes.x > 590, "35 ms belongs to the Ubuntu peer branch on the right");
});

test("dashboard device focus leaves unrelated RTTs off the selected relay branch", () => {
  const { labels, flows } = render({ selected: "3" });
  assert.deepEqual(values(labels), ["1 ms", "33 ms"]);
  assert.equal(flows.filter((path) => path.attributes.class.includes("relay")).length, 2);
  assert.equal(flows.filter((path) => path.attributes.class.includes("direct")).length, 1);
});

test("LAN-only peers render their direct link without a server node", () => {
  const peers = [
    { id: "local", name: "Laptop", ips: ["10.232.1.2"], online: true,
      links: [{ target: "10.232.3.4", path: "direct", latencyMs: 2 }] },
    { id: "peer", name: "Workstation", ips: ["10.232.3.4"], online: true },
  ];
  const host = new Element();
  mountTopology(host, () => {})(networkGraph(peers, "local"), null, "peer");
  const paths = descendants(host);
  assert.ok(paths.some((path) => path.attributes.class?.includes("topology-edge direct")));
  assert.ok(paths.some((path) => path.attributes.class?.includes("topology-flow direct")));
  assert.ok(paths.every((path) => !path.attributes.class?.includes("control")));
  assert.ok(paths.every((path) => !path.attributes.class?.includes("topology-node server")));
});
