/**
 * @file flow-import.ts
 * @description Reads a flow out of a JSON document and turns it into a draft in this workspace.
 *
 * Responsibility: the portable flow format, its validation, automatic layout and the
 * resolution of agents by name. No React and no direct API access: the caller injects
 * the writes, so the order of calls (and the cleanup on failure) can be tested.
 * Layer: web (fork package)
 *
 * Accepted shapes (all produce the same result):
 *   { "name": "...", "nodes": [...], "edges": [...] }             portable format
 *   { "name": "...", "draft": { "nodes": [...], "edges": [...] } } what GET /flows/:id returns
 *   { "nodes": [...], "edges": [...] }                             bare graph
 *
 * Agent nodes may name the agent (`"agent": "seo-analyst-mavi"`) instead of holding a
 * workspace-specific `agent_id`, so the same file imports into any workspace. The same goes
 * for publish_social nodes and their social connection (`"connection": "Cliente X"`).
 *
 * @example
 * const parsed = parseFlowJson(text, "Fluxo importado")
 * if (parsed.ok) await importFlow(parsed.doc, deps)
 */
import { z } from "zod";
import type { FlowAgent, FlowGraph, FlowNode } from "./flows-api";

/** Same alphabet the server accepts on publish (flow_graph.go). */
const NODE_ID = /^[a-z0-9_-]{1,64}$/;
const NODE_TYPES = new Set(["trigger", "agent", "condition", "approval", "join", "loop", "code", "switch", "set", "wait", "http", "subflow", "output", "comment_children", "publish_social", "send_approval"]);
/** Mirrors the 1 MiB body limit of PUT /flows/:id, with room for the envelope. */
const MAX_TEXT_LENGTH = 900_000;
/** Distance between nodes when the file carries no positions. */
const COLUMN_WIDTH = 280;
const ROW_HEIGHT = 160;

/** A node as written in the file: positions are optional and the agent can be named. */
export type PortableNode = {
  id: string;
  type: string;
  position?: { x: number; y: number };
  /** Agent name; resolved to an id on import. */
  agent?: string;
  agent_id?: string;
  /** Social connection name (publish_social); resolved to an id on import. */
  connection?: string;
  prompt?: string;
  field?: string;
  operator?: string;
  value?: string;
  headers?: string;
  retries?: string;
};

export type FlowDocument = {
  name: string;
  nodes: PortableNode[];
  edges: FlowGraph["edges"];
};

export type ParseResult = { ok: true; doc: FlowDocument } | { ok: false; errors: string[] };

const text = z.string().optional();
// Hand-written files often have `"value": 5`; the server stores strings.
const scalar = z.union([z.string(), z.number(), z.boolean()]).transform(String).optional();

const nodeSchema = z.object({
  id: z.string(),
  type: z.string(),
  position: z.object({ x: z.number(), y: z.number() }).optional(),
  agent: text,
  agent_id: text,
  connection: text,
  prompt: text,
  field: text,
  operator: text,
  value: scalar,
  headers: text,
  retries: scalar,
});

const edgeSchema = z.object({ source: z.string(), target: z.string(), handle: text });

const graphSchema = z.object({
  nodes: z.array(nodeSchema),
  edges: z.array(edgeSchema).default([]),
});

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

/**
 * Parses and checks a flow file. Only what would corrupt the editor is an error;
 * everything the server checks on publish (missing prompts, unconnected nodes) is left
 * to publish, because a draft is allowed to be incomplete.
 *
 * @param raw - Content of the file or of the pasted text
 * @param fallbackName - Name to use when the file has none
 * @returns The document, or every problem found (pt-BR, shown to the user)
 */
