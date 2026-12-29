/**
 * @file social-tab.tsx
 * @description Settings tab to connect Facebook Pages / Instagram accounts and to follow the posts queue.
 *
 * Responsibility: UI for social connections (token pasted by the user, no OAuth) and for
 * the posts the flows queued. Copy is pt-BR (RNF-08).
 * Layer: web (fork package)
 */
"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { toast } from "sonner";
import { projectListOptions } from "@multica/core/projects/queries";
import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import { FigmaSection } from "./figma-section";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";
import { ImportPagesDialog } from "./social-import-dialog";
import {
  PLATFORM_LABELS,
  POST_STATUS_LABELS,
  socialApi,
  type SocialConnection,
  type SocialPost,
} from "./social-api";

/**
 * Dialog to add a connection, or to replace the token of an existing one.
 *
 * @param props.connection - The connection being edited; absent when adding
 */
function ConnectionDialog(props: {
  connection?: SocialConnection;
  projects: { id: string; title: string }[];
  pending: boolean;
  onSave: (input: { name: string; token: string; pageId: string; projectId: string }) => void;
  onClose: () => void;
}) {
  const editing = props.connection !== undefined;
  const [name, setName] = useState(props.connection?.name ?? "");
  const [token, setToken] = useState("");
  const [pageId, setPageId] = useState("");
  const [projectId, setProjectId] = useState(props.connection?.project_id ?? "");

  const submit = (event: FormEvent) => {
    event.preventDefault();
    props.onSave({ name: name.trim(), token: token.trim(), pageId: pageId.trim(), projectId });
  };

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent>
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{editing ? "Editar conexão" : "Nova conexão"}</DialogTitle>
            <DialogDescription>
              Cole o token de acesso da Página do Facebook. O Instagram ligado a ela é encontrado
              sozinho. O token é guardado criptografado e nunca é mostrado de novo.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-1.5">
            <Label htmlFor="ext-social-name">Nome (ex.: o cliente)</Label>
            <Input id="ext-social-name" required value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="ext-social-project">Projeto do cliente</Label>
            <select
              id="ext-social-project"
              value={projectId}
              onChange={(e) => setProjectId(e.target.value)}
              className="w-full rounded-md border bg-transparent px-2 py-1.5 text-body"
            >
              <option value="">Nenhum (aceita qualquer projeto)</option>
              {props.projects.map((p) => (
                <option key={p.id} value={p.id}>{p.title}</option>
              ))}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="ext-social-token">{editing ? "Novo token (deixe vazio para só renomear)" : "Token de acesso"}</Label>
            <Input
              id="ext-social-token"
              type="password"
              autoComplete="off"
              required={!editing}
              value={token}
              onChange={(e) => setToken(e.target.value)}
            />
          </div>
          {!editing && (
            <div className="space-y-1.5">
              <Label htmlFor="ext-social-page">ID da Página (só se o token não for o da própria Página)</Label>
              <Input id="ext-social-page" value={pageId} onChange={(e) => setPageId(e.target.value)} />
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={props.onClose}>Cancelar</Button>
            <Button type="submit" disabled={props.pending}>{props.pending ? "Validando na Meta…" : "Salvar"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function Connections({ wsId }: { wsId: string }) {
  const connections = useQuery({ queryKey: extKeys.socialConnections(wsId), queryFn: socialApi.connections });
  const projects = useQuery(projectListOptions(wsId)).data ?? [];
  const [dialog, setDialog] = useState<"new" | SocialConnection | null>(null);
  const [importing, setImporting] = useState(false);
  const save = useExtMutation(
    wsId,
    async (input: { id?: string; name: string; token: string; pageId: string; projectId: string }) => {
      if (input.id) await socialApi.updateConnection(input.id, { name: input.name, token: input.token || undefined, project_id: input.projectId });
      else await socialApi.createConnection({ name: input.name, token: input.token, page_id: input.pageId || undefined, project_id: input.projectId });
      setDialog(null);
      toast.success("Conexão salva");
    },
  );
  const test = useExtMutation(wsId, async (id: string) => {
    await socialApi.testConnection(id);
    toast.success("Token válido: a Meta respondeu normalmente");
  });
  const remove = useExtMutation(wsId, (id: string) => socialApi.deleteConnection(id));

  return (
    <>
      <Section
        title="Conexões"
        description="Uma por cliente: a Página do Facebook e o Instagram ligado a ela. Os fluxos escolhem a conexão no nó “Publicar no Facebook/Instagram”."
        action={
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => setImporting(true)}>Importar páginas</Button>
            <Button size="sm" onClick={() => setDialog("new")}><Plus className="size-4" /> Nova conexão</Button>
          </div>
        }
      >
        {connections.data?.length === 0 && <Empty>Nenhuma conexão ainda.</Empty>}
        {connections.data?.map((c) => (
          <div key={c.id} className="flex items-center gap-3 p-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-body font-medium">{c.name}</p>
              <p className="truncate text-caption text-muted-foreground">
                Facebook: {c.page_name || c.page_id}
                {" · "}
                {c.has_instagram ? "Instagram conectado" : "sem Instagram ligado à Página"}
                {" · "}
                {c.project_id ? `Projeto: ${projects.find((p) => p.id === c.project_id)?.title ?? "removido"}` : "sem projeto"}
              </p>
            </div>
            <div className="flex shrink-0 gap-2">
              <Button size="sm" variant="outline" disabled={test.isPending} onClick={() => test.mutate(c.id)}>Testar</Button>
              <Button size="sm" variant="outline" onClick={() => setDialog(c)}>Editar</Button>
              <Button
                size="sm"
                variant="outline"
                disabled={remove.isPending}
                onClick={() => window.confirm(`Remover a conexão "${c.name}"?`) && remove.mutate(c.id)}
              >
                Remover
              </Button>
            </div>
          </div>
        ))}
      </Section>
      {importing && <ImportPagesDialog wsId={wsId} projects={projects} onClose={() => setImporting(false)} />}
      {dialog !== null && (
        <ConnectionDialog
          connection={dialog === "new" ? undefined : dialog}
          projects={projects}
          pending={save.isPending}
          onClose={() => setDialog(null)}
          onSave={(input) => save.mutate({ ...input, id: dialog === "new" ? undefined : dialog.id })}
        />
      )}
    </>
  );
}

function PostRow({ post, onRetry, retrying }: { post: SocialPost; onRetry: () => void; retrying: boolean }) {
  return (
    <div className="flex items-start gap-3 p-3">
      <div className="min-w-0 flex-1">
        <p className="truncate text-body font-medium">
          {PLATFORM_LABELS[post.platform] ?? post.platform} · {post.issue_title || "post"}
        </p>
        <p className="truncate text-caption text-muted-foreground">
          {post.connection} · {new Date(post.scheduled_for).toLocaleString("pt-BR")} · {POST_STATUS_LABELS[post.status] ?? post.status}
        </p>
        {post.error !== "" && <p className="mt-1 text-caption text-destructive">{post.error}</p>}
      </div>
      {post.status === "failed" && (
        <Button size="sm" variant="outline" disabled={retrying} onClick={onRetry}>Tentar de novo</Button>
      )}
    </div>
  );
}

function Posts({ wsId }: { wsId: string }) {
  // Polled: the worker moves posts along without any action here.
  const posts = useQuery({ queryKey: extKeys.socialPosts(wsId), queryFn: socialApi.posts, refetchInterval: 15_000 });
  const retry = useExtMutation(wsId, (id: string) => socialApi.retryPost(id));
  return (
    <Section title="Posts" description="O que os fluxos enviaram para publicar. O Facebook é agendado direto na Meta; o Instagram sai no horário marcado.">
      {posts.data?.length === 0 && <Empty>Nenhum post na fila.</Empty>}
      {posts.data?.map((p) => (
        <PostRow key={p.id} post={p} retrying={retry.isPending} onRetry={() => retry.mutate(p.id)} />
      ))}
    </Section>
  );
}

/**
 * Settings tab for social publishing.
 *
 * @param props.wsId - Current workspace id
 */
export function SocialTab({ wsId }: { wsId: string }) {
  return (
    <div className="space-y-8">
      <Connections wsId={wsId} />
      <FigmaSection wsId={wsId} />
      <Posts wsId={wsId} />
    </div>
  );
}
