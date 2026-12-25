import { describe, expect, it } from "vitest";
import { parseBatch, parseCandidates, whatsappUrl } from "./approval-api";

describe("batch approval parsing", () => {
  it("survives malformed answers", () => {
    expect(parseCandidates({ nope: true })).toEqual([]);
    expect(parseCandidates([{ issue_id: "a" }])).toEqual([{ issue_id: "a", title: "", reason: "", waiting: false }]);
    expect(parseBatch(null)).toBeNull();
    expect(parseBatch({ path: "/api/ext-approval/x", count: 3 })?.count).toBe(3);
  });

  it("says how many posts the message is about", () => {
    expect(decodeURIComponent(whatsappUrl("55 11 9", "Ana Souza", "u", 3))).toContain("Olá, Ana! Você tem 3 posts para aprovar: u");
  });
});
