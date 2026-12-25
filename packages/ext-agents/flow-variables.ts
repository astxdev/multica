/**
 * @file flow-variables.ts
 * @description Which variables a flow node can reference, and how they are completed in text.
 *
 * Responsibility: variable discovery, completion and reference checking. Pure logic.
 * The path syntax mirrors flowScope in server/internal/ext/flow_graph.go.
 * Layer: web (fork package)
 *
 * @example
 * const variables = availableVariables(graph, "copywriter", agents, samples)
 */
import { z } from "zod";
import { switchCases, type FlowAgent, type FlowGraph, type FlowNode } from "./flows-api";

export type FlowVariable = {
  /** Path as the engine reads it, without braces: nos.analista.saida.volume */
  path: string;
  /** Heading it is listed under: "Entrada" or the node id. */
  group: string;
  label: string;
  /** Value seen in a previous run or in the test input; "" when unknown. */
  preview: string;
  /** The node only runs on some branches, so the value may be missing. */
  maybe: boolean;
};

export type FlowSamples = {
  /** Trigger inputs, most relevant first (test input, then past runs). */
  entrada: unknown[];
  /** Outputs seen per node id, most recent first. */
  outputs: Record<string, unknown[]>;
};

const MAX_DEPTH = 3;
const recordSchema = z.record(z.string(), z.unknown());

function asRecord(value: unknown): Record<string, unknown> | null {
  if (Array.isArray(value)) return null;
  const parsed = recordSchema.safeParse(value);
  return parsed.success ? parsed.data : null;
}

function preview(value: unknown): string {
  const text = typeof value === "string" ? value : (JSON.stringify(value) ?? "");
  const flat = text.replace(/\s+/g, " ");
  return flat.length > 60 ? `${flat.slice(0, 59)}…` : flat;
}

/**
 * Lists the paths inside a value. Keys with dots, spaces or braces are left
 * out: the placeholder syntax has no way to address them.
 */
function pathsIn(value: unknown, depth = 1): [path: string, value: unknown][] {
  const record = asRecord(value);
  const entries = Array.isArray(value)
    ? value.slice(0, 1).map((item, i): [string, unknown] => [String(i), item])
    : Object.entries(record ?? {}).filter(([key]) => /^[^.{}\s]+$/.test(key));
  return entries.flatMap(([key, child]) => [
    [key, child] as [string, unknown],
    ...(depth < MAX_DEPTH
      ? pathsIn(child, depth + 1).map(([sub, v]): [string, unknown] => [`${key}.${sub}`, v])
      : []),
  ]);
}

/** Ids of every node with a path of edges leading to nodeId. */
function ancestorsOf(graph: FlowGraph, nodeId: string): Set<string> {
  const found = new Set<string>();
  const pending = [nodeId];
  for (let id = pending.pop(); id !== undefined; id = pending.pop()) {
    for (const edge of graph.edges) {
      if (edge.target !== id || found.has(edge.source)) continue;
      found.add(edge.source);
      pending.push(edge.source);
    }
  }
  found.delete(nodeId);
  return found;
}

/**
 * Maps every node inside a loop to that loop: the nodes after its "item"
 * handle. Mirrors bodies() in flow_loop.go.
 */
export function loopBodies(graph: FlowGraph): Map<string, string> {
  const bodies = new Map<string, string>();
  for (const loop of graph.nodes.filter((n) => n.type === "loop")) {
    const pending = graph.edges.filter((e) => e.source === loop.id && e.handle === "item").map((e) => e.target);
    for (let id = pending.pop(); id !== undefined; id = pending.pop()) {
      if (bodies.has(id)) continue;
      bodies.set(id, loop.id);
      pending.push(...graph.edges.filter((e) => e.source === id).map((e) => e.target));
    }
  }
  return bodies;
}

/** Reads a dotted path out of a sample value. */
function valueAt(value: unknown, keys: string[]): unknown {
  return keys.reduce<unknown>((current, key) => (Array.isArray(current) ? current[Number(key)] : asRecord(current)?.[key]), value);
}

/** The first element seen in the list a loop goes through, per sample. */
function itemSamples(list: string, samples: FlowSamples): unknown[] {
  const [root, ...rest] = list.trim().split(".");
  const sources = root === "entrada" ? samples.entrada : (samples.outputs[rest[0] ?? ""] ?? []);
  const keys = root === "entrada" ? rest : rest.slice(2);
  return sources.flatMap((sample) => {
    const found = valueAt(sample, keys);
    return Array.isArray(found) && found.length > 0 ? [found[0]] : [];
  });
}

/** Above this, every branch combination is not worth enumerating. */
const MAX_OUTCOMES = 4096;

