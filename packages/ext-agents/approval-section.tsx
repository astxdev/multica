/**
 * @file approval-section.tsx
 * @description Issue sidebar section to send a post to the client for approval.
 *
 * Responsibility: create, show and cancel approval links, and update the art
 * from Figma. Copy is pt-BR.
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
import { ApprovalBatchDialog } from "./approval-batch";
import { figmaApi, figmaSyncNotice } from "./figma-api";
import { extKeys } from "./keys";
import { useExtMutation } from "./shared";

function ApprovalSection({ issueId, hasPost, hasFigma, inReview }: { issueId: string; hasPost: boolean; hasFigma: boolean; inReview: boolean }) {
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
  // Posts waiting for the client in this project, this one included.
  const candidates = useQuery({
    queryKey: [...extKeys.clientApprovals(wsId, issueId), "candidates"],
    queryFn: () => approvalApi.candidates(issueId),
    enabled: enabled && inReview,
  });
  const [batchOpen, setBatchOpen] = useState(false);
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
  const sync = useExtMutation<void>(wsId, async () => {
    const notice = figmaSyncNotice(await figmaApi.sync(issueId), latest !== undefined);
    if (notice.warning) toast.warning(notice.text);
    else toast.success(notice.text);
  });
  if (!enabled || (!inReview && !hasPost && !latest)) return null;

  const mine = candidates.data?.find((c) => c.issue_id === issueId);
  const ready = candidates.data?.filter((c) => c.reason === "") ?? [];
  // A post in review without its block is told what is missing.
  const blocked = mine?.reason ?? "";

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
      {blocked && <p className="text-caption text-warning">Para enviar este post: {blocked}</p>}
      {latest && (
        <p className="text-caption text-muted-foreground">
          {approvalStatusLabel(latest, Date.now())}
          {latest.contact_name && ` · ${latest.contact_name}`}
        </p>
      )}
      {latest && deliveryLabel(latest) && <p className="text-caption text-muted-foreground">{deliveryLabel(latest)}</p>}
      {latest && ninthDigitHint(latest) && <p className="text-caption">{ninthDigitHint(latest)}</p>}
      {latest?.feedback && <p className="whitespace-pre-wrap text-caption">{latest.feedback}</p>}
      {hasPost && !hasFigma && (
        <p className="text-caption text-muted-foreground">Sem link do Figma: o cliente recebe o que está anexado.</p>
      )}
      {hasFigma && (
        <Button size="sm" variant="outline" className="w-full" disabled={sync.isPending} onClick={() => sync.mutate()}>
          {sync.isPending ? "Exportando do Figma…" : "Atualizar do Figma"}
        </Button>
      )}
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
      {create.isPending && hasFigma && (
        <p role="status" className="text-caption text-muted-foreground">Atualizando a arte pelo Figma e preparando o link…</p>
      )}
      <div className="flex flex-wrap gap-2">
        {config.data?.client_approval_send && (
          <Button size="sm" disabled={create.isPending || blocked !== ""} onClick={() => create.mutate(true)}>
            {latest ? "Reenviar no WhatsApp" : "Enviar no WhatsApp"}
          </Button>
        )}
        <Button
          size="sm"
          variant={config.data?.client_approval_send ? "outline" : "default"}
          disabled={create.isPending || blocked !== ""}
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
      {ready.length > 1 && (
        <Button size="sm" variant="outline" className="w-full" onClick={() => setBatchOpen(true)}>
          Enviar {ready.length} posts em um link
        </Button>
      )}
      {batchOpen && (
        <ApprovalBatchDialog
          wsId={wsId}
          posts={candidates.data ?? []}
          canSend={config.data?.client_approval_send === true}
          onClose={() => setBatchOpen(false)}
        />
      )}
    </div>
  );
}

/**
 * Renderer for the issue sidebar slot.
 *
 * @param issue - Id and description of the open issue
 * @returns The approval section; it renders nothing when it does not apply
 */
export function renderExtIssueSection(issue: { id: string; description: string; status: string }) {
  return (
    <ApprovalSection
      key={issue.id}
      issueId={issue.id}
      hasPost={issue.description.includes('"legenda"')}
      hasFigma={issue.description.includes('"figma"')}
      // "in_review" is shown as In Review - External.
      inReview={issue.status === "in_review"}
    />
  );
}
