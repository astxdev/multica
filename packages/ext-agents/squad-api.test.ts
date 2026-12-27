import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ClientDetail } from "./clients-api";
import { createClientTeam } from "./squad-api";

const api = vi.hoisted(() => ({
  extRequest: vi.fn(),
  listSkills: vi.fn(),
  listProjects: vi.fn(),
  createProject: vi.fn(),
  createSkill: vi.fn(),
  listAgents: vi.fn(),
  createAgent: vi.fn(),
  setAgentSkills: vi.fn(),
  getAgentEnv: vi.fn(),
  updateAgentEnv: vi.fn(),
}));
vi.mock("@multica/core/api", () => ({ api }));

const client: ClientDetail = {
  id: "c1", project_id: "", has_key: false, name: "ACME", document: "", services: ["social_media"], catalog_style: "",
  brand: { segment: "", site: "", tagline: "", palette: [], fonts: "", voice: "", rules: [], figma_url: "", figma_page: "" },
  folders: [], files: [], catalog: [],
};
const options = { runtimeId: "r1", env: { PEXELS_API_KEY: "p" } };
/** No optional variables, for the cases about what stays untouched. */
const plain = { ...options, env: {} };
const agentNames = ["social-media-acme", "social-media-designer-acme", "social-video-acme"];

beforeEach(() => {
  vi.resetAllMocks();
  api.listSkills.mockResolvedValue([{ id: "s1", name: "entrega-multica" }]);
  api.listProjects.mockResolvedValue({ projects: [] });
  api.createProject.mockResolvedValue({ id: "p1" });
  api.createSkill.mockResolvedValue({ id: "s2" });
  api.listAgents.mockResolvedValue([]);
  api.createAgent.mockImplementation(async ({ name }: { name: string }) => ({ id: name }));
  api.extRequest.mockImplementation(async (path: string) => (path.endsWith("/key") ? { key: "mcli_new", brand_url: "u" } : {}));
});

