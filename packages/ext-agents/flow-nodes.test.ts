/**
 * @file flow-nodes.test.ts
 * @description Tests for the switch, set and wait nodes in the editor's logic.
 *
 * Responsibility: guards case outputs, suggestions and import
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseFlowJson } from "./flow-import";
import { availableVariables } from "./flow-variables";
import { remapCaseEdges, switchCases, type FlowGraph } from "./flows-api";

const node = (id: string, type: string, extra: Record<string, string> = {}) => ({ id, type, position: { x: 0, y: 0 }, ...extra });

describe("switch outputs", () => {
  const edges = [
    { source: "s", target: "a", sourceHandle: "um" },
    { source: "s", target: "b", sourceHandle: "dois" },
    { source: "s", target: "c", sourceHandle: "default" },
    { source: "outro", target: "a", sourceHandle: "um" },
  ];
  const handles = (from: string, to: string) => remapCaseEdges(edges, "s", from, to).map((e) => e.sourceHandle);

  it("reads one case per line", () => {
    expect(switchCases(" um \n\ndois")).toEqual(["um", "dois"]);
  });
  it("keeps the connection of a case being renamed", () => {
    expect(handles("um\ndois", "uno\ndois")).toEqual(["uno", "dois", "default", "um"]);
  });
  it("drops the connection of a removed case only", () => {
    expect(handles("um\ndois", "dois")).toEqual(["dois", "default", "um"]);
    expect(handles("um\ndois", "um\ndois\ntres")).toEqual(["um", "dois", "default", "um"]);
  });
});

// inicio -> s -(um)-> d
//             -(default)-> e      both -> f
const graph: FlowGraph = {
  nodes: [node("inicio", "trigger"), node("s", "switch", { value: "um" }), node("d", "set", { prompt: '{"nome": "x"}' }), node("e", "wait"), node("f", "output")],
  edges: [
    { source: "inicio", target: "s" },
    { source: "s", target: "d", handle: "um" },
    { source: "s", target: "e", handle: "default" },
    { source: "d", target: "f" },
    { source: "e", target: "f" },
  ],
};

describe("new node types", () => {
  it("suggests their fields and marks the ones that may not run", () => {
    const found = availableVariables(graph, "f", [], { entrada: [], outputs: {} });
    const at = (path: string) => found.find((v) => v.path === path);
    expect(at("nos.s.saida.caso")?.maybe).toBe(false);
    expect(at("nos.d.saida.nome")?.maybe).toBe(true);
    expect(at("nos.e.saida.ate")?.maybe).toBe(true);
  });
  it("are known on import", () => {
    expect(parseFlowJson(JSON.stringify(graph), "x").ok).toBe(true);
  });
});
