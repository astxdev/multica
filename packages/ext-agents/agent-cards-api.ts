/**
 * @file agent-cards-api.ts
 * @description Schema, parser and calls for the agent card endpoints.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/agent-cards.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const contractSchema = z.record(z.string(), z.unknown()).nullable().default(null);

const cardSchema = z.object({
  id: z.string(),
  name: z.string().default(""),
  instructions: z.string().default(""),
  harness: z.string().default(""),
  runtime: z.string().default(""),
  model: z.string().default(""),
  fallback_model: z.string().default(""),
  guardrail_profile: z.string().default(""),
  skills: z.array(z.string()).nullable().default([]),
  version: z.number().nullable().default(null),
  owner_user_id: z.string().nullable().default(null),
  input_schema: contractSchema,
  output_schema: contractSchema,
});

const responseSchema = z.object({
  agents: z.array(cardSchema).default([]),
  members: z
    .array(z.object({ user_id: z.string(), name: z.string().default("") }))
    .default([]),
});

export type AgentCard = z.output<typeof cardSchema>;
export type AgentCards = z.output<typeof responseSchema>;
export type Contract = Record<string, unknown> | null;

/** @param data - Raw JSON. @returns Cards and members, empty when malformed. */
export function parseAgentCards(data: unknown): AgentCards {
  return parseWithFallback<AgentCards>(data, responseSchema, { agents: [], members: [] }, {
    endpoint: "GET /api/ext/agent-cards",
  });
}

/**
 * Parses what the user typed in a contract field.
 *
 * @param text - Raw textarea value; blank means "no contract"
 * @returns The schema object, or null when blank
 * @throws {Error} When the text is not a JSON object
 */
export function parseContractInput(text: string): Contract {
  if (text.trim() === "") return null;
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    throw new Error("O contrato não é um JSON válido");
  }
  const parsed = z.record(z.string(), z.unknown()).safeParse(value);
  if (!parsed.success) throw new Error("O contrato precisa ser um objeto JSON Schema");
  return parsed.data;
}

export const agentCardsApi = {
  list: async () => parseAgentCards(await api.extRequest("/agent-cards")),
  save: async (
    agentId: string,
    input: { owner_user_id: string | null; input_schema: Contract; output_schema: Contract },
  ): Promise<void> => {
    await api.extRequest(`/agent-cards/${agentId}`, { method: "PUT", body: input });
  },
};
