/**
 * @file versions-tabs.tsx
 * @description Settings tabs for skill versions and the per-run history.
 *
 * Responsibility: UI for RF-16, RF-17, RF-22 and RF-32. Copy is pt-BR (RNF-08).
 * Layer: web (fork package)
 */
"use client";

import { useQuery } from "@tanstack/react-query";
import { Button } from "@multica/ui/components/ui/button";
import {
  NativeSelect,
  NativeSelectOption,
} from "@multica/ui/components/ui/native-select";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";
import { versionsApi, type Run, type SkillVersions } from "./versions-api";

function skillStatus(skill: SkillVersions): string {
  const latest = skill.versions[0];
  if (!latest) return "Nunca publicada: os agentes recebem o texto atual, a cada edição.";
  return skill.has_draft
    ? `Publicada v${latest.version}. Há edições em rascunho, que os agentes ainda não recebem.`
    : `Publicada v${latest.version}. Sem edições pendentes.`;
}

/**
 * Content of the "Versões de skills" settings tab.
 *
 * @param props.wsId - Current workspace id
 */
export function SkillVersionsTab({ wsId }: { wsId: string }) {
  const skills = useQuery({ queryKey: extKeys.skillVersions(wsId), queryFn: versionsApi.skills });
  const pins = useQuery({ queryKey: extKeys.skillPins(wsId), queryFn: versionsApi.pins });
  const publish = useExtMutation(wsId, versionsApi.publish);
  const pin = useExtMutation(wsId, (input: { agentId: string; skillId: string; versionId: string | null }) =>
    versionsApi.pin(input.agentId, input.skillId, input.versionId),
  );

  return (
    <div className="space-y-8">
      <h2 className="text-title-lg font-semibold tracking-tight">Versões de skills</h2>
      <Section
        title="Skills do workspace"
        description="Você edita a skill na página Skills, como sempre. Depois da primeira publicação, os agentes só recebem o que você publicar."
      >
        {skills.data?.length === 0 && <Empty>Nenhuma skill neste workspace.</Empty>}
        {skills.data?.map((skill) => (
          <div key={skill.id} className="space-y-2 p-3">
            <div className="flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-body font-medium">{skill.name}</p>
                <p className="text-caption text-muted-foreground">{skillStatus(skill)}</p>
              </div>
              <Button size="sm" variant="outline" disabled={publish.isPending || !skill.has_draft} onClick={() => publish.mutate(skill.id)}>
                Publicar versão
              </Button>
            </div>
            {skill.versions.length > 0 &&
              pins.data
                ?.filter((p) => p.skill_id === skill.id)
                .map((p) => (
                  <div key={p.agent_id} className="flex items-center gap-3 pl-3">
                    <p className="min-w-0 flex-1 truncate text-caption">{p.agent_name}</p>
                    <NativeSelect
                      size="sm"
                      aria-label={`Versão de ${skill.name} para ${p.agent_name}`}
                      value={p.version_id ?? ""}
                      disabled={pin.isPending}
                      onChange={(e) => pin.mutate({ agentId: p.agent_id, skillId: skill.id, versionId: e.target.value || null })}
                    >
                      <NativeSelectOption value="">Sempre a mais recente</NativeSelectOption>
                      {skill.versions.map((v) => (
                        <NativeSelectOption key={v.id} value={v.id}>Fixar na v{v.version}</NativeSelectOption>
                      ))}
                    </NativeSelect>
                  </div>
                ))}
          </div>
        ))}
      </Section>
    </div>
  );
}

const STATUS_LABELS: Record<string, string> = {
  queued: "na fila",
  dispatched: "iniciando",
  running: "rodando",
  completed: "concluída",
  failed: "falhou",
  cancelled: "cancelada",
  cost_exceeded: "custo excedido",
};

const compact = new Intl.NumberFormat("pt-BR", { notation: "compact", maximumFractionDigits: 1 });

function duration(seconds: number | null): string {
  if (seconds === null) return "";
  if (seconds < 60) return `${seconds}s`;
  return `${Math.floor(seconds / 60)}min ${seconds % 60}s`;
}

function runDetails(run: Run): string {
  const parts = [
    run.created_at ? new Date(run.created_at).toLocaleString("pt-BR") : "",
    duration(run.duration_seconds),
    run.models,
    run.input_tokens + run.output_tokens > 0
      ? `${compact.format(run.input_tokens)} entrada / ${compact.format(run.output_tokens)} saída`
      : "",
    `custo ${run.cost_usd === null ? "—" : `US$ ${run.cost_usd.toFixed(2)}`}`,
    run.blocks > 0 ? `${run.blocks} bloqueio${run.blocks > 1 ? "s" : ""}` : "",
  ];
  return parts.filter(Boolean).join(" · ");
}

/**
 * Content of the "Execuções" settings tab.
 *
 * @param props.wsId - Current workspace id
 */
export function RunsTab({ wsId }: { wsId: string }) {
  const runs = useQuery({
    queryKey: extKeys.runs(wsId),
    queryFn: versionsApi.runs,
    refetchInterval: 15000,
  });
  return (
    <div className="space-y-8">
      <h2 className="text-title-lg font-semibold tracking-tight">Execuções</h2>
      <Section
        title="Últimas 100 execuções"
        description="Qual agente rodou, em que versão, com que modelo e quanto consumiu. O custo aparece quando o runtime informa."
      >
        {runs.data?.length === 0 && <Empty>Nenhuma execução ainda.</Empty>}
        {runs.data?.map((run) => (
          <div key={run.id} className="p-3">
            <div className="flex items-baseline gap-3">
              <p className="min-w-0 flex-1 truncate text-body font-medium">
                {run.agent_name}
                {run.agent_version !== null && <span className="ml-2 font-normal text-muted-foreground">v{run.agent_version}</span>}
              </p>
              <span className={run.status === "failed" || run.status === "cost_exceeded" ? "text-caption text-destructive" : "text-caption text-muted-foreground"}>
                {STATUS_LABELS[run.status] ?? run.status}
              </span>
            </div>
            <p className="mt-0.5 text-caption text-muted-foreground">{runDetails(run)}</p>
            {(run.input || run.output) && (
              <details className="mt-1">
                <summary className="cursor-pointer text-caption text-muted-foreground">Entrada e saída</summary>
                <div className="mt-2 max-h-64 space-y-2 overflow-y-auto text-caption break-words whitespace-pre-wrap">
                  {run.input && <p><span className="text-muted-foreground">Entrada: </span>{run.input}</p>}
                  {run.output && <p><span className="text-muted-foreground">Saída: </span>{run.output}</p>}
                </div>
              </details>
            )}
            {run.error && <p className="mt-1 text-caption break-words text-destructive">{run.error}</p>}
          </div>
        ))}
      </Section>
    </div>
  );
}
