/**
 * @file agent-import.test.ts
 * @description Tests for the agent archive reader and the import write order.
 *
 * Responsibility: guards the accepted .zip layouts and partial-failure behavior
 * Layer: web (fork package)
 */
import { strToU8, zipSync } from "fflate";
import { describe, expect, it, vi } from "vitest";
import { importAgent, readAgentArchive, splitFrontmatter, type ImportDeps, type ImportedAgent } from "./agent-import";

const zip = (files: Record<string, string>) =>
  zipSync(Object.fromEntries(Object.entries(files).map(([path, text]) => [path, strToU8(text)])));

describe("splitFrontmatter", () => {
  it("reads plain, quoted and block values", () => {
    const { fields, body } = splitFrontmatter('---\nname: "A: B"\nmodel: \'x\'\ndescription: >\n  linha um\n  linha dois\n---\ncorpo');
    expect(fields).toEqual({ name: "A: B", model: "x", description: "linha um linha dois" });
    expect(body).toBe("corpo");
  });

  it("leaves a document without a header alone", () => {
    expect(splitFrontmatter("# Identidade")).toEqual({ fields: {}, body: "# Identidade" });
  });
});

describe("readAgentArchive", () => {
  it("reads AGENTE.md, nested skills and knowledge files", () => {
    const { agents } = readAgentArchive(zip({
      "atendimento/AGENTE.md": "# Identidade\nConfira `base/clientes.md`.",
      "atendimento/README.md": "# Título\n\nAgente que atende os clientes.\n\n## Estrutura",
      "atendimento/base/clientes.md": "# Clientes",
      "atendimento/skills/conhecimento/design/SKILL.md": "---\nname: design\ndescription: Peças\n---\n# Design",
      "atendimento/skills/conhecimento/design/formatos.md": "PNG",
      "atendimento/skills/comportamento/triagem/SKILL.md": "# sem cabeçalho",
    }), "x.zip");

    expect(agents).toHaveLength(1);
    const [agent] = agents;
    expect(agent?.name).toBe("atendimento");
    expect(agent?.description).toBe("Agente que atende os clientes.");
    expect(agent?.attachments).toEqual(["base/clientes.md"]);
    expect(agent?.instructions).toContain("## base/clientes.md\n\n# Clientes");
    expect(agent?.instructions).not.toContain("## Estrutura");
    expect(agent?.skills.map((s) => [s.name, s.description, s.files])).toEqual([
      ["triagem", "", []],
      ["design", "Peças", [{ path: "formatos.md", content: "PNG" }]],
    ]);
  });

  it("takes name, description and model from the frontmatter", () => {
    const { agents } = readAgentArchive(zip({
      "AGENT.md": "---\nname: Pesquisador\ndescription: Pesquisa mercado\nmodel: modelo-x\n---\n\nCite as fontes.",
    }), "x.zip");
    expect(agents[0]).toMatchObject({ name: "Pesquisador", description: "Pesquisa mercado", model: "modelo-x", instructions: "Cite as fontes." });
  });

  it("finds one agent per folder, including older exports", () => {
    const { agents } = readAgentArchive(zip({
      "redator/INSTRUCTIONS.md": "Escreva.",
      "pesquisador/AGENT.md": "Pesquise.",
    }), "x.zip");
    expect(agents.map((a) => [a.name, a.instructions])).toEqual([["pesquisador", "Pesquise."], ["redator", "Escreva."]]);
  });

  it("names a root-level agent after the file", () => {
    expect(readAgentArchive(zip({ "AGENT.md": "oi" }), "suporte.zip").agents[0]?.name).toBe("suporte");
  });

  it("leaves out noise, hidden files and binaries", () => {
    const { agents, ignored } = readAgentArchive(zip({
      "a/AGENT.md": "oi",
      "a/.env": "SEGREDO=1",
      "a/.secrets/chave.md": "segredo",
      "__MACOSX/a/AGENT.md": "lixo",
      "a/logo.png": "binário",
    }), "x.zip");
    expect(agents).toHaveLength(1);
    expect(agents[0]?.instructions).toBe("oi");
    expect(ignored).toEqual(["a/logo.png"]);
  });

  it("rejects an archive without an agent file", () => {
    expect(() => readAgentArchive(zip({ "a/SKILL.md": "x" }), "x.zip")).toThrow(/Nenhum agente/);
  });

  it("rejects bytes that are not a zip", () => {
    expect(() => readAgentArchive(strToU8("nada"), "x.zip")).toThrow(/não é um \.zip válido/);
  });
});

describe("importAgent", () => {
  const skill = (name: string) => ({ name, description: "", content: "", files: [] });
  const agent: ImportedAgent = {
    root: "a/", name: "Astro", description: "", model: "", instructions: "oi", attachments: [],
    skills: [skill("design"), skill("copy")],
  };
  const deps = (overrides: Partial<ImportDeps> = {}) => ({
    createAgent: vi.fn(async () => ({ id: "agent-1" })),
    createSkill: vi.fn(async (input: { name: string }) => ({ id: `id-${input.name}` })),
    attachSkills: vi.fn(async () => undefined),
    publishSkill: vi.fn(async () => undefined),
    ...overrides,
  });

  it("creates a private agent, publishes new skills and reuses existing ones", async () => {
    const d = deps();
    const result = await importAgent(agent, { runtimeId: "rt", skillIdsByName: new Map([["design", "old"]]) }, d);
    expect(result).toEqual({ ok: true, warnings: [] });
    expect(d.createAgent).toHaveBeenCalledWith(expect.objectContaining({ visibility: "private", runtime_id: "rt" }));
    expect(d.createSkill).toHaveBeenCalledTimes(1);
    expect(d.publishSkill).toHaveBeenCalledExactlyOnceWith("id-copy");
    expect(d.attachSkills).toHaveBeenCalledWith("agent-1", ["old", "id-copy"]);
  });

  it("writes nothing else when the agent cannot be created", async () => {
    const d = deps({ createAgent: vi.fn(async () => { throw new Error("nome em uso"); }) });
    const result = await importAgent(agent, { runtimeId: "rt", skillIdsByName: new Map() }, d);
    expect(result).toEqual({ ok: false, error: "nome em uso" });
    expect(d.createSkill).not.toHaveBeenCalled();
  });

  it("keeps going when one skill fails, and says which", async () => {
    const d = deps({
      createSkill: vi.fn(async (input: { name: string }) => {
        if (input.name === "design") throw new Error("boom");
        return { id: "id-copy" };
      }),
    });
    const result = await importAgent(agent, { runtimeId: "rt", skillIdsByName: new Map() }, d);
    expect(result).toEqual({ ok: true, warnings: ['A skill "design" não foi criada: boom'] });
    expect(d.attachSkills).toHaveBeenCalledWith("agent-1", ["id-copy"]);
  });

  it("warns when a skill cannot be published, but still attaches it", async () => {
    const d = deps({ publishSkill: vi.fn(async () => { throw new Error("sem permissão"); }) });
    const result = await importAgent(agent, { runtimeId: "rt", skillIdsByName: new Map() }, d);
    expect(result.ok && result.warnings).toHaveLength(2);
    expect(d.attachSkills).toHaveBeenCalledWith("agent-1", ["id-design", "id-copy"]);
  });
});
