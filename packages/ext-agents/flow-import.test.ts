/**
 * @file flow-import.test.ts
 * @description Tests for reading a flow from JSON and importing it as a draft.
 *
 * Responsibility: format variants, validation messages, layout, agent resolution and the
 * order of writes (including cleanup when a write fails).
 * Layer: web (fork package)
 */
import { describe, expect, it, vi } from "vitest";
import { importFlow, layoutNodes, parseFlowJson, resolveAgents, type FlowDocument, type FlowImportDeps } from "./flow-import";

const graph = {
  nodes: [
    { id: "inicio", type: "trigger" },
    { id: "analise", type: "agent", agent: "SEO-Analyst-Mavi", prompt: "Analise {{entrada}}" },
    { id: "fim", type: "output" },
  ],
  edges: [
    { source: "inicio", target: "analise" },
    { source: "analise", target: "fim" },
  ],
};

const parse = (value: unknown, name = "Fallback") => parseFlowJson(JSON.stringify(value), name);

describe("parseFlowJson", () => {
  it("reads the portable format and keeps the file's name", () => {
    const result = parse({ name: "Planejamento mensal", ...graph });
    expect(result).toMatchObject({ ok: true, doc: { name: "Planejamento mensal" } });
  });

  it("reads what GET /flows/:id returns", () => {
    const result = parse({ id: "x", name: "Copiado", draft: graph, service: { version: 2 } });
    expect(result).toMatchObject({ ok: true, doc: { name: "Copiado" } });
    expect(result.ok && result.doc.nodes).toHaveLength(3);
  });

  it("uses the fallback name for a bare graph", () => {
    expect(parse(graph, "Fluxo importado")).toMatchObject({ ok: true, doc: { name: "Fluxo importado" } });
  });

  it("turns numbers and booleans in a condition value into strings", () => {
    const result = parse({ nodes: [{ id: "a", type: "trigger" }, { id: "c", type: "condition", field: "x", operator: "equals", value: 5 }], edges: [] });
    expect(result.ok && result.doc.nodes[1]?.value).toBe("5");
  });

  it.each([
    ["", "Cole o JSON"],
    ["{nao e json", "não é um JSON válido"],
    ["[]", "precisa ser um objeto"],
    [JSON.stringify({ edges: [] }), "fora do formato"],
    [JSON.stringify({ nodes: "x" }), "fora do formato"],
  ])("rejects %j", (raw, message) => {
    const result = parseFlowJson(raw, "x");
    expect(result.ok).toBe(false);
    expect(!result.ok && result.errors.join(" ")).toContain(message);
  });

  it("reports every structural problem at once", () => {
    const result = parse({
      nodes: [
        { id: "Inicio", type: "trigger" },
        { id: "a", type: "robot" },
        { id: "a", type: "output" },
      ],
      edges: [{ source: "a", target: "fantasma" }],
    });
    const errors = !result.ok ? result.errors.join("\n") : "";
    expect(errors).toContain('"Inicio" só pode ter');
    expect(errors).toContain('Tipo de nó desconhecido em "a"');
    expect(errors).toContain('mais de um nó com o identificador "a"');
    expect(errors).toContain('"fantasma"');
  });

  it.each([[0], [2]])("requires exactly one trigger (%i given)", (count) => {
    const nodes = Array.from({ length: count }, (_, i) => ({ id: `t${i}`, type: "trigger" }));
    const result = parse({ nodes: [...nodes, { id: "fim", type: "output" }], edges: [] });
    expect(!result.ok && result.errors.join(" ")).toContain("exatamente um nó do tipo trigger");
  });

  it("accepts an incomplete draft: prompts and connections are checked on publish", () => {
    expect(parse({ nodes: [{ id: "inicio", type: "trigger" }, { id: "a", type: "agent" }], edges: [] }).ok).toBe(true);
  });

  it("refuses text over the size limit", () => {
    expect(parseFlowJson(" ".repeat(900_001), "x").ok).toBe(false);
  });
});

