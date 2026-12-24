/**
 * @file flow-errors.test.ts
 * @description Tests for the error output, retries and sub-flows in the editor's logic.
 *
 * Responsibility: guards variables on the error path, import and run parsing
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseFlowJson } from "./flow-import";
import { availableVariables, referenceProblems } from "./flow-variables";
import { parseFlowRun, type FlowGraph } from "./flows-api";

const at = (id: string, type: string, x: number) => ({ id, type, position: { x, y: 0 } });
const graph: FlowGraph = {
  nodes: [at("i", "trigger", 0), at("chama", "http", 1), at("ok", "output", 2), at("falhou", "output", 3)],
  edges: [
    { source: "i", target: "chama" },
    { source: "chama", target: "ok" },
    { source: "chama", target: "falhou", handle: "error" },
  ],
};
const none = { entrada: [], outputs: {} };

describe("error output", () => {
  it("offers only the error on the error path, and the result on the other", () => {
    const paths = (node: string) =>
      availableVariables(graph, node, [], none).filter((v) => v.group === "chama").map((v) => [v.path, v.maybe]);
    expect(paths("falhou")).toEqual([["nos.chama.saida.erro", false], ["nos.chama.saida", false]]);
    expect(paths("ok")).toContainEqual(["nos.chama.saida.status", false]);
    expect(referenceProblems("{{nos.chama.saida.erro}}", "template", graph, "falhou")).toEqual([]);
  });

  it("keeps the error edge and retries when imported", () => {
    const parsed = parseFlowJson(
      JSON.stringify({ nodes: [...graph.nodes.slice(0, 1), { ...graph.nodes[1], value: "https://a.com", retries: 2 }, ...graph.nodes.slice(2)], edges: graph.edges }),
      "x",
    );
    expect(parsed.ok && parsed.doc.nodes[1]?.retries).toBe("2");
    expect(parsed.ok && parsed.doc.edges[2]?.handle).toBe("error");
  });

  it("reads the runs a step created, from old and new servers", () => {
    const run = parseFlowRun({
      id: "r",
      status: "running",
      nodes: [{ node_id: "s", status: "running", iterations: [{ id: "c" }] }],
    });
    expect(run?.nodes[0]?.iterations[0]).toMatchObject({ trigger: "", nested: [], waiting: [] });
  });
});
