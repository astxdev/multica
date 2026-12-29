/**
 * @file figma-api.ts
 * @description Schemas, parsers and calls for the Figma token and the art update of a post.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/figma.
 * Layer: web (fork package)
 *
 * @example
 * const result = await figmaApi.sync(issueId)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

const accountSchema = z.object({ saved: z.boolean() });

const syncSchema = z.object({
  frames: z.number().default(0),
  changed: z.boolean(),
  // The post is already in the publishing queue with its previous art.
  scheduled: z.boolean().default(false),
});

export type FigmaSync = z.output<typeof syncSchema>;

/** @param data - Raw JSON. @returns Whether a token is kept, false when malformed. */
export function parseFigmaAccount(data: unknown): boolean {
  return parseWithFallback<{ saved: boolean }>(data, accountSchema, { saved: false }, {
    endpoint: "GET /api/ext/figma/account",
  }).saved;
}

/** @param data - Raw JSON. @returns What the update did, or null when malformed. */
export function parseFigmaSync(data: unknown): FigmaSync | null {
  return parseWithFallback<FigmaSync | null>(data, syncSchema, null, {
    endpoint: "POST /api/ext/figma/sync",
  });
}

/**
 * What to tell the person after updating a post from Figma.
 *
 * @param result - Parsed answer, null when the server answered something else
 * @param hasLink - Whether a link to the client was already made
 * @returns pt-BR text and whether it needs attention
 */
export function figmaSyncNotice(result: FigmaSync | null, hasLink: boolean): { text: string; warning: boolean } {
  if (!result) return { text: "Não foi possível confirmar a atualização: confira a arte na issue", warning: true };
  if (!result.changed) return { text: "A arte já está igual à do Figma", warning: false };
  if (result.scheduled) {
    return { text: "Arte atualizada, mas o post já está na fila de publicação e sai com a arte antiga", warning: true };
  }
  const next = hasLink ? " Envie um link novo ao cliente." : "";
  return { text: `Arte atualizada a partir do Figma.${next}`, warning: false };
}

export const figmaApi = {
  account: async () => parseFigmaAccount(await api.extRequest("/figma/account")),
  /** The token is sent once and never read back. */
  saveAccount: async (token: string): Promise<void> => {
    await api.extRequest("/figma/account", { method: "PUT", body: { token } });
  },
  forgetAccount: async (): Promise<void> => {
    await api.extRequest("/figma/account", { method: "DELETE" });
  },
  sync: async (issueId: string) =>
    parseFigmaSync(await api.extRequest("/figma/sync", { method: "POST", body: { issue_id: issueId } })),
};
