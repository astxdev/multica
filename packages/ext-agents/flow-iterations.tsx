/**
 * @file flow-iterations.tsx
 * @description The items of a "for each" step of a run, each expandable to its own steps.
 *
 * Responsibility: presentation of loop items. Every item is a run of its own on
 * the server, loaded only when opened. Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { flowsApi, type FlowRunDetail } from "./flows-api";
import { extKeys } from "./keys";

export const STATUS_LABELS: Record<string, string> = {
  running: "rodando",
  paused: "pausada",
  waiting_approval: "aguardando aprovação",
  completed: "concluída",
  failed: "falhou",
  cancelled: "cancelada",
  skipped: "pulada",
};

type Iteration = FlowRunDetail["nodes"][number]["iterations"][number];

const show = (value: unknown) => (typeof value === "string" ? value : JSON.stringify(value, null, 2));

function IterationRow(props: { wsId: string; item: Iteration }) {
  const { item } = props;
  const [open, setOpen] = useState(false);
  const run = useQuery({
    queryKey: extKeys.flowRun(props.wsId, item.id),
    queryFn: () => flowsApi.run(item.id),
    enabled: open,
    refetchInterval: item.status === "running" || item.status === "waiting_approval" ? 2000 : false,
  });
  const status = item.waiting.length + item.nested.length > 0 ? "waiting_approval" : item.status;
  return (
    <details className="rounded-md border border-surface-border p-2" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="cursor-pointer text-caption">
        {item.trigger === "subflow" ? "Fluxo chamado" : `Item ${item.index}`} · {STATUS_LABELS[status] ?? status}
      </summary>
      <div className="mt-2 space-y-2 text-caption break-words whitespace-pre-wrap">
        {item.error && <p className="text-destructive">{item.error}</p>}
        {/* The first step is the run's own trigger. */}
        {run.data?.nodes.slice(1).map((step) => (
          <div key={step.node_id}>
            <p className="text-muted-foreground">{step.node_id} · {STATUS_LABELS[step.status] ?? step.status}</p>
            {step.output != null && <p>{show(step.output)}</p>}
            {step.output == null && step.input != null && <p>{show(step.input)}</p>}
            {step.error && <p className="text-destructive">{step.error}</p>}
            <IterationList wsId={props.wsId} items={step.iterations} />
          </div>
        ))}
      </div>
    </details>
  );
}

/** One row per item of a loop step; renders nothing for other steps. */
export function IterationList(props: { wsId: string; items: Iteration[] }) {
  if (props.items.length === 0) return null;
  const done = props.items.filter((i) => i.status === "completed").length;
  const loop = props.items.some((i) => i.trigger !== "subflow");
  return (
    <div className="space-y-1">
      {loop && <p className="text-caption text-muted-foreground">{done} de {props.items.length} itens iniciados concluídos</p>}
      {props.items.map((item) => <IterationRow key={item.id} wsId={props.wsId} item={item} />)}
    </div>
  );
}
