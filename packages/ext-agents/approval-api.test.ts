/**
 * @file approval-api.test.ts
 * @description Checks parsing, status text and the WhatsApp address of approval links.
 */
import { describe, expect, it } from "vitest";
import { approvalStatusLabel, deliveryLabel, ninthDigitHint, parseApprovals, whatsappUrl } from "./approval-api";

const link = (over: Record<string, unknown>) =>
  parseApprovals([{ id: "a1", status: "pending", expires_at: "2027-01-01T00:00:00Z", ...over }])[0]!;
const now = Date.parse("2026-12-25T00:00:00Z");

describe("client approval links", () => {
  it.each([null, {}, [{ id: 1 }], "x"])("returns no links for malformed %j", (payload) => {
    expect(parseApprovals(payload)).toEqual([]);
  });

  it("does not show a changed post as approved", () => {
    expect(approvalStatusLabel(link({ status: "approved" }), now)).toBe("Aprovado pelo cliente");
    expect(approvalStatusLabel(link({ status: "approved", current: false }), now)).toBe("O post mudou: gere um novo link");
  });

  it("tells a rejected post from a change request, even after the post changed", () => {
    expect(approvalStatusLabel(link({ status: "rejected", current: false }), now)).toBe("Reprovado pelo cliente");
    expect(approvalStatusLabel(link({ status: "changes_requested" }), now)).toBe("Cliente pediu ajuste");
  });

  it("tells a waiting link from an expired one", () => {
    expect(approvalStatusLabel(link({}), now)).toBe("Aguardando o cliente");
    expect(approvalStatusLabel(link({ expires_at: "2026-01-01T00:00:00Z" }), now)).toBe("Link vencido: gere outro");
  });

  it("tells what happened with the delivery", () => {
    expect(deliveryLabel(link({ sent_at: null }))).toBe("");
    expect(deliveryLabel(link({ sent_at: "2026-12-25T00:00:00Z", contact_phone: "551133334444" }))).toBe(
      "Enviado ao número +551133334444",
    );
    expect(deliveryLabel(link({ send_error: "x" }))).toBe("Falha no envio: x");
  });

  it("suggests dropping the ninth digit only for a sent Brazilian number that has it", () => {
    const sent = { sent_at: "2026-12-25T00:00:00Z" };
    expect(ninthDigitHint(link({ ...sent, contact_phone: "5531999990000" }))).toContain("tire o 9");
    expect(ninthDigitHint(link({ ...sent, contact_phone: "553199990000" }))).toBe("");
    expect(ninthDigitHint(link({ contact_phone: "5531999990000" }))).toBe("");
    expect(ninthDigitHint(link({ ...sent, status: "approved", contact_phone: "5531999990000" }))).toBe("");
  });

  it("builds the WhatsApp address with the message encoded", () => {
    const url = whatsappUrl("+55 (11) 99999-0000", "Ana Souza", "https://x.test/api/ext-approval/abc");
    expect(url.startsWith("https://wa.me/5511999990000?text=")).toBe(true);
    expect(decodeURIComponent(url.split("text=")[1]!)).toBe(
      "Olá, Ana! Seu post está pronto para aprovação: https://x.test/api/ext-approval/abc",
    );
  });
});
