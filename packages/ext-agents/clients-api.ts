/**
 * @file clients-api.ts
 * @description Schemas, parsers and calls for the agency's client records.
 *
 * Responsibility: the only place that knows the wire format of /api/ext/clients.
 * Layer: web (fork package)
 */
import { api } from "@multica/core/api";
import { parseWithFallback } from "@multica/core/api/schema";
import { z } from "zod";

// A null list from the server must not break the page.
const list = <T extends z.ZodType>(item: T) =>
  z.array(item).nullish().transform((value) => value ?? []);

const brandSchema = z.object({
  segment: z.string().default(""),
  site: z.string().default(""),
  tagline: z.string().default(""),
  palette: list(z.object({ hex: z.string(), role: z.string().default(""), name: z.string().default("") })),
  fonts: z.string().default(""),
  voice: z.string().default(""),
  rules: list(z.string()),
  figma_url: z.string().default(""),
  figma_page: z.string().default(""),
});

const recordShape = {
  id: z.string(),
  project_id: z.string().default(""),
  has_key: z.boolean().default(false),
  name: z.string().default(""),
  document: z.string().default(""),
  services: list(z.string()),
  brand: brandSchema,
  catalog_style: z.string().default(""),
};

const recordSchema = z.object(recordShape);

const detailSchema = z.object({
  ...recordShape,
  folders: list(z.object({ id: z.string(), kind: z.string(), drive_folder_id: z.string(), label: z.string().default("") })),
  files: list(z.object({ id: z.string(), category: z.string(), variant: z.string().default(""), name: z.string().default("") })),
  catalog: list(z.object({ code: z.string(), name: z.string().default(""), format: z.string().default(""), figma_node_id: z.string().default("") })),
});

const keySchema = z.object({ key: z.string(), brand_url: z.string() });

export type ClientRecord = z.output<typeof recordSchema>;
export type ClientDetail = z.output<typeof detailSchema>;
export type ClientInput = Omit<ClientRecord, "id" | "has_key">;
export type ClientKey = z.output<typeof keySchema>;

/** @param data - Raw JSON. @returns Clients, empty when malformed. */
export function parseClients(data: unknown): ClientRecord[] {
  return parseWithFallback<ClientRecord[]>(data, z.array(recordSchema), [], { endpoint: "GET /api/ext/clients" });
}

/** @param data - Raw JSON. @returns The record with its attachments, or null when malformed. */
export function parseClientDetail(data: unknown): ClientDetail | null {
  return parseWithFallback<ClientDetail | null>(data, detailSchema, null, { endpoint: "GET /api/ext/clients/{id}" });
}

/** @param data - Raw JSON. @returns The new key, or null when malformed. */
export function parseClientKey(data: unknown): ClientKey | null {
  return parseWithFallback<ClientKey | null>(data, keySchema, null, { endpoint: "POST /api/ext/clients/{id}/key" });
}

const write = async (path: string, method: string, body?: unknown): Promise<void> => {
  await api.extRequest(path, { method, body });
};

export const clientsApi = {
  list: async () => parseClients(await api.extRequest("/clients")),
  get: async (id: string) => parseClientDetail(await api.extRequest(`/clients/${id}`)),
  /** @returns The record's id, or "" when the response is malformed. */
  save: async (input: { id: string; data: ClientInput }) => {
    const saved = await api.extRequest(input.id ? `/clients/${input.id}` : "/clients", { method: input.id ? "PUT" : "POST", body: input.data });
    return input.id || (recordSchema.safeParse(saved).data?.id ?? "");
  },
  remove: (id: string) => write(`/clients/${id}`, "DELETE"),
  issueKey: async (id: string) => parseClientKey(await api.extRequest(`/clients/${id}/key`, { method: "POST" })),
  revokeKey: (id: string) => write(`/clients/${id}/key`, "DELETE"),
  addFolder: (input: { id: string; kind: string; label: string; drive_folder_id: string }) =>
    write(`/clients/${input.id}/folders`, "POST", { kind: input.kind, label: input.label, drive_folder_id: input.drive_folder_id }),
  addFile: (input: { id: string; file: File; category: string; variant: string }) => {
    const form = new FormData();
    form.append("category", input.category);
    form.append("variant", input.variant);
    form.append("file", input.file);
    return api.extUpload(`/clients/${input.id}/files`, form);
  },
  putModel: (input: { id: string; code: string; name: string; format: string; figma_node_id: string }) =>
    write(`/clients/${input.id}/catalog`, "PUT", { code: input.code, name: input.name, format: input.format, figma_node_id: input.figma_node_id }),
  removeChild: (input: { id: string; group: "folders" | "files" | "catalog"; child: string }) =>
    write(`/clients/${input.id}/${input.group}/${encodeURIComponent(input.child)}`, "DELETE"),
};
