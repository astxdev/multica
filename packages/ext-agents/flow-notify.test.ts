/**
 * @file flow-notify.test.ts
 * @description Parsing of a flow's e-mail setting, including old and broken servers.
 *
 * Responsibility: wire format of the notify field
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseFlows } from "./flows-api";

const flow = { id: "1", name: "f", draft: { nodes: [], edges: [] }, service: null };

describe("flow notify", () => {
  it("reads the setting", () => {
    const notify = { on_success: true, on_failure: false, recipient_ids: ["u1"] };
    expect(parseFlows([{ ...flow, notify }])[0]?.notify).toEqual(notify);
  });

  it("is absent when the server does not send it or sends garbage, keeping the flow", () => {
    expect(parseFlows([flow])[0]?.notify).toBeUndefined();
    expect(parseFlows([{ ...flow, notify: "yes" }])[0]?.notify).toBeUndefined();
  });
});
