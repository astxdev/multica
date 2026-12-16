/**
 * @file keys.ts
 * @description Workspace-scoped React Query keys for the fork's /api/ext data.
 *
 * Responsibility: cache key factory
 * Layer: web (fork package)
 */
export const extKeys = {
  all: (wsId: string) => ["ext", wsId] as const,
  config: (wsId: string) => ["ext", wsId, "config"] as const,
  models: (wsId: string) => ["ext", wsId, "models"] as const,
  agents: (wsId: string) => ["ext", wsId, "agents"] as const,
  runtimes: (wsId: string) => ["ext", wsId, "runtimes"] as const,
};
