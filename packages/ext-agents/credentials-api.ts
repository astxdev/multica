/**
 * @file credentials-api.ts
 * @description Schema, parser and calls for the credentials of the HTTP node.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/flow-credentials.
 * The secret value is write-only: the server never returns it.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const credentialSchema = z.object({
  id: z.string(),
  name: z.string().default(""),
  host: z.string().default(""),
  header: z.string().default(""),
});

export type FlowCredential = z.output<typeof credentialSchema>;

/** @param data - Raw JSON. @returns Credentials, empty when malformed. */
export function parseCredentials(data: unknown): FlowCredential[] {
  return parseWithFallback<FlowCredential[]>(data, z.array(credentialSchema), [], {
    endpoint: "GET /api/ext/flow-credentials",
  });
}

export const credentialsApi = {
  list: async () => parseCredentials(await api.extRequest("/flow-credentials")),
  create: async (input: { name: string; host: string; header: string; value: string }): Promise<void> => {
    await api.extRequest("/flow-credentials", { method: "POST", body: input });
  },
  remove: async (id: string): Promise<void> => {
    await api.extRequest(`/flow-credentials/${id}`, { method: "DELETE" });
  },
};
