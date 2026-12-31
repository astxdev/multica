import { describe, expect, it } from "vitest";
import { clientOfAgent, parseSubscription, summarizeSubscription } from "./subscription-api";

const clients = ["Acme", "Pedalbikes", "Academia Norte Jardim Azul", "Marina Duarte [X]", "Ótica [wrk]"].map((name) => ({
  id: name,
  name,
}));

// A dollar per output token keeps the sums readable.
const pricing = { estimate: (u: { output_tokens: number }) => u.output_tokens, isPriced: () => true };
const NOW = Date.parse("2026-12-31T12:00:00Z");

describe("claude subscription", () => {
  it("rejects a malformed answer", () => {
    expect(parseSubscription(null)).toBeNull();
    expect(parseSubscription({ usage: "x" })).toBeNull();
  });

  it("tells the client from the agent name", () => {
    const of = (name: string) => clientOfAgent(name, clients)?.name;
    expect(of("seo-writer-ótica")).toBe("Ótica [wrk]");
    expect(of("seo-writer-pedal")).toBe("Pedalbikes");
    expect(of("social-media-designer-academia-norte-jardim-azul")).toBe("Academia Norte Jardim Azul");
    expect(of("social-media-marina-duarte-x")).toBe("Marina Duarte [X]");
    expect(of("Radar Acme — Editor de Pauta")).toBe("Acme");
    expect(of("Radar Geral — Editor de Pauta")).toBeUndefined();
    expect(of("Desk Researcher Agent")).toBeUndefined();
  });

  it("splits the price by usage and estimates each share of the limit", () => {
    const report = parseSubscription({
      setting: { monthly_price: "600.00", outside_percent: 25 },
      limits: [
        { limit_window: "five_hour", utilization: 0.03, resets_at: "2026-12-31T11:00:00Z", measured_at: "2026-12-31T08:00:00Z" },
        { limit_window: "seven_day", utilization: 0.27, resets_at: "2027-01-03T21:00:00Z", measured_at: "2026-12-31T11:45:00Z" },
      ],
      calibration: { utilization: 0.2 },
      clients,
      usage: [
        { client_id: "Acme", agent: "qualquer", output_tokens: 30 },
        { client_id: null, agent: "seo-writer-pedal", output_tokens: 10 },
        { client_id: null, agent: "Desk Researcher Agent", output_tokens: 20 },
      ],
      week_usage: [{ output_tokens: 30 }],
    })!;
    const data = summarizeSubscription(report, pricing, 30, NOW);

    expect(data.rows.map((r) => [r.name, r.cost, r.price])).toEqual([
      ["Acme", 30, 225],
      ["Sem cliente", 20, 150],
      ["Pedalbikes", 10, 75],
    ]);
    expect([data.total.price, data.outsidePrice]).toEqual([450, 150]);
    // 30 of Multica is 75% of the week's 40, which took 20%: a week fits 200.
    expect(data.weekCapacity).toBeCloseTo(200, 6);
    expect(data.total.limitShare).toBeCloseTo(60 / ((200 * 30) / 7), 6);
    expect(data.windows.map((w) => [w.key, w.expired, w.stale])).toEqual([
      ["five_hour", true, true],
      ["seven_day", false, false],
    ]);
  });

  it("works before the first reading and the first setting", () => {
    const data = summarizeSubscription(parseSubscription({ usage: [{ agent: "x", output_tokens: 1 }] })!, pricing, 7, NOW);
    expect([data.weekCapacity, data.total.price, data.total.limitShare, data.windows.length]).toEqual([null, 0, null, 0]);
  });
});
