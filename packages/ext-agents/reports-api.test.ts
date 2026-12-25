import { describe, expect, it } from "vitest";
import { durationLabel, parseReport, summarize, usdLabel } from "./reports-api";

describe("flow reports", () => {
  it("rejects a malformed answer", () => {
    expect(parseReport(null)).toBeNull();
    expect(parseReport({ flows: "x" })).toBeNull();
  });

  it("adds up cost and tokens and points out models without price", () => {
    const report = parseReport({
      flows: [
        { flow_id: "a", name: "A", runs: 2, errors: 1, agent_seconds: 30, usage: [{ model: "known", input_tokens: 10, output_tokens: 5 }] },
        { flow_id: "b", name: "B", runs: 1, usage: [{ model: "new", input_tokens: 100, uncosted_input_tokens: 100 }] },
      ],
    })!;
    const { rows, total, unpriced } = summarize(report, {
      estimate: (u) => (u.model === "known" ? 2 : 0),
      isPriced: (model) => model === "known",
    });
    expect(rows.map((r) => r.name)).toEqual(["A", "B"]);
    expect(total).toEqual({ cost: 2, tokens: 115, seconds: 30, runs: 3, errors: 1 });
    expect(unpriced).toEqual(["new"]);
  });

  it("formats durations and money", () => {
    expect([durationLabel(9), durationLabel(125), durationLabel(7500)]).toEqual(["9 s", "2 min 5 s", "2 h 5 min"]);
    expect([usdLabel(0), usdLabel(0.001), usdLabel(1234.5)]).toEqual(["US$ 0,00", "< US$ 0,01", "US$ 1.234,50"]);
  });
});
