/**
 * @file approval-section.tsx
 * @description Issue sidebar section to send a post to the client for approval.
 *
 * Responsibility: create, show and cancel approval links. Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useWorkspaceId } from "@multica/core/hooks";
import { Button } from "@multica/ui/components/ui/button";
import { extApi } from "./api";
import { approvalApi, approvalStatusLabel, deliveryLabel, ninthDigitHint, whatsappUrl, type ClientApproval } from "./approval-api";
import { extKeys } from "./keys";
import { useExtMutation } from "./shared";

function ApprovalSection({ issueId, hasPost }: { issueId: string; hasPost: boolean }) {
  const wsId = useWorkspaceId();
  // Fails for anyone but owners/admins, which hides the section.
  const config = useQuery({ queryKey: extKeys.config(wsId), queryFn: extApi.config, retry: false });
  const enabled = config.data?.client_approval === true;
  const links = useQuery({
    queryKey: extKeys.clientApprovals(wsId, issueId),
    queryFn: () => approvalApi.list(issueId),
    enabled,
    // The client answers from outside the app, so there is no event to wait for.
    refetchInterval: 30_000,
  });
  // The full link exists only right after creating it.
  const [created, setCreated] = useState<ClientApproval | null>(null);
  const create = useExtMutation(wsId, async (send: boolean) => {
    const link = (await approvalApi.create(issueId, send)) ?? null;
    setCreated(link);
    if (link?.send_error) toast.error(`${link.send_error}. Envie o link manualmente.`);
    else if (link?.sent_at) toast.success("Enviado ao cliente no WhatsApp");
  });
  const cancel = useExtMutation(wsId, async (id: string) => {
    await approvalApi.cancel(id);
    setCreated(null);
  });

  const latest = links.data?.[0];
  if (!enabled || (!hasPost && !latest)) return null;

  const fresh = created && created.id === latest?.id && created.path ? created : null;
  const url = fresh ? `${window.location.origin}${fresh.path}` : "";
  const copy = () =>
    navigator.clipboard.writeText(url).then(
      () => toast.success("Link copiado"),
      () => toast.error("Não foi possível copiar: selecione o link e copie"),
    );

  return (
    <div className="space-y-2 px-2">
      <p className="text-caption font-medium">Aprovação do cliente</p>
      {latest && (
        <p className="text-caption text-muted-foreground">
          {approvalStatusLabel(latest, Date.now())}
          {latest.contact_name && ` · ${latest.contact_name}`}
        </p>
      )}
      {latest && deliveryLabel(latest) && <p className="text-caption text-muted-foreground">{deliveryLabel(latest)}</p>}
      {latest && ninthDigitHint(latest) && <p className="text-caption">{ninthDigitHint(latest)}</p>}
      {latest?.feedback && <p className="whitespace-pre-wrap text-caption">{latest.feedback}</p>}
      {fresh && (
        <>
          <p className="break-all rounded-md border p-2 text-caption select-all">{url}</p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" onClick={copy}>Copiar</Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => window.open(whatsappUrl(fresh.contact_phone, fresh.contact_name, url), "_blank", "noopener")}
            >
              Abrir no WhatsApp
            </Button>
          </div>
        </>
      )}
      <div className="flex flex-wrap gap-2">
        {config.data?.client_approval_send && (
          <Button size="sm" disabled={create.isPending} onClick={() => create.mutate(true)}>
            {latest ? "Reenviar no WhatsApp" : "Enviar no WhatsApp"}
          </Button>
        )}
        <Button
          size="sm"
          variant={config.data?.client_approval_send ? "outline" : "default"}
          disabled={create.isPending}
          onClick={() => create.mutate(false)}
        >
          {latest ? "Gerar novo link" : "Gerar link"}
        </Button>
        {latest && (latest.status === "pending" || latest.status === "approved") && (
          <Button size="sm" variant="ghost" disabled={cancel.isPending} onClick={() => cancel.mutate(latest.id)}>
            Cancelar
          </Button>
        )}
      </div>
    </div>
  );
}

/**
 * Renderer for the issue sidebar slot.
 *
 * @param issue - Id and description of the open issue
 * @returns The approval section; it renders nothing when it does not apply
 */
export function renderExtIssueSection(issue: { id: string; description: string }) {
  return <ApprovalSection key={issue.id} issueId={issue.id} hasPost={issue.description.includes('"legenda"')} />;
}
