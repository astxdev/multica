/**
 * @file flows-tab.tsx
 * @description Settings tab that lists the workspace's flows and opens the editor.
 *
 * Responsibility: create, import, open, duplicate and delete flows (RF-24, RF-29). Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { createPortal } from "react-dom";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { FlowCredentialsSection } from "./flow-credentials-section";
import { FlowEditor } from "./flow-editor";
import { FlowImportDialog } from "./flow-import-dialog";
import { flowsApi, type Flow } from "./flows-api";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";

/**
 * Content of the "Fluxos" settings tab.
 *
 * @param props.wsId - Current workspace id
 */
export function FlowsTab({ wsId }: { wsId: string }) {
  const [name, setName] = useState("");
  const [openId, setOpenId] = useState("");
  const [confirmId, setConfirmId] = useState("");
  const [importing, setImporting] = useState(false);
  const flows = useQuery({ queryKey: extKeys.flows(wsId), queryFn: flowsApi.list });
  const create = useExtMutation(wsId, flowsApi.create);
  const remove = useExtMutation(wsId, flowsApi.remove);
  // Opens the copy right away: the next thing the user does is adapt it.
  const duplicate = useExtMutation(wsId, async (flow: Flow) => setOpenId(await flowsApi.duplicate(flow)));
  return (
    <div className="space-y-8">
      <h2 className="text-title-lg font-semibold tracking-tight">Fluxos</h2>
      <Section
        title="Fluxos de agentes"
        description="Encadeie agentes, condições e aprovações. Um fluxo publicado pode rodar manualmente, por webhook ou por agenda."
        action={<Button size="sm" variant="outline" onClick={() => setImporting(true)}>Importar JSON</Button>}
      >
        {flows.data?.length === 0 && <Empty>Nenhum fluxo ainda.</Empty>}
        {flows.data?.map((flow) => (
          <div key={flow.id} className="flex items-center gap-3 p-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-body font-medium">{flow.name}</p>
              <p className="text-caption text-muted-foreground">
                {flow.service ? `Publicado v${flow.service.version}${flow.service.active ? "" : " · pausado"}` : "Rascunho"}
              </p>
            </div>
            <Button size="sm" variant="outline" onClick={() => setOpenId(flow.id)}>Abrir</Button>
            <Button size="sm" variant="outline" disabled={duplicate.isPending} onClick={() => duplicate.mutate(flow)}>Duplicar</Button>
            {confirmId === flow.id ? (
              <Button size="sm" variant="destructive" disabled={remove.isPending} onClick={() => remove.mutate(flow.id)}>Confirmar exclusão</Button>
            ) : (
              <Button size="sm" variant="outline" onClick={() => setConfirmId(flow.id)}>Excluir</Button>
            )}
          </div>
        ))}
        <form
          className="flex gap-2 p-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (name.trim() === "") return;
            create.mutate(name.trim(), { onSuccess: () => setName("") });
          }}
        >
          <Input value={name} placeholder="Nome do novo fluxo" onChange={(e) => setName(e.target.value)} />
          <Button type="submit" size="sm" disabled={create.isPending}>Criar fluxo</Button>
        </form>
      </Section>
      <FlowCredentialsSection wsId={wsId} />
      {importing && (
        <FlowImportDialog wsId={wsId} onClose={() => setImporting(false)} onImported={setOpenId} />
      )}
      {openId !== "" &&
        createPortal(
          <FlowEditor wsId={wsId} flowId={openId} onClose={() => setOpenId("")} />,
          document.body,
        )}
    </div>
  );
}
