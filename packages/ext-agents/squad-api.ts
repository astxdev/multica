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
import { seoFlow, socialFlow } from "./flow-templates";
import { socialApi } from "./social-api";
import {
  brandSkill,
  DELIVERY_SKILL,
  isOlderVideoAgent,
  isSameAgent,
  isSeoFlowOf,
  isSocialFlowOf,
  LEGACY_SKILL,
  slugOf,
  teamOf,
  type RoleKey,
} from "./squad-plan";
import { versionsApi } from "./versions-api";

export type TeamOptions = {
  runtimeId: string;
  /** Extra variables (Pexels, ElevenLabs) written to the new agents. */
  env: Record<string, string>;
  /** Creates the standard flows of the contracted services, as drafts. */
  flows?: boolean;
  /** Allows replacing the client's key when an agent lacks it. */
  replaceKey?: boolean;
};

export type StepStatus = "created" | "existing" | "failed";
export type Step = { label: string; status: StepStatus; detail: string };
export type TeamReport = { steps: Step[]; warnings: string[] };

const message = (error: unknown) => (error instanceof Error ? error.message : "erro inesperado");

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
    const found =
      existing.find((a) => a.name === spec.name) ??
      existing.find((a) => isSameAgent(a.name, spec, client.name)) ??
      existing.find((a) => !a.archived_at && isOlderVideoAgent(a, spec, client.name));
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
        agent.env = { ...rest, ASTX_BRAND_URL: url, ASTX_INGEST_KEY: key };
        await api.updateAgentEnv(agent.id, { custom_env: agent.env });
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

  // Optional variables typed now also reach social agents that lack them.
  try {
    for (const agent of team.filter((a) => !a.isNew && a.role.startsWith("social-"))) {
      const env = agent.env ?? (await api.getAgentEnv(agent.id)).custom_env;
      const lacking = Object.entries(options.env).filter(([key]) => !env[key]);
      if (lacking.length === 0) continue;
      agent.env = { ...env, ...Object.fromEntries(lacking) };
      await api.updateAgentEnv(agent.id, { custom_env: agent.env });
      add(`Variáveis de ${agent.name}`, "created", lacking.map(([key]) => key).join(", "));
    }
  } catch (error) {
    add("Variáveis opcionais", "failed", message(error));
  }

  // 5. Standard flows, left as drafts for a person to review and publish.
  const agentOf = (role: RoleKey) => team.find((a) => a.role === role);
  const flow = async (label: string, isOwn: (flowName: string) => boolean, name: string, draft: () => Promise<FlowGraph | string>) => {
    try {
      const found = (await flowsApi.list()).find((f) => isOwn(f.name));
      if (found) {
        add(label, "existing", found.name);
        return;
      }
      const graph = await draft();
      if (typeof graph === "string") {
        add(label, "failed", graph);
        return;
      }
      await createFlow(name, graph);
      add(label, "created", `${name} (rascunho)`);
    } catch (error) {
      add(label, "failed", message(error));
    }
  };

  if (options.flows && client.services.includes("social_media")) {
    await flow("Fluxo de mídias sociais", (n) => isSocialFlowOf(n, client.name), `Social Media | ${client.name}`, async () => {
      const social = agentOf("social-media");
      const designer = agentOf("social-media-designer");
      const video = agentOf("social-video");
      if (!social || !designer || !video) return "os três agentes de mídias sociais precisam estar prontos";
      const connections = await socialApi.connections().catch(() => []);
      const connection = connections.find((c) => c.project_id === projectId || c.name.trim().toLowerCase() === client.name.trim().toLowerCase());
      if (!connection) warnings.push("No fluxo de mídias sociais, escolha a conexão nos dois passos de publicar.");
      warnings.push("No fluxo de mídias sociais, complete público e pilares no nó perfil antes de publicar.");
      return socialFlow({
        client,
        slug: slugOf(client.name),
        projectId,
        agents: { social: social.id, designer: designer.id, video: video.id },
        connectionId: connection?.id,
      });
    });
  }

  if (options.flows && client.services.includes("seo")) {
    await flow("Fluxo de SEO", (n) => isSeoFlowOf(n, client.name), `SEO | ${client.name}`, async () => {
      const analyst = agentOf("seo-analyst");
      const writer = agentOf("seo-writer");
      if (!analyst || !writer) return "os dois agentes de SEO precisam estar prontos";
      return seoFlow({ projectId, analystId: analyst.id, writer });
    });
  }

  if (client.services.includes("seo")) warnings.push("Cadastre as credenciais do CMS no ambiente do redator de SEO.");
  if (!brand.content.includes("## Cores")) warnings.push(`A ficha não tem cores: complete a skill brand-${slugOf(client.name)}.`);
  warnings.push("Cadastre no projeto o contato do WhatsApp.");
  if (client.services.includes("social_media")) warnings.push("Conecte as contas de Instagram e Facebook no projeto.");
  if (client.files.length === 0) warnings.push("Envie logos e fontes na ficha do cliente.");
  if (client.services.includes("social_media") && client.folders.length === 0) warnings.push("Cadastre as pastas de fotos e vídeos do Drive.");
  return { steps, warnings };
}
