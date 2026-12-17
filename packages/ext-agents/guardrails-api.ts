/**
 * @file guardrails-api.ts
 * @description Schemas, parsers and calls for the fork's guardrail endpoints.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/guardrails.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

// The server encodes empty Go slices as null. For deny/approval lists null
// means "none"; for the two allow-lists null means "no restriction".
const ruleList = z
  .array(z.string())
  .nullish()
  .transform((value) => value ?? []);
const allowList = z
  .array(z.string())
  .nullish()
  .transform((value) => value ?? null);

const rulesSchema = z.object({
  read_only: z.boolean().default(false),
  denied_tools: ruleList,
  approval_tools: ruleList,
  allowed_mcp_servers: allowList,
  allowed_models: allowList,
  max_turns: z.number().default(0),
  max_cost_usd: z.number().default(0),
});

const profileSchema = z.object({
  id: z.string(),
  name: z.string(),
  rules: rulesSchema,
});

const agentProfileSchema = z.object({
  id: z.string(),
  name: z.string(),
  profile_id: z.string().nullable().default(null),
});

const eventSchema = z.object({
  id: z.string(),
  agent_name: z.string().default(""),
  tool: z.string(),
  detail: z.string().default(""),
  status: z.string(),
  reason: z.string().default(""),
  created_at: z.string().default(""),
});

export type Rules = z.output<typeof rulesSchema>;
export type Profile = z.output<typeof profileSchema>;
export type AgentProfile = z.output<typeof agentProfileSchema>;
export type GuardrailEvent = z.output<typeof eventSchema>;

export const NO_RULES: Rules = {
  read_only: false,
  denied_tools: [],
  approval_tools: [],
  allowed_mcp_servers: null,
  allowed_models: null,
  max_turns: 0,
  max_cost_usd: 0,
};

/** Ready-made profiles offered when the workspace has none (RF-09). */
export const PRESETS: { name: string; rules: Rules }[] = [
  { name: "Somente leitura", rules: { ...NO_RULES, read_only: true } },
  {
    name: "Escreve com aprovação",
    rules: {
      ...NO_RULES,
      approval_tools: ["Write", "Edit", "MultiEdit", "NotebookEdit", "Bash"],
    },
  },
  {
    name: "Autônomo com teto",
    rules: { ...NO_RULES, max_turns: 80, max_cost_usd: 5 },
  },
];

/** @param data - Raw JSON. @returns Profiles, empty when malformed. */
export function parseProfiles(data: unknown): Profile[] {
  return parseWithFallback<Profile[]>(data, z.array(profileSchema), [], {
    endpoint: "GET /api/ext/guardrails/profiles",
  });
}

/** @param data - Raw JSON. @returns Agents with their profile, empty when malformed. */
export function parseAgentProfiles(data: unknown): AgentProfile[] {
  return parseWithFallback<AgentProfile[]>(data, z.array(agentProfileSchema), [], {
    endpoint: "GET /api/ext/guardrails/agents",
  });
}

/** @param data - Raw JSON. @returns Events, empty when malformed. */
export function parseEvents(data: unknown): GuardrailEvent[] {
  return parseWithFallback<GuardrailEvent[]>(data, z.array(eventSchema), [], {
    endpoint: "GET /api/ext/guardrails/events",
  });
}

/**
 * Parses the workspace policy. Unlike the lists, a malformed policy must not
 * fall back to "no rules": the editor would then save an empty policy over a
 * real one.
 *
 * @param data - Raw JSON
 * @returns The policy rules
 * @throws {Error} When the payload does not match the schema
 */
export function parsePolicy(data: unknown): Rules {
  const result = rulesSchema.safeParse(data);
  if (!result.success) throw new Error("Não foi possível ler a política do workspace");
  return result.data;
}

export const guardrailsApi = {
  profiles: async () => parseProfiles(await api.extRequest("/guardrails/profiles")),
  agents: async () => parseAgentProfiles(await api.extRequest("/guardrails/agents")),
  events: async () => parseEvents(await api.extRequest("/guardrails/events")),
  policy: async () => parsePolicy(await api.extRequest("/guardrails/policy")),
  savePolicy: async (rules: Rules): Promise<void> => {
    await api.extRequest("/guardrails/policy", { method: "PUT", body: rules });
  },
  saveProfile: async (input: { name: string; rules: Rules }, id?: string): Promise<void> => {
    await api.extRequest(id ? `/guardrails/profiles/${id}` : "/guardrails/profiles", {
      method: id ? "PUT" : "POST",
      body: input,
    });
  },
  deleteProfile: async (id: string): Promise<void> => {
    await api.extRequest(`/guardrails/profiles/${id}`, { method: "DELETE" });
  },
  /** A null `profileId` removes the assignment. */
  setAgentProfile: async (agentId: string, profileId: string | null): Promise<void> => {
    await api.extRequest(
      `/guardrails/agents/${agentId}`,
      profileId
        ? { method: "PUT", body: { profile_id: profileId } }
        : { method: "DELETE" },
    );
  },
  decide: async (id: string, approve: boolean): Promise<void> => {
    await api.extRequest(`/guardrails/events/${id}/decision`, {
      method: "POST",
      body: { approve },
    });
  },
};
