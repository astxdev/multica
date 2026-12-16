/**
 * @file versions-api.test.ts
 * @description Checks that version and run responses are parsed defensively.
 */
import { describe, expect, it } from "vitest";
import { parsePins, parseRuns, parseSkills } from "./versions-api";

describe("versions api parsing", () => {
  it.each([null, {}, [{ id: 1 }], "x"])("returns empty lists for %j", (payload) => {
    expect(parseSkills(payload)).toEqual([]);
    expect(parsePins(payload)).toEqual([]);
    expect(parseRuns(payload)).toEqual([]);
  });

  it("keeps an unknown cost as null instead of zero", () => {
    expect(parseRuns([{ id: "t", status: "completed", cost_usd: null }])[0]?.cost_usd).toBeNull();
    expect(parseRuns([{ id: "t", status: "completed" }])[0]?.cost_usd).toBeNull();
  });
});
