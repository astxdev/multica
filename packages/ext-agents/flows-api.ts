/**
 * @file flows-api.ts
 * @description Schemas, parsers, calls and contract checks for flows.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/flows.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const nodeSchema = z.object({
  id: z.string(),
  type: z.string(),
  position: z.object({ x: z.number(), y: z.number() }).default({ x: 0, y: 0 }),
  agent_id: z.string().optional(),
  prompt: z.string().optional(),
  field: z.string().optional(),
  operator: z.string().optional(),
  value: z.string().optional(),
  headers: z.string().optional(),
  retries: z.string().optional(),
});

const graphSchema = z.object({
  nodes: z.array(nodeSchema).nullable().default([]).transform((v) => v ?? []),
  edges: z
    .array(z.object({ source: z.string(), target: z.string(), handle: z.string().optional() }))
    .nullable()
    .default([])
    .transform((v) => v ?? []),
});

const notifySchema = z.object({
  on_success: z.boolean().default(false),
  on_failure: z.boolean().default(false),
  recipient_ids: z.array(z.string()).nullable().default([]).transform((v) => v ?? []),
});

const flowSchema = z.object({
  id: z.string(),
  name: z.string().default(""),
  draft: graphSchema,
  service: z
    .object({
      version: z.number(),
      active: z.boolean().default(false),
      has_webhook: z.boolean().default(false),
      cron: z.string().default(""),
      timezone: z.string().default(""),
    })
    .nullable()
    .default(null),
  // Absent on servers without e-mail notifications: the section is then hidden.
  notify: notifySchema.optional().catch(undefined),
});

const contractSchema = z.record(z.string(), z.unknown()).nullable().default(null);

const flowDetailSchema = z.object({
  flow: flowSchema,
  agents: z
    .array(z.object({
      id: z.string(),
      name: z.string().default(""),
      input_schema: contractSchema,
      output_schema: contractSchema,
    }))
    .default([]),
});

const runSummarySchema = z.object({
  id: z.string(),
  status: z.string(),
  trigger: z.string().default(""),
  error: z.string().default(""),
  created_at: z.string().default(""),
});

const runDetailSchema = z.object({
  id: z.string(),
  status: z.string(),
  trigger: z.string().default(""),
  current_node: z.string().default(""),
  // Absent on servers without parallel branches; `current_node` is the fallback.
  active_nodes: z.array(z.string()).catch([]),
  error: z.string().default(""),
  output: z.unknown(),
  nodes: z
    .array(z.object({
      node_id: z.string(),
      status: z.string(),
      input: z.unknown(),
      output: z.unknown(),
      error: z.string().default(""),
      models: z.string().default(""),
      input_tokens: z.number().default(0),
      output_tokens: z.number().default(0),
      cost_usd: z.number().nullable().default(null),
      // Items of a "for each" step; absent on servers without loops.
      iterations: z
        .array(z.object({
          id: z.string(),
          index: z.number().default(0),
          status: z.string().default(""),
          error: z.string().default(""),
          waiting: z.array(z.string()).catch([]),
          trigger: z.string().default(""),
          nested: z.array(z.object({ run_id: z.string(), node_id: z.string() })).catch([]),
        }))
        .catch([]),
    }))
    .default([]),
});

export type FlowGraph = z.output<typeof graphSchema>;
export type FlowNode = FlowGraph["nodes"][number];
export type Flow = z.output<typeof flowSchema>;
export type FlowNotify = z.output<typeof notifySchema>;
export type FlowDetail = z.output<typeof flowDetailSchema>;
export type FlowAgent = FlowDetail["agents"][number];
export type FlowRunSummary = z.output<typeof runSummarySchema>;
export type FlowRunDetail = z.output<typeof runDetailSchema>;

/** @param data - Raw JSON. @returns Flows, empty when malformed. */
export function parseFlows(data: unknown): Flow[] {
  return parseWithFallback<Flow[]>(data, z.array(flowSchema), [], { endpoint: "GET /api/ext/flows" });
}

