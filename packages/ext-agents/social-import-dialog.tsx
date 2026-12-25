/**
 * @file social-import-dialog.tsx
 * @description Dialog that connects many Facebook Pages at once from one Meta token.
 *
 * Responsibility: paste the token, pick Pages and their projects, import. The token
 * stays in this component's state and is discarded when the dialog closes. Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState, type FormEvent } from "react";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import { Checkbox } from "@multica/ui/components/ui/checkbox";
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
import { useExtMutation } from "./shared";
import { socialApi, type ImportablePage } from "./social-api";

/** Chosen Pages: page id to project id ("" is no project). */
type Selection = Record<string, string>;

/**
 * @param props.wsId - Current workspace
 * @param props.projects - Projects a Page can be tied to
 * @param props.onClose - Called when the dialog should close
 */
export function ImportPagesDialog(props: {
  wsId: string;
  projects: { id: string; title: string }[];
  onClose: () => void;
}) {
  const [token, setToken] = useState("");
  const [pages, setPages] = useState<ImportablePage[] | null>(null);
  const [selection, setSelection] = useState<Selection>({});
  const [search, setSearch] = useState("");

  const load = useExtMutation(props.wsId, async () => {
    const found = await socialApi.importablePages(token.trim());
    setPages(found);
    setSelection({});
  });
  const save = useExtMutation(props.wsId, async () => {
    const items = Object.entries(selection).map(([page_id, project_id]) => ({ page_id, project_id }));
    const result = await socialApi.importPages(token.trim(), items);
    toast.success(`${result.created} conexão(ões) criada(s), ${result.updated} atualizada(s)`);
    props.onClose();
  });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (pages === null) load.mutate(undefined);
    else save.mutate(undefined);
  };
  const toggle = (page: ImportablePage, checked: boolean) =>
    setSelection((current) => {
      const next = { ...current };
      if (checked) next[page.page_id] = page.project_id;
      else delete next[page.page_id];
      return next;
    });
  const visible = (pages ?? []).filter((page) =>
    `${page.page_name} ${page.ig_username}`.toLowerCase().includes(search.trim().toLowerCase()),
  );
  const chosen = Object.keys(selection).length;

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>Importar páginas</DialogTitle>
            <DialogDescription>
              Cole um token de usuário estendido (ou de usuário do sistema) da Meta. Ele só é usado para
              listar e importar: o que fica guardado, criptografado, é o token de cada Página.
            </DialogDescription>
          </DialogHeader>
          {pages === null ? (
            <div className="space-y-1.5">
              <Label htmlFor="ext-social-user-token">Token da Meta</Label>
              <Input
                id="ext-social-user-token"
                type="password"
                autoComplete="off"
                required
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
            </div>
          ) : (
            <>
              <Input aria-label="Buscar página" placeholder="Buscar página" value={search} onChange={(e) => setSearch(e.target.value)} />
              <ul className="max-h-80 divide-y overflow-y-auto rounded-md border">
                {visible.length === 0 && <li className="p-3 text-caption text-muted-foreground">Nenhuma Página encontrada.</li>}
                {visible.map((page) => {
                  const checked = page.page_id in selection;
                  return (
                    <li key={page.page_id} className="flex items-center gap-3 p-3">
                      <Checkbox
                        aria-label={`Importar ${page.page_name}`}
                        checked={checked}
                        disabled={!page.can_publish}
                        onCheckedChange={(value) => toggle(page, value === true)}
                      />
                      <div className="min-w-0 flex-1">
                        <p className="truncate text-body font-medium">{page.page_name}</p>
                        <p className="truncate text-caption text-muted-foreground">
                          {page.has_instagram ? `Instagram: @${page.ig_username}` : "sem Instagram ligado"}
                          {page.connected && " · já conectada"}
                          {!page.can_publish && " · sem permissão para publicar"}
                        </p>
                      </div>
                      {checked && (
                        <select
                          aria-label={`Projeto de ${page.page_name}`}
                          value={selection[page.page_id]}
                          onChange={(e) => setSelection((current) => ({ ...current, [page.page_id]: e.target.value }))}
                          className="w-48 shrink-0 rounded-md border bg-transparent px-2 py-1.5 text-body"
                        >
                          <option value="">Sem projeto</option>
                          {props.projects.map((p) => (
                            <option key={p.id} value={p.id}>{p.title}</option>
                          ))}
                        </select>
                      )}
                    </li>
                  );
                })}
              </ul>
              <p className="text-caption text-muted-foreground">
                Falta uma Página? Ao gerar o token, a Meta pergunta quais Páginas liberar: marque todas e inclua a permissão business_management.
              </p>
            </>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={props.onClose}>Cancelar</Button>
            {pages === null ? (
              <Button type="submit" disabled={load.isPending}>{load.isPending ? "Buscando…" : "Buscar páginas"}</Button>
            ) : (
              <Button type="submit" disabled={chosen === 0 || save.isPending}>
                {save.isPending ? "Importando…" : `Importar ${chosen}`}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
