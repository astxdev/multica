/**
 * @file costs-api.test.ts
 * @description Tests the parsing and the sums of the per-node cost screen.
 *
 * Layer: web (fork package)
 */
import { describe, expect, it, vi } from "vitest";
import { parseCosts, shortModel, summarizeCosts, summarizeFlow } from "./costs-api";

vi.mock("@multica/core/api", () => ({ api: { extRequest: vi.fn() } }));

// One dollar per output token and model "free" without a price.
const pricing = {
  estimate: (u: { model: string; output_tokens: number }) => (u.model === "free" ? 0 : u.output_tokens),
  isPriced: (model: string) => model !== "free",
};

const usage = (model: string, output: number, agent = "analista") => ({
  agent, provider: "claude", model, output_tokens: output, uncosted_output_tokens: output,
});

const report = parseCosts({
  flows: [
    {
      flow_id: "f",
      name: "Social",
      nodes: [{ id: "posts", type: "agent", agent: "social" }, { id: "saida", type: "output" }, { type: "note" }],
      runs: [{ id: "r2", created_at: "2026-12-26T10:00:00Z" }, { id: "r1", created_at: "2026-12-25T10:00:00Z" }],
      steps: [
        { run_id: "r1", node_id: "posts", tasks: 2, usage: [usage("big", 6), usage("free", 100)] },
        { run_id: "r2", node_id: "posts", tasks: 1, usage: [usage("big", 2, "redator")] },
        { run_id: "r2", node_id: "gone", tasks: 1, usage: [usage("big", 2)] },
      ],
    },
  ],
});

describe("flow costs", () => {
  it("adds up each node, across executions and models", () => {
    const view = summarizeFlow(report!.flows[0]!, pricing);
    expect(view.cost).toBe(10);
    expect(view.nodes.map((n) => [n.id, n.cost, n.tasks, n.runs, n.average, n.share])).toEqual([
      ["posts", 8, 3, 2, 4, 0.8],
      ["gone", 2, 1, 1, 2, 0.2],
    ]);
    expect(view.nodes[0]!.models.map((m) => [m.agent, m.model, m.output])).toEqual([
      ["analista", "big", 6],
      ["redator", "big", 2],
      ["analista", "free", 100],
    ]);
    expect(view.nodes[0]!.agents).toEqual([{ name: "analista", cost: 6 }, { name: "redator", cost: 2 }]);
    expect(view.idle).toEqual(["saida", ""]);
  });

  it("narrows to one execution and totals the period", () => {
    expect(summarizeFlow(report!.flows[0]!, pricing, "r1").cost).toBe(6);
    const all = summarizeCosts(report!, pricing);
    expect(all.total).toEqual({ cost: 10, tokens: 110, runs: 2 });
    expect(all.flows[0]!.runs.map((r) => [r.id, r.cost])).toEqual([["r2", 4], ["r1", 6]]);
    expect(all.unpriced).toEqual(["free"]);
  });

  it("returns null for a malformed answer", () => {
    expect(parseCosts({ flows: [{ name: "sem id" }] })).toBeNull();
    expect(parseCosts("erro")).toBeNull();
  });

  it("shortens model names", () => {
    expect(shortModel("claude-haiku-4-5-20251001")).toBe("haiku-4-5");
    expect(shortModel("claude-opus-5[1m]")).toBe("opus-5");
    expect(shortModel("gpt-5.5")).toBe("gpt-5.5");
  });
});
