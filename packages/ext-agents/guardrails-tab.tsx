/**
 * @file guardrails-tab.tsx
 * @description Settings tab for guardrail profiles, assignments and approvals.
 *
 * Responsibility: UI for RF-09 and RF-11. Copy is pt-BR (RNF-08).
 * Layer: web (fork package)
 */
"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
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
import {
  NativeSelect,
  NativeSelectOption,
} from "@multica/ui/components/ui/native-select";
import { Switch } from "@multica/ui/components/ui/switch";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  guardrailsApi,
  NO_RULES,
  PRESETS,
  type GuardrailEvent,
  type Profile,
  type Rules,
} from "./guardrails-api";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";

const lines = (value: string): string[] =>
  value
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);

/**
 * Human-readable one-line summary of a set of rules.
 *
 * @param rules - Rules to describe
 * @returns Summary in pt-BR
 */
function describe(rules: Rules): string {
  const parts: string[] = [];
  if (rules.read_only) parts.push("somente leitura");
  if (rules.denied_tools.length > 0) parts.push(`bloqueia ${rules.denied_tools.join(", ")}`);
  if (rules.approval_tools.length > 0) parts.push(`pede aprovação para ${rules.approval_tools.join(", ")}`);
  if (rules.allowed_mcp_servers) parts.push(`MCP: ${rules.allowed_mcp_servers.join(", ") || "nenhum"}`);
  if (rules.allowed_models) parts.push(`modelos: ${rules.allowed_models.join(", ") || "nenhum"}`);
  if (rules.max_cost_usd > 0) parts.push(`até US$ ${rules.max_cost_usd} por execução`);
  if (rules.max_turns > 0) parts.push(`até ${rules.max_turns} turnos`);
  return parts.length > 0 ? parts.join(" · ") : "sem restrições";
}

