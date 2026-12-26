/**
 * @file api.ts
 * @description Schemas, parsers and calls for the fork's /api/ext endpoints.
 *
 * Responsibility: the only place that knows the wire format of /api/ext.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const configSchema = z.object({
  model_gateway: z.boolean(),
  runtime_limits: z.boolean(),
  // Absent on servers that predate the guardrails feature.
  guardrails: z.boolean().default(false),
  versions: z.boolean().default(false),
  flows: z.boolean().default(false),
  client_approval: z.boolean().default(false),
  client_approval_send: z.boolean().default(false),
  clients: z.boolean().default(false),
});

const modelSchema = z.object({
  id: z.string(),
  display_name: z.string(),
  provider: z.string(),
  gateway_id: z.string(),
  tool_calling: z.boolean().default(false),
  anthropic_format: z.boolean().default(false),
  context_window: z.number().default(0),
  cost_input: z.number().default(0),
  cost_output: z.number().default(0),
  is_local: z.boolean().default(false),
});

const agentBindingSchema = z.object({
  id: z.string(),
  name: z.string(),
  harness: z.string().default(""),
  model_id: z.string().nullable().default(null),
  fallback_model_id: z.string().nullable().default(null),
  compatible_model_ids: z.array(z.string()).default([]),
});

const runtimeLimitSchema = z.object({
  id: z.string(),
  name: z.string(),
  max_parallel: z.number().nullable().default(null),
});

export type ExtConfig = z.infer<typeof configSchema>;
export type ExtModel = z.infer<typeof modelSchema>;
export type ExtModelInput = Omit<ExtModel, "id">;
export type AgentBinding = z.infer<typeof agentBindingSchema>;
export type RuntimeLimit = z.infer<typeof runtimeLimitSchema>;

/** @param data - Raw JSON. @returns Feature flags, all off when malformed. */
export function parseExtConfig(data: unknown): ExtConfig {
  return parseWithFallback<ExtConfig>(
    data,
    configSchema,
    { model_gateway: false, runtime_limits: false, guardrails: false, versions: false, flows: false, client_approval: false, client_approval_send: false, clients: false },
    { endpoint: "GET /api/ext/config" },
  );
}

/** @param data - Raw JSON. @returns The model catalog, empty when malformed. */
export function parseModels(data: unknown): ExtModel[] {
  return parseWithFallback<ExtModel[]>(data, z.array(modelSchema), [], {
    endpoint: "GET /api/ext/models",
  });
}

/** @param data - Raw JSON. @returns Agents with their bindings, empty when malformed. */
export function parseAgentBindings(data: unknown): AgentBinding[] {
  return parseWithFallback<AgentBinding[]>(data, z.array(agentBindingSchema), [], {
    endpoint: "GET /api/ext/agents",
  });
}

/** @param data - Raw JSON. @returns Runtimes with their limits, empty when malformed. */
export function parseRuntimeLimits(data: unknown): RuntimeLimit[] {
  return parseWithFallback<RuntimeLimit[]>(data, z.array(runtimeLimitSchema), [], {
    endpoint: "GET /api/ext/runtimes",
  });
}

export const extApi = {
  config: async () => parseExtConfig(await api.extRequest("/config")),
  models: async () => parseModels(await api.extRequest("/models")),
  agents: async () => parseAgentBindings(await api.extRequest("/agents")),
  runtimes: async () => parseRuntimeLimits(await api.extRequest("/runtimes")),
  saveModel: async (input: ExtModelInput, id?: string): Promise<void> => {
    await api.extRequest(id ? `/models/${id}` : "/models", {
      method: id ? "PUT" : "POST",
      body: input,
    });
  },
  deleteModel: async (id: string): Promise<void> => {
    await api.extRequest(`/models/${id}`, { method: "DELETE" });
  },
  /** A null `modelId` removes the binding, so the agent runs as upstream. */
  setAgentModel: async (
    agent: AgentBinding,
    modelId: string | null,
  ): Promise<void> => {
    await api.extRequest(
      `/agents/${agent.id}/model`,
      modelId
        ? {
            method: "PUT",
            // The PUT replaces the row: resend the fallback so it is not erased.
            body: { model_id: modelId, fallback_model_id: agent.fallback_model_id },
          }
        : { method: "DELETE" },
    );
  },
  /** A null `maxParallel` removes the cap. */
  setRuntimeLimit: async (id: string, maxParallel: number | null): Promise<void> => {
    await api.extRequest(
      `/runtimes/${id}/limit`,
      maxParallel === null
        ? { method: "DELETE" }
        : { method: "PUT", body: { max_parallel: maxParallel } },
    );
  },
};
