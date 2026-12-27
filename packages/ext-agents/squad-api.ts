/**
 * @file squad-api.ts
 * @description Creates a client's agent team through the existing Multica APIs.
 *
 * Responsibility: run the steps in order, skip what already exists and report
 * each one. Running it again completes what failed. Agents that already exist
 * keep their instructions.
 * Layer: web (fork package)
 *
 * @example
 * const report = await createClientTeam(client, { runtimeId, env: {} })
 */
import { api } from "@multica/core/api";
import { clientsApi, type ClientDetail } from "./clients-api";
import { flowsApi, type FlowGraph } from "./flows-api";
import {
  brandSkill,
  copyFlow,
  DELIVERY_SKILL,
  isSameAgent,
  isSeoFlowOf,
  LEGACY_SKILL,
  seoFlow,
  slugOf,
  teamOf,
  type RoleKey,
} from "./squad-plan";
import { versionsApi } from "./versions-api";

export type TeamOptions = {
  runtimeId: string;
  /** Extra variables (Pexels, ElevenLabs) written to the new agents. */
  env: Record<string, string>;
  /** Social media flow to copy; empty skips the step. */
  modelFlowId?: string;
  /** Creates the SEO flow from the standard template. */
  seoFlow?: boolean;
  /** Allows replacing the client's key when an agent lacks it. */
  replaceKey?: boolean;
};

export type StepStatus = "created" | "existing" | "failed";
export type Step = { label: string; status: StepStatus; detail: string };
export type TeamReport = { steps: Step[]; warnings: string[] };

const message = (error: unknown) => (error instanceof Error ? error.message : "erro inesperado");

export const flowNameOf = (clientName: string) => `Social Media | ${clientName}`;

/** Whether these variables already read from Multica (the old platform used the same key names). */
const readsMultica = (env: Record<string, string> | null) =>
  Boolean(env?.ASTX_INGEST_KEY && env.ASTX_BRAND_URL?.includes("/api/ext-brand/"));

/** Creates a flow with its draft, removing it if the draft cannot be saved. */
async function createFlow(name: string, draft: FlowGraph) {
  const id = await flowsApi.createWithId(name);
  try {
    await flowsApi.save(id, name, draft);
  } catch (error) {
    await flowsApi.remove(id);
    throw error;
  }
}

/** @returns The online Claude runtime agents are created on, if any. */
export async function findRuntime() {
  const runtimes = await api.listRuntimes();
  return runtimes.find((r) => r.provider === "claude" && r.status === "online") ?? null;
}

/**
 * @param client - The client record with its services and brand
 * @returns One line per step; a failed step does not stop the independent ones
 * @throws {Error} When nothing can be done: delivery skill missing
 */
