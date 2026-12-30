/**
 * @file approval-api.ts
 * @description Schemas, parsers and calls for the client approval links of a post.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/client-approvals.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const approvalSchema = z.object({
  id: z.string(),
  contact_name: z.string().default(""),
  contact_phone: z.string().default(""),
  status: z.string().default(""),
  feedback: z.string().default(""),
  expires_at: z.string().default(""),
  // False when the post changed after the link was created.
  current: z.boolean().default(true),
  path: z.string().default(""),
  // Empty when not delivered by WhatsApp.
  sent_at: z.string().nullish(),
  reminded_at: z.string().nullish(),
  send_error: z.string().default(""),
});

export type ClientApproval = z.output<typeof approvalSchema>;

/** @param data - Raw JSON. @returns Links, newest first; empty when malformed. */
export function parseApprovals(data: unknown): ClientApproval[] {
  return parseWithFallback<ClientApproval[]>(data, z.array(approvalSchema), [], {
    endpoint: "GET /api/ext/client-approvals",
  });
}

/**
 * Text shown for a link.
 *
 * @param link - The newest link of the issue
 * @param now - Current time in milliseconds
 * @returns pt-BR status
 */
export function approvalStatusLabel(link: ClientApproval, now: number): string {
  if (link.status === "cancelled") return "Link cancelado";
  if (link.status === "changes_requested") return "Cliente pediu ajuste";
  if (link.status === "rejected") return "Reprovado pelo cliente";
  if (!link.current) return "O post mudou: gere um novo link";
  if (link.status === "approved") return "Aprovado pelo cliente";
  if (Date.parse(link.expires_at) <= now) return "Link vencido: gere outro";
  return "Aguardando o cliente";
}

/**
 * WhatsApp address that opens the chat with the message already typed.
 *
 * @param phone - Digits with country code
 * @param name - Contact name, may be empty
 * @param url - Full approval link
 * @param count - Posts the link covers
 * @returns wa.me URL
 */
export function whatsappUrl(phone: string, name: string, url: string, count = 1): string {
  const first = name.trim().split(/\s+/)[0];
  const what = count > 1 ? `Você tem ${count} posts para aprovar` : "Seu post está pronto para aprovação";
  const text = `Olá${first ? `, ${first}` : ""}! ${what}: ${url}`;
  return `https://wa.me/${phone.replace(/\D/g, "")}?text=${encodeURIComponent(text)}`;
}

/**
 * What happened with the WhatsApp delivery of a link.
 *
 * @param link - The newest link of the issue
 * @returns pt-BR text, empty for a link never sent by the app
 */
export function deliveryLabel(link: ClientApproval): string {
  if (link.send_error) return `Falha no envio: ${link.send_error}`;
  if (!link.sent_at) return "";
  // "Sent" means Hermes took it: WhatsApp does not tell us whether it arrived.
  const sent = `Enviado ao número +${link.contact_phone}`;
  return link.reminded_at ? `${sent}, com um lembrete` : sent;
}

/**
 * Advice for a message that may not arrive: many Brazilian accounts are
 * registered without the ninth digit.
 *
 * @param link - The newest link of the issue
 * @returns pt-BR hint, empty when it does not apply
 */
export function ninthDigitHint(link: ClientApproval): string {
  const brazilianWithNine = /^55\d{2}9\d{8}$/.test(link.contact_phone);
  if (!link.sent_at || link.status !== "pending" || !brazilianWithNine) return "";
  return "Se o cliente não receber, tire o 9 do número no contato do projeto e reenvie.";
}

const candidateSchema = z.object({
  issue_id: z.string(),
  title: z.string().default(""),
  // Why the post cannot be sent yet; empty when it can.
  reason: z.string().default(""),
  // A link for it is still unanswered.
  waiting: z.boolean().default(false),
});

export type ApprovalCandidate = z.output<typeof candidateSchema>;

/** @param data - Raw JSON. @returns Posts in external review; empty when malformed. */
export function parseCandidates(data: unknown): ApprovalCandidate[] {
  return parseWithFallback<ApprovalCandidate[]>(data, z.array(candidateSchema), [], {
    endpoint: "GET /api/ext/client-approvals/candidates",
  });
}

const batchSchema = z.object({
  path: z.string(),
  count: z.number().default(0),
  contact_name: z.string().default(""),
  contact_phone: z.string().default(""),
  sent_at: z.string().nullish(),
  send_error: z.string().default(""),
});

export type ApprovalBatch = z.output<typeof batchSchema>;

/** @param data - Raw JSON. @returns The new link, or null when malformed. */
export function parseBatch(data: unknown): ApprovalBatch | null {
  return parseWithFallback<ApprovalBatch | null>(data, batchSchema, null, {
    endpoint: "POST /api/ext/client-approvals/batch",
  });
}

export const approvalApi = {
  /** Posts in external review of the same project as the issue. */
  candidates: async (issueId: string) =>
    parseCandidates(await api.extRequest(`/client-approvals/candidates?issue_id=${encodeURIComponent(issueId)}`)),
  /** @returns One link for all the posts, with its path, sent only once. */
  createBatch: async (issueIds: string[], send: boolean) =>
    parseBatch(await api.extRequest("/client-approvals/batch", { method: "POST", body: { issue_ids: issueIds, send } })),
  list: async (issueId: string) =>
    parseApprovals(await api.extRequest(`/client-approvals?issue_id=${encodeURIComponent(issueId)}`)),
  /** @returns The new link with its path, which the server sends only once. */
  create: async (issueId: string, send: boolean): Promise<ClientApproval | undefined> =>
    parseApprovals([await api.extRequest("/client-approvals", { method: "POST", body: { issue_id: issueId, send } })])[0],
  cancel: async (id: string): Promise<void> => {
    await api.extRequest(`/client-approvals/${id}`, { method: "DELETE" });
  },
};