describe("layoutNodes", () => {
  const nodes = [
    { id: "inicio", type: "trigger" },
    { id: "a", type: "agent" },
    { id: "b", type: "agent" },
    { id: "solto", type: "approval" },
  ];
  const edges = [{ source: "inicio", target: "a" }, { source: "inicio", target: "b" }];

  it("stacks nodes by distance from the trigger and spreads siblings", () => {
    const positions = Object.fromEntries(layoutNodes(nodes, edges).map((n) => [n.id, n.position]));
    expect(positions.inicio).toEqual({ x: 0, y: 0 });
    expect(positions.a).toEqual({ x: 0, y: 160 });
    expect(positions.b).toEqual({ x: 280, y: 160 });
  });

  it("puts unreachable nodes below everything else", () => {
    expect(layoutNodes(nodes, edges).find((n) => n.id === "solto")?.position.y).toBe(320);
  });

  it("keeps positions the file already has and survives cycles", () => {
    const placed = [{ id: "inicio", type: "trigger", position: { x: 9, y: 9 } }, { id: "a", type: "agent" }];
    const result = layoutNodes(placed, [{ source: "inicio", target: "a" }, { source: "a", target: "inicio" }]);
    expect(result[0]?.position).toEqual({ x: 9, y: 9 });
    expect(result[1]?.position).toEqual({ x: 0, y: 160 });
  });
});

describe("resolveAgents", () => {
  const agents = [{ id: "ag-1", name: "seo-analyst-mavi" }];

  it("matches by name ignoring case and spaces, and drops the name field", () => {
    const { nodes, warnings } = resolveAgents([{ id: "a", type: "agent", agent: " SEO-Analyst-Mavi " }], agents);
    expect(nodes[0]).toMatchObject({ id: "a", agent_id: "ag-1" });
    expect(nodes[0]).not.toHaveProperty("agent");
    expect(warnings).toEqual([]);
  });

  it("keeps an agent_id that exists in this workspace", () => {
    expect(resolveAgents([{ id: "a", type: "agent", agent_id: "ag-1" }], agents).nodes[0]?.agent_id).toBe("ag-1");
  });

  it.each([
    [{ agent: "nao-existe" }, '"nao-existe"'],
    [{ agent_id: "de-outro-workspace" }, "do arquivo"],
    [{}, "Nenhum agente"],
  ])("warns and leaves the node without agent for %j", (extra, text) => {
    const { nodes, warnings } = resolveAgents([{ id: "a", type: "agent", ...extra }], agents);
    expect(nodes[0]).not.toHaveProperty("agent_id");
    expect(warnings[0]).toContain(text);
  });

  it("resolves the agent of a comment_children node by name too", () => {
    const { nodes, warnings } = resolveAgents(
      [{ id: "agendar", type: "comment_children", field: "analise", agent: "SEO-Analyst-Mavi", prompt: "agende" }],
      agents,
    );
    expect(nodes[0]).toMatchObject({ agent_id: "ag-1", field: "analise" });
    expect(warnings).toEqual([]);
  });

  it("accepts comment_children as a node type", () => {
    const parsed = parse({ nodes: [...graph.nodes.slice(0, 2), { id: "agendar", type: "comment_children", field: "analise" }, graph.nodes[2]], edges: [] });
    expect(parsed.ok).toBe(true);
  });

  it("does not touch other node types", () => {
    const { nodes, warnings } = resolveAgents([{ id: "c", type: "condition", field: "entrada.x", operator: "exists" }], agents);
    expect(nodes[0]).toMatchObject({ field: "entrada.x", operator: "exists" });
    expect(warnings).toEqual([]);
  });
});

