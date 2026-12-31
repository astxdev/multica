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
  skillVersions: (wsId: string) => ["ext", wsId, "skill-versions"] as const,
  skillPins: (wsId: string) => ["ext", wsId, "skill-pins"] as const,
  agentCards: (wsId: string) => ["ext", wsId, "agent-cards"] as const,
  flows: (wsId: string) => ["ext", wsId, "flows"] as const,
  flow: (wsId: string, id: string) => ["ext", wsId, "flows", id] as const,
  flowRuns: (wsId: string, id: string) => ["ext", wsId, "flows", id, "runs"] as const,
  flowRun: (wsId: string, id: string) => ["ext", wsId, "flow-runs", id] as const,
  flowCredentials: (wsId: string) => ["ext", wsId, "flows", "credentials"] as const,
  socialConnections: (wsId: string) => ["ext", wsId, "social", "connections"] as const,
  socialPosts: (wsId: string) => ["ext", wsId, "social", "posts"] as const,
  socialAccount: (wsId: string) => ["ext", wsId, "social", "account"] as const,
  figmaAccount: (wsId: string) => ["ext", wsId, "figma", "account"] as const,
  clientApprovals: (wsId: string, issueId: string) => ["ext", wsId, "client-approvals", issueId] as const,
  clients: (wsId: string) => ["ext", wsId, "clients"] as const,
  client: (wsId: string, id: string) => ["ext", wsId, "clients", id] as const,
  runs: (wsId: string) => ["ext", wsId, "runs"] as const,
  subscription: (wsId: string, days: number) => ["ext", wsId, "subscription", days] as const,
  guardrailProfiles: (wsId: string) => ["ext", wsId, "guardrails", "profiles"] as const,
  guardrailAgents: (wsId: string) => ["ext", wsId, "guardrails", "agents"] as const,
  guardrailPolicy: (wsId: string) => ["ext", wsId, "guardrails", "policy"] as const,
  guardrailEvents: (wsId: string) => ["ext", wsId, "guardrails", "events"] as const,
};
