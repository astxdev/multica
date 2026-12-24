/**
 * @file flow-credentials-section.tsx
 * @description Section of the "Fluxos" tab that manages the HTTP node's credentials.
 *
 * Responsibility: list, add and delete credentials. Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { credentialsApi } from "./credentials-api";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";

const EMPTY = { name: "", host: "", header: "Authorization", value: "" };

/** @param props.wsId - Current workspace id */
export function FlowCredentialsSection({ wsId }: { wsId: string }) {
  const [form, setForm] = useState(EMPTY);
  const [confirmId, setConfirmId] = useState("");
  const credentials = useQuery({ queryKey: extKeys.flowCredentials(wsId), queryFn: credentialsApi.list });
  const create = useExtMutation(wsId, credentialsApi.create);
  const remove = useExtMutation(wsId, credentialsApi.remove);
  const field = (key: keyof typeof EMPTY, label: string, placeholder: string, type = "text") => (
    <Input
      aria-label={label}
      type={type}
      autoComplete="off"
      placeholder={placeholder}
      value={form[key]}
      onChange={(e) => setForm({ ...form, [key]: e.target.value })}
    />
  );
  return (
    <Section
      title="Credenciais"
      description="Tokens que o nó “Requisição HTTP” pode enviar. Cada um só é enviado por HTTPS para o domínio cadastrado, e o valor não é mostrado de novo."
    >
      {credentials.data?.length === 0 && <Empty>Nenhuma credencial ainda.</Empty>}
      {credentials.data?.map((c) => (
        <div key={c.id} className="flex items-center gap-3 p-3">
          <div className="min-w-0 flex-1">
            <p className="truncate text-body font-medium">{c.name}</p>
            <p className="truncate text-caption text-muted-foreground">{c.header} → {c.host}</p>
          </div>
          {confirmId === c.id ? (
            <Button size="sm" variant="destructive" disabled={remove.isPending} onClick={() => remove.mutate(c.id)}>Confirmar exclusão</Button>
          ) : (
            <Button size="sm" variant="outline" onClick={() => setConfirmId(c.id)}>Excluir</Button>
          )}
        </div>
      ))}
      <form
        className="grid gap-2 p-3 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault();
          create.mutate(form, { onSuccess: () => setForm(EMPTY) });
        }}
      >
        {field("name", "Nome da credencial", "Nome")}
        {field("host", "Domínio", "Domínio, ex.: api.exemplo.com")}
        {field("header", "Cabeçalho", "Cabeçalho")}
        {field("value", "Valor", "Valor, ex.: Bearer abc123", "password")}
        <Button type="submit" size="sm" className="sm:col-span-2" disabled={create.isPending}>Salvar credencial</Button>
      </form>
    </Section>
  );
}
