/**
 * @file agent-import.ts
 * @description Reads agents out of a .zip and creates them through the existing APIs.
 *
 * Responsibility: archive layout rules and the order of writes of an import.
 * No React and no direct API access: the caller injects the writes.
 * Layer: web (fork package)
 *
 * @example
 * const archive = readAgentArchive(new Uint8Array(await file.arrayBuffer()), file.name)
 * const result = await importAgent(archive.agents[0], options, deps)
 */
import { strFromU8, unzipSync } from "fflate";

export type ImportedSkill = {
  name: string;
  description: string;
  content: string;
  files: { path: string; content: string }[];
};

export type ImportedAgent = {
  /** Folder of the agent inside the archive; "" when it sits at the root. */
  root: string;
  name: string;
  description: string;
  model: string;
  instructions: string;
  skills: ImportedSkill[];
  /** Paths of the knowledge files that were appended to the instructions. */
  attachments: string[];
};

export type AgentArchive = {
  agents: ImportedAgent[];
  /** Paths left out because they are not text or are too large. */
  ignored: string[];
};

// In order of preference. INSTRUCTIONS.md is what older exports contain.
const AGENT_FILES = ["agent.md", "agente.md", "instructions.md"];
const SKILL_FILE = "skill.md";
const TEXT_FILE = /\.(md|markdown|txt|json|ya?ml|csv)$/i;
const MAX_ARCHIVE_BYTES = 20 * 1024 * 1024;
const MAX_FILE_BYTES = 1024 * 1024;
const MAX_TOTAL_BYTES = 30 * 1024 * 1024;

const dirOf = (path: string) => path.slice(0, path.lastIndexOf("/") + 1);
const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
const folderName = (dir: string) => baseOf(dir.replace(/\/$/, ""));

/** OS noise, hidden files and paths that try to escape the archive. */
function isUnsafeOrNoise(path: string): boolean {
  return (
    path.startsWith("/") ||
    path.includes("\\") ||
    path.split("/").some((part) => part === "__MACOSX" || part.startsWith("."))
  );
}

/**
 * Splits a markdown document into its frontmatter fields and its body. Only
 * top-level `key: value` pairs and `|` / `>` blocks are understood, which is
 * all that agent and skill headers use.
 *
 * @param text - Raw file content
 * @returns The fields (empty without frontmatter) and the text after the header
 */
export function splitFrontmatter(text: string): { fields: Record<string, string>; body: string } {
  const match = /^\uFEFF?---\r?\n([\s\S]*?)\r?\n---[ \t]*(?:\r?\n|$)/.exec(text);
  if (!match) return { fields: {}, body: text };
  const fields: Record<string, string> = {};
  let blockKey = "";
  for (const line of (match[1] ?? "").split(/\r?\n/)) {
    if (blockKey && /^\s+\S/.test(line)) {
      fields[blockKey] = [fields[blockKey], line.trim()].filter(Boolean).join(" ");
      continue;
    }
    blockKey = "";
    const pair = /^([A-Za-z_][\w-]*):\s*(.*)$/.exec(line);
    if (!pair?.[1]) continue;
    const key = pair[1].toLowerCase();
    let value = (pair[2] ?? "").trim();
    if (/^[|>][+-]?$/.test(value)) {
      blockKey = key;
      value = "";
    } else if (value.length > 1 && value.startsWith('"') && value.endsWith('"')) {
      try {
        const parsed: unknown = JSON.parse(value);
        if (typeof parsed === "string") value = parsed;
      } catch {
        value = value.slice(1, -1);
      }
    } else if (value.length > 1 && value.startsWith("'") && value.endsWith("'")) {
      value = value.slice(1, -1).replace(/''/g, "'");
    }
    fields[key] = value;
  }
  return { fields, body: text.slice(match[0].length) };
}

