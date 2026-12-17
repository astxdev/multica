/**
 * @file agent-import-dialog.tsx
 * @description "Importar .zip" button of the agents page, with its preview dialog.
 *
 * Responsibility: file picking, preview/edit of the agents found and the report
 * of what was created. Archive rules live in agent-import.ts. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <AgentsPage headerExtra={<ExtAgentImportButton />} />
 */
"use client";

import { useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Upload } from "lucide-react";
import { toast } from "sonner";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { runtimeListOptions } from "@multica/core/runtimes";
import { agentListOptions, skillListOptions } from "@multica/core/workspace/queries";
import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@multica/ui/components/ui/native-select";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  importAgent,
  readAgentArchive,
  type AgentArchive,
  type ImportedAgent,
  type ImportResult,
} from "./agent-import";
import { extApi } from "./api";
import { extKeys } from "./keys";
import { versionsApi } from "./versions-api";

// Mirrors maxAgentDescriptionLength on the server.
const MAX_DESCRIPTION = 255;
const FIELD = "block space-y-1";
const LABEL = "text-caption text-muted-foreground";

type Draft = { agent: ImportedAgent; selected: boolean; result?: ImportResult };

function AgentPreview(props: {
  draft: Draft;
  nameTaken: boolean;
  existingSkills: Set<string>;
  disabled: boolean;
  onChange: (patch: Partial<Draft>) => void;
}) {
  const { agent, selected, result } = props.draft;
  const edit = (patch: Partial<ImportedAgent>) => props.onChange({ agent: { ...agent, ...patch } });
  const locked = props.disabled || result?.ok === true;
  const length = [...agent.description].length;
  return (
    <div className="space-y-3 rounded-xl border border-surface-border p-3">
      <label className="flex items-center gap-2 text-body font-medium">
        <input type="checkbox" checked={selected} disabled={locked} onChange={(e) => props.onChange({ selected: e.target.checked })} />
        <span className="min-w-0 break-words">{agent.name || "Sem nome"}</span>
      </label>
      {result?.ok === true && (
        <div className="space-y-1 text-caption">
          <p className="text-success">Importado</p>
          {result.warnings.map((w) => <p key={w} className="break-words text-warning">{w}</p>)}
        </div>
      )}
      {result?.ok === false && <p className="text-caption break-words text-destructive">{result.error}</p>}
      {selected && result?.ok !== true && (
        <>
          <label className={FIELD}>
            <span className={LABEL}>Nome</span>
            <Input value={agent.name} disabled={locked} onChange={(e) => edit({ name: e.target.value })} />
            {props.nameTaken && <span className="block text-caption text-destructive">Já existe um agente com esse nome. Renomeie ou desmarque.</span>}
          </label>
          <label className={FIELD}>
            <span className={LABEL}>Descrição ({length}/{MAX_DESCRIPTION})</span>
            <Textarea rows={2} value={agent.description} disabled={locked} onChange={(e) => edit({ description: e.target.value })} />
            {length > MAX_DESCRIPTION && <span className="block text-caption text-destructive">Encurte a descrição para até {MAX_DESCRIPTION} caracteres.</span>}
          </label>
          <label className={FIELD}>
            <span className={LABEL}>Orientação</span>
            <Textarea rows={6} className="max-h-64" value={agent.instructions} disabled={locked} onChange={(e) => edit({ instructions: e.target.value })} />
            {agent.attachments.length > 0 && (
              <span className={`block break-words ${LABEL}`}>Inclui no final: {agent.attachments.join(", ")}</span>
            )}
          </label>
          <label className={FIELD}>
            <span className={LABEL}>Modelo (vazio = padrão do runtime)</span>
            <Input value={agent.model} disabled={locked} onChange={(e) => edit({ model: e.target.value })} />
          </label>
          {agent.skills.length > 0 && (
            <div className="space-y-1">
              <p className={LABEL}>Skills ({agent.skills.length})</p>
              <ul className="space-y-0.5 text-caption">
                {agent.skills.map((s) => (
                  <li key={s.name} className="break-words">
                    {s.name}
                    {props.existingSkills.has(s.name) && <span className="text-warning"> · já existe no workspace, será reaproveitada</span>}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </>
      )}
    </div>
  );
}

function ImportDialog(props: { wsId: string; archive: AgentArchive; onClose: () => void }) {
  const { wsId } = props;
  const client = useQueryClient();
  const [drafts, setDrafts] = useState<Draft[]>(() => props.archive.agents.map((agent) => ({ agent, selected: true })));
  const [runtimeId, setRuntimeId] = useState("");
  const [running, setRunning] = useState(false);

  const runtimes = useQuery(runtimeListOptions(wsId));
  const agents = useQuery(agentListOptions(wsId));
  const skills = useQuery(skillListOptions(wsId));
  // /api/ext answers only owners/admins: an error here means we cannot publish skills.
  const config = useQuery({ queryKey: extKeys.config(wsId), queryFn: extApi.config, retry: false });

  const takenNames = new Set((agents.data ?? []).map((a) => a.name.toLowerCase()));
  const existingSkills = new Set((skills.data ?? []).map((s) => s.name));
  const pending = drafts.filter((d) => d.selected && d.result?.ok !== true);
  const valid = pending.every(
    (d) => d.agent.name.trim() !== "" && !takenNames.has(d.agent.name.trim().toLowerCase()) && [...d.agent.description].length <= MAX_DESCRIPTION,
  );
  const ready =
    pending.length > 0 && valid && runtimeId !== "" && !running &&
    agents.isSuccess && skills.isSuccess && !config.isPending;

  const patch = (root: string, change: Partial<Draft>) =>
    setDrafts((all) => all.map((d) => (d.agent.root === root ? { ...d, ...change } : d)));

  const run = async () => {
    setRunning(true);
    const skillIdsByName = new Map((skills.data ?? []).map((s) => [s.name, s.id]));
    let created = 0;
    for (const draft of pending) {
      const result = await importAgent(draft.agent, { runtimeId, skillIdsByName }, {
        createAgent: (input) => api.createAgent(input),
        createSkill: (input) => api.createSkill(input),
        attachSkills: (agentId, ids) => api.addAgentSkills(agentId, { skill_ids: ids }),
        publishSkill: config.data?.versions === true ? versionsApi.publish : undefined,
      });
      if (result.ok) created += 1;
      patch(draft.agent.root, { result });
    }
    await Promise.all([
      client.invalidateQueries({ queryKey: agentListOptions(wsId).queryKey }),
      client.invalidateQueries({ queryKey: skillListOptions(wsId).queryKey }),
      client.invalidateQueries({ queryKey: extKeys.all(wsId) }),
    ]);
    setRunning(false);
    if (created > 0) toast.success(created === 1 ? "Agente importado" : `${created} agentes importados`);
  };

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !running) props.onClose(); }}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Importar agentes</DialogTitle>
          <DialogDescription>Confira o que foi encontrado no .zip. Os agentes entram como privados.</DialogDescription>
        </DialogHeader>
        <label className={FIELD}>
          <span className={LABEL}>Runtime</span>
          <NativeSelect size="sm" value={runtimeId} disabled={running} onChange={(e) => setRuntimeId(e.target.value)}>
            <NativeSelectOption value="">Escolha onde os agentes vão rodar</NativeSelectOption>
            {(runtimes.data ?? []).map((r) => (
              <NativeSelectOption key={r.id} value={r.id}>{r.name}</NativeSelectOption>
            ))}
          </NativeSelect>
          {runtimes.data?.length === 0 && <span className="block text-caption text-destructive">Nenhum runtime neste workspace. Conecte um antes de importar.</span>}
        </label>
        {config.isError && drafts.some((d) => d.agent.skills.length > 0) && (
          <p className="text-caption text-warning">Se este workspace exige publicar skills, peça a um admin para publicar as novas em Configurações → Versões de skills. Até lá elas não chegam ao agente.</p>
        )}
        {props.archive.ignored.length > 0 && (
          <p className="text-caption break-words text-warning">Ficaram de fora (não são texto ou são grandes demais): {props.archive.ignored.join(", ")}</p>
        )}
        {drafts.map((draft) => (
          <AgentPreview
            key={draft.agent.root}
            draft={draft}
            // Once created, its own name shows up in the refetched list.
            nameTaken={draft.result?.ok !== true && takenNames.has(draft.agent.name.trim().toLowerCase())}
            existingSkills={existingSkills}
            disabled={running}
            onChange={(change) => patch(draft.agent.root, change)}
          />
        ))}
        <DialogFooter>
          <Button size="sm" variant="outline" disabled={running} onClick={props.onClose}>
            {drafts.some((d) => d.result?.ok === true) ? "Fechar" : "Cancelar"}
          </Button>
          <Button size="sm" disabled={!ready} onClick={() => void run()}>
            {running ? "Importando..." : "Importar"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Header action for the agents page: picks a .zip and opens the import preview. */
export function ExtAgentImportButton() {
  const wsId = useWorkspaceId();
  const input = useRef<HTMLInputElement>(null);
  const [archive, setArchive] = useState<AgentArchive | null>(null);

  const open = async (file: File) => {
    try {
      setArchive(readAgentArchive(new Uint8Array(await file.arrayBuffer()), file.name));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Não foi possível ler o arquivo");
    }
  };

  return (
    <>
      <input
        ref={input}
        type="file"
        accept=".zip,application/zip"
        className="hidden"
        onChange={(e) => {
          const file = e.target.files?.[0];
          // Reset so picking the same file again fires onChange.
          e.target.value = "";
          if (file) void open(file);
        }}
      />
      <Button size="sm" variant="outline" className="h-8" aria-label="Importar .zip" onClick={() => input.current?.click()}>
        <Upload aria-hidden="true" className="size-3.5" />
        <span className="hidden md:inline">Importar .zip</span>
      </Button>
      {archive && <ImportDialog wsId={wsId} archive={archive} onClose={() => setArchive(null)} />}
    </>
  );
}
