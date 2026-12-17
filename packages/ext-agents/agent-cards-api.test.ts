/**
 * @file agent-cards-api.test.ts
 * @description Parsing tests for the agent card endpoints, including malformed input.
 *
 * Responsibility: guards the UI against response drift
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseAgentCards, parseContractInput } from "./agent-cards-api";

describe("parseAgentCards", () => {
  it.each([null, "nope", { agents: [{ name: "sem id" }] }])("falls back on %j", (data) => {
    expect(parseAgentCards(data)).toEqual({ agents: [], members: [] });
  });

  it("defaults optional fields", () => {
    expect(parseAgentCards({ agents: [{ id: "a" }] }).agents[0]).toMatchObject({
      id: "a",
      owner_user_id: null,
      output_schema: null,
    });
  });
});

describe("parseContractInput", () => {
  it("treats blank as no contract", () => {
    expect(parseContractInput("  ")).toBeNull();
  });

  it.each(["{", "[]", "1"])("rejects %s", (text) => {
    expect(() => parseContractInput(text)).toThrow();
  });
});
