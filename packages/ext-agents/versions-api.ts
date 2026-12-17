/**
 * @file versions-api.ts
 * @description Schemas, parsers and calls for skill versions and run history.
 *
 * Responsibility: the only place that knows the wire format of these endpoints.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const skillSchema = z.object({
  id: z.string(),
  name: z.string(),
  has_draft: z.boolean().default(false),
  versions: z
    .array(z.object({ id: z.string(), version: z.number() }))
    .default([]),
});

const pinSchema = z.object({
  agent_id: z.string(),
  agent_name: z.string().default(""),
  skill_id: z.string(),
  version_id: z.string().nullable().default(null),
});

const runSchema = z.object({
  id: z.string(),
  agent_name: z.string().default(""),
  agent_version: z.number().nullable().default(null),
  status: z.string(),
  input: z.string().default(""),
  output: z.string().default(""),
  error: z.string().default(""),
  models: z.string().default(""),
  input_tokens: z.number().default(0),
  output_tokens: z.number().default(0),
  cost_usd: z.number().nullable().default(null),
  duration_seconds: z.number().nullable().default(null),
  blocks: z.number().default(0),
  created_at: z.string().default(""),
});

export type SkillVersions = z.output<typeof skillSchema>;
export type SkillPin = z.output<typeof pinSchema>;
export type Run = z.output<typeof runSchema>;

/** @param data - Raw JSON. @returns Skills with versions, empty when malformed. */
export function parseSkills(data: unknown): SkillVersions[] {
  return parseWithFallback<SkillVersions[]>(data, z.array(skillSchema), [], {
    endpoint: "GET /api/ext/skills",
  });
}

/** @param data - Raw JSON. @returns Assignments with pins, empty when malformed. */
export function parsePins(data: unknown): SkillPin[] {
  return parseWithFallback<SkillPin[]>(data, z.array(pinSchema), [], {
    endpoint: "GET /api/ext/skill-pins",
  });
}

/** @param data - Raw JSON. @returns Recent runs, empty when malformed. */
export function parseRuns(data: unknown): Run[] {
  return parseWithFallback<Run[]>(data, z.array(runSchema), [], {
    endpoint: "GET /api/ext/runs",
  });
}

export const versionsApi = {
  skills: async () => parseSkills(await api.extRequest("/skills")),
  pins: async () => parsePins(await api.extRequest("/skill-pins")),
  runs: async () => parseRuns(await api.extRequest("/runs")),
  publish: async (skillId: string): Promise<void> => {
    await api.extRequest(`/skills/${skillId}/versions`, { method: "POST" });
  },
  /** A null `versionId` means "always the latest published version". */
  pin: async (agentId: string, skillId: string, versionId: string | null): Promise<void> => {
    await api.extRequest("/skill-pins", {
      method: "PUT",
      body: { agent_id: agentId, skill_id: skillId, version_id: versionId },
    });
  },
};
