/**
 * @file flow-code.test.ts
 * @description Tests for the JavaScript code node in the editor's logic.
 *
 * Responsibility: guards renames and import for code nodes
 * Layer: web (fork package)
 */
import { describe, expect, it } from "vitest";
import { parseFlowJson } from "./flow-import";
import { renameInNode } from "./flows-api";

const code = (prompt: string) => ({ id: "c", type: "code", position: { x: 0, y: 0 }, prompt });

describe("code node", () => {
  it("follows a renamed node in both notations", () => {
    const node = code('return nos.busca.saida.v + nos["busca"].saida.v + nos.busca2.saida');
    expect(renameInNode(node, "busca", "pesquisa").prompt).toBe(
      'return nos.pesquisa.saida.v + nos["pesquisa"].saida.v + nos.busca2.saida',
    );
    // A dash would be read as a minus, so it needs brackets.
    expect(renameInNode(code("return nos.busca.saida"), "busca", "busca-web").prompt).toBe('return nos["busca-web"].saida');
  });

  it("leaves braces in code alone", () => {
    expect(renameInNode(code('return "{{nos.busca.saida}}"'), "outro", "x").prompt).toBe('return "{{nos.busca.saida}}"');
  });

  it("is a known type on import", () => {
    const doc = { nodes: [{ id: "i", type: "trigger" }, code("return 1")], edges: [] };
    expect(parseFlowJson(JSON.stringify(doc), "x").ok).toBe(true);
  });
});
