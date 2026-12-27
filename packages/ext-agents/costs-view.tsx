/**
 * @file costs-view.tsx
 * @description The "Custos" tab of the flows page.
 *
 * Responsibility: show what each node of each flow spent in money and tokens.
 * Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { Button } from "@multica/ui/components/ui/button";
import { NativeSelect, NativeSelectOption } from "@multica/ui/components/ui/native-select";
import { cn } from "@multica/ui/lib/utils";
import { costsApi, shortModel, summarizeCosts, summarizeFlow, type NodeCost } from "./costs-api";
import { GROUP_TONE, nodeKind } from "./flow-catalog";
import { extKeys } from "./keys";
import { tokensLabel, usdLabel, type Pricing } from "./reports-api";
import { Empty, Section, Stat } from "./shared";

const PERIODS = [7, 30, 90];

const runLabel = (at: string) => new Date(at).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" });
const percentLabel = (share: number) => (share > 0 && share < 0.01 ? "< 1%" : `${Math.round(share * 100)}%`);
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** Thin bar for a share between 0 and 1. */
function Bar({ share }: { share: number }) {
  return (
    <span className="block h-1 w-full overflow-hidden rounded-full bg-muted">
      <span className="block h-full rounded-full bg-primary" style={{ width: `${share * 100}%` }} />
    </span>
  );
}

/** Arrow of a row that opens. */
function Chevron({ open }: { open: boolean }) {
  return <ChevronRight className={cn("size-4 shrink-0 text-muted-foreground transition-transform", open && "rotate-90")} />;
}