/** First paragraph of a README that is neither a heading nor markup. */
function readmeSummary(text: string | undefined): string {
  const paragraph = (text ?? "")
    .split(/\r?\n\s*\r?\n/)
    .map((p) => p.trim())
    .find((p) => p !== "" && !/^(#|```|[-*|>!<])/.test(p));
  return paragraph?.replace(/\s+/g, " ") ?? "";
}

/**
 * Finds every agent in a .zip. A folder holding AGENT.md, AGENTE.md or
 * INSTRUCTIONS.md is an agent; any SKILL.md below it is one of its skills, at
 * any depth; its remaining text files are knowledge and are appended to the
 * instructions, because an agent has no other place to read them from.
 *
 * @param data - Raw bytes of the archive
 * @param filename - Name of the uploaded file, used to name a root-level agent
 * @returns The agents found and the paths that were left out
 * @throws {Error} When the file is not a zip, is too large or has no agent
 */
export function readAgentArchive(data: Uint8Array, filename: string): AgentArchive {
  if (data.length > MAX_ARCHIVE_BYTES) throw new Error("O .zip passa do limite de 20 MB");

  const ignored: string[] = [];
  let total = 0;
  let entries: Record<string, Uint8Array>;
  try {
    entries = unzipSync(data, {
      // Runs before inflating, so oversized entries are never decompressed.
      filter: (file) => {
        if (file.name.endsWith("/") || isUnsafeOrNoise(file.name)) return false;
        if (!TEXT_FILE.test(file.name) || file.originalSize > MAX_FILE_BYTES || total + file.originalSize > MAX_TOTAL_BYTES) {
          ignored.push(file.name);
          return false;
        }
        total += file.originalSize;
        return true;
      },
    });
  } catch {
    throw new Error("O arquivo não é um .zip válido");
  }

  const files = new Map(Object.entries(entries).map(([path, bytes]) => [path, strFromU8(bytes)]));
  const paths = [...files.keys()].sort();
  const skillRoots = paths.filter((p) => baseOf(p).toLowerCase() === SKILL_FILE).map(dirOf);
  const insideSkill = (path: string) => skillRoots.some((root) => path.startsWith(root));

  const mainFiles = new Map<string, string>();
  for (const candidate of AGENT_FILES) {
    for (const path of paths) {
      const dir = dirOf(path);
      if (baseOf(path).toLowerCase() === candidate && !insideSkill(path) && !mainFiles.has(dir)) {
        mainFiles.set(dir, path);
      }
    }
  }
  if (mainFiles.size === 0) {
    throw new Error("Nenhum agente encontrado: cada agente precisa de um AGENT.md ou AGENTE.md");
  }

  // A file belongs to the deepest agent folder that contains it.
  const roots = [...mainFiles.keys()].sort((a, b) => b.length - a.length);
  const ownerOf = (path: string) => roots.find((root) => path.startsWith(root));

  const agents = [...mainFiles.entries()].map(([root, mainPath]): ImportedAgent => {
    const owned = paths.filter((path) => ownerOf(path) === root);
    const { fields, body } = splitFrontmatter(files.get(mainPath) ?? "");
    const isReadme = (path: string) => dirOf(path) === root && /^readme\.(md|markdown|txt)$/i.test(baseOf(path));

    const ownSkillRoots = skillRoots
      .filter((dir) => dir !== root && ownerOf(dir) === root)
      .sort((a, b) => b.length - a.length);
    const skillOf = (path: string) => ownSkillRoots.find((dir) => path.startsWith(dir));
    const skills = [...ownSkillRoots].sort().map((dir): ImportedSkill => {
      const inSkill = owned.filter((path) => skillOf(path) === dir);
      const skillPath = inSkill.find((path) => dirOf(path) === dir && baseOf(path).toLowerCase() === SKILL_FILE) ?? "";
      const content = files.get(skillPath) ?? "";
      const header = splitFrontmatter(content).fields;
      return {
        name: header.name || folderName(dir),
        description: header.description ?? "",
        content,
        files: inSkill
          .filter((path) => path !== skillPath)
          .map((path) => ({ path: path.slice(dir.length), content: files.get(path) ?? "" })),
      };
    });

    const attachments = owned.filter((path) => path !== mainPath && !isReadme(path) && !skillOf(path));
    let instructions = body.trim();
    if (attachments.length > 0) {
      const sections = attachments.map((path) => `## ${path.slice(root.length)}\n\n${(files.get(path) ?? "").trim()}`);
      instructions += [
        "\n\n---\n\n# Arquivos de consulta",
        "Quando estas instruções ou uma skill citarem um dos caminhos abaixo, o conteúdo é o da seção com esse nome.",
        ...sections,
      ].join("\n\n");
    }

    const readme = owned.find(isReadme);
    return {
      root,
      name: fields.name || folderName(root) || filename.replace(/\.zip$/i, ""),
      description: fields.description || readmeSummary(readme ? files.get(readme) : undefined),
      model: fields.model ?? "",
      instructions,
      skills,
      attachments: attachments.map((path) => path.slice(root.length)),
    };
  });

  return { agents: agents.sort((a, b) => a.root.localeCompare(b.root)), ignored };
}

/** The writes an import performs; injected so the order can be tested. */
export type ImportDeps = {
  createAgent: (input: {
    name: string;
    description: string;
    instructions: string;
    model?: string;
    runtime_id: string;
    visibility: "private";
  }) => Promise<{ id: string }>;
  createSkill: (input: ImportedSkill) => Promise<{ id: string }>;
  attachSkills: (agentId: string, skillIds: string[]) => Promise<void>;
  /** Absent when the workspace does not require skills to be published. */
  publishSkill?: (skillId: string) => Promise<void>;
};

export type ImportResult =
  | { ok: false; error: string }
  | { ok: true; warnings: string[] };

const messageOf = (error: unknown) => (error instanceof Error ? error.message : "erro inesperado");

/**
 * Creates one agent with its skills. The agent goes first: if its name is
 * taken nothing else is written. After that, a failing skill becomes a warning
 * instead of aborting, since the agent already exists.
 *
 * @param agent - The agent as confirmed by the user in the preview
 * @param options.runtimeId - Runtime the agent will run on
 * @param options.skillIdsByName - Skills already in the workspace; reused by
 *   name and extended in place, so later agents of the same archive reuse them too
 * @param deps - The API calls to use
 * @returns Whether the agent was created, plus anything that needs attention
 */
export async function importAgent(
  agent: ImportedAgent,
  options: { runtimeId: string; skillIdsByName: Map<string, string> },
  deps: ImportDeps,
): Promise<ImportResult> {
  let agentId: string;
  try {
    const created = await deps.createAgent({
      name: agent.name.trim(),
      description: agent.description.trim(),
      instructions: agent.instructions,
      model: agent.model.trim() || undefined,
      runtime_id: options.runtimeId,
      visibility: "private",
    });
    agentId = created.id;
  } catch (error) {
    return { ok: false, error: messageOf(error) };
  }

  const warnings: string[] = [];
  const skillIds: string[] = [];
  for (const skill of agent.skills) {
    let id = options.skillIdsByName.get(skill.name);
    if (!id) {
      try {
        id = (await deps.createSkill(skill)).id;
      } catch (error) {
        warnings.push(`A skill "${skill.name}" não foi criada: ${messageOf(error)}`);
        continue;
      }
      options.skillIdsByName.set(skill.name, id);
      // Only skills created here are published: a reused one may hold someone's draft.
      try {
        await deps.publishSkill?.(id);
      } catch (error) {
        warnings.push(`A skill "${skill.name}" foi criada, mas não publicada (publique em Versões de skills): ${messageOf(error)}`);
      }
    }
    skillIds.push(id);
  }

  if (skillIds.length > 0) {
    try {
      await deps.attachSkills(agentId, [...new Set(skillIds)]);
    } catch (error) {
      warnings.push(`O agente foi criado, mas as skills não foram vinculadas: ${messageOf(error)}`);
    }
  }
  return { ok: true, warnings };
}
