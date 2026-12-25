/**
 * @file flow-node.tsx
 * @description A flow node on the canvas: a square with its icon, name and outputs.
 *
 * Responsibility: node presentation, handles, run status and test results
 * Layer: web (fork package)
 */
"use client";

import { createContext, useContext, useEffect } from "react";
import { Handle, Position, useUpdateNodeInternals, type Node, type NodeProps } from "@xyflow/react";
import { GROUP_TONE, nodeKind } from "./flow-catalog";
import { switchCases, type FlowNode, type FlowRunDetail } from "./flows-api";
import { STATUS_LABELS } from "./flow-iterations";
import { NodeRunButtons } from "./flow-run-controls";
import { NodeTestResult, activeNodes } from "./flow-test-run";

export type StepData = { step: FlowNode };
export type StepNode = Node<StepData, "step">;

/** Nodes that may be retried and have an error output. Mirrors canFail() in flow_nodes.go. */
export const CAN_FAIL = new Set(["agent", "code", "http", "subflow"]);

const STATUS_RING: Record<string, string> = {
  running: "ring-2 ring-primary animate-pulse",
  waiting_approval: "ring-2 ring-warning",
  completed: "ring-2 ring-success",
  failed: "ring-2 ring-destructive",
  skipped: "opacity-50",
  cancelled: "opacity-50",
};

/** Status of each node in the run being watched; empty when none is selected. */
export const RunStatusContext = createContext<Record<string, string>>({});

/** Set only while the run being watched is a step-by-step test. */
export type TestControls = {
  run: FlowRunDetail;
  busy: boolean;
  step: () => void;
  rerun: (nodeId: string) => void;
};
export const TestRunContext = createContext<TestControls | null>(null);

type Output = { handle?: string; label: string; danger?: boolean };

/** The source handles of a node, top to bottom. `label` is shown beside each. */
function outputsOf(step: FlowNode): Output[] {
  switch (step.type) {
    case "output":
      return [];
    case "condition":
      return [{ handle: "true", label: "sim" }, { handle: "false", label: "não" }];
    case "loop":
      return [{ handle: "item", label: "item" }, { handle: "done", label: "depois" }];
    case "switch":
      return [...switchCases(step.value).map((c) => ({ handle: c, label: c })), { handle: "default", label: "nenhum dos casos" }];
    default:
      return CAN_FAIL.has(step.type) ? [{ label: "" }, { handle: "error", label: "erro", danger: true }] : [{ label: "" }];
  }
}

export function StepNodeView({ data, selected }: NodeProps<StepNode>) {
  const status = useContext(RunStatusContext)[data.step.id];
  const test = useContext(TestRunContext);
  const { type, id } = data.step;
  const { icon: Icon, label, group } = nodeKind(type);
  const outputs = outputsOf(data.step);
  // React Flow only finds handles added or moved after mounting when told to.
  const update = useUpdateNodeInternals();
  const handleKey = outputs.map((o) => o.handle ?? "").join("\n");
  useEffect(() => update(id), [handleKey, id, update]);
  return (
    <div className="relative flex w-28 flex-col items-center">
      <div
        title={label}
        // A switch grows with its cases so their labels do not overlap.
        style={{ height: Math.max(96, outputs.length * 22 + 16) }}
        className={`relative flex w-24 items-center justify-center rounded-2xl border-2 bg-card shadow-sm ${selected ? "border-primary" : "border-surface-border"} ${status ? (STATUS_RING[status] ?? "") : ""}`}
      >
        {type !== "trigger" && <Handle type="target" position={Position.Left} className="!size-3" />}
        <span className={`flex size-14 items-center justify-center rounded-xl ${GROUP_TONE[group]}`}>
          <Icon className="size-8" strokeWidth={1.5} />
        </span>
        {outputs.map((o, i) => {
          const top = `${((i + 1) / (outputs.length + 1)) * 100}%`;
          return (
            <div key={o.handle ?? ""}>
              <Handle type="source" id={o.handle} position={Position.Right} style={{ top }} className={`!size-3 ${o.danger ? "!bg-destructive" : ""}`} />
              {o.label && (
                <span style={{ top }} className={`pointer-events-none absolute left-full ml-3 -translate-y-1/2 text-caption whitespace-nowrap ${o.danger ? "text-destructive" : "text-muted-foreground"}`}>
                  {o.label}
                </span>
              )}
            </div>
          );
        })}
      </div>
      <p className="mt-1.5 w-full truncate text-center text-body font-medium" title={id}>{id}</p>
      <p className="w-full truncate text-center text-caption text-muted-foreground">
        {status ? (STATUS_LABELS[status] ?? status) : label}
      </p>
      <NodeRunButtons nodeId={id} isTrigger={type === "trigger"} />
      {test && (
        // Opaque, so it stays readable over a neighbouring node. hidden when empty,
        // as when a node the test has not reached renders nothing.
        <div className="relative z-10 mt-1 w-56 rounded-lg bg-popover px-2 pb-2 shadow-md empty:hidden [&:has(>div:empty)]:hidden">
          <NodeTestResult
            record={test.run.nodes.find((n) => n.node_id === id)}
            isTrigger={type === "trigger"}
            isNext={test.run.status === "paused" && activeNodes(test.run).includes(id)}
            canRerun={["paused", "completed", "failed"].includes(test.run.status)
              && test.run.nodes.some((n) => n.node_id === id && n.status !== "skipped")}
            busy={test.busy}
            onStep={test.step}
            onRerun={() => test.rerun(id)}
          />
        </div>
      )}
    </div>
  );
}