export function parseFlowJson(raw: string, fallbackName: string): ParseResult {
  if (raw.trim() === "") return { ok: false, errors: ["Cole o JSON do fluxo ou escolha um arquivo."] };
  if (raw.length > MAX_TEXT_LENGTH) return { ok: false, errors: ["O arquivo é grande demais para um fluxo (limite de cerca de 900 KB)."] };

  let json: unknown;
  try {
    json = JSON.parse(raw);
  } catch {
    return { ok: false, errors: ["O texto não é um JSON válido."] };
  }
  if (!isRecord(json)) return { ok: false, errors: ["O JSON precisa ser um objeto com \"nodes\" e \"edges\"."] };

  const body = isRecord(json.draft) ? json.draft : json;
  const graph = graphSchema.safeParse(body);
  if (!graph.success) {
    const issue = graph.error.issues[0];
    const where = issue?.path.length ? ` (em ${issue.path.join(".")})` : "";
    return { ok: false, errors: [`O fluxo está fora do formato esperado${where}. Confira "nodes" e "edges".`] };
  }

  const { nodes, edges } = graph.data;
  const errors: string[] = [];
  const ids = new Set<string>();
  for (const node of nodes) {
    if (!NODE_ID.test(node.id)) errors.push(`O identificador "${node.id}" só pode ter letras minúsculas, números, _ e -.`);
    else if (ids.has(node.id)) errors.push(`Há mais de um nó com o identificador "${node.id}".`);
    ids.add(node.id);
    if (!NODE_TYPES.has(node.type)) errors.push(`Tipo de nó desconhecido em "${node.id}": "${node.type}". Use trigger, agent, condition, approval, join, loop, code, switch, set, wait, http, subflow, comment_children, send_approval, publish_social ou output.`);
  }
  if (nodes.length === 0) errors.push("O fluxo não tem nenhum nó.");
  else if (nodes.filter((node) => node.type === "trigger").length !== 1) errors.push("O fluxo precisa de exatamente um nó do tipo trigger.");
  for (const edge of edges) {
    if (!ids.has(edge.source) || !ids.has(edge.target)) errors.push(`A conexão "${edge.source}" → "${edge.target}" aponta para um nó que não existe.`);
  }
  if (errors.length > 0) return { ok: false, errors: [...new Set(errors)] };

  const name = typeof json.name === "string" && json.name.trim() !== "" ? json.name.trim() : fallbackName;
  return {
    ok: true,
    doc: { name, nodes, edges: edges.map((edge) => (edge.handle ? edge : { source: edge.source, target: edge.target })) },
  };
}

/**
 * Gives a position to every node that has none, laying them out in columns by distance
 * from the trigger (left to right would hide long labels, so rows go top to bottom).
 * Nodes that already have a position are left where they are.
 *
 * @param nodes - Nodes as read from the file
 * @param edges - Connections between them
 * @returns The same nodes, all with a position
 */
export function layoutNodes(nodes: PortableNode[], edges: FlowGraph["edges"]): (PortableNode & { position: { x: number; y: number } })[] {
  const depth = new Map<string, number>();
  const trigger = nodes.find((node) => node.type === "trigger");
  const queue = trigger ? [trigger.id] : [];
  if (trigger) depth.set(trigger.id, 0);
  for (let head = 0; head < queue.length; head += 1) {
    const current = queue[head] ?? "";
    for (const edge of edges) {
      // First visit wins, which also stops cycles (they are only rejected on publish).
      if (edge.source !== current || depth.has(edge.target)) continue;
      depth.set(edge.target, (depth.get(current) ?? 0) + 1);
      queue.push(edge.target);
    }
  }
  // Nodes the trigger cannot reach go below everything else, so they stay visible.
  const last = Math.max(0, ...depth.values());
  const perRow = new Map<number, number>();
  return nodes.map((node) => {
    if (node.position) return { ...node, position: node.position };
    const row = depth.get(node.id) ?? last + 1;
    const column = perRow.get(row) ?? 0;
    perRow.set(row, column + 1);
    return { ...node, position: { x: column * COLUMN_WIDTH, y: row * ROW_HEIGHT } };
  });
}

/**
 * Replaces agent names by this workspace's agent ids.
 *
 * @param nodes - Nodes as read from the file
 * @param agents - Agents of the workspace
 * @returns Editor-ready nodes, plus one warning per agent that could not be matched
 *   (such a node keeps no agent, so the user picks one in the editor)
 */
