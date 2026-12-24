/**
 * @file flow-loop.test.ts
 * @description Tests for the "for each item" loop in the editor's logic.
 *
 * Responsibility: guards suggestions, reference problems, import and parsing for loops
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseFlowJson } from "./flow-import";
import { availableVariables, referenceProblems } from "./flow-variables";
import { parseFlowRun, type FlowGraph } from "./flows-api";

const node = (id: string, type: string, x = 0, field?: string) => ({ id, type, field, position: { x, y: 0 } });

// inicio -> busca -> cada -(item)-> faz
//                         -(done)-> fim
const graph: FlowGraph = {
  nodes: [node("inicio", "trigger"), node("busca", "agent", 1), node("cada", "loop", 2, "nos.busca.saida.lista"), node("faz", "agent", 3), node("fim", "output", 4)],
  edges: [
    { source: "inicio", target: "busca" },
    { source: "busca", target: "cada" },
    { source: "cada", target: "faz", handle: "item" },
    { source: "cada", target: "fim", handle: "done" },
  ],
};
const samples = { entrada: [], outputs: { busca: [{ lista: [{ titulo: "A" }] }] } };
const paths = (nodeId: string) => availableVariables(graph, nodeId, [], samples).map((v) => v.path);

describe("variables around a loop", () => {
  it("offers the item and its fields only inside the loop", () => {
    expect(paths("faz")).toEqual(expect.arrayContaining(["item", "item.titulo", "indice", "nos.busca.saida.lista"]));
    expect(paths("faz").some((p) => p.startsWith("nos.cada"))).toBe(false);
    expect(paths("fim")).toEqual(expect.arrayContaining(["nos.cada.saida.itens", "nos.cada.saida.total"]));
    expect(paths("fim")).not.toContain("item");
  });

  it("points out references that will fail", () => {
    expect(referenceProblems("{{item.titulo}} {{indice}}", "template", graph, "faz")).toEqual([]);
    expect(referenceProblems("{{item}}", "template", graph, "fim")[0]).toContain("dentro de um loop");
    expect(referenceProblems("{{nos.cada.saida}}", "template", graph, "faz")[0]).toContain("{{item}}");
  });
});

describe("loop data", () => {
  it("imports the node type", () => {
    expect(parseFlowJson(JSON.stringify(graph), "x").ok).toBe(true);
  });

  it("reads the items of a loop step and tolerates their absence", () => {
    const run = parseFlowRun({
      id: "r",
      status: "running",
      nodes: [
        { node_id: "cada", status: "running", iterations: [{ id: "c1", index: 1, status: "waiting_approval", waiting: ["ok"] }] },
        { node_id: "x", status: "completed" },
        { node_id: "y", status: "completed", iterations: "broken" },
      ],
    });
    expect(run?.nodes.map((n) => n.iterations.length)).toEqual([1, 0, 0]);
    expect(run?.nodes[0]?.iterations[0]?.waiting).toEqual(["ok"]);
  });
});