/** @param data - Raw JSON. @returns The flow with its agents, or null when malformed. */
export function parseFlowDetail(data: unknown): FlowDetail | null {
  return parseWithFallback<FlowDetail | null>(data, flowDetailSchema, null, { endpoint: "GET /api/ext/flows/:id" });
}

/** @param data - Raw JSON. @returns Run summaries, empty when malformed. */
export function parseFlowRuns(data: unknown): FlowRunSummary[] {
  return parseWithFallback<FlowRunSummary[]>(data, z.array(runSummarySchema), [], { endpoint: "GET /api/ext/flows/:id/runs" });
}

/** @param data - Raw JSON. @returns A run with its node records, or null when malformed. */
export function parseFlowRun(data: unknown): FlowRunDetail | null {
  return parseWithFallback<FlowRunDetail | null>(data, runDetailSchema, null, { endpoint: "GET /api/ext/flow-runs/:id" });
}

/**
 * Turns free text into a valid node id (same alphabet the server accepts on publish).
 *
 * @param value - What the user typed, e.g. "Pesquisa de Mercado"
 * @returns A slug such as "pesquisa_de_mercado"; empty when nothing usable is left
 */
export function toNodeId(value: string): string {
  return value
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .trim()
    .toLowerCase()
    .replace(/\s+/g, "_")
    .replace(/[^a-z0-9_-]/g, "")
    .slice(0, 64);
}

/** The cases of a switch node, one per line. Mirrors switchCases() in flow_nodes.go. */
export function switchCases(value: string | undefined): string[] {
  return (value ?? "").split("\n").map((line) => line.trim()).filter(Boolean);
}

/**
 * Keeps the connections of a switch node in step with its cases. With the same
 * number of cases a changed one was renamed; otherwise the connections of the
 * cases that are gone are dropped.
 *
 * @param edges - Editor edges
 * @param nodeId - The switch node
 * @param before - Its cases text before the change
 * @param after - Its cases text after the change
 */
export function remapCaseEdges<E extends { source: string; sourceHandle?: string | null }>(
  edges: E[],
  nodeId: string,
  before: string,
  after: string,
): E[] {
  const [old, now] = [switchCases(before), switchCases(after)];
  return edges.flatMap((edge) => {
    const handle = edge.sourceHandle ?? "";
    if (edge.source !== nodeId || handle === "default" || now.includes(handle)) return [edge];
    const renamed = old.length === now.length ? now[old.indexOf(handle)] : undefined;
    return renamed === undefined ? [] : [{ ...edge, sourceHandle: renamed }];
  });
}

/** Rewrites nos.<from> and nos["<from>"] in JavaScript. Ids only hold [a-z0-9_-]. */
function renameInCode(code: string, from: string, to: string): string {
  const dotted = /^[a-z_][a-z0-9_]*$/.test(to) ? `nos.${to}` : `nos["${to}"]`;
  return code
    .replace(new RegExp(`\\bnos\\.${from}(?![a-z0-9_-])`, "g"), dotted)
    .replace(new RegExp(`\\bnos\\[(["'])${from}\\1\\]`, "g"), `nos[$1${to}$1]`);
}

/**
 * Applies a node rename to one node: its own id and every reference it holds
 * to the renamed node ({{nos.<id>...}} in the prompt, nos.<id>... in a condition
 * field, and the key it has inside the output of a join).
 *
 * @param node - Any node of the flow, including the renamed one
 * @param from - Current id of the renamed node
 * @param to - New id of the renamed node
 * @param joins - Ids of the join nodes, whose outputs are keyed by node id
 * @returns A copy of the node with id and references updated
 */
