/**
 * @file social-api.test.ts
 * @description Checks that social connection and post responses are parsed defensively.
 */
import { describe, expect, it } from "vitest";
import { parseConnections, parseImportablePages, parsePosts, parseSavedAccount } from "./social-api";

describe("social api parsing", () => {
  it.each([null, {}, [{ id: 1 }], "x"])("returns empty lists for malformed %j", (payload) => {
    expect(parseConnections(payload)).toEqual([]);
    expect(parsePosts(payload)).toEqual([]);
  });

  it("defaults fields a newer or older server leaves out", () => {
    expect(parseConnections([{ id: "c1" }])).toEqual([
      { id: "c1", name: "", page_id: "", page_name: "", ig_user_id: "", has_instagram: false, created_at: "", project_id: "" },
    ]);
    expect(parsePosts([{ id: "p1", status: "queued" }])[0]).toMatchObject({ id: "p1", status: "queued", error: "", attempts: 0 });
  });

  it("never carries a token field through", () => {
    const [conn] = parseConnections([{ id: "c1", name: "X", token: "segredo" }]);
    expect(conn).not.toHaveProperty("token");
  });
});

describe("parseImportablePages", () => {
  it("fills missing fields and never keeps a token", () => {
    const pages = parseImportablePages({ pages: [{ page_id: "P1", access_token: "secret" }] });
    expect(pages).toHaveLength(1);
    expect(pages[0]).not.toHaveProperty("access_token");
    expect(pages[0]?.can_publish).toBe(false);
  });

  it("returns nothing for a malformed answer", () => {
    expect(parseImportablePages({ pages: "x" })).toEqual([]);
  });
});

describe("parseSavedAccount", () => {
  it("never keeps a token and treats a malformed answer as not saved", () => {
    expect(parseSavedAccount({ saved: true, token: "secret" })).not.toHaveProperty("token");
    expect(parseSavedAccount("x")).toEqual({ saved: false, expires_at: "" });
  });
});
