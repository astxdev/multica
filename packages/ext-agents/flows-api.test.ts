/**
 * @file flows-api.test.ts
 * @description Parsing and contract-compatibility tests for flows.
 *
 * Responsibility: guards the UI against response drift and covers RF-27
 * Layer: web (fork package)
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { contractWarnings, flowsApi, parseFlowDetail, parseFlowRun, parseFlowRuns, parseFlows, renameInNode, toNodeId } from "./flows-api";

const request = vi.hoisted(() => vi.fn<(path: string, init?: unknown) => Promise<unknown>>());
vi.mock("@multica/core/api", () => ({ api: { extRequest: request } }));

describe("flow parsers", () => {
  it.each([null, "x", [{ name: "sem id" }]])("fall back on %j", (data) => {
    expect(parseFlows(data)).toEqual([]);
    expect(parseFlowRuns(data)).toEqual([]);
    expect(parseFlowDetail(data)).toBeNull();
    expect(parseFlowRun(data)).toBeNull();
  });

  it("accepts a draft with null arrays", () => {
    expect(parseFlows([{ id: "f", draft: { nodes: null, edges: null } }])[0]?.draft).toEqual({ nodes: [], edges: [] });
  });
});

describe("contractWarnings", () => {
  const graph = {
    nodes: [
      { id: "a", type: "agent", agent_id: "1", position: { x: 0, y: 0 } },
      { id: "b", type: "agent", agent_id: "2", position: { x: 0, y: 0 } },
    ],
    edges: [{ source: "a", target: "b" }],
  };
  const agents = (properties: Record<string, unknown>) => [
    { id: "1", name: "A", input_schema: null, output_schema: { properties } },
    { id: "2", name: "B", input_schema: { required: ["titulo"] }, output_schema: null },
  ];

  it("warns when a required field is not declared upstream", () => {
    expect(contractWarnings(graph, agents({}))).toHaveLength(1);
  });

  it("is quiet when the output covers the input", () => {
    expect(contractWarnings(graph, agents({ titulo: {} }))).toEqual([]);
  });

  const through = (...middle: { id: string; type: string; handle?: string }[]) => {
    const ids = ["a", ...middle.map((m) => m.id), "b"];
    return {
      nodes: [...graph.nodes, ...middle.map(({ id, type }) => ({ id, type, position: { x: 0, y: 0 } }))],
      edges: ids.slice(1).map((target, i) => ({ source: ids[i]!, target, handle: middle[i - 1]?.handle })),
    };
  };

  it.each([
    ["a condition", through({ id: "c", type: "condition", handle: "true" })],
    ["an approval", through({ id: "p", type: "approval" })],
    ["both", through({ id: "c", type: "condition", handle: "false" }, { id: "p", type: "approval" })],
  ])("warns across %s", (_, g) => {
    expect(contractWarnings(g, agents({}))).toEqual(['A saída de "a" não declara titulo, que "b" exige.']);
    expect(contractWarnings(g, agents({ titulo: {} }))).toEqual([]);
  });

  it("warns once when both branches of a condition reach the same agent", () => {
    const g = through({ id: "c", type: "condition", handle: "true" });
    g.edges.push({ source: "c", target: "b", handle: "false" });
    expect(contractWarnings(g, agents({}))).toHaveLength(1);
  });

  it("terminates on a draft with a cycle of pass-through nodes", () => {
    const g = through({ id: "c", type: "condition", handle: "true" }, { id: "p", type: "approval" });
    g.edges.push({ source: "p", target: "c", handle: undefined });
    expect(contractWarnings(g, agents({}))).toHaveLength(1);
  });

  it("is quiet when the target has no contract", () => {
    const loose = agents({}).map((a) => ({ ...a, input_schema: null }));
    expect(contractWarnings(graph, loose)).toEqual([]);
  });
});

describe("node rename", () => {
  const position = { x: 0, y: 0 };

  it.each([
    ["Pesquisa de Mercado", "pesquisa_de_mercado"],
    ["  Revisão! ", "revisao"],
    ["!!!", ""],
  ])("turns %j into %j", (typed, id) => {
    expect(toNodeId(typed)).toBe(id);
  });

  it("renames the node itself", () => {
    expect(renameInNode({ id: "agent_1", type: "agent", position }, "agent_1", "pesquisa").id).toBe("pesquisa");
  });

  it.each(["comment_children", "publish_social", "send_approval"])("follows a rename in the source step of a %s node", (type) => {
    const node = renameInNode({ id: "pub", type, position, field: "agent_1" }, "agent_1", "pesquisa");
    expect(node.field).toBe("pesquisa");
    // Another step's id that merely looks similar is left alone.
    expect(renameInNode({ id: "pub", type, position, field: "agent_10" }, "agent_1", "pesquisa").field).toBe("agent_10");
    // A condition keeps using dotted paths.
    expect(renameInNode({ id: "c", type: "condition", position, field: "agent_1" }, "agent_1", "pesquisa").field).toBe("agent_1");
  });

  it("rewrites only the references to the renamed node", () => {
    const node = renameInNode(
      {
        id: "out",
        type: "output",
        position,
        prompt: "{{nos.agent_1.saida.texto}} {{ nos.agent_1 }} {{nos.agent_10.saida.texto}} {{entrada.agent_1}} agent_1",
      },
      "agent_1",
      "pesquisa",
    );
    expect(node.id).toBe("out");
    expect(node.prompt).toBe(
      "{{nos.pesquisa.saida.texto}} {{ nos.pesquisa }} {{nos.agent_10.saida.texto}} {{entrada.agent_1}} agent_1",
    );
  });

  it("rewrites a condition field", () => {
    const node = { id: "c", type: "condition", position, field: "nos.agent_1.saida.nota" };
    expect(renameInNode(node, "agent_1", "pesquisa").field).toBe("nos.pesquisa.saida.nota");
  });
});

describe("flowsApi.duplicate", () => {
  const draft = {
    nodes: [{ id: "inicio", type: "trigger", position: { x: 0, y: 0 } }],
    edges: [],
  };
  const flow = { id: "origem", name: "SEO", draft, service: null };

  afterEach(() => request.mockReset());

  it("creates a new flow and saves the original draft into it", async () => {
    request.mockResolvedValueOnce({ id: "copia" }).mockResolvedValue(undefined);
    await expect(flowsApi.duplicate(flow)).resolves.toBe("copia");
    expect(request.mock.calls).toEqual([
      ["/flows", { method: "POST", body: { name: "SEO (cópia)" } }],
      ["/flows/copia", { method: "PUT", body: { name: "SEO (cópia)", draft } }],
    ]);
  });

  it("removes the copy when the draft cannot be saved", async () => {
    request
      .mockResolvedValueOnce({ id: "copia" })
      .mockRejectedValueOnce(new Error("boom"))
      .mockResolvedValue(undefined);
    await expect(flowsApi.duplicate(flow)).rejects.toThrow("boom");
    expect(request).toHaveBeenLastCalledWith("/flows/copia", { method: "DELETE", body: undefined });
  });

  it.each([null, {}, { id: 1 }])("rejects a malformed create response: %j", async (response) => {
    request.mockResolvedValue(response);
    await expect(flowsApi.duplicate(flow)).rejects.toThrow(/não devolveu/);
  });
});

describe("test runs", () => {
  const graph = { nodes: [], edges: [] };
  afterEach(() => request.mockReset());

  it("returns the id of the started test", async () => {
    request.mockResolvedValue({ id: "t1" });
    await expect(flowsApi.startTest("f1", { tema: "x" }, graph)).resolves.toBe("t1");
    expect(request).toHaveBeenCalledWith("/flows/f1/test-runs", { method: "POST", body: { input: { tema: "x" }, graph } });
  });

  it.each([null, {}, { id: 3 }])("rejects a malformed start response: %j", async (response) => {
    request.mockResolvedValue(response);
    await expect(flowsApi.startTest("f1", {}, graph)).rejects.toThrow(/não devolveu/);
  });

  it("reads current_node and tolerates a server that does not send it", () => {
    expect(parseFlowRun({ id: "r", status: "paused", current_node: "copy" })?.current_node).toBe("copy");
    expect(parseFlowRun({ id: "r", status: "running" })?.current_node).toBe("");
  });
});
