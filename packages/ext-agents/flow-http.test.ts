/**
 * @file flow-http.test.ts
 * @description Tests for the HTTP node in the editor's logic and the credentials parser.
 *
 * Responsibility: guards renames, import, saving of headers and malformed responses
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseCredentials } from "./credentials-api";
import { parseFlowJson } from "./flow-import";
import { parseFlowDetail, renameInNode } from "./flows-api";

const http = {
  id: "h",
  type: "http",
  position: { x: 0, y: 0 },
  value: "https://api.com/{{nos.a.saida.id}}",
  headers: "X-Id: {{nos.a.saida.id}}",
  prompt: "{{nos.a.saida}}",
};

describe("http node", () => {
  it("follows a renamed node in the address, headers and body", () => {
    const renamed = renameInNode(http, "a", "b");
    expect([renamed.value, renamed.headers, renamed.prompt]).toEqual([
      "https://api.com/{{nos.b.saida.id}}",
      "X-Id: {{nos.b.saida.id}}",
      "{{nos.b.saida}}",
    ]);
  });

  it("keeps the headers when a flow is loaded or imported", () => {
    const detail = parseFlowDetail({ flow: { id: "f", draft: { nodes: [http], edges: [] } } });
    expect(detail?.flow.draft.nodes[0]?.headers).toBe(http.headers);
    const parsed = parseFlowJson(JSON.stringify({ nodes: [{ id: "i", type: "trigger" }, http], edges: [] }), "x");
    expect(parsed.ok && parsed.doc.nodes[1]?.headers).toBe(http.headers);
  });
});

describe("credentials", () => {
  it("tolerates a malformed response", () => {
    expect(parseCredentials({ nope: true })).toEqual([]);
    expect(parseCredentials([{ id: "1" }])).toEqual([{ id: "1", name: "", host: "", header: "" }]);
  });
});