export async function createClientTeam(client: ClientDetail, options: TeamOptions): Promise<TeamReport> {
  const steps: Step[] = [];
  const warnings: string[] = [];
  const add = (label: string, status: StepStatus, detail = "") => steps.push({ label, status, detail });

  const skills = new Map((await api.listSkills()).map((s) => [s.name, s.id]));
  if (!skills.has(DELIVERY_SKILL)) throw new Error(`A skill ${DELIVERY_SKILL} não existe neste workspace.`);

  // 1. Project. Without it the flow and the approval link have nowhere to go.
  let projectId = client.project_id;
  if (projectId) {
    add("Projeto", "existing");
  } else {
    const { projects } = await api.listProjects();
    const same = projects.find((p) => p.title.trim().toLowerCase() === client.name.trim().toLowerCase());
    projectId = same?.id ?? (await api.createProject({ title: client.name })).id;
    const { project_id: _old, name, document, services, brand, catalog_style } = client;
    await clientsApi.save({ id: client.id, data: { project_id: projectId, name, document, services, brand, catalog_style } });
    add("Projeto", same ? "existing" : "created", "ligado à ficha");
  }

  // 2. Brand skill, never overwritten.
  const brand = brandSkill(client);
  if (skills.has(brand.name)) {
    add(`Skill ${brand.name}`, "existing");
  } else {
    try {
      const created = await api.createSkill(brand);
      skills.set(brand.name, created.id);
      await versionsApi.publish(created.id);
      add(`Skill ${brand.name}`, "created");
    } catch (error) {
      add(`Skill ${brand.name}`, "failed", message(error));
    }
  }

  // 3. Agents and their skills.
  const existing = await api.listAgents({ include_archived: true });
  const team: { role: RoleKey; name: string; id: string; env: Record<string, string> | null; isNew: boolean }[] = [];
  const specs = teamOf(client);
  for (const spec of specs) {
    const found = existing.find((a) => a.name === spec.name) ?? existing.find((a) => isSameAgent(a.name, spec, client.name));
    const label = `Agente ${found?.name ?? spec.name}`;
    if (found?.archived_at) {
      add(label, "failed", "está arquivado: restaure e rode de novo");
      continue;
    }
    if (found?.skills.some((s) => s.name === LEGACY_SKILL)) {
      add(label, "existing", "ainda na plataforma antiga: não alterado");
      warnings.push(`${found.name} ainda entrega pela plataforma antiga (skill ${LEGACY_SKILL}).`);
      continue;
    }
    try {
      const id = found?.id ?? (await api.createAgent({
        name: spec.name,
        description: spec.description,
        instructions: spec.instructions,
        runtime_id: options.runtimeId,
        custom_env: options.env,
        ...(spec.model ? { model: spec.model } : {}),
        visibility: "workspace",
      })).id;
      // A null env means it has to be read before it is written.
      team.push({ role: spec.role, name: found?.name ?? spec.name, id, env: found ? null : options.env, isNew: !found });
      if (!found || found.skills.length === 0) {
        const ids = spec.skills.flatMap((name) => skills.get(name) ?? []);
        await api.setAgentSkills(id, { skill_ids: ids });
      }
      add(label, found ? "existing" : "created", found ? "instruções mantidas" : "");
    } catch (error) {
      add(label, "failed", message(error));
    }
  }

  // 4. Key: one per client. A teammate that already has it lends it; only
  // otherwise a new one is issued, which ends the current one.
  try {
    for (const agent of team) agent.env ??= (await api.getAgentEnv(agent.id)).custom_env;
    const missing = team.filter((a) => !readsMultica(a.env));
    const donor = client.has_key ? team.find((a) => readsMultica(a.env))?.env : undefined;
    const write = async (targets: typeof team, url: string, key: string) => {
      for (const agent of targets) {
        const { ASTX_INGEST_URL: _platform, ...rest } = agent.env ?? {};
        await api.updateAgentEnv(agent.id, { custom_env: { ...rest, ASTX_BRAND_URL: url, ASTX_INGEST_KEY: key } });
      }
    };
    if (team.length === 0) {
      // Nothing to write to.
    } else if (missing.length === 0) {
      add("Chave do cliente", "existing");
    } else if (donor) {
      await write(missing, donor.ASTX_BRAND_URL ?? "", donor.ASTX_INGEST_KEY ?? "");
      add("Chave do cliente", "created", `copiada para ${missing.length} agentes; a atual continua valendo`);
    } else if (client.has_key && !options.replaceKey) {
      add("Chave do cliente", "failed", `falta em ${missing.map((a) => a.name).join(", ")}: marque "trocar a chave" e rode de novo`);
    } else {
      const issued = await clientsApi.issueKey(client.id);
      if (!issued) throw new Error("o servidor não devolveu a chave");
      await write(team, issued.brand_url, issued.key);
      add("Chave do cliente", "created", `gravada em ${team.length} agentes`);
    }
  } catch (error) {
    add("Chave do cliente", "failed", message(error));
  }

  // 5. Flow, left as a draft for a person to review.
  if (options.modelFlowId && client.services.includes("social_media")) {
    const name = flowNameOf(client.name);
    try {
      if ((await flowsApi.list()).some((f) => f.name === name)) {
        add("Fluxo", "existing", name);
      } else if (team.filter((a) => a.role.startsWith("social-")).length < 3) {
        add("Fluxo", "failed", "os três agentes de mídias sociais precisam estar prontos");
      } else {
        const source = await flowsApi.get(options.modelFlowId);
        if (!source) throw new Error("fluxo modelo não encontrado");
        const clients = await clientsApi.list();
        const texts = source.flow.draft.nodes.map((n) => `${n.prompt ?? ""} ${n.value ?? ""}`).join(" ");
        const model = clients.find((c) => c.project_id && texts.includes(c.project_id));
        if (!model) throw new Error("o fluxo modelo não cita o projeto de um cliente cadastrado");
        const copy = copyFlow({
          draft: source.flow.draft,
          agents: existing,
          team: Object.fromEntries(team.map((a) => [a.role, a.id])),
          model: { name: model.name, projectId: model.project_id },
          client,
          projectId,
        });
        await createFlow(name, copy.draft);
        warnings.push(...copy.warnings);
        add("Fluxo", "created", `${name} (rascunho)`);
      }
    } catch (error) {
      add("Fluxo", "failed", message(error));
    }
  }

  if (options.seoFlow && client.services.includes("seo")) {
    try {
      const found = (await flowsApi.list()).find((f) => isSeoFlowOf(f.name, client.name));
      const analyst = team.find((a) => a.role === "seo-analyst");
      const writer = team.find((a) => a.role === "seo-writer");
      if (found) {
        add("Fluxo de SEO", "existing", found.name);
      } else if (!analyst || !writer) {
        add("Fluxo de SEO", "failed", "os dois agentes de SEO precisam estar prontos");
      } else {
        const name = `SEO | ${client.name}`;
        await createFlow(name, seoFlow({ client: client.name, projectId, analystId: analyst.id, writer }));
        add("Fluxo de SEO", "created", `${name} (rascunho)`);
      }
    } catch (error) {
      add("Fluxo de SEO", "failed", message(error));
    }
  }

  if (client.services.includes("seo")) warnings.push("Cadastre as credenciais do CMS no ambiente do redator de SEO.");
  if (!brand.content.includes("## Cores")) warnings.push(`A ficha não tem cores: complete a skill brand-${slugOf(client.name)}.`);
  warnings.push("Cadastre no projeto o contato do WhatsApp.");
  if (client.services.includes("social_media")) warnings.push("Conecte as contas de Instagram e Facebook no projeto.");
  if (Object.keys(options.env).length > 0 && team.some((a) => !a.isNew)) {
    warnings.push("As chaves opcionais só foram gravadas nos agentes novos: ajuste os que já existiam no ambiente deles.");
  }
  if (client.files.length === 0) warnings.push("Envie logos e fontes na ficha do cliente.");
  if (client.services.includes("social_media") && client.folders.length === 0) warnings.push("Cadastre as pastas de fotos e vídeos do Drive.");
  return { steps, warnings };
}
