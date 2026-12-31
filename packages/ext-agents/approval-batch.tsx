/**
 * @file approval-batch.tsx
 * @description Dialog to send several posts of a client in one approval link.
 *
 * Responsibility: pick the posts, create the link and show it once. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <ApprovalBatchDialog wsId={wsId} posts={posts} canSend onClose={close} />
 */
"use client";

import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { approvalApi, whatsappUrl, type ApprovalBatch, type ApprovalCandidate } from "./approval-api";
import { useExtMutation } from "./shared";

export function ApprovalBatchDialog(props: {
  wsId: string;
  posts: ApprovalCandidate[];
  canSend: boolean;
  onClose: () => void;
}) {
  // Posts already waiting for an answer start unchecked, so the client does not
  // get the same one twice by accident.
  const [chosen, setChosen] = useState(
    () => new Set(props.posts.filter((p) => p.reason === "" && !p.waiting).map((p) => p.issue_id)),
  );
  const [done, setDone] = useState<ApprovalBatch | null>(null);
  const create = useExtMutation(props.wsId, async (send: boolean) => {
    const ids = props.posts.filter((p) => chosen.has(p.issue_id)).map((p) => p.issue_id);
    const batch = await approvalApi.createBatch(ids, send);
    if (!batch) throw new Error("O servidor não devolveu o link");
    setDone(batch);
    if (batch.send_error) toast.error(`${batch.send_error}. Envie o link manualmente.`);
    else if (batch.sent_at) toast.success("Enviado ao cliente no WhatsApp");
  });
  const toggle = (id: string) =>
    setChosen((current) => {
      const next = new Set(current);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  const url = done ? `${window.location.origin}${done.path}` : "";
  const copy = () =>
    navigator.clipboard.writeText(url).then(
      () => toast.success("Link copiado"),
      () => toast.error("Não foi possível copiar: selecione o link e copie"),
    );

  // A link made without sending is shown only once: closing while it is being
  // made would lose it.
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !create.isPending) props.onClose(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{done ? `Link com ${done.count} posts` : "Enviar vários posts em um link"}</DialogTitle>
          <DialogDescription>
            {done
              ? "Copie agora: o link não será mostrado de novo."
              : "O cliente abre uma página só e responde post por post. Links anteriores ainda sem resposta destes posts deixam de valer."}
          </DialogDescription>
        </DialogHeader>
        {done ? (
          <p className="break-all rounded-md border p-2 text-caption select-all">{url}</p>
        ) : (
          <ul className="max-h-72 space-y-1 overflow-y-auto">
            {props.posts.map((p) => (
              <li key={p.issue_id}>
                <label className="flex items-start gap-2 rounded-md p-2 hover:bg-accent">
                  <input
                    type="checkbox"
                    className="mt-1"
                    checked={chosen.has(p.issue_id)}
                    disabled={p.reason !== ""}
                    onChange={() => toggle(p.issue_id)}
                  />
                  <span className="min-w-0">
                    <span className="block text-body break-words">{p.title}</span>
                    {p.reason && <span className="block text-caption text-warning">{p.reason}</span>}
                    {p.waiting && <span className="block text-caption text-muted-foreground">Já enviado, aguardando resposta</span>}
                  </span>
                </label>
              </li>
            ))}
          </ul>
        )}
        {create.isPending && (
          <p role="status" className="text-caption text-muted-foreground">
            Atualizando as artes pelo Figma e preparando o link. Com muitos posts pode levar alguns minutos; deixe esta janela aberta.
          </p>
        )}
        <DialogFooter>
          {done ? (
            <>
              <Button size="sm" variant="outline" onClick={copy}>Copiar</Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => window.open(whatsappUrl(done.contact_phone, done.contact_name, url, done.count), "_blank", "noopener")}
              >
                Abrir no WhatsApp
              </Button>
              <Button size="sm" onClick={props.onClose}>Fechar</Button>
            </>
          ) : (
            <>
              <Button size="sm" variant="outline" disabled={create.isPending || chosen.size === 0} onClick={() => create.mutate(false)}>
                Gerar link
              </Button>
              {props.canSend && (
                <Button size="sm" disabled={create.isPending || chosen.size === 0} onClick={() => create.mutate(true)}>
                  Enviar {chosen.size} no WhatsApp
                </Button>
              )}
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