describe("publish_social import", () => {
  const social: FlowDocument = {
    name: "Social",
    nodes: [
      { id: "inicio", type: "trigger" },
      { id: "propostas", type: "agent", agent: "seo-analyst-mavi", prompt: "p" },
      { id: "publicar", type: "publish_social", field: "propostas", connection: "cliente x" },
      { id: "fim", type: "output" },
    ],
    edges: [
      { source: "inicio", target: "propostas" },
      { source: "propostas", target: "publicar" },
      { source: "publicar", target: "fim" },
    ],
  };
  const base = (over: Partial<FlowImportDeps> = {}): FlowImportDeps => ({
    create: async () => "flow-1",
    agents: async () => [{ id: "ag-1", name: "seo-analyst-mavi" }],
    save: vi.fn(async () => {}),
    remove: async () => {},
    ...over,
  });

  it("accepts publish_social as a node type", () => {
    expect(parse({ nodes: social.nodes, edges: social.edges }).ok).toBe(true);
  });

  it("resolves the connection by name and drops the portable field", async () => {
    const deps = base({ connections: async () => [{ id: "conn-1", name: "Cliente X" }] });
    const result = await importFlow(social, deps);
    expect(result.warnings).toEqual([]);
    const saved = vi.mocked(deps.save).mock.calls[0]?.[2].nodes.find((n) => n.id === "publicar");
    expect(saved).toMatchObject({ value: "conn-1", field: "propostas" });
    expect(saved).not.toHaveProperty("connection");
  });

  it("warns and leaves the node without a connection when none matches", async () => {
    const deps = base({ connections: async () => [{ id: "conn-1", name: "Outro" }] });
    const result = await importFlow(social, deps);
    expect(result.warnings.join(" ")).toContain('"cliente x"');
    expect(vi.mocked(deps.save).mock.calls[0]?.[2].nodes.find((n) => n.id === "publicar")?.value).toBeUndefined();
  });

  it("does not ask for connections when no node needs one", async () => {
    const connections = vi.fn(async () => []);
    const plain: FlowDocument = { ...social, nodes: social.nodes.filter((n) => n.type !== "publish_social"), edges: [] };
    await importFlow(plain, base({ connections }));
    expect(connections).not.toHaveBeenCalled();
  });
});

describe("importFlow", () => {
  const doc = (): FlowDocument => {
    const parsed = parse({ name: "Mensal", ...graph });
    if (!parsed.ok) throw new Error("fixture is invalid");
    return parsed.doc;
  };
  const deps = (over: Partial<FlowImportDeps> = {}) => {
    const calls: string[] = [];
    const value: FlowImportDeps = {
      create: vi.fn(async () => { calls.push("create"); return "flow-1"; }),
      agents: vi.fn(async () => { calls.push("agents"); return [{ id: "ag-1", name: "seo-analyst-mavi" }]; }),
      save: vi.fn(async () => { calls.push("save"); }),
      remove: vi.fn(async () => { calls.push("remove"); }),
      ...over,
    };
    return { calls, value };
  };

  it("creates, resolves agents against the new flow, then saves a laid-out draft", async () => {
    const { calls, value } = deps();
    const result = await importFlow(doc(), value);
    expect(calls).toEqual(["create", "agents", "save"]);
    expect(result).toEqual({ id: "flow-1", warnings: [] });
    const saved = vi.mocked(value.save).mock.calls[0];
    expect(saved?.[1]).toBe("Mensal");
    expect(saved?.[2].nodes.map((n) => [n.id, n.agent_id, n.position.y])).toEqual([["inicio", undefined, 0], ["analise", "ag-1", 160], ["fim", undefined, 320]]);
    expect(saved?.[2].edges).toHaveLength(2);
  });

  it("returns warnings for agents it could not match", async () => {
    const { value } = deps({ agents: async () => [] });
    expect((await importFlow(doc(), value)).warnings).toHaveLength(1);
  });

  it("removes the half-made flow when saving fails and reports the original error", async () => {
    const { calls, value } = deps({ save: async () => { throw new Error("falhou ao salvar"); } });
    await expect(importFlow(doc(), value)).rejects.toThrow("falhou ao salvar");
    expect(calls).toEqual(["create", "agents", "remove"]);
  });

  it("does not hide the original error when the cleanup fails too", async () => {
    const { value } = deps({ agents: async () => { throw new Error("sem agentes"); }, remove: async () => { throw new Error("sem remover"); } });
    await expect(importFlow(doc(), value)).rejects.toThrow("sem agentes");
  });

  it("writes nothing when the flow cannot be created", async () => {
    const { calls, value } = deps({ create: async () => { throw new Error("nome em uso"); } });
    await expect(importFlow(doc(), value)).rejects.toThrow("nome em uso");
    expect(calls).toEqual([]);
  });
});
