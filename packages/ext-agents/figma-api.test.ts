/**
 * @file figma-api.test.ts
 * @description Checks parsing and the notice of the Figma art update.
 */
import { describe, expect, it } from "vitest";
import { figmaSyncNotice, parseFigmaAccount, parseFigmaSync } from "./figma-api";

describe("figma", () => {
  it.each([null, {}, { saved: "yes", changed: "yes" }, [], "x"])("is safe with malformed %j", (payload) => {
    expect(parseFigmaAccount(payload)).toBe(false);
    expect(parseFigmaSync(payload)).toBeNull();
  });

  it("tells what to do after an update", () => {
    const notice = (over: Record<string, unknown>, hasLink: boolean) =>
      figmaSyncNotice(parseFigmaSync({ frames: 1, changed: true, ...over }), hasLink);

    expect(notice({ changed: false }, true).text).toBe("A arte já está igual à do Figma");
    expect(notice({}, false)).toEqual({ text: "Arte atualizada a partir do Figma.", warning: false });
    expect(notice({}, true).text).toContain("Envie um link novo");
    expect(notice({ scheduled: true }, true)).toMatchObject({ warning: true });
    expect(figmaSyncNotice(null, false).warning).toBe(true);
  });
});