export function resolveAgents(nodes: PortableNode[], agents: Pick<FlowAgent, "id" | "name">[]): { nodes: FlowNode[]; warnings: string[] } {
  const byName = new Map(agents.map((agent) => [agent.name.trim().toLowerCase(), agent.id]));
  const knownIds = new Set(agents.map((agent) => agent.id));
  const warnings: string[] = [];
  const resolved = nodes.map(({ agent, agent_id, ...rest }): FlowNode => {
    const node: FlowNode = { ...rest, position: rest.position ?? { x: 0, y: 0 } };
    if (node.type !== "agent" && node.type !== "comment_children") return node;
    const named = agent ? byName.get(agent.trim().toLowerCase()) : undefined;
    const id = named ?? (agent_id && knownIds.has(agent_id) ? agent_id : undefined);
    if (id) return { ...node, agent_id: id };
    const wanted = agent ? `O agente "${agent}"` : agent_id ? "O agente do arquivo" : "Nenhum agente";
    warnings.push(`${wanted} do nó "${node.id}" não foi encontrado neste workspace. Escolha o agente no editor.`);
    return node;
  });
  return { nodes: resolved, warnings };
}

/**
 * Replaces connection names by this workspace's social connection ids.
 *
 * @param nodes - Editor-ready nodes (agents already resolved)
 * @param connections - Social connections of the workspace
 * @returns The nodes, plus one warning per publish_social node whose connection was not
 *   found (such a node keeps no connection, so the user picks one in the editor)
 */
export function resolveConnections(
  nodes: (FlowNode & { connection?: string })[],
  connections: { id: string; name: string }[],
): { nodes: FlowNode[]; warnings: string[] } {
  const byName = new Map(connections.map((c) => [c.name.trim().toLowerCase(), c.id]));
  const known = new Set(connections.map((c) => c.id));
  const warnings: string[] = [];
  const resolved = nodes.map(({ connection, ...node }): FlowNode => {
    if (node.type !== "publish_social") return node;
    const id = (connection ? byName.get(connection.trim().toLowerCase()) : undefined) ?? (node.value && known.has(node.value) ? node.value : undefined);
    if (id) return { ...node, value: id };
    const wanted = connection ? `A conexão "${connection}"` : "Nenhuma conexão";
    warnings.push(`${wanted} do nó "${node.id}" não foi encontrada neste workspace. Crie em Redes sociais e escolha no editor.`);
    return { ...node, value: undefined };
  });
  return { nodes: resolved, warnings };
}

/** The writes an import performs; injected so the order and the cleanup can be tested. */
export type FlowImportDeps = {
  create: (name: string) => Promise<string>;
  agents: (flowId: string) => Promise<Pick<FlowAgent, "id" | "name">[]>;
  /** Social connections of the workspace; only asked for when a node needs one. */
  connections?: () => Promise<{ id: string; name: string }[]>;
  save: (flowId: string, name: string, graph: FlowGraph) => Promise<void>;
  remove: (flowId: string) => Promise<void>;
};

/**
 * Creates a flow and fills its draft. Triggers (schedule, webhook), published versions
 * and runs are not part of the file: the user sets them after publishing.
 *
 * @param doc - A document accepted by `parseFlowJson`
 * @param deps - The API calls to use
 * @returns The id of the new flow and what needs attention in the editor
 * @throws {Error} When any write fails; a half-made flow is removed first
 */
export async function importFlow(doc: FlowDocument, deps: FlowImportDeps): Promise<{ id: string; warnings: string[] }> {
  const id = await deps.create(doc.name);
  try {
    const agents = resolveAgents(layoutNodes(doc.nodes, doc.edges), await deps.agents(id));
    const needsConnection = doc.nodes.some((node) => node.type === "publish_social");
    const connections = needsConnection && deps.connections ? await deps.connections() : [];
    const resolved = needsConnection
      ? resolveConnections(agents.nodes.map((node, i) => ({ ...node, connection: doc.nodes[i]?.connection })), connections)
      : { nodes: agents.nodes, warnings: [] };
    await deps.save(id, doc.name, { nodes: resolved.nodes, edges: doc.edges });
    return { id, warnings: [...agents.warnings, ...resolved.warnings] };
  } catch (error) {
    // Best effort: the original failure is the one worth reporting.
    await deps.remove(id).catch(() => undefined);
    throw error;
  }
}
