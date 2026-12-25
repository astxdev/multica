/**
 * @file flow-run-controls.tsx
 * @description The "stop" and "run again" buttons of a node in the run being watched.
 *
 * Responsibility: which of the two a node offers, and the confirmation before a
 * real run repeats work. The editor performs the calls. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <RunControlsContext.Provider value={controls}><NodeRunButtons nodeId="api" type="http" /></RunControlsContext.Provider>
 */
"use client";

import { createContext, useContext } from "react";
import { RotateCw, Square } from "lucide-react";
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

export type RunControls = {
  run: FlowRunDetail;
  busy: boolean;
  stop: (nodeId: string) => void;
  /** Asks to run a node of a real run again; the editor confirms first. */
  rerun: (nodeId: string) => void;
};

/** Null when no run is being watched. */
export const RunControlsContext = createContext<RunControls | null>(null);

const OPEN = new Set(["running", "waiting_approval"]);
const ENDED = new Set(["completed", "failed", "cancelled"]);

/**
 * What can be done to a node of a run.
 *
 * @param run - Run being watched
 * @param nodeId - Node on the canvas
 * @param isTrigger - The trigger is never run again on its own
 * @returns Whether the node can be stopped and whether it can run again. A test
 * run has its own rerun button, which uses the graph on screen.
 */
export function nodeActions(run: FlowRunDetail, nodeId: string, isTrigger: boolean): { stop: boolean; rerun: boolean } {
  const status = run.nodes.find((n) => n.node_id === nodeId)?.status ?? "";
  return {
    stop: OPEN.has(run.status) && OPEN.has(status),
    rerun: !isTrigger && run.trigger !== "test" && ENDED.has(run.status) && ENDED.has(status),
  };
}

export function NodeRunButtons(props: { nodeId: string; isTrigger: boolean }) {
  const controls = useContext(RunControlsContext);
  if (!controls) return null;
  const actions = nodeActions(controls.run, props.nodeId, props.isTrigger);
  if (!actions.stop && !actions.rerun) return null;
  // nodrag: React Flow would otherwise treat a press on the button as the start
  // of a drag. The click is not passed on, so it does not open the node form.
  const act = (fn: (id: string) => void) => (e: { stopPropagation: () => void }) => {
    e.stopPropagation();
    fn(props.nodeId);
  };
  return (
    <div className="nodrag relative z-10 mt-1 flex justify-center gap-1">
      {actions.stop && (
        <Button size="sm" variant="outline" className="bg-popover text-destructive" disabled={controls.busy} onClick={act(controls.stop)}>
          <Square />Parar
        </Button>
      )}
      {actions.rerun && (
        <Button size="sm" variant="outline" className="bg-popover" disabled={controls.busy} onClick={act(controls.rerun)}>
          <RotateCw />Rodar de novo
        </Button>
      )}
    </div>
  );
}

/** Confirmation before a node of a real run runs again. */
export function RerunDialog(props: { nodeId: string; busy: boolean; onCancel: () => void; onConfirm: () => void }) {
  return (
    <Dialog open={props.nodeId !== ""} onOpenChange={(open) => { if (!open) props.onCancel(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Rodar “{props.nodeId}” de novo</DialogTitle>
          <DialogDescription>
            Usa a versão publicada do fluxo: se você corrigiu algo, publique antes. O que rodou antes deste nó é mantido.
          </DialogDescription>
        </DialogHeader>
        <p className="text-body text-warning">
          Este nó e os que vêm depois fazem tudo de novo, inclusive enviar, publicar e criar issues.
        </p>
        <DialogFooter>
          <Button size="sm" variant="outline" onClick={props.onCancel}>Cancelar</Button>
          <Button size="sm" disabled={props.busy} onClick={props.onConfirm}>Rodar de novo</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
