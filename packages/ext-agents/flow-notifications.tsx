/**
 * @file flow-notifications.tsx
 * @description E-mail settings of one flow: when to send and to whom.
 *
 * Responsibility: form for /api/ext/flows/:id/notifications
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { memberListOptions } from "@multica/core/workspace/queries";
import { Button } from "@multica/ui/components/ui/button";
import { flowsApi, type FlowNotify } from "./flows-api";
import { useExtMutation } from "./shared";

/**
 * Lets an admin choose which run results are e-mailed and which members get them.
 *
 * @param props.wsId - Current workspace id
 * @param props.flowId - Flow being edited
 * @param props.notify - Setting currently saved on the server
 */
export function FlowNotifications(props: { wsId: string; flowId: string; notify: FlowNotify }) {
  const [form, setForm] = useState(props.notify);
  const members = useQuery(memberListOptions(props.wsId));
  const save = useExtMutation(props.wsId, (value: FlowNotify) => flowsApi.notifications(props.flowId, value));
  const toggle = (userId: string, on: boolean) =>
    setForm((f) => ({ ...f, recipient_ids: on ? [...f.recipient_ids, userId] : f.recipient_ids.filter((id) => id !== userId) }));
  // Someone who left the workspace is dropped on save: the server rejects non-members.
  const submit = () => {
    const current = new Set((members.data ?? []).map((m) => m.user_id));
    save.mutate(
      { ...form, recipient_ids: form.recipient_ids.filter((id) => current.has(id)) },
      { onSuccess: () => toast.success("Avisos salvos") },
    );
  };
  return (
    <div className="space-y-2">
      <p className="text-body font-semibold">Avisar por e-mail</p>
      <label className="flex items-center gap-2 text-caption">
        <input type="checkbox" checked={form.on_success} onChange={(e) => setForm({ ...form, on_success: e.target.checked })} />
        Quando concluir com sucesso
      </label>
      <label className="flex items-center gap-2 text-caption">
        <input type="checkbox" checked={form.on_failure} onChange={(e) => setForm({ ...form, on_failure: e.target.checked })} />
        Quando falhar
      </label>
      {(form.on_success || form.on_failure) && (
        <fieldset className="max-h-40 space-y-1 overflow-y-auto rounded-lg border border-surface-border p-2">
          <legend className="text-caption text-muted-foreground">Destinatários</legend>
          {(members.data ?? []).map((m) => (
            <label key={m.user_id} className="flex min-w-0 items-center gap-2 text-caption">
              <input type="checkbox" checked={form.recipient_ids.includes(m.user_id)} onChange={(e) => toggle(m.user_id, e.target.checked)} />
              <span className="truncate" title={m.email}>{m.name || m.email}</span>
            </label>
          ))}
        </fieldset>
      )}
      <p className="text-caption text-muted-foreground">
        O e-mail traz as etapas e os erros, sem as entradas e saídas. Testes e execuções canceladas não avisam.
      </p>
      <Button size="sm" variant="outline" disabled={save.isPending || !members.data} onClick={submit}>Salvar avisos</Button>
    </div>
  );
}
