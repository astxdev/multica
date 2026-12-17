/**
 * @file flow-variables.test.ts
 * @description Tests for variable discovery, completion and reference checks.
 *
 * Responsibility: guards what the flow editor suggests and warns about
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import {
  applyCompletion,
  availableVariables,
  filterVariables,
  findCompletion,
  referenceProblems,
  type FlowSamples,
} from "./flow-variables";
import type { FlowAgent, FlowGraph } from "./flows-api";

const node = (id: string, type: string, x: number, agent_id?: string) => ({ id, type, agent_id, position: { x, y: 0 } });

// inicio -> analista -> cond -(true)-> revisor -> copy
//                            -(false)-----------> copy
const graph: FlowGraph = {
  nodes: [
    node("inicio", "trigger", 0),
    node("analista", "agent", 1, "a1"),
    node("cond", "condition", 2),
    node("revisor", "agent", 3, "a2"),
    node("copy", "agent", 4, "a2"),
  ],
  edges: [
    { source: "inicio", target: "analista" },
    { source: "analista", target: "cond" },
    { source: "cond", target: "revisor", handle: "true" },
    { source: "cond", target: "copy", handle: "false" },
    { source: "revisor", target: "copy" },
  ],
};
const agents: FlowAgent[] = [
  { id: "a1", name: "Analista", input_schema: null, output_schema: { properties: { volume: {} } } },
  { id: "a2", name: "Texto", input_schema: null, output_schema: null },
];
const none: FlowSamples = { entrada: [], outputs: {} };
const paths = (nodeId: string, samples = none) => availableVariables(graph, nodeId, agents, samples).map((v) => v.path);

describe("availableVariables", () => {
  it("offers only the input to the first node", () => {
    expect(paths("analista")).toEqual(["entrada"]);
  });

  it("does not offer nodes that come later", () => {
    expect(paths("cond")).toEqual(["entrada", "nos.analista.saida.volume", "nos.analista.saida"]);
  });

  it("uses the contract, the node type or texto when nothing has run", () => {
    expect(paths("copy")).toEqual([
      "entrada",
      "nos.analista.saida.volume", "nos.analista.saida",
      "nos.cond.saida.resultado", "nos.cond.saida",
      "nos.revisor.saida.texto", "nos.revisor.saida",
    ]);
  });

  it("marks nodes that only run on one branch", () => {
    const maybe = availableVariables(graph, "copy", agents, none).filter((v) => v.maybe).map((v) => v.group);
    expect([...new Set(maybe)]).toEqual(["revisor"]);
  });

  it("prefers the fields seen in runs, with the most recent value", () => {
    const samples: FlowSamples = {
      entrada: [],
      outputs: { analista: [{ titulo: { sugestao: "novo" } }, { titulo: { sugestao: "velho" }, lista: ["x", "y"] }] },
    };
    const found = availableVariables(graph, "cond", agents, samples).filter((v) => v.group === "analista");
    expect(found.map((v) => [v.path, v.preview])).toEqual([
      ["nos.analista.saida.titulo", '{"sugestao":"novo"}'],
      ["nos.analista.saida.titulo.sugestao", "novo"],
      ["nos.analista.saida.lista", '["x","y"]'],
      ["nos.analista.saida.lista.0", "x"],
      ["nos.analista.saida", ""],
    ]);
  });

  it("lists input fields and skips keys the syntax cannot address", () => {
    const samples: FlowSamples = { entrada: [{ tema: "jiu", "com espaço": 1, "a.b": 2 }], outputs: {} };
    expect(paths("analista", samples)).toEqual(["entrada.tema", "entrada"]);
  });
});

describe("findCompletion", () => {
  it.each([
    ["base em {{", 10, { start: 8, end: 10, query: "" }],
    ["base em {{vol", 13, { start: 8, end: 13, query: "vol" }],
    ["a {{ent}} b", 7, { start: 2, end: 9, query: "ent" }],
    ["a {{entrada.x}} b", 17, null],
    ["sem chaves", 5, null],
    ["uma {so", 7, null],
  ])("%j at %i", (text, caret, expected) => {
    expect(findCompletion(text, caret, "template")).toEqual(expected);
  });

  it("treats the whole value as the query in a path field", () => {
    expect(findCompletion("nos.ana", 3, "path")).toEqual({ start: 0, end: 7, query: "nos.ana" });
  });
});

describe("applyCompletion", () => {
  it("replaces an existing placeholder without nesting braces", () => {
    const text = "a {{ent}} b";
    const completion = findCompletion(text, 7, "template");
    expect(completion && applyCompletion(text, completion, "entrada.tema", "template")).toEqual({ text: "a {{entrada.tema}} b", caret: 18 });
  });

  it("writes a bare path in a path field", () => {
    expect(applyCompletion("vol", { start: 0, end: 3, query: "vol" }, "nos.a.saida.volume", "path").text).toBe("nos.a.saida.volume");
  });
});

describe("filterVariables", () => {
  it("matches path or label, ignoring case", () => {
    const all = availableVariables(graph, "copy", agents, none);
    expect(filterVariables(all, "VOL").map((v) => v.path)).toEqual(["nos.analista.saida.volume"]);
    expect(filterVariables(all, "inteira")).toHaveLength(4);
  });
});

describe("referenceProblems", () => {
  it.each([
    ["{{entrada.qualquer}} {{nos.analista.saida.qualquer}}", []],
    ["{{nos.analsta.saida.texto}}", ['Não existe um nó chamado "analsta".']],
    ["{{nos.copy.saida.texto}}", ['O nó "copy" não vem antes deste no fluxo.']],
    ["{{nos.analista.texto}}", ['Falta o "saida" depois do nome do nó: nos.analista.saida']],
    ["{{nós.analista.saida.texto}}", ['"nós.analista.saida.texto" precisa começar com entrada ou nos.']],
    ["ainda digitando {{nos.ana", []],
  ])("%j", (text, expected) => {
    expect(referenceProblems(text, "template", graph, "cond")).toEqual(expected);
  });

  it("checks a bare path and accepts an empty one", () => {
    expect(referenceProblems("nos.revisor.saida.texto", "path", graph, "cond")).toHaveLength(1);
    expect(referenceProblems("  ", "path", graph, "cond")).toEqual([]);
  });
});