export function renameInNode(node: FlowNode, from: string, to: string, joins: ReadonlySet<string> = new Set()): FlowNode {
  const templates = (text: string) =>
    text.replace(
      /\{\{(\s*)([^{}\s]+)(\s*)\}\}/g,
      (_match, before: string, ref: string, after: string) => `{{${before}${path(ref)}${after}}}`,
    );
  const path = (value: string) => {
    const parts = value.split(".");
    const [root, id, saida, key] = parts.map((part) => part.trim());
    if (root !== "nos") return value;
    if (id === from) parts[1] = to;
    if (id !== undefined && joins.has(id) && saida === "saida" && key === from) parts[3] = to;
    return parts.join(".");
  };
  return {
    ...node,
    id: node.id === from ? to : node.id,
    prompt: node.type === "code"
      ? node.prompt && renameInCode(node.prompt, from, to)
      : node.prompt && templates(node.prompt),
    // The HTTP node also has variables in its address and headers.
    ...(node.type === "http" ? { value: templates(node.value ?? ""), headers: templates(node.headers ?? "") } : {}),
    // These two keep the bare id of the agent step they read from in `field`.
    field:
      node.field === undefined
        ? undefined
        : ["comment_children", "publish_social", "send_approval"].includes(node.type) && node.field === from
          ? to
          : path(node.field),
  };
}

function keysOf(value: unknown): string[] {
  const parsed = z.record(z.string(), z.unknown()).safeParse(value);
  return parsed.success ? Object.keys(parsed.data) : [];
}

/**
 * Checks every agent-to-agent path against the agents' contracts (RF-27).
 * Condition and approval nodes are looked through: they sit between two agents
 * without producing the data the second one asks for.
 *
 * @param graph - The flow being edited
 * @param agents - Agents with their input/output JSON Schemas
 * @returns One human-readable warning per pair of agent nodes whose source does not
 *   declare a field the target requires; empty when nothing can be said
 */
export function contractWarnings(graph: FlowGraph, agents: FlowAgent[]): string[] {
  const agentOf = (nodeId: string) => {
    const node = graph.nodes.find((n) => n.id === nodeId);
    return node?.type === "agent" ? agents.find((a) => a.id === node.agent_id) : undefined;
  };
  const passThrough = new Set(
    graph.nodes.filter((n) => n.type === "condition" || n.type === "switch" || n.type === "approval" || n.type === "wait").map((n) => n.id),
  );
  // Ids of the first non-pass-through nodes reachable from nodeId. `seen` also
  // ends the walk on drafts with cycles, which are only rejected on publish.
  const successors = (nodeId: string, seen = new Set<string>()): Set<string> => {
    const found = new Set<string>();
    for (const edge of graph.edges) {
      if (edge.source !== nodeId || seen.has(edge.target)) continue;
      if (!passThrough.has(edge.target)) {
        found.add(edge.target);
        continue;
      }
      seen.add(edge.target);
      for (const id of successors(edge.target, seen)) found.add(id);
    }
    return found;
  };
  const warnings: string[] = [];
  for (const node of graph.nodes) {
    const source = agentOf(node.id);
    if (!source) continue;
    const provided = new Set(keysOf(source.output_schema?.properties));
    for (const targetId of successors(node.id)) {
      const required = z.array(z.string()).safeParse(agentOf(targetId)?.input_schema?.required);
      if (!required.success) continue;
      const missing = required.data.filter((field) => !provided.has(field));
      if (missing.length > 0) {
        warnings.push(`A saída de "${node.id}" não declara ${missing.join(", ")}, que "${targetId}" exige.`);
      }
    }
  }
  return warnings;
}

const send = async (path: string, method: string, body?: unknown): Promise<void> => {
  await api.extRequest(path, { method, body });
};