/** Nodes that run when each condition takes the given handle. Mirrors frontier() in flow_state.go. */
function executedNodes(graph: FlowGraph, branches: Map<string, string>): Set<string> {
  const executed = new Set(graph.nodes.filter((n) => n.type === "trigger").map((n) => n.id));
  for (let changed = true; changed; ) {
    changed = false;
    for (const edge of graph.edges) {
      if (!executed.has(edge.source) || executed.has(edge.target)) continue;
      const taken = branches.get(edge.source);
      if (taken !== undefined && taken !== (edge.handle ?? "")) continue;
      executed.add(edge.target);
      changed = true;
    }
  }
  return executed;
}

/** Whether a failure of the node goes down its error output. */
const catches = (graph: FlowGraph, id: string) => graph.edges.some((e) => e.source === id && e.handle === "error");

/** Whether `target` is reached through the error output of `source`. */
function onErrorPath(graph: FlowGraph, source: string, target: string): boolean {
  const seen = new Set<string>();
  const pending = graph.edges.filter((e) => e.source === source && e.handle === "error").map((e) => e.target);
  for (let id = pending.pop(); id !== undefined; id = pending.pop()) {
    if (seen.has(id)) continue;
    seen.add(id);
    pending.push(...graph.edges.filter((e) => e.source === id).map((e) => e.target));
  }
  return seen.has(target);
}

/**
 * Every way the conditions and switches of the graph can go. A node that runs in
 * one of them without another may find that other one's output missing.
 */
function branchOutcomes(graph: FlowGraph): Set<string>[] {
  let choices: [string, string][][] = [[]];
  for (const node of graph.nodes) {
    const handles = node.type === "condition" ? ["true", "false"]
      : node.type === "switch" ? [...switchCases(node.value), "default"]
      : catches(graph, node.id) ? ["", "error"]
      : [];
    if (handles.length === 0 || choices.length * handles.length > MAX_OUTCOMES) continue;
    choices = choices.flatMap((chosen) => handles.map((handle): [string, string][] => [...chosen, [node.id, handle]]));
  }
  return choices.map((chosen) => executedNodes(graph, new Map(chosen)));
}

function keysOfJson(text: string): string[] {
  try {
    return Object.keys(asRecord(JSON.parse(text)) ?? {});
  } catch {
    return []; // still being typed
  }
}

/** Fields a node is known to produce even if it has never run. */
function declaredFields(node: FlowNode, agents: FlowAgent[], graph: FlowGraph): string[] {
  switch (node.type) {
    case "join":
      return graph.edges.filter((e) => e.target === node.id).map((e) => e.source);
    case "loop":
      return ["itens", "total"];
    case "switch":
      return ["caso", "valor"];
    case "wait":
      return ["ate"];
    case "http":
      return ["status", "corpo", "tipo"];
    case "set":
      return keysOfJson(node.prompt ?? "");
    case "condition":
      return ["resultado"];
    case "approval":
      return ["aprovado"];
    case "comment_children":
      return ["comentadas", "issues"];
    case "send_approval":
      return ["enviados", "ja_enviados", "links", "contato", "simulado"];
    case "publish_social":
      return ["enfileirados", "posts", "conexao", "simulado"];
    case "agent": {
      const contract = asRecord(agents.find((a) => a.id === node.agent_id)?.output_schema?.properties);
      return contract ? Object.keys(contract) : ["texto"];
    }
    default:
      return [];
  }
}

/** Merges the paths of several samples; the first sample that has a path provides its preview. */
function sampledPaths(samples: unknown[]): Map<string, string> {
  const paths = new Map<string, string>();
  for (const sample of samples) {
    for (const [path, value] of pathsIn(sample)) {
      if (!paths.has(path)) paths.set(path, preview(value));
    }
  }
  return paths;
}

/**
 * Lists what a node can reference: the trigger input plus the output of every
 * node that comes before it. Fields come from previous runs when there are
 * any, otherwise from the agent's output contract or the node type.
 *
 * @param graph - The flow being edited
 * @param nodeId - Node whose text is being written
 * @param agents - Agents with their output contracts
 * @param samples - Inputs and outputs already seen
 * @returns Variables grouped by origin: input first, then nodes in canvas order
 */
