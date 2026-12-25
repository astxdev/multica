/**
 * @file social-api.ts
 * @description Schemas, parsers and calls for social connections and the post queue.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/social.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const connectionSchema = z.object({
  id: z.string(),
  name: z.string().default(""),
  page_id: z.string().default(""),
  page_name: z.string().default(""),
  ig_user_id: z.string().default(""),
  has_instagram: z.boolean().default(false),
  created_at: z.string().default(""),
  // Empty: the connection serves any project.
  project_id: z.string().default(""),
});

const postSchema = z.object({
  id: z.string(),
  platform: z.string().default(""),
  status: z.string().default(""),
  caption: z.string().default(""),
  scheduled_for: z.string().default(""),
  error: z.string().default(""),
  external_id: z.string().default(""),
  issue_id: z.string().default(""),
  issue_title: z.string().default(""),
  connection_id: z.string().default(""),
  connection: z.string().default(""),
  attempts: z.number().default(0),
});

export type SocialConnection = z.output<typeof connectionSchema>;
export type SocialPost = z.output<typeof postSchema>;

/** @param data - Raw JSON. @returns Connections, empty when malformed. */
export function parseConnections(data: unknown): SocialConnection[] {
  return parseWithFallback<SocialConnection[]>(data, z.array(connectionSchema), [], {
    endpoint: "GET /api/ext/social/connections",
  });
}

/** @param data - Raw JSON. @returns Posts, empty when malformed. */
export function parsePosts(data: unknown): SocialPost[] {
  return parseWithFallback<SocialPost[]>(data, z.array(postSchema), [], {
    endpoint: "GET /api/ext/social/posts",
  });
}

export const POST_STATUS_LABELS: Record<string, string> = {
  queued: "na fila",
  scheduled: "agendado na Meta",
  published: "publicado",
  failed: "falhou",
};

export const PLATFORM_LABELS: Record<string, string> = {
  facebook: "Facebook",
  instagram: "Instagram",
};

export const socialApi = {
  connections: async () => parseConnections(await api.extRequest("/social/connections")),
  posts: async () => parsePosts(await api.extRequest("/social/posts")),
  /** The token is sent once and never read back. */
  createConnection: async (input: { name: string; token: string; page_id?: string; project_id?: string }): Promise<void> => {
    await api.extRequest("/social/connections", { method: "POST", body: input });
  },
  /** An empty token only renames the connection. */
  updateConnection: async (id: string, input: { name: string; token?: string; project_id?: string }): Promise<void> => {
    await api.extRequest(`/social/connections/${id}`, { method: "PUT", body: input });
  },
  testConnection: async (id: string): Promise<void> => {
    await api.extRequest(`/social/connections/${id}/test`, { method: "POST" });
  },
  deleteConnection: async (id: string): Promise<void> => {
    await api.extRequest(`/social/connections/${id}`, { method: "DELETE" });
  },
  retryPost: async (id: string): Promise<void> => {
    await api.extRequest(`/social/posts/${id}/retry`, { method: "POST" });
  },
};
