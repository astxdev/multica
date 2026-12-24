/**
 * @file flow-parallel.test.ts
 * @description Tests for parallel branches and the join node in the editor's logic.
 *
 * Responsibility: guards suggestions, renames, import and parsing for parallel flows
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseFlowJson } from "./flow-import";
import { availableVariables } from "./flow-variables";
import { parseFlowRun, renameInNode, type FlowGraph } from "./flows-api";

const node = (id: string, type: string, x = 0) => ({ id, type, position: { x, y: 0 } });

// inicio -> a ------------------> juncao -> fim
//        -> cond -(true)-> b ---> juncao
const graph: FlowGraph = {
  nodes: [node("inicio", "trigger"), node("a", "agent", 1), node("cond", "condition", 2), node("b", "agent", 3), node("juncao", "join", 4), node("fim", "output", 5)],
  edges: [
    { source: "inicio", target: "a" },
    { source: "inicio", target: "cond" },
    { source: "cond", target: "b", handle: "true" },
    { source: "cond", target: "juncao", handle: "false" },
    { source: "a", target: "juncao" },
    { source: "b", target: "juncao" },
    { source: "juncao", target: "fim" },
  ],
};
const variables = (nodeId: string) => availableVariables(graph, nodeId, [], { entrada: [], outputs: {} });

describe("parallel branches", () => {
  it("marks only the nodes a condition can skip, not sibling branches", () => {
    const maybe = variables("fim").filter((v) => v.maybe).map((v) => v.group);
    expect([...new Set(maybe)]).toEqual(["b"]);
  });

  it("does not offer a sibling branch", () => {
    expect(variables("b").map((v) => v.group)).not.toContain("a");
  });

  it("offers the join output keyed by the nodes that reach it", () => {
    const paths = variables("fim").map((v) => v.path);
    expect(paths).toEqual(expect.arrayContaining(["nos.juncao.saida.a", "nos.juncao.saida.b"]));
  });

  it("renames the keys of a join output along with the node", () => {
    const output = { ...node("fim", "output"), prompt: "{{nos.juncao.saida.a.v}} {{nos.b.saida.a}}" };
    expect(renameInNode(output, "a", "resumo", new Set(["juncao"])).prompt).toBe("{{nos.juncao.saida.resumo.v}} {{nos.b.saida.a}}");
  });

  it("imports a join node", () => {
    const parsed = parseFlowJson(JSON.stringify(graph), "x");
    expect(parsed.ok).toBe(true);
  });
});

describe("run detail", () => {
  it("reads the active nodes", () => {
    expect(parseFlowRun({ id: "r", status: "running", active_nodes: ["a", "b"] })?.active_nodes).toEqual(["a", "b"]);
  });

  it("survives a missing or malformed list", () => {
    expect(parseFlowRun({ id: "r", status: "running" })?.active_nodes).toEqual([]);
    expect(parseFlowRun({ id: "r", status: "running", active_nodes: null })?.active_nodes).toEqual([]);
    expect(parseFlowRun({ id: "r", status: "running", active_nodes: "a" })?.active_nodes).toEqual([]);
  });
});
