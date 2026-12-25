import { describe, expect, it } from "vitest";
import { nodeActions } from "./flow-run-controls";
import { parseFlowRun } from "./flows-api";

const run = (status: string, step: string, trigger = "manual") =>
  parseFlowRun({ id: "r", status, trigger, nodes: [{ node_id: "api", status: step }] })!;

describe("nodeActions", () => {
  it("stops only what is still open", () => {
    expect(nodeActions(run("running", "running"), "api", false)).toEqual({ stop: true, rerun: false });
    expect(nodeActions(run("waiting_approval", "waiting_approval"), "api", false).stop).toBe(true);
    expect(nodeActions(run("running", "completed"), "api", false)).toEqual({ stop: false, rerun: false });
  });

  it("runs again only after the run ended, and not the trigger or a test", () => {
    expect(nodeActions(run("failed", "cancelled"), "api", false).rerun).toBe(true);
    expect(nodeActions(run("completed", "completed"), "api", false).rerun).toBe(true);
    expect(nodeActions(run("completed", "skipped"), "api", false).rerun).toBe(false);
    expect(nodeActions(run("completed", "completed"), "api", true).rerun).toBe(false);
    expect(nodeActions(run("failed", "failed", "test"), "api", false).rerun).toBe(false);
  });

  it("offers nothing for a node the run never reached", () => {
    expect(nodeActions(run("failed", "failed"), "outro", false)).toEqual({ stop: false, rerun: false });
  });
});