function RulesDialog(props: {
  title: string;
  initialName?: string;
  initialRules: Rules;
  withName: boolean;
  pending: boolean;
  onSave: (name: string, rules: Rules) => void;
  onClose: () => void;
}) {
  const initial = props.initialRules;
  const [name, setName] = useState(props.initialName ?? "");
  const [readOnly, setReadOnly] = useState(initial.read_only);
  const [denied, setDenied] = useState(initial.denied_tools.join("\n"));
  const [approval, setApproval] = useState(initial.approval_tools.join("\n"));
  const [limitMcp, setLimitMcp] = useState(initial.allowed_mcp_servers !== null);
  const [mcp, setMcp] = useState((initial.allowed_mcp_servers ?? []).join("\n"));
  const [limitModels, setLimitModels] = useState(initial.allowed_models !== null);
  const [models, setModels] = useState((initial.allowed_models ?? []).join("\n"));
  const [turns, setTurns] = useState(initial.max_turns ? String(initial.max_turns) : "");
  const [cost, setCost] = useState(initial.max_cost_usd ? String(initial.max_cost_usd) : "");

  const submit = (event: FormEvent) => {
    event.preventDefault();
    props.onSave(name, {
      read_only: readOnly,
      denied_tools: lines(denied),
      approval_tools: lines(approval),
      allowed_mcp_servers: limitMcp ? lines(mcp) : null,
      allowed_models: limitModels ? lines(models) : null,
      max_turns: Number(turns) || 0,
      max_cost_usd: Number(cost) || 0,
    });
  };

  const area = (id: string, label: string, placeholder: string, value: string, set: (v: string) => void) => (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Textarea id={id} rows={3} placeholder={placeholder} value={value} onChange={(e) => set(e.target.value)} />
    </div>
  );
  const toggle = (id: string, label: string, value: boolean, set: (v: boolean) => void) => (
    <div className="flex items-center justify-between gap-4">
      <Label htmlFor={id}>{label}</Label>
      <Switch id={id} checked={value} onCheckedChange={set} />
    </div>
  );

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className="max-h-[85vh] overflow-y-auto">
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{props.title}</DialogTitle>
            <DialogDescription>
              Uma regra por linha. Use o nome da ferramenta (Write, WebFetch,
              mcp__gmail__*) ou Bash(trecho) para comandos, como Bash(git push).
            </DialogDescription>
          </DialogHeader>
          {props.withName && (
            <div className="space-y-1.5">
              <Label htmlFor="ext-guard-name">Nome</Label>
              <Input id="ext-guard-name" required value={name} onChange={(e) => setName(e.target.value)} />
            </div>
          )}
          {toggle("ext-guard-readonly", "Somente leitura", readOnly, setReadOnly)}
          {area("ext-guard-denied", "Bloquear sempre", "WebFetch\nBash(rm -rf)", denied, setDenied)}
          {area("ext-guard-approval", "Pedir minha aprovação antes", "Bash(git push)", approval, setApproval)}
          {toggle("ext-guard-limit-mcp", "Restringir servidores MCP", limitMcp, setLimitMcp)}
          {limitMcp && area("ext-guard-mcp", "Servidores permitidos (vazio = nenhum)", "github", mcp, setMcp)}
          {toggle("ext-guard-limit-models", "Restringir modelos", limitModels, setLimitModels)}
          {limitModels && area("ext-guard-models", "Modelos permitidos (ID exato do modelo do agente)", "claude-sonnet-5-5", models, setModels)}
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1.5">
              <Label htmlFor="ext-guard-cost">Teto por execução (US$)</Label>
              <Input id="ext-guard-cost" type="number" min={0} step="any" placeholder="Sem teto" value={cost} onChange={(e) => setCost(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="ext-guard-turns">Máximo de turnos</Label>
              <Input id="ext-guard-turns" type="number" min={0} step={1} placeholder="Sem limite" value={turns} onChange={(e) => setTurns(e.target.value)} />
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={props.onClose}>Cancelar</Button>
            <Button type="submit" disabled={props.pending}>Salvar</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

const STATUS_LABELS: Record<string, string> = {
  blocked: "bloqueado",
  approved: "aprovado",
  denied: "negado",
  expired: "expirou",
};

function Events({ wsId }: { wsId: string }) {
  // Polled: a waiting agent creates requests without any user action here.
  const events = useQuery({
    queryKey: extKeys.guardrailEvents(wsId),
    queryFn: guardrailsApi.events,
    refetchInterval: 4000,
  });
  const decide = useExtMutation(wsId, (input: { id: string; approve: boolean }) =>
    guardrailsApi.decide(input.id, input.approve),
  );
  const all = events.data ?? [];
  const pending = all.filter((e) => e.status === "pending");
  const history = all.filter((e) => e.status !== "pending");

  const summary = (e: GuardrailEvent) => (
    <div className="min-w-0 flex-1">
      <p className="truncate text-body font-medium">{[e.agent_name, e.tool].filter(Boolean).join(" · ")}</p>
      <p className="truncate text-caption text-muted-foreground">{e.reason}</p>
      <pre className="mt-1 max-h-24 overflow-auto rounded-md bg-muted p-2 text-caption whitespace-pre-wrap break-all">{e.detail}</pre>
    </div>
  );

  return (
    <>
      <Section title="Aguardando sua aprovação" description="O agente fica parado até você decidir. Sem resposta em 25 minutos, a ação é negada.">
        {pending.length === 0 && <Empty>Nada esperando por você.</Empty>}
        {pending.map((e) => (
          <div key={e.id} className="flex items-start gap-3 p-3">
            {summary(e)}
            <div className="flex shrink-0 gap-2">
              <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => decide.mutate({ id: e.id, approve: false })}>Negar</Button>
              <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate({ id: e.id, approve: true })}>Aprovar</Button>
            </div>
          </div>
        ))}
      </Section>
      {history.length > 0 && (
        <Section title="Histórico" description="Ações bloqueadas e pedidos já decididos.">
          {history.map((e) => (
            <div key={e.id} className="flex items-start gap-3 p-3">
              {summary(e)}
              <span className="shrink-0 text-caption text-muted-foreground">{STATUS_LABELS[e.status] ?? e.status}</span>
            </div>
          ))}
        </Section>
      )}
    </>
  );
}

/**
 * Content of the "Guardrails" settings tab.
 *
 * @param props.wsId - Current workspace id
 */
export function GuardrailsTab({ wsId }: { wsId: string }) {
  // `undefined` = closed, `null` = creating, a profile = editing it.
  const [editing, setEditing] = useState<Profile | null | undefined>(undefined);
  const [editingPolicy, setEditingPolicy] = useState(false);
  const profiles = useQuery({ queryKey: extKeys.guardrailProfiles(wsId), queryFn: guardrailsApi.profiles });
  const agents = useQuery({ queryKey: extKeys.guardrailAgents(wsId), queryFn: guardrailsApi.agents });
  const policy = useQuery({ queryKey: extKeys.guardrailPolicy(wsId), queryFn: guardrailsApi.policy });
  const save = useExtMutation(wsId, (input: { name: string; rules: Rules; id?: string }) =>
    guardrailsApi.saveProfile({ name: input.name, rules: input.rules }, input.id),
  );
  const savePolicy = useExtMutation(wsId, guardrailsApi.savePolicy);
  const remove = useExtMutation(wsId, guardrailsApi.deleteProfile);
  const assign = useExtMutation(wsId, (input: { agentId: string; profileId: string | null }) =>
    guardrailsApi.setAgentProfile(input.agentId, input.profileId),
  );
  const createPresets = useExtMutation(wsId, async () => {
    for (const preset of PRESETS) await guardrailsApi.saveProfile(preset);
  });

  return (
    <div className="space-y-8">
      <h2 className="text-title-lg font-semibold tracking-tight">Guardrails</h2>
      <Events wsId={wsId} />

      <Section
        title="Perfis"
        description="Conjuntos de limites que você atribui aos agentes."
        action={<Button size="sm" onClick={() => setEditing(null)}><Plus />Novo perfil</Button>}
      >
        {profiles.data?.length === 0 && (
          <div className="flex items-center justify-between gap-4 pr-3">
            <Empty>Nenhum perfil ainda.</Empty>
            <Button size="sm" variant="outline" disabled={createPresets.isPending} onClick={() => createPresets.mutate(undefined)}>
              Criar os 3 perfis prontos
            </Button>
          </div>
        )}
        {profiles.data?.map((profile) => (
          <div key={profile.id} className="flex items-center gap-3 p-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-body font-medium">{profile.name}</p>
              <p className="text-caption text-muted-foreground">{describe(profile.rules)}</p>
            </div>
            <Button size="icon-sm" variant="ghost" aria-label={`Editar ${profile.name}`} onClick={() => setEditing(profile)}><Pencil /></Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Excluir ${profile.name}`} disabled={remove.isPending} onClick={() => remove.mutate(profile.id)}><Trash2 /></Button>
          </div>
        ))}
      </Section>

      <Section title="Perfil por agente" description="Vale a partir da próxima execução. Guardrails funcionam em agentes com runtime Claude Code.">
        {agents.data?.length === 0 && <Empty>Nenhum agente neste workspace.</Empty>}
        {agents.data?.map((agent) => (
          <div key={agent.id} className="flex items-center gap-3 p-3">
            <p className="min-w-0 flex-1 truncate text-body font-medium">{agent.name}</p>
            <NativeSelect
              size="sm"
              aria-label={`Perfil de ${agent.name}`}
              value={agent.profile_id ?? ""}
              disabled={assign.isPending}
              onChange={(e) => assign.mutate({ agentId: agent.id, profileId: e.target.value || null })}
            >
              <NativeSelectOption value="">Sem perfil</NativeSelectOption>
              {profiles.data?.map((p) => (
                <NativeSelectOption key={p.id} value={p.id}>{p.name}</NativeSelectOption>
              ))}
            </NativeSelect>
          </div>
        ))}
      </Section>

      <Section
        title="Política do workspace"
        description="Vale para todos os agentes, por cima dos perfis. A regra mais restritiva sempre vence."
        action={<Button size="sm" variant="outline" disabled={!policy.data} onClick={() => setEditingPolicy(true)}>Editar</Button>}
      >
        <Empty>{policy.data ? describe(policy.data) : "Carregando…"}</Empty>
      </Section>

      {editing !== undefined && (
        <RulesDialog
          title={editing ? "Editar perfil" : "Novo perfil"}
          initialName={editing?.name}
          initialRules={editing?.rules ?? NO_RULES}
          withName
          pending={save.isPending}
          onClose={() => setEditing(undefined)}
          onSave={(name, rules) => save.mutate({ name, rules, id: editing?.id }, { onSuccess: () => setEditing(undefined) })}
        />
      )}
      {editingPolicy && policy.data && (
        <RulesDialog
          title="Política do workspace"
          initialRules={policy.data}
          withName={false}
          pending={savePolicy.isPending}
          onClose={() => setEditingPolicy(false)}
          onSave={(_name, rules) => savePolicy.mutate(rules, { onSuccess: () => setEditingPolicy(false) })}
        />
      )}
    </div>
  );
}
