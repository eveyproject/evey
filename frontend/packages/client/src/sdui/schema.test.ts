import { describe, it, expect } from "vitest";
import conformance from "./conformance.json";
import {
  groupLayers,
  SDUI_LIMITS,
  SDUI_NODE_TYPES,
  SDUI_VERSION,
  isSupportedSduiVersion,
  sanitizeSduiDocument,
  sduiHasInteractiveNode,
  sduiSafePath,
  type SduiNode,
} from "./schema";

// The vectors are the contract the server's Go sanitizer replays too
// (internal/domain/sdui): the same input must give the same document.
describe("SDUI schema - conformance vectors", () => {
  it("is the vector file of this schema version, complete", () => {
    expect(conformance.version).toBe(SDUI_VERSION);
    expect(conformance.vectors.length).toBeGreaterThanOrEqual(30);
  });

  for (const v of conformance.vectors) {
    it(v.name, () => {
      expect(sanitizeSduiDocument(v.input)).toEqual(v.output);
    });
  }

  it("exercises every node type", () => {
    const raw = JSON.stringify(conformance.vectors.map((v) => v.output));
    for (const type of SDUI_NODE_TYPES) expect(raw).toContain(`"type":"${type}"`);
  });
});

describe("SDUI schema - budgets", () => {
  it("caps the node count across the tree", () => {
    const nodes = Array.from({ length: 60 }, () => ({
      type: "panel",
      children: Array.from({ length: 10 }, () => ({ type: "text", value: "x" })),
    }));
    const doc = sanitizeSduiDocument({ version: 1, nodes });
    const total = doc.nodes.reduce((sum, n) => sum + 1 + (n.type === "panel" ? n.children.length : 0), 0);
    expect(total).toBe(SDUI_LIMITS.maxNodes);
  });

  it("caps collections", () => {
    const many = Array.from({ length: SDUI_LIMITS.maxArray + 50 }, () => ({ type: "text", value: "x" }));
    expect(sanitizeSduiDocument({ nodes: many }).nodes).toHaveLength(SDUI_LIMITS.maxArray);
    const pairs = Array.from({ length: SDUI_LIMITS.maxArray + 1 }, () => ({ k: "a", v: "b" }));
    const kv = sanitizeSduiDocument({ nodes: [{ type: "kv", pairs }] }).nodes[0] as Extract<SduiNode, { type: "kv" }>;
    expect(kv.pairs).toHaveLength(SDUI_LIMITS.maxArray);
  });

  it("gives the budget of an unknown type back", () => {
    const nodes: unknown[] = Array.from({ length: SDUI_LIMITS.maxArray - 1 }, () => ({ type: "hologram" }));
    nodes.push({ type: "text", value: "last" });
    expect(sanitizeSduiDocument({ nodes }).nodes).toEqual([{ type: "text", value: "last", tone: "default", size: "md", weight: "regular" }]);
  });

  it("bounds a chain of fallbacks by the nesting depth", () => {
    let node: unknown = { type: "text", value: "end" };
    for (let i = 0; i < 50; i++) node = { type: "hologram", fallback: node };
    expect(sanitizeSduiDocument({ nodes: [node] }).nodes).toEqual([]);
  });
});

describe("SDUI schema - hostile input", () => {
  it("never throws on garbage", () => {
    const garbage: unknown[] = [null, undefined, 42, "str", [], true, { nodes: "nope" }, { nodes: [null, 1, "x", {}] }, () => 1, Symbol("s")];
    for (const g of garbage) expect(() => sanitizeSduiDocument(g)).not.toThrow();
  });

  it("ignores prototype-pollution payloads", () => {
    const doc = sanitizeSduiDocument(
      JSON.parse(
        '{"nodes":[{"type":"text","value":"x","__proto__":{"polluted":true}},{"type":"button","label":"b","action":{"type":"invoke","name":"n","params":{"__proto__":{"polluted":true},"constructor":"c"}}}],"__proto__":{"x":1}}',
      ),
    );
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
    expect(doc.nodes).toHaveLength(2);
    const button = doc.nodes[1] as Extract<SduiNode, { type: "button" }>;
    expect(button.action).toEqual({ type: "invoke", name: "n", params: { constructor: "c" } });
  });

  it("does not split a surrogate pair when it cuts a string", () => {
    const doc = sanitizeSduiDocument({ nodes: [{ type: "text", value: "a" + "😀".repeat(600) }] });
    const value = (doc.nodes[0] as Extract<SduiNode, { type: "text" }>).value;
    expect(Array.from(value)).toHaveLength(SDUI_LIMITS.maxString);
    expect(value.endsWith("😀")).toBe(true);
  });
});

describe("SDUI schema - helpers", () => {
  it("accepts a missing version as version 1 and refuses the others", () => {
    expect(isSupportedSduiVersion({ nodes: [] })).toBe(true);
    expect(isSupportedSduiVersion({ version: 1 })).toBe(true);
    expect(isSupportedSduiVersion({ version: 2 })).toBe(false);
    expect(isSupportedSduiVersion({ version: "1" })).toBe(false);
    expect(isSupportedSduiVersion({ version: null })).toBe(false);
  });

  it("keeps only app routes a plugin may send the user to", () => {
    expect(sduiSafePath("/media/abc")).toBe("/media/abc");
    expect(sduiSafePath("/admin")).toBe("");
    expect(sduiSafePath("/media/" + "a".repeat(SDUI_LIMITS.maxString))).toBe("");
    expect(sduiSafePath(undefined)).toBe("");
  });

  it("knows whether a tree holds something to press", () => {
    const tree = (nodes: unknown[]) => sanitizeSduiDocument({ nodes }).nodes;
    expect(sduiHasInteractiveNode(tree([{ type: "text", value: "x" }, { type: "kv", pairs: [{ k: "a", v: "b" }] }]))).toBe(false);
    expect(sduiHasInteractiveNode(tree([{ type: "link", label: "dead", to: "https://example.org" }]))).toBe(false);
    expect(sduiHasInteractiveNode(tree([{ type: "button", label: "dead", action: { type: "open" } }]))).toBe(false);
    expect(sduiHasInteractiveNode(tree([{ type: "panel", children: [{ type: "link", label: "go", to: "/media/a" }] }]))).toBe(true);
    expect(sduiHasInteractiveNode(tree([{ type: "table", rows: [{ cells: ["a"], to: "/media/a" }] }]))).toBe(true);
    expect(sduiHasInteractiveNode(tree([{ type: "button", label: "r", action: { type: "refresh" } }]))).toBe(true);
  });
});

describe("SDUI schema - layers sharing an anchor", () => {
  it("groups them at the first one's place, in their order, and leaves each fill alone", () => {
    const t = (value: string) => ({ type: "text" as const, value, tone: "default" as const, size: "md" as const, weight: "regular" as const });
    const groups = groupLayers([
      { anchor: "fill", child: t("a") },
      { anchor: "top-end", child: t("b") },
      { anchor: "start", child: t("c") },
      { anchor: "top-end", child: t("d") },
      { anchor: "fill", child: t("e") },
    ]);
    expect(groups.map((g) => [g.anchor, g.children.map((c) => (c.type === "text" ? c.value : ""))])).toEqual([
      ["fill", ["a"]],
      ["top-end", ["b", "d"]],
      ["start", ["c"]],
      ["fill", ["e"]],
    ]);
  });
});
