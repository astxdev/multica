/**
 * @file agent-cards-tab.tsx
 * @description Settings tab with the card of each agent in the workspace (RF-21).
 *
 * Responsibility: shows what defines an agent and edits the fork-owned fields
 * (responsible human and contracts). Copy is pt-BR (RNF-08).
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import {
  NativeSelect,
  NativeSelectOption,
} from "@multica/ui/components/ui/native-select";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  agentCardsApi,
  parseContractInput,
  type AgentCard,
  type AgentCards,
  type Contract,
} from "./agent-cards-api";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";

const format = (contract: Contract) => (contract ? JSON.stringify(contract, null, 2) : "");

function CardEditor(props: { wsId: string; card: AgentCard; members: AgentCards["members"] }) {
  const { card } = props;
  const [owner, setOwner] = useState(card.owner_user_id ?? "");
  const [input, setInput] = useState(() => format(card.input_schema));
  const [output, setOutput] = useState(() => format(card.output_schema));
  const save = useExtMutation(props.wsId, (body: Parameters<typeof agentCardsApi.save>[1]) =>
    agentCardsApi.save(card.id, body),
  );

  const submit = () => {
    try {
      save.mutate(
        {
          owner_user_id: owner || null,
          input_schema: parseContractInput(input),
          output_schema: parseContractInput(output),
        },
        { onSuccess: () => toast.success("Ficha salva") },
      );
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Contrato inválido");
    }
  };

  const facts: Array<[string, string]> = [
    ["Harness", card.harness || "—"],
    ["Runtime", card.runtime || "—"],
    ["Modelo", card.model || "padrão do runtime"],
    ["Fallback", card.fallback_model || "—"],
    ["Guardrail", card.guardrail_profile || "sem perfil"],
    ["Skills", card.skills?.join(", ") || "nenhuma"],
  ];

  return (
    <div className="space-y-4 pt-3">
      <dl className="grid grid-cols-[6rem_1fr] gap-y-1 text-caption">
        {facts.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="min-w-0 break-words">{value}</dd>
          </div>
        ))}
      </dl>
      {card.instructions && (
        <div className="space-y-1">
          <p className="text-caption text-muted-foreground">Papel e instruções</p>
          <p className="max-h-40 overflow-y-auto text-caption break-words whitespace-pre-wrap">{card.instructions}</p>
        </div>
      )}
      <label className="block space-y-1">
        <span className="text-caption text-muted-foreground">Responsável humano</span>
        <NativeSelect size="sm" value={owner} onChange={(e) => setOwner(e.target.value)}>
          <NativeSelectOption value="">Ninguém</NativeSelectOption>
          {props.members.map((m) => (
            <NativeSelectOption key={m.user_id} value={m.user_id}>{m.name}</NativeSelectOption>
          ))}
        </NativeSelect>
      </label>
      <label className="block space-y-1">
        <span className="text-caption text-muted-foreground">Contrato de entrada (JSON Schema)</span>
        <Textarea className="font-mono text-caption" rows={4} value={input} onChange={(e) => setInput(e.target.value)} />
      </label>
      <label className="block space-y-1">
        <span className="text-caption text-muted-foreground">Contrato de saída (JSON Schema)</span>
        <Textarea className="font-mono text-caption" rows={4} value={output} onChange={(e) => setOutput(e.target.value)} />
      </label>
      <Button size="sm" disabled={save.isPending} onClick={submit}>Salvar ficha</Button>
    </div>
  );
}

/**
 * Content of the "Equipe de agentes" settings tab.
 *
 * @param props.wsId - Current workspace id
 */
export function AgentCardsTab({ wsId }: { wsId: string }) {
  const cards = useQuery({ queryKey: extKeys.agentCards(wsId), queryFn: agentCardsApi.list });
  return (
    <div className="space-y-8">
      <h2 className="text-title-lg font-semibold tracking-tight">Equipe de agentes</h2>
      <Section
        title="Fichas"
        description="Tudo o que define cada agente num lugar só. Modelo, guardrail e skills são alterados nas abas deles; uma mudança vira nova versão na próxima execução."
      >
        {cards.data?.agents.length === 0 && <Empty>Nenhum agente neste workspace.</Empty>}
        {cards.data?.agents.map((card) => (
          <details key={card.id} className="p-3">
            <summary className="cursor-pointer text-body font-medium">
              {card.name}
              {card.version !== null && <span className="ml-2 font-normal text-muted-foreground">v{card.version}</span>}
            </summary>
            <CardEditor wsId={wsId} card={card} members={cards.data.members} />
          </details>
        ))}
      </Section>
    </div>
  );
}
