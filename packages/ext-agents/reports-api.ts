/**
 * @file reports-api.ts
 * @description Reads and adds up the flow report of the server.
 *
 * Responsibility: parse GET /api/ext/flow-reports and price its token usage
 * with the function the app gives, the same used on the rest of the screens.
 * Layer: web (fork package)
 */
import { z } from "zod";
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";

const count = z.coerce.number().default(0);

export const usageSchema = z.object({
  provider: z.string().default(""),
  model: z.string().default(""),
  input_tokens: count,
  output_tokens: count,
  cache_read_tokens: count,
  cache_write_tokens: count,
  cost_usd_ticks: count,
  uncosted_input_tokens: count,
  uncosted_output_tokens: count,
  uncosted_cache_read_tokens: count,
  uncosted_cache_write_tokens: count,
});

export type ReportUsage = z.output<typeof usageSchema>;

const reportSchema = z.object({
  flows: z.array(
    z.object({
      flow_id: z.string(),
      name: z.string().default(""),
      runs: count,
      completed: count,
      failed: count,
      errors: count,
      avg_seconds: count,
      agent_seconds: count,
      usage: z.array(usageSchema).default([]),
    }),
  ),
  errors_by_day: z.array(z.object({ day: z.string(), count })).default([]),
  recent_errors: z
    .array(z.object({ flow_name: z.string().default(""), node_id: z.string().default(""), error: z.string().default(""), at: z.string() }))
    .default([]),
});

export type FlowReport = z.output<typeof reportSchema>;

/** @param data - Raw JSON. @returns The report, or null when malformed. */
export function parseReport(data: unknown): FlowReport | null {
  return parseWithFallback<FlowReport | null>(data, reportSchema, null, { endpoint: "GET /api/ext/flow-reports" });
}

export const reportsApi = {
  get: async (days: number) => parseReport(await api.extRequest(`/flow-reports?days=${days}`)),
};

/** Prices of the app, given by the page so this package does not depend on it. */
export interface Pricing {
  estimate: (usage: ReportUsage) => number;
  isPriced: (model: string, provider?: string) => boolean;
}

/**
 * One line per flow with money and tokens, the most expensive first.
 *
 * @param report - What the server answered
 * @param pricing - How the app prices a model
 * @returns Lines, totals and the models that have no price
 */
export function summarize(report: FlowReport, pricing: Pricing) {
  const unpriced = new Set<string>();
  const rows = report.flows
    .map((flow) => {
      let cost = 0;
      let tokens = 0;
      for (const usage of flow.usage) {
        tokens += usage.input_tokens + usage.output_tokens + usage.cache_read_tokens + usage.cache_write_tokens;
        cost += pricing.estimate(usage);
        // Rows the provider priced do not need a price of ours.
        const uncosted = usage.uncosted_input_tokens + usage.uncosted_output_tokens;
        if (uncosted > 0 && !pricing.isPriced(usage.model, usage.provider)) unpriced.add(usage.model);
      }
      return { ...flow, cost, tokens };
    })
    .sort((a, b) => b.cost - a.cost || b.tokens - a.tokens);
  const total = rows.reduce(
    (sum, row) => ({
      cost: sum.cost + row.cost,
      tokens: sum.tokens + row.tokens,
      seconds: sum.seconds + row.agent_seconds,
      runs: sum.runs + row.runs,
      errors: sum.errors + row.errors,
    }),
    { cost: 0, tokens: 0, seconds: 0, runs: 0, errors: 0 },
  );
  return { rows, total, unpriced: [...unpriced].sort() };
}

/** @param n - A token count. @returns It in short form, e.g. "4,2 mi". */
export function tokensLabel(n: number): string {
  return n.toLocaleString("pt-BR", { notation: "compact", maximumFractionDigits: 1 });
}

/** @param seconds - A duration. @returns It in the largest two units, e.g. "2 h 5 min". */
export function durationLabel(seconds: number): string {
  const s = Math.round(seconds);
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min ${s % 60} s`;
  return `${Math.floor(m / 60)} h ${m % 60} min`;
}

/** @param value - US dollars. @returns It for display; tiny amounts are not shown as zero. */
export function usdLabel(value: number): string {
  if (value > 0 && value < 0.01) return "< US$ 0,01";
  return `US$ ${value.toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}