export const flowsApi = {
  list: async () => parseFlows(await api.extRequest("/flows")),
  get: async (id: string) => parseFlowDetail(await api.extRequest(`/flows/${id}`)),
  create: (name: string) => send("/flows", "POST", { name }),
  /**
   * Creates an empty flow and returns its id, for callers that fill it right away.
   *
   * @throws {Error} When the server does not return the created flow
   */
  createWithId: async (name: string): Promise<string> => {
    const created = z.object({ id: z.string() }).safeParse(await api.extRequest("/flows", { method: "POST", body: { name } }));
    if (!created.success) throw new Error("O servidor não devolveu o fluxo criado");
    return created.data.id;
  },
  save: (id: string, name: string, draft: FlowGraph) => send(`/flows/${id}`, "PUT", { name, draft }),
  remove: (id: string) => send(`/flows/${id}`, "DELETE"),
  /**
   * Copies a flow's draft into a new flow. Triggers, published versions and
   * runs stay with the original.
   *
   * @returns The id of the copy
   * @throws {Error} When the copy cannot be created; a half-made copy is removed
   */
  duplicate: async (flow: Flow): Promise<string> => {
    const created = z.object({ id: z.string() }).safeParse(
      await api.extRequest("/flows", { method: "POST", body: { name: `${flow.name} (cópia)` } }),
    );
    if (!created.success) throw new Error("O servidor não devolveu o fluxo criado");
    const { id } = created.data;
    try {
      await send(`/flows/${id}`, "PUT", { name: `${flow.name} (cópia)`, draft: flow.draft });
    } catch (error) {
      // Best effort: the original failure is the one worth reporting.
      await send(`/flows/${id}`, "DELETE").catch(() => undefined);
      throw error;
    }
    return id;
  },
  notifications: (id: string, input: FlowNotify) => send(`/flows/${id}/notifications`, "PUT", input),
  publish: (id: string) => send(`/flows/${id}/publish`, "POST"),
  service: (id: string, input: { active: boolean; cron: string; timezone: string }) =>
    send(`/flows/${id}/service`, "PUT", input),
  /** @returns The webhook path; the server shows it only once. */
  webhook: async (id: string): Promise<string> => {
    const parsed = z.object({ path: z.string() }).safeParse(
      await api.extRequest(`/flows/${id}/service/webhook`, { method: "POST" }),
    );
    if (!parsed.success) throw new Error("O servidor não devolveu a URL do webhook");
    return parsed.data.path;
  },
  runs: async (id: string) => parseFlowRuns(await api.extRequest(`/flows/${id}/runs`)),
  /** @returns The id of the started run, or "" when the server does not say. */
  start: async (id: string, input: unknown): Promise<string> => {
    const parsed = z.object({ id: z.string() }).safeParse(
      await api.extRequest(`/flows/${id}/runs`, { method: "POST", body: input }),
    );
    return parsed.success ? parsed.data.id : "";
  },
  run: async (runId: string) => parseFlowRun(await api.extRequest(`/flow-runs/${runId}`)),
  /**
   * Starts a step-by-step test of the graph as it is in the editor.
   *
   * @returns The id of the test run
   * @throws {Error} When `input` is not a JSON object or the server rejects the graph
   */
  startTest: async (id: string, input: unknown, graph: FlowGraph): Promise<string> => {
    const parsed = z.object({ id: z.string() }).safeParse(
      await api.extRequest(`/flows/${id}/test-runs`, { method: "POST", body: { input, graph } }),
    );
    if (!parsed.success) throw new Error("O servidor não devolveu o teste criado");
    return parsed.data.id;
  },
  stepTest: (runId: string, graph: FlowGraph, untilEnd: boolean) =>
    send(`/flow-runs/${runId}/step`, "POST", { graph, until_end: untilEnd }),
  rerunTest: (runId: string, graph: FlowGraph, nodeId: string) =>
    send(`/flow-runs/${runId}/rerun`, "POST", { graph, node_id: nodeId }),
  /** `nodeId` says which approval is answered when more than one is pending. */
  decide: (runId: string, approve: boolean, nodeId: string) =>
    send(`/flow-runs/${runId}/decision`, "POST", { approve, node_id: nodeId }),
  /** With `nodeId`, also reruns a node that completed, and everything after it. */
  retry: (runId: string, nodeId?: string) =>
    send(`/flow-runs/${runId}/retry`, "POST", nodeId ? { node_id: nodeId } : undefined),
  stopNode: (runId: string, nodeId: string) => send(`/flow-runs/${runId}/stop`, "POST", { node_id: nodeId }),
  cancel: (runId: string) => send(`/flow-runs/${runId}/cancel`, "POST"),
};
