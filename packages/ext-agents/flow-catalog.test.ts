/**
 * @file flow-catalog.test.ts
 * @description Every node type the server runs has a name and icon.
 *
 * Responsibility: catalog completeness
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { NODE_KINDS, nodeKind } from "./flow-catalog";

describe("flow catalog", () => {
  it("covers the node types of flow_graph.go, once each", () => {
    const server = ["trigger", "agent", "condition", "approval", "output", "comment_children", "publish_social", "send_approval",
      "join", "loop", "code", "switch", "set", "wait", "http", "subflow"];
    expect(NODE_KINDS.map((k) => k.type).sort()).toEqual([...server].sort());
  });

  it("still names a type this client does not know", () => {
    expect(nodeKind("future").label).toBe("future");
  });
});
