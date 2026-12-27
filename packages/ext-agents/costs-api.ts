/**
 * @file costs-api.ts
 * @description Reads the per-node cost of the flows and adds it up for the screen.
 *
 * Responsibility: parse GET /api/ext/flow-costs and price its token usage with
 * the function the app gives, the same used on the rest of the screens.
 * Layer: web (fork package)
 */
import { z } from "zod";
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { usageSchema, type Pricing } from "./reports-api";

const count = z.coerce.number().default(0);

// The same row as the report, plus who used the tokens.
const nodeUsageSchema = usageSchema.extend({ agent: z.string().catch("") });

const flowSchema = z.object({
  flow_id: z.string(),
  name: z.string().default(""),
  // A draft may hold a node without id or type; it must not hide the others.
  nodes: z.array(z.object({ id: z.string().catch(""), type: z.string().catch(""), agent: z.string().catch("") })).default([]),
  runs: z.array(z.object({ id: z.string(), created_at: z.string() })).default([]),
  steps: z
    .array(z.object({ run_id: z.string(), node_id: z.string().default(""), tasks: count, usage: z.array(nodeUsageSchema).default([]) }))
    .default([]),
});

const costsSchema = z.object({ flows: z.array(flowSchema) });

export type CostsReport = z.output<typeof costsSchema>;
export type CostsFlow = CostsReport["flows"][number];

/** @param data - Raw JSON. @returns The costs, or null when malformed. */
export function parseCosts(data: unknown): CostsReport | null {
  return parseWithFallback<CostsReport | null>(data, costsSchema, null, { endpoint: "GET /api/ext/flow-costs" });
}

export const costsApi = {
  get: async (days: number) => parseCosts(await api.extRequest(`/flow-costs?days=${days}`)),
};

export interface ModelCost {
  /** Agent that used the model, "" when it no longer exists. */
  agent: string;
  model: string;
  provider: string;
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  cost: number;
}

export interface NodeCost {
  id: string;
  type: string;
  /** Agent set on the node; a node may spend through others, listed in `agents`. */
  agent: string;
  /** Who spent in the node, the most expensive first. */
  agents: { name: string; cost: number }[];
  cost: number;
  tokens: number;
  tasks: number;
  /** Executions in which the node used a model. */
  runs: number;
  /** Cost per execution in which the node ran. */
  average: number;
  /** Fraction of the flow's cost, or of its tokens when nothing is priced. */
  share: number;
  models: ModelCost[];
}

const tokensOf = (m: ModelCost) => m.input + m.output + m.cacheRead + m.cacheWrite;
const sumOf = <T>(items: T[], value: (item: T) => number) => items.reduce((sum, item) => sum + value(item), 0);

/** Adds one usage row to the line of its agent and model. */
function addUsage(models: Map<string, ModelCost>, usage: z.output<typeof nodeUsageSchema>, pricing: Pricing) {
  const key = `${usage.agent}/${usage.provider}/${usage.model}`;
  const line = models.get(key) ?? {
    agent: usage.agent, model: usage.model, provider: usage.provider, input: 0, output: 0, cacheRead: 0, cacheWrite: 0, cost: 0,
  };
  line.input += usage.input_tokens;
  line.output += usage.output_tokens;
  line.cacheRead += usage.cache_read_tokens;
  line.cacheWrite += usage.cache_write_tokens;
  line.cost += pricing.estimate(usage);
  models.set(key, line);
}

/** Cost per agent of a node, the most expensive first. */
function byAgent(models: ModelCost[]) {
  const agents = new Map<string, number>();
  for (const m of models) if (m.agent !== "") agents.set(m.agent, (agents.get(m.agent) ?? 0) + m.cost);
  return [...agents].map(([name, cost]) => ({ name, cost })).sort((a, b) => b.cost - a.cost);
}

/**
 * The nodes of one flow, the most expensive first.
 *
 * @param flow - One flow of the report
 * @param pricing - How the app prices a model
 * @param runId - Only this execution, or "" for every one of the period
 * @returns Totals, a line per node that used a model and the nodes that did not
 */
export function summarizeFlow(flow: CostsFlow, pricing: Pricing, runId = "") {
  const byNode = new Map<string, { tasks: number; runs: Set<string>; models: Map<string, ModelCost> }>();
  for (const step of flow.steps) {
    if (runId !== "" && step.run_id !== runId) continue;
    const node = byNode.get(step.node_id) ?? { tasks: 0, runs: new Set<string>(), models: new Map<string, ModelCost>() };
    node.tasks += step.tasks;
    node.runs.add(step.run_id);
    for (const usage of step.usage) addUsage(node.models, usage, pricing);
    byNode.set(step.node_id, node);
  }
  const lines = [...byNode].map(([id, node]) => {
    const models = [...node.models.values()].sort((a, b) => b.cost - a.cost || tokensOf(b) - tokensOf(a));
    // A node removed from the flow keeps its cost, without type or agent.
    const known = flow.nodes.find((n) => n.id === id);
    const cost = sumOf(models, (m) => m.cost);
    return {
      id, type: known?.type ?? "", agent: known?.agent ?? "", agents: byAgent(models), cost, tokens: sumOf(models, tokensOf),
      tasks: node.tasks, runs: node.runs.size, average: cost / node.runs.size, models,
    };
  });
  const cost = sumOf(lines, (l) => l.cost);
  const tokens = sumOf(lines, (l) => l.tokens);
  const nodes: NodeCost[] = lines
    .map((l) => ({ ...l, share: cost > 0 ? l.cost / cost : tokens > 0 ? l.tokens / tokens : 0 }))
    .sort((a, b) => b.cost - a.cost || b.tokens - a.tokens);
  return { cost, tokens, nodes, idle: flow.nodes.filter((n) => !byNode.has(n.id)).map((n) => n.id) };
}

/**
 * Totals of the period and the flows, the most expensive first.
 *
 * @param report - What the server answered
 * @param pricing - How the app prices a model
 * @returns Flows, totals and the models that have no price
 */
export function summarizeCosts(report: CostsReport, pricing: Pricing) {
  const unpriced = new Set<string>();
  const flows = report.flows
    .map((flow) => {
      for (const usage of flow.steps.flatMap((s) => s.usage)) {
        // Rows the provider priced do not need a price of ours.
        const uncosted = usage.uncosted_input_tokens + usage.uncosted_output_tokens;
        if (uncosted > 0 && !pricing.isPriced(usage.model, usage.provider)) unpriced.add(usage.model);
      }
      const { cost, tokens } = summarizeFlow(flow, pricing);
      const runs = flow.runs.map((r) => ({ ...r, cost: summarizeFlow(flow, pricing, r.id).cost }));
      return { flow, cost, tokens, runs, runCount: new Set(flow.steps.map((s) => s.run_id)).size };
    })
    .sort((a, b) => b.cost - a.cost || b.tokens - a.tokens);
  const total = {
    cost: sumOf(flows, (f) => f.cost),
    tokens: sumOf(flows, (f) => f.tokens),
    runs: sumOf(flows, (f) => f.runCount),
  };
  return { flows, total, unpriced: [...unpriced].sort() };
}

/** @param model - A model id. @returns It without vendor, release date and context tag. */
export function shortModel(model: string): string {
  return model.replace(/^claude-/, "").replace(/\[[^\]]*\]$/, "").replace(/-20\d{6}$/, "");
}