describe("createClientTeam", () => {
  it("creates project, skill, agents and writes the key without reading the new envs", async () => {
    const report = await createClientTeam(client, options);
    expect(report.steps.every((s) => s.status === "created")).toBe(true);
    expect(api.createAgent).toHaveBeenCalledTimes(3);
    expect(api.getAgentEnv).not.toHaveBeenCalled();
    expect(api.updateAgentEnv).toHaveBeenCalledWith("social-video-acme", { custom_env: { PEXELS_API_KEY: "p", ASTX_BRAND_URL: "u", ASTX_INGEST_KEY: "mcli_new" } });
    expect(api.setAgentSkills).toHaveBeenCalledWith("social-media-acme", { skill_ids: ["s1", "s2"] });
    expect(JSON.stringify(report)).not.toContain("mcli_");
  });

  it("changes nothing when everything is already there", async () => {
    api.listSkills.mockResolvedValue([{ id: "s1", name: "entrega-multica" }, { id: "s2", name: "brand-acme" }]);
    api.listAgents.mockResolvedValue(agentNames.map((name) => ({ id: name, name, skills: [{ id: "s1", name: "entrega-multica" }], archived_at: null })));
    api.getAgentEnv.mockResolvedValue({ custom_env: { ASTX_INGEST_KEY: "mcli_old", ASTX_BRAND_URL: "h/api/ext-brand/brand-assets" } });
    const report = await createClientTeam({ ...client, project_id: "p1", has_key: true }, plain);
    expect(report.steps.every((s) => s.status === "existing")).toBe(true);
    for (const write of [api.createProject, api.createSkill, api.createAgent, api.setAgentSkills, api.updateAgentEnv, api.extRequest]) {
      expect(write).not.toHaveBeenCalled();
    }
  });

  it("does not replace an existing key unless allowed", async () => {
    api.listAgents.mockResolvedValue(agentNames.map((name) => ({ id: name, name, skills: [{ id: "s1", name: "entrega-multica" }], archived_at: null })));
    api.getAgentEnv.mockResolvedValue({ custom_env: { OTHER: "1", ASTX_INGEST_URL: "old" } });
    const withKey = { ...client, project_id: "p1", has_key: true };
    const refused = await createClientTeam(withKey, plain);
    expect(refused.steps.at(-1)?.status).toBe("failed");
    expect(api.updateAgentEnv).not.toHaveBeenCalled();
    await createClientTeam(withKey, { ...plain, replaceKey: true });
    expect(api.updateAgentEnv).toHaveBeenCalledWith("social-media-acme", { custom_env: { OTHER: "1", ASTX_BRAND_URL: "u", ASTX_INGEST_KEY: "mcli_new" } });
  });

  it("copies the client's key to new agents instead of replacing it", async () => {
    const url = "h/api/ext-brand/brand-assets";
    api.listAgents.mockResolvedValue(agentNames.map((name) => ({ id: name, name, skills: [{ id: "s1", name: "entrega-multica" }], archived_at: null })));
    api.getAgentEnv.mockResolvedValue({ custom_env: { ASTX_INGEST_KEY: "mcli_old", ASTX_BRAND_URL: url } });
    await createClientTeam({ ...client, project_id: "p1", has_key: true, services: ["social_media", "website"] }, plain);
    expect(api.updateAgentEnv).toHaveBeenCalledTimes(1);
    expect(api.updateAgentEnv).toHaveBeenCalledWith("website-acme", { custom_env: { ASTX_BRAND_URL: url, ASTX_INGEST_KEY: "mcli_old" } });
    expect(api.extRequest).not.toHaveBeenCalledWith("/clients/c1/key", expect.anything());
  });

  it("leaves agents of the old platform untouched", async () => {
    api.listAgents.mockResolvedValue([{ id: "a", name: "seo-analyst-acme", skills: [{ id: "x", name: "astx-agencia" }], archived_at: null }]);
    const report = await createClientTeam({ ...client, services: ["seo"] }, options);
    expect(api.createAgent).toHaveBeenCalledTimes(1);
    expect(api.getAgentEnv).not.toHaveBeenCalled();
    expect(api.updateAgentEnv).toHaveBeenCalledTimes(1);
    expect(report.warnings.join(" ")).toContain("plataforma antiga");
  });

  it("adds the optional variables to existing social agents that lack them", async () => {
    const url = "h/api/ext-brand/brand-assets";
    api.listAgents.mockResolvedValue(agentNames.map((name) => ({ id: name, name, skills: [{ id: "s1", name: "entrega-multica" }], archived_at: null })));
    api.getAgentEnv.mockResolvedValue({ custom_env: { ASTX_INGEST_KEY: "mcli_old", ASTX_BRAND_URL: url } });
    await createClientTeam({ ...client, project_id: "p1", has_key: true }, options);
    expect(api.updateAgentEnv).toHaveBeenCalledTimes(3);
    expect(api.updateAgentEnv).toHaveBeenCalledWith("social-video-acme", { custom_env: { ASTX_INGEST_KEY: "mcli_old", ASTX_BRAND_URL: url, PEXELS_API_KEY: "p" } });
  });

  it("creates the standard flows as drafts, once", async () => {
    const flows: { id: string; name: string; draft: { nodes: []; edges: [] } }[] = [];
    api.extRequest.mockImplementation(async (path: string, init?: { method?: string; body?: { name: string } }) => {
      if (path.endsWith("/key")) return { key: "mcli_new", brand_url: "u" };
      if (path === "/flows" && init?.method === "POST") {
        flows.push({ id: `f${flows.length}`, name: init.body?.name ?? "", draft: { nodes: [], edges: [] } });
        return { id: flows.at(-1)?.id };
      }
      return path === "/flows" ? flows : [];
    });
    const both = { ...client, services: ["social_media", "seo"] };
    const first = await createClientTeam(both, { ...plain, flows: true });
    expect(flows.map((f) => f.name)).toEqual(["Social Media | ACME", "SEO | ACME"]);
    expect(first.steps.filter((s) => s.label.startsWith("Fluxo")).map((s) => s.status)).toEqual(["created", "created"]);
    const second = await createClientTeam(both, { ...plain, flows: true });
    expect(second.steps.filter((s) => s.label.startsWith("Fluxo")).map((s) => s.status)).toEqual(["existing", "existing"]);
    expect(flows).toHaveLength(2);
  });

  it("uses an older video editor of the client instead of creating another", async () => {
    const editor = (name: string, brand: string) => ({ id: name, name, skills: [{ id: "s2", name: brand }], archived_at: null });
    api.listAgents.mockResolvedValue([editor("social-media-video-editor-other", "brand-other"), editor("social-media-video-editor-ac", "brand-acme")]);
    api.getAgentEnv.mockResolvedValue({ custom_env: {} });
    const report = await createClientTeam(client, plain);
    expect(api.createAgent.mock.calls.map(([input]) => input.name)).toEqual(["social-media-acme", "social-media-designer-acme"]);
    expect(report.steps.map((s) => s.label)).toContain("Agente social-media-video-editor-ac");
    expect(JSON.stringify(report)).not.toContain("editor-other");
  });

  it("keeps going when one agent fails", async () => {
    api.createAgent.mockRejectedValueOnce(new Error("limite"));
    const report = await createClientTeam(client, options);
    expect(report.steps.filter((s) => s.status === "failed")).toHaveLength(1);
    expect(api.updateAgentEnv).toHaveBeenCalledTimes(2);
  });

  it("stops before writing when the delivery skill is missing", async () => {
    api.listSkills.mockResolvedValue([]);
    await expect(createClientTeam(client, options)).rejects.toThrow("entrega-multica");
    expect(api.createProject).not.toHaveBeenCalled();
  });
});
