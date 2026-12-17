/**
 * @file guardrails-api.test.ts
 * @description Checks that guardrail responses are parsed defensively.
 */
import { describe, expect, it } from "vitest";
import {
  NO_RULES,
  parseAgentProfiles,
  parseEvents,
  parsePolicy,
  parseProfiles,
} from "./guardrails-api";

describe("guardrails api parsing", () => {
  it.each([null, {}, [{ id: 1 }], "x"])("returns empty lists for %j", (payload) => {
    expect(parseProfiles(payload)).toEqual([]);
    expect(parseAgentProfiles(payload)).toEqual([]);
    expect(parseEvents(payload)).toEqual([]);
  });

  it("reads Go's null slices", () => {
    expect(
      parsePolicy({
        read_only: false,
        denied_tools: null,
        approval_tools: null,
        allowed_mcp_servers: null,
        allowed_models: null,
        max_turns: 0,
        max_cost_usd: 0,
      }),
    ).toEqual(NO_RULES);
  });

  it("keeps an empty allow-list distinct from no restriction", () => {
    expect(parsePolicy({ allowed_mcp_servers: [] }).allowed_mcp_servers).toEqual([]);
    expect(parsePolicy({}).allowed_mcp_servers).toBeNull();
  });

  it.each([null, "x", { read_only: "yes" }])("refuses a malformed policy: %j", (payload) => {
    expect(() => parsePolicy(payload)).toThrow();
  });
});