export function availableVariables(
  graph: FlowGraph,
  nodeId: string,
  agents: FlowAgent[],
  samples: FlowSamples,
): FlowVariable[] {
  const variables: FlowVariable[] = [...sampledPaths(samples.entrada)].map(([path, value]) => ({
    path: `entrada.${path}`,
    group: "Entrada",
    label: path,
    preview: value,
    maybe: false,
  }));
  variables.push({ path: "entrada", group: "Entrada", label: "entrada inteira", preview: "", maybe: false });

  const ancestors = ancestorsOf(graph, nodeId);
  const loop = graph.nodes.find((n) => n.id === loopBodies(graph).get(nodeId));
  if (loop) {
    // Inside the loop its output does not exist yet; the current item does.
    ancestors.delete(loop.id);
    variables.push({ path: "item", group: "Item do loop", label: "item inteiro", preview: "", maybe: false });
    for (const [path, value] of sampledPaths(itemSamples(loop.field ?? "", samples))) {
      variables.push({ path: `item.${path}`, group: "Item do loop", label: path, preview: value, maybe: false });
    }
    variables.push({ path: "indice", group: "Item do loop", label: "posição do item (começa em 1)", preview: "", maybe: false });
  }
  const before = graph.nodes
    .filter((n) => ancestors.has(n.id) && n.type !== "trigger")
    .sort((a, b) => a.position.x - b.position.x);
  const outcomes = branchOutcomes(graph);
  for (const node of before) {
    const failed = onErrorPath(graph, node.id, nodeId);
    // On the error path the node's output is only what went wrong.
    const seen = failed ? [] : (samples.outputs[node.id] ?? []);
    const fields = sampledPaths(seen);
    if (failed) fields.set("erro", "");
    else if (fields.size === 0) {
      for (const field of declaredFields(node, agents, graph)) fields.set(field, "");
    }
    const maybe = outcomes.some((ran) => ran.has(nodeId) && !ran.has(node.id));
    for (const [path, value] of fields) {
      variables.push({ path: `nos.${node.id}.saida.${path}`, group: node.id, label: path, preview: value, maybe });
    }
    variables.push({ path: `nos.${node.id}.saida`, group: node.id, label: "resposta inteira", preview: "", maybe });
  }
  return variables;
}

/** "template" fields hold text with {{placeholders}}; a "path" field is one bare path. */
export type FieldMode = "template" | "path";

export type Completion = { start: number; end: number; query: string };

/**
 * Finds the variable being typed at the caret.
 *
 * @param text - Current value of the field
 * @param caret - Caret position
 * @param mode - How the field is interpreted
 * @returns The range to replace and the text to filter by, or null when nothing is being typed
 */
export function findCompletion(text: string, caret: number, mode: FieldMode): Completion | null {
  if (mode === "path") return { start: 0, end: text.length, query: text.trim() };
  const open = /\{\{[ \t]*([^{}\s]*)$/.exec(text.slice(0, caret));
  if (!open) return null;
  // Swallow the rest of the path and its closing braces, so completing inside
  // an existing placeholder replaces it instead of nesting a new one.
  const rest = /^[^{}\s]*[ \t]*\}\}/.exec(text.slice(caret));
  return { start: open.index, end: caret + (rest?.[0].length ?? 0), query: open[1] ?? "" };
}

/**
 * Writes the chosen variable into the text.
 *
 * @returns The new value and where the caret goes
 */
export function applyCompletion(
  text: string,
  completion: Completion,
  path: string,
  mode: FieldMode,
): { text: string; caret: number } {
  const insert = mode === "path" ? path : `{{${path}}}`;
  return {
    text: text.slice(0, completion.start) + insert + text.slice(completion.end),
    caret: completion.start + insert.length,
  };
}

/** Case-insensitive match against the path and the label. */
export function filterVariables(variables: FlowVariable[], query: string): FlowVariable[] {
  const needle = query.toLowerCase();
  return variables.filter((v) => v.path.toLowerCase().includes(needle) || v.label.toLowerCase().includes(needle));
}

function problemWith(path: string, graph: FlowGraph, ancestors: Set<string>, loop: string | undefined): string | null {
  const [root, id, saida] = path.split(".");
  if (root === "entrada") return null;
  if (root === "item" || root === "indice") return loop ? null : `"${path}" só existe dentro de um loop.`;
  if (root !== "nos") return `"${path}" precisa começar com entrada ou nos.`;
  const node = graph.nodes.find((n) => n.id === id);
  if (!node) return `Não existe um nó chamado "${id ?? ""}".`;
  if (node.id === loop) return `Dentro do loop, use {{item}} no lugar da saída de "${node.id}".`;
  if (!ancestors.has(node.id)) return `O nó "${node.id}" não vem antes deste no fluxo.`;
  if (saida !== "saida") return `Falta o "saida" depois do nome do nó: nos.${node.id}.saida`;
  return null;
}

/**
 * Finds references that are certain to fail when the flow runs. Field names
 * inside an output are not checked: an agent can answer with any field.
 *
 * @param text - Value of the field
 * @param mode - How the field is interpreted
 * @param graph - The flow being edited
 * @param nodeId - Node that owns the field
 * @returns One pt-BR message per distinct problem
 */
export function referenceProblems(text: string, mode: FieldMode, graph: FlowGraph, nodeId: string): string[] {
  const paths = mode === "path"
    ? [text.trim()].filter(Boolean)
    : [...text.matchAll(/\{\{\s*([^{}\s]+)\s*\}\}/g)].map((m) => m[1] ?? "");
  const ancestors = ancestorsOf(graph, nodeId);
  const loop = loopBodies(graph).get(nodeId);
  const problems = paths.map((p) => problemWith(p, graph, ancestors, loop)).filter((p): p is string => p !== null);
  return [...new Set(problems)];
}
