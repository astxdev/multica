/**
 * @file subscription-api.ts
 * @description Reads the Claude subscription report and splits it by client.
 *
 * Responsibility: parse GET /api/ext/claude-subscription, price the usage with
 * the function the app gives and share the monthly price between clients.
 * Layer: web (fork package)
 */
import { z } from "zod";
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { usageSchema, type Pricing, type ReportUsage } from "./reports-api";
import { slugOf } from "./squad-plan";

const count = z.coerce.number().default(0);

const subscriptionSchema = z.object({
  setting: z.object({ monthly_price: count, outside_percent: count }).nullable().default(null),
  limits: z
    .array(z.object({ limit_window: z.string(), utilization: z.coerce.number(), resets_at: z.string(), measured_at: z.string() }))
    .default([]),
  calibration: z.object({ utilization: count }).nullable().default(null),
  clients: z.array(z.object({ id: z.string(), name: z.string().default("") })).default([]),
  usage: z.array(usageSchema.extend({ client_id: z.string().nullable().default(null), agent: z.string().catch("") })).default([]),
  week_usage: z.array(usageSchema).default([]),
});

export type SubscriptionReport = z.output<typeof subscriptionSchema>;
export type SubscriptionSetting = NonNullable<SubscriptionReport["setting"]>;
type Client = SubscriptionReport["clients"][number];

/** @param data - Raw JSON. @returns The report, or null when malformed. */
export function parseSubscription(data: unknown): SubscriptionReport | null {
  return parseWithFallback<SubscriptionReport | null>(data, subscriptionSchema, null, {
    endpoint: "GET /api/ext/claude-subscription",
  });
}

export const subscriptionApi = {
  get: async (days: number) => parseSubscription(await api.extRequest(`/claude-subscription?days=${days}`)),
  save: async (setting: SubscriptionSetting) => {
    await api.extRequest("/claude-subscription", { method: "PUT", body: setting });
  },
};

const ROLE_PREFIX = /^(social-media-video-editor|social-media-designer|social-media|social-video|seo-analyst|seo-writer|website)-/;

/**
 * The client an agent works for, told by its name. Used for tasks whose issue is
 * not in a client's project.
 *
 * @param agentName - Such as "seo-writer-padaria-sol"
 * @param clients - The workspace's clients
 * @returns The client, or undefined when the name points to none
 */
export function clientOfAgent(agentName: string, clients: Client[]): Client | undefined {
  const agent = slugOf(agentName);
  // "Ótica Sol [wrk]" answers to "otica-sol".
  const named = clients
    .map((client) => ({ client, slug: slugOf(client.name.replace(/\[.*?\]/g, "")) }))
    .filter((c) => c.slug !== "");
  const inside = named.filter((c) => `-${agent}-`.includes(`-${c.slug}-`)).sort((a, b) => b.slug.length - a.slug.length);
  if (inside[0]) return inside[0].client;
  // A shortened name after the role, such as "pedal" for "Pedalbikes".
  if (!ROLE_PREFIX.test(agent)) return undefined;
  const owner = agent.replace(ROLE_PREFIX, "");
  const starts = named.filter((c) => owner.length > 3 && c.slug.startsWith(owner));
  return starts.length === 1 ? starts[0]?.client : undefined;
}

/** Past this age a reading no longer says how much is left. */
const STALE_MS = 2 * 60 * 60 * 1000;

export interface LimitWindow {
  key: string;
  /** Fraction used, 0 to 1. */
  used: number;
  resetsAt: string;
  measuredAt: string;
  /** The window started again after the reading. */
  expired: boolean;
  /** The probe on the server has not reported for a while. */
  stale: boolean;
}

export interface ClientShare {
  /** "" for what belongs to no client. */
  id: string;
  name: string;
  /** API list price of the usage, in dollars. */
  cost: number;
  /** Part of the subscription price, in the currency of the setting. */
  price: number;
  /** Fraction of what the subscription allows in the period, or null without an estimate. */
  limitShare: number | null;
}

/**
 * Splits the subscription between clients. The price of the period (monthly
 * price × days/30), minus the share used outside Multica, goes in proportion to
 * the API list price of each client's usage, which weighs output and the larger
 * models more than cached input. The weekly capacity is estimated from how much
 * of the limit the usage of a week took.
 *
 * @param report - What the server answered
 * @param pricing - How the app prices a model
 * @param days - Period the report covers
 * @param now - Current time in milliseconds
 * @returns Client lines, totals, limit windows and the models without price
 */
export function summarizeSubscription(report: SubscriptionReport, pricing: Pricing, days: number, now: number) {
  const unpriced = new Set<string>();
  const priceOf = (usage: ReportUsage) => {
    if (usage.uncosted_input_tokens + usage.uncosted_output_tokens > 0 && !pricing.isPriced(usage.model, usage.provider)) {
      unpriced.add(usage.model);
    }
    return pricing.estimate(usage);
  };

  const costs = new Map<string, { name: string; cost: number }>();
  for (const usage of report.usage) {
    const client = report.clients.find((c) => c.id === usage.client_id) ?? clientOfAgent(usage.agent, report.clients);
    const id = client?.id ?? "";
    const line = costs.get(id) ?? { name: client?.name ?? "Sem cliente", cost: 0 };
    line.cost += priceOf(usage);
    costs.set(id, line);
  }

  const outside = (report.setting?.outside_percent ?? 0) / 100;
  const periodPrice = (report.setting?.monthly_price ?? 0) * (days / 30);
  const weekCost = report.week_usage.reduce((sum, usage) => sum + priceOf(usage), 0);
  const used = report.calibration?.utilization ?? 0;
  const weekCapacity = used > 0 && weekCost > 0 && outside < 1 ? weekCost / (1 - outside) / used : null;
  const periodCapacity = weekCapacity === null ? null : weekCapacity * (days / 7);

  const totalCost = [...costs.values()].reduce((sum, line) => sum + line.cost, 0);
  const share = (id: string, name: string, cost: number): ClientShare => ({
    id,
    name,
    cost,
    price: totalCost > 0 ? (periodPrice * (1 - outside) * cost) / totalCost : 0,
    limitShare: periodCapacity === null ? null : cost / periodCapacity,
  });

  const windows: LimitWindow[] = report.limits.map((l) => ({
    key: l.limit_window,
    used: l.utilization,
    resetsAt: l.resets_at,
    measuredAt: l.measured_at,
    expired: Date.parse(l.resets_at) <= now,
    stale: now - Date.parse(l.measured_at) > STALE_MS,
  }));

  return {
    rows: [...costs].map(([id, line]) => share(id, line.name, line.cost)).sort((a, b) => b.cost - a.cost),
    total: share("total", "Total do Multica", totalCost),
    outsidePrice: periodPrice * outside,
    weekCapacity,
    windows,
    unpriced: [...unpriced].sort(),
  };
}