/** One node of a flow; opening it shows each model's tokens and cost. */
function NodeRow({ node }: { node: NodeCost }) {
  const [open, setOpen] = useState(false);
  const kind = nodeKind(node.type);
  const Icon = kind.icon;
  const models = [...new Set(node.models.map((m) => shortModel(m.model)))].join(", ");
  const spenders = node.agents.map((a) => a.name).join(", ");
  return (
    <li>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="w-full space-y-2 p-3 text-left hover:bg-muted/50">
        <span className="flex items-center gap-3">
          <Chevron open={open} />
          <span className={cn("flex size-7 shrink-0 items-center justify-center rounded-md", GROUP_TONE[kind.group])}>
            <Icon className="size-4" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-body font-medium">{node.id || "Outras tarefas"}</span>
            <span className="block truncate text-caption text-muted-foreground">
              {spenders || node.agent || kind.label || "Nó que saiu do fluxo"} · {models}
            </span>
          </span>
          <span className="shrink-0 text-right tabular-nums">
            <span className="block text-body font-semibold">{usdLabel(node.cost)}</span>
            <span className="block text-caption text-muted-foreground">
              {percentLabel(node.share)} · {tokensLabel(node.tokens)} tokens
            </span>
          </span>
        </span>
        <Bar share={node.share} />
      </button>
      {open && (
        <div className="space-y-2 px-3 pb-3">
          <p className="text-caption text-muted-foreground">
            {plural(node.tasks, "tarefa", "tarefas")} em {plural(node.runs, "execução", "execuções")} · média de{" "}
            {usdLabel(node.average)} por execução
          </p>
          {node.agents.length > 1 && (
            <ul className="flex flex-wrap gap-x-4 gap-y-1 text-caption tabular-nums">
              {node.agents.map((a) => (
                <li key={a.name}>
                  <span className="text-muted-foreground">{a.name}</span> {usdLabel(a.cost)}
                  {node.cost > 0 && ` (${percentLabel(a.cost / node.cost)})`}
                </li>
              ))}
            </ul>
          )}
          <div className="overflow-x-auto rounded-lg border border-surface-border">
            <table className="w-full text-caption tabular-nums">
              <thead>
                <tr className="text-right text-muted-foreground">
                  <th className="p-2 text-left font-normal">Modelo</th>
                  <th className="p-2 font-normal">Entrada</th>
                  <th className="p-2 font-normal">Saída</th>
                  <th className="p-2 font-normal whitespace-nowrap">Cache lido</th>
                  <th className="p-2 font-normal whitespace-nowrap">Cache gravado</th>
                  <th className="p-2 font-normal">Custo</th>
                </tr>
              </thead>
              <tbody>
                {node.models.map((m) => (
                  <tr key={`${m.agent}/${m.provider}/${m.model}`} className="border-t border-surface-border text-right">
                    <td className="p-2 text-left whitespace-nowrap">
                      {m.model}
                      {node.agents.length > 1 && <span className="block text-muted-foreground">{m.agent}</span>}
                    </td>
                    <td className="p-2">{tokensLabel(m.input)}</td>
                    <td className="p-2">{tokensLabel(m.output)}</td>
                    <td className="p-2">{tokensLabel(m.cacheRead)}</td>
                    <td className="p-2">{tokensLabel(m.cacheWrite)}</td>
                    <td className="p-2 whitespace-nowrap">{usdLabel(m.cost)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </li>
  );
}

type FlowLine = ReturnType<typeof summarizeCosts>["flows"][number];

/** One flow of the period; opening it shows its nodes, for every execution or one. */
function FlowRow({ line, max, pricing }: { line: FlowLine; max: number; pricing: Pricing }) {
  const [open, setOpen] = useState(false);
  const [runId, setRunId] = useState("");
  // An execution picked before the period changed may be gone.
  const picked = line.runs.some((r) => r.id === runId) ? runId : "";
  const view = open ? summarizeFlow(line.flow, pricing, picked) : null;
  return (
    <div>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="w-full space-y-2 p-3 text-left hover:bg-muted/50">
        <span className="flex items-center gap-3">
          <Chevron open={open} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-body font-medium">{line.flow.name}</span>
            <span className="block text-caption text-muted-foreground">
              {plural(line.runCount, "execução", "execuções")} · {tokensLabel(line.tokens)} tokens
            </span>
          </span>
          <span className="shrink-0 text-body font-semibold tabular-nums">{usdLabel(line.cost)}</span>
        </span>
        <Bar share={max > 0 ? line.cost / max : 0} />
      </button>
      {view && (
        <div className="space-y-3 border-t border-surface-border bg-muted/30 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <NativeSelect size="sm" aria-label="Execução" value={picked} onChange={(e) => setRunId(e.target.value)}>
              <NativeSelectOption value="">Todas as execuções</NativeSelectOption>
              {line.runs.map((r) => (
                <NativeSelectOption key={r.id} value={r.id}>
                  {runLabel(r.created_at)} · {usdLabel(r.cost)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <p className="text-caption text-muted-foreground tabular-nums">
              {usdLabel(view.cost)} · {tokensLabel(view.tokens)} tokens
            </p>
          </div>
          <ul className="divide-y divide-surface-border overflow-hidden rounded-lg border border-surface-border bg-background">
            {view.nodes.map((node) => (
              <NodeRow key={node.id} node={node} />
            ))}
          </ul>
          {view.idle.some(Boolean) && (
            <p className="text-caption break-words text-muted-foreground">
              Sem consumo de IA: {view.idle.filter(Boolean).join(", ")}.
            </p>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * Body of the "Custos" tab.
 *
 * @param props.wsId - Current workspace id
 * @param props.pricing - The app's model prices
 */
export function FlowCostsView({ wsId, pricing }: { wsId: string; pricing: Pricing }) {
  const [days, setDays] = useState(30);
  const report = useQuery({
    queryKey: [...extKeys.flows(wsId), "costs", days],
    queryFn: () => costsApi.get(days),
  });
  const data = report.data ? summarizeCosts(report.data, pricing) : null;
  const max = Math.max(0, ...(data?.flows.map((f) => f.cost) ?? []));

  return (
    <div className="space-y-6">
      <div className="flex gap-2">
        {PERIODS.map((p) => (
          <Button key={p} size="sm" variant={p === days ? "default" : "outline"} onClick={() => setDays(p)}>
            {p} dias
          </Button>
        ))}
      </div>
      {report.isLoading && <Empty>Carregando…</Empty>}
      {!report.isLoading && !data && <Empty>Não foi possível carregar os custos.</Empty>}
      {data && (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Stat label="Custo estimado" value={usdLabel(data.total.cost)} hint="pelo preço de tabela da API" />
            <Stat label="Tokens" value={tokensLabel(data.total.tokens)} hint="entrada, saída e cache" />
            <Stat label="Execuções" value={String(data.total.runs)} hint="com consumo no período" />
            <Stat label="Média por execução" value={data.total.runs > 0 ? usdLabel(data.total.cost / data.total.runs) : "—"} />
          </div>
          {data.unpriced.length > 0 && (
            <p className="text-caption text-warning">Sem preço cadastrado, fora do custo: {data.unpriced.join(", ")}.</p>
          )}
          <Section
            title="Custo por nó"
            description="Abra um fluxo para ver cada nó. Sub-tarefas contam no nó que as criou, e o que um nó pede nelas por comentário conta nele. Só modelos de IA: ElevenLabs, Higgsfield e Pexels não entram."
          >
            {data.flows.length === 0 && <Empty>Nada consumiu tokens neste período.</Empty>}
            {data.flows.map((line) => (
              <FlowRow key={line.flow.flow_id} line={line} max={max} pricing={pricing} />
            ))}
          </Section>
        </>
      )}
    </div>
  );
}
