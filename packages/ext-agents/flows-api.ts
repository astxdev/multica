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
});

const graphSchema = z.object({
  nodes: z.array(nodeSchema).nullable().default([]).transform((v) => v ?? []),
  edges: z
    .array(z.object({ source: z.string(), target: z.string(), handle: z.string().optional() }))
    .nullable()
    .default([])
    .transform((v) => v ?? []),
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
    }))
    .default([]),
});

export type FlowGraph = z.output<typeof graphSchema>;
export type FlowNode = FlowGraph["nodes"][number];
export type Flow = z.output<typeof flowSchema>;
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

function keysOf(value: unknown): string[] {
  const parsed = z.record(z.string(), z.unknown()).safeParse(value);
  return parsed.success ? Object.keys(parsed.data) : [];
}

/**
 * Checks every agent-to-agent connection against the agents' contracts (RF-27).
 *
 * @param graph - The flow being edited
 * @param agents - Agents with their input/output JSON Schemas
 * @returns One human-readable warning per connection whose source does not
 *   declare a field the target requires; empty when nothing can be said
 */
export function contractWarnings(graph: FlowGraph, agents: FlowAgent[]): string[] {
  const agentOf = (nodeId: string) => {
    const node = graph.nodes.find((n) => n.id === nodeId);
    return node?.type === "agent" ? agents.find((a) => a.id === node.agent_id) : undefined;
  };
  const warnings: string[] = [];
  for (const edge of graph.edges) {
    const source = agentOf(edge.source);
    const target = agentOf(edge.target);
    const required = z.array(z.string()).safeParse(target?.input_schema?.required);
    if (!source || !target || !required.success) continue;
    const provided = new Set(keysOf(source.output_schema?.properties));
    const missing = required.data.filter((field) => !provided.has(field));
    if (missing.length > 0) {
      warnings.push(`A saída de "${edge.source}" não declara ${missing.join(", ")}, que "${edge.target}" exige.`);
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
  save: (id: string, name: string, draft: FlowGraph) => send(`/flows/${id}`, "PUT", { name, draft }),
  remove: (id: string) => send(`/flows/${id}`, "DELETE"),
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
  start: (id: string, input: unknown) => send(`/flows/${id}/runs`, "POST", input),
  run: async (runId: string) => parseFlowRun(await api.extRequest(`/flow-runs/${runId}`)),
  decide: (runId: string, approve: boolean) => send(`/flow-runs/${runId}/decision`, "POST", { approve }),
  retry: (runId: string) => send(`/flow-runs/${runId}/retry`, "POST"),
  cancel: (runId: string) => send(`/flow-runs/${runId}/cancel`, "POST"),
};
