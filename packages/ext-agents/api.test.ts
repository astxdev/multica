/**
 * @file api.test.ts
 * @description Checks that /api/ext responses are parsed defensively.
 */
import { describe, expect, it } from "vitest";
import {
  parseAgentBindings,
  parseExtConfig,
  parseModels,
  parseRuntimeLimits,
} from "./api";

describe("ext api parsing", () => {
  it.each([null, undefined, "nope", 42, { model_gateway: "yes" }])(
    "keeps every feature off for a malformed config: %j",
    (payload) => {
      expect(parseExtConfig(payload)).toEqual({
        model_gateway: false,
        runtime_limits: false,
        guardrails: false,
      versions: false,
      flows: false,
      client_approval: false,
      client_approval_send: false, clients: false,
      });
    },
  );

  it("reads a valid config", () => {
    expect(parseExtConfig({ model_gateway: true, runtime_limits: false })).toEqual({
      model_gateway: true,
      runtime_limits: false,
      guardrails: false,
      versions: false,
      flows: false,
      client_approval: false,
      client_approval_send: false, clients: false,
    });
  });

  it.each([null, {}, [{ id: 1 }], "x"])("returns empty lists for %j", (payload) => {
    expect(parseModels(payload)).toEqual([]);
    expect(parseAgentBindings(payload)).toEqual([]);
    expect(parseRuntimeLimits(payload)).toEqual([]);
  });

  it("defaults optional fields of an agent binding", () => {
    expect(parseAgentBindings([{ id: "a", name: "Dev" }])).toEqual([
      {
        id: "a",
        name: "Dev",
        harness: "",
        model_id: null,
        fallback_model_id: null,
        compatible_model_ids: [],
      },
    ]);
  });

  it("treats a missing runtime limit as unlimited", () => {
    expect(parseRuntimeLimits([{ id: "r", name: "vps" }])).toEqual([
      { id: "r", name: "vps", max_parallel: null },
    ]);
  });
});
