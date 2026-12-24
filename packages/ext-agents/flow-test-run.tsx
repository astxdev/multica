/**
 * @file flow-test-run.tsx
 * @description UI of the step-by-step test of a flow: start dialog, control bar and per-node results.
 *
 * Responsibility: presentation of a test run. Which calls are made is decided
 * by the editor; this module only renders state and reports clicks. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <TestBar run={run} busy={false} onStep={step} onClose={close} ... />
 */
"use client";

import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import type { FlowRunDetail } from "./flows-api";
import { IterationList } from "./flow-iterations";

type NodeRecord = FlowRunDetail["nodes"][number];

const show = (value: unknown) => (typeof value === "string" ? value : JSON.stringify(value, null, 2));

/** Text of a node output as shown on the canvas: plain answers without their {"texto"} wrapper. */
export function outputSummary(output: unknown): string {
  if (output == null) return "";
  if (typeof output === "object" && !Array.isArray(output)) {
    const entries = Object.entries(output);
    const [first] = entries;
    if (entries.length === 1 && first?.[0] === "texto" && typeof first[1] === "string") return first[1];
    return entries
      .map(([key, value]) => `${key}: ${typeof value === "string" ? value : JSON.stringify(value)}`)
      .join("\n");
  }
  return show(output);
}

/** Confirmation before a test starts: agents act for real. */
export function StartTestDialog(props: {
  open: boolean;
  busy: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <Dialog open={props.open} onOpenChange={(open) => { if (!open) props.onCancel(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Testar passo a passo</DialogTitle>
          <DialogDescription>
            O fluxo roda um nó e para, para você ver a saída antes de continuar. Usa o que está na tela agora, sem precisar salvar ou publicar, e a entrada do campo Entrada (JSON).
          </DialogDescription>
        </DialogHeader>
        <p className="text-body text-warning">
          Os agentes e as requisições HTTP rodam de verdade: criam issues, gastam tokens e fazem o que foi configurado, inclusive publicar ou enviar coisas. Rodar um nó de novo faz tudo de novo.
        </p>
        <DialogFooter>
          <Button size="sm" variant="outline" onClick={props.onCancel}>Cancelar</Button>
          <Button size="sm" disabled={props.busy} onClick={props.onConfirm}>Começar teste</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Nodes running, waiting or about to run; older servers only report one. */
export function activeNodes(run: FlowRunDetail): string[] {
  if (run.active_nodes.length > 0) return run.active_nodes;
  return run.current_node ? [run.current_node] : [];
}

type Decide = (approve: boolean, nodeId: string, runId: string) => void;

/**
 * One pair of buttons per pending approval, including those of loop items,
 * each named when there is more than one.
 */
export function ApprovalButtons(props: { run: FlowRunDetail; busy: boolean; onDecide: Decide }) {
  const { run, busy } = props;
  if (run.status !== "running" && run.status !== "waiting_approval") return null;
  const pending = run.nodes.flatMap((n) => [
    ...(n.status === "waiting_approval" ? [{ runId: run.id, nodeId: n.node_id, label: n.node_id }] : []),
    ...n.iterations.flatMap((item) => {
      const where = item.trigger === "subflow" ? "fluxo chamado" : `item ${item.index}`;
      return [
        ...item.waiting.map((nodeId) => ({ runId: item.id, nodeId, label: `${nodeId} (${where})` })),
        ...item.nested.map((w) => ({ runId: w.run_id, nodeId: w.node_id, label: `${w.node_id} (${where})` })),
      ];
    }),
  ]);
  return pending.map(({ runId, nodeId, label }) => (
    <span key={`${runId}:${nodeId}`} className="flex items-center gap-2">
      <Button size="sm" disabled={busy} onClick={() => props.onDecide(true, nodeId, runId)}>
        {pending.length > 1 || runId !== run.id ? `Aprovar ${label}` : "Aprovar"}
      </Button>
      <Button size="sm" variant="outline" disabled={busy} onClick={() => props.onDecide(false, nodeId, runId)}>Negar</Button>
    </span>
  ));
}

function statusLine(run: FlowRunDetail): string {
  const active = activeNodes(run).join(", ");
  switch (run.status) {
    case "running":
      return `Rodando ${active}…`;
    case "paused":
      return `Pausado antes de ${active}`;
    case "waiting_approval":
      return `${active} aguardando a sua aprovação`;
    case "completed":
      return "Teste concluído";
    case "failed":
      return `Falhou em ${run.current_node}: ${run.error}`;
    case "cancelled":
      return "Teste cancelado";
    default:
      return run.status;
  }
}

/** Controls of the test run being watched, floating over the canvas. */
export function TestBar(props: {
  run: FlowRunDetail;
  busy: boolean;
  onStep: (untilEnd: boolean) => void;
  onDecide: Decide;
  onCancel: () => void;
  onClose: () => void;
}) {
  const { run, busy } = props;
  const active = run.status === "running" || run.status === "paused" || run.status === "waiting_approval";
  return (
    <div className="absolute top-3 left-1/2 z-10 flex w-max max-w-[calc(100%-1.5rem)] -translate-x-1/2 flex-wrap items-center gap-2 rounded-xl border border-surface-border bg-popover p-2 shadow-md">
      <p role="status" className={`max-w-96 min-w-0 px-1 text-caption break-words ${run.status === "failed" ? "text-destructive" : ""}`}>
        {statusLine(run)}
      </p>
      {run.status === "paused" && (
        <>
          <Button size="sm" disabled={busy} onClick={() => props.onStep(false)}>
            {activeNodes(run).length > 1 ? "▶ Rodar próximos nós" : "▶ Rodar próximo nó"}
          </Button>
          <Button size="sm" variant="outline" disabled={busy} onClick={() => props.onStep(true)}>▶▶ Rodar até o fim</Button>
        </>
      )}
      <ApprovalButtons run={run} busy={busy} onDecide={props.onDecide} />
      {active && <Button size="sm" variant="outline" disabled={busy} onClick={props.onCancel}>Cancelar teste</Button>}
      <Button size="sm" variant="ghost" onClick={props.onClose}>Fechar</Button>
    </div>
  );
}

/** What a test run adds to one node on the canvas: its output and its play button. */
export function NodeTestResult(props: {
  record: NodeRecord | undefined;
  isTrigger: boolean;
  isNext: boolean;
  canRerun: boolean;
  busy: boolean;
  onStep: () => void;
  onRerun: () => void;
}) {
  const { record } = props;
  const summary = outputSummary(record?.output);
  if (!record && !props.isNext) return null;
  return (
    <div className="mt-2 space-y-2">
      {summary && (
        <p className="line-clamp-5 rounded-md bg-muted px-2 py-1 text-caption break-words whitespace-pre-wrap">{summary}</p>
      )}
      {record?.error && <p className="line-clamp-4 text-caption break-words text-destructive">{record.error}</p>}
      {record?.cost_usd != null && <p className="text-caption text-muted-foreground">US$ {record.cost_usd.toFixed(2)}</p>}
      {/* nodrag: React Flow would otherwise treat a press on the button as the start of a drag. */}
      {props.isNext && (
        <Button size="sm" className="nodrag w-full" disabled={props.busy} onClick={props.onStep}>▶ Rodar este nó</Button>
      )}
      {record && !props.isTrigger && props.canRerun && (
        <Button size="sm" variant="outline" className="nodrag w-full" disabled={props.busy} onClick={props.onRerun}>↻ Rodar de novo</Button>
      )}
    </div>
  );
}

/** Full input and output of a node, for the side panel. */
export function NodeTestDetails(props: { wsId: string; record: NodeRecord }) {
  const { record } = props;
  const block = "max-h-72 overflow-auto rounded-lg border border-surface-border p-2 font-mono text-caption break-words whitespace-pre-wrap";
  return (
    <div className="space-y-3">
      <p className="text-body font-semibold">Resultado desta execução</p>
      {record.input != null && (
        <div className="space-y-1">
          <p className="text-caption text-muted-foreground">O que o nó recebeu, com as variáveis preenchidas</p>
          <pre className={block}>{show(record.input)}</pre>
        </div>
      )}
      {record.output != null && (
        <div className="space-y-1">
          <p className="text-caption text-muted-foreground">O que o nó devolveu</p>
          <pre className={block}>{show(record.output)}</pre>
        </div>
      )}
      <IterationList wsId={props.wsId} items={record.iterations} />
      {record.error && <p className="text-caption break-words text-destructive">{record.error}</p>}
      {record.input == null && record.output == null && !record.error && (
        <p className="text-caption text-muted-foreground">Ainda sem resultado.</p>
      )}
    </div>
  );
}
