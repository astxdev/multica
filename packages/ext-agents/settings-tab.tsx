/**
 * @file settings-tab.tsx
 * @description Settings tab for the model catalog, agent models and runtime limits.
 *
 * Responsibility: UI for RF-01, RF-02, RF-04 and RF-06. Copy is pt-BR (RNF-08).
 * Layer: web (fork package)
 */
"use client";

import { useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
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
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import {
  NativeSelect,
  NativeSelectOption,
} from "@multica/ui/components/ui/native-select";
import { Switch } from "@multica/ui/components/ui/switch";
import {
  extApi,
  type AgentBinding,
  type ExtConfig,
  type ExtModel,
  type ExtModelInput,
  type RuntimeLimit,
} from "./api";
import { extKeys } from "./keys";

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : "Erro inesperado";
}

/**
 * Wraps a write against /api/ext: refetches every ext query of the workspace
 * on settle and surfaces failures as a toast.
 *
 * @param wsId - Workspace whose ext cache is invalidated
 * @param fn - The write to perform
 * @returns A TanStack mutation
 */
function useExtMutation<T>(wsId: string, fn: (input: T) => Promise<void>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onError: (error) => toast.error(errorMessage(error)),
    onSettled: () => client.invalidateQueries({ queryKey: extKeys.all(wsId) }),
  });
}

function Section(props: {
  title: string;
  description: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="space-y-3">
      <div className="flex items-end justify-between gap-4">
        <div className="min-w-0">
          <h3 className="text-body font-semibold">{props.title}</h3>
          <p className="mt-1 text-caption text-muted-foreground">{props.description}</p>
        </div>
        {props.action}
      </div>
      <div className="divide-y divide-surface-border rounded-xl border border-surface-border">
        {props.children}
      </div>
    </section>
  );
}

function Empty({ children }: { children: ReactNode }) {
  return <p className="p-4 text-body text-muted-foreground">{children}</p>;
}

const EMPTY_MODEL: ExtModelInput = {
  display_name: "",
  provider: "",
  gateway_id: "",
  tool_calling: true,
  anthropic_format: true,
  context_window: 0,
  cost_input: 0,
  cost_output: 0,
  is_local: false,
};

function ModelDialog(props: {
  wsId: string;
  model: ExtModel | null;
  onClose: () => void;
}) {
  const [form, setForm] = useState<ExtModelInput>(() => {
    if (!props.model) return EMPTY_MODEL;
    const { id: _id, ...rest } = props.model;
    return rest;
  });
  const save = useExtMutation(props.wsId, (input: ExtModelInput) =>
    extApi.saveModel(input, props.model?.id),
  );

  const submit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate(form, { onSuccess: props.onClose });
  };

  const text = (key: "display_name" | "provider" | "gateway_id", label: string, placeholder: string) => (
    <div className="space-y-1.5">
      <Label htmlFor={`ext-model-${key}`}>{label}</Label>
      <Input
        id={`ext-model-${key}`}
        required
        placeholder={placeholder}
        value={form[key]}
        onChange={(e) => setForm({ ...form, [key]: e.target.value })}
      />
    </div>
  );
  const number = (key: "context_window" | "cost_input" | "cost_output", label: string, step: string) => (
    <div className="space-y-1.5">
      <Label htmlFor={`ext-model-${key}`}>{label}</Label>
      <Input
        id={`ext-model-${key}`}
        type="number"
        min={0}
        step={step}
        value={form[key]}
        onChange={(e) => setForm({ ...form, [key]: Number(e.target.value) || 0 })}
      />
    </div>
  );
  const toggle = (key: "tool_calling" | "anthropic_format" | "is_local", label: string) => (
    <div className="flex items-center justify-between gap-4">
      <Label htmlFor={`ext-model-${key}`}>{label}</Label>
      <Switch
        id={`ext-model-${key}`}
        checked={form[key]}
        onCheckedChange={(checked) => setForm({ ...form, [key]: checked })}
      />
    </div>
  );

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent>
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{props.model ? "Editar modelo" : "Novo modelo"}</DialogTitle>
            <DialogDescription>
              O ID no gateway precisa ser igual ao model_name configurado no LiteLLM. As
              chaves dos provedores ficam no LiteLLM, não aqui.
            </DialogDescription>
          </DialogHeader>
          {text("display_name", "Nome de exibição", "Claude Sonnet")}
          {text("provider", "Provedor", "anthropic")}
          {text("gateway_id", "ID no gateway", "claude-sonnet")}
          {number("context_window", "Janela de contexto (tokens)", "1")}
          <div className="grid grid-cols-2 gap-3">
            {number("cost_input", "US$ / 1M entrada", "any")}
            {number("cost_output", "US$ / 1M saída", "any")}
          </div>
          {toggle("tool_calling", "Suporta tool calling")}
          {toggle("anthropic_format", "Exposto no formato Anthropic (/v1/messages)")}
          {toggle("is_local", "Modelo local")}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={props.onClose}>
              Cancelar
            </Button>
            <Button type="submit" disabled={save.isPending}>
              Salvar
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function ModelsSections({ wsId }: { wsId: string }) {
  // `undefined` = dialog closed, `null` = creating, a model = editing it.
  const [editing, setEditing] = useState<ExtModel | null | undefined>(undefined);
  const models = useQuery({ queryKey: extKeys.models(wsId), queryFn: extApi.models });
  const agents = useQuery({ queryKey: extKeys.agents(wsId), queryFn: extApi.agents });
  const remove = useExtMutation(wsId, extApi.deleteModel);
  const bind = useExtMutation(wsId, (input: { agent: AgentBinding; modelId: string | null }) =>
    extApi.setAgentModel(input.agent, input.modelId),
  );

  return (
    <>
      <Section
        title="Catálogo de modelos"
        description="Modelos disponíveis no LiteLLM que os agentes deste workspace podem usar."
        action={
          <Button size="sm" onClick={() => setEditing(null)}>
            <Plus />
            Novo modelo
          </Button>
        }
      >
        {models.data?.length === 0 && <Empty>Nenhum modelo cadastrado.</Empty>}
        {models.data?.map((model) => (
          <div key={model.id} className="flex items-center gap-3 p-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-body font-medium">{model.display_name}</p>
              <p className="truncate text-caption text-muted-foreground">
                {[model.provider, model.gateway_id, model.tool_calling ? "tools" : "sem tools", model.is_local ? "local" : "hospedado"].join(" · ")}
              </p>
            </div>
            <Button size="icon-sm" variant="ghost" aria-label={`Editar ${model.display_name}`} onClick={() => setEditing(model)}>
              <Pencil />
            </Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Excluir ${model.display_name}`} disabled={remove.isPending} onClick={() => remove.mutate(model.id)}>
              <Trash2 />
            </Button>
          </div>
        ))}
      </Section>

      <Section
        title="Modelo por agente"
        description="Vale a partir da próxima execução. Sem modelo escolhido, o agente roda como antes. Por enquanto só agentes Claude Code usam o gateway."
      >
        {agents.data?.length === 0 && <Empty>Nenhum agente neste workspace.</Empty>}
        {agents.data?.map((agent) => {
          const options = (models.data ?? []).filter(
            (m) => agent.compatible_model_ids.includes(m.id) || m.id === agent.model_id,
          );
          return (
            <div key={agent.id} className="flex items-center gap-3 p-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-body font-medium">{agent.name}</p>
                <p className="truncate text-caption text-muted-foreground">
                  {agent.harness || "sem runtime"}
                </p>
              </div>
              <NativeSelect
                size="sm"
                aria-label={`Modelo de ${agent.name}`}
                value={agent.model_id ?? ""}
                disabled={bind.isPending || options.length === 0}
                onChange={(e) => bind.mutate({ agent, modelId: e.target.value || null })}
              >
                <NativeSelectOption value="">
                  {options.length === 0 ? "Nenhum modelo compatível" : "Padrão do agente"}
                </NativeSelectOption>
                {options.map((m) => (
                  <NativeSelectOption key={m.id} value={m.id}>
                    {m.display_name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </div>
          );
        })}
      </Section>

      {editing !== undefined && (
        <ModelDialog wsId={wsId} model={editing} onClose={() => setEditing(undefined)} />
      )}
    </>
  );
}

function RuntimeRow({ wsId, runtime }: { wsId: string; runtime: RuntimeLimit }) {
  const saved = runtime.max_parallel === null ? "" : String(runtime.max_parallel);
  const [draft, setDraft] = useState(saved);
  const save = useExtMutation(wsId, (value: number | null) =>
    extApi.setRuntimeLimit(runtime.id, value),
  );

  const submit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate(draft === "" ? null : Number(draft));
  };

  return (
    <form onSubmit={submit} className="flex items-center gap-3 p-3">
      <p className="min-w-0 flex-1 truncate text-body font-medium">{runtime.name}</p>
      <Input
        type="number"
        min={1}
        max={1000}
        step={1}
        className="w-28"
        placeholder="Sem limite"
        aria-label={`Execuções paralelas em ${runtime.name}`}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
      />
      <Button type="submit" size="sm" variant="outline" disabled={save.isPending || draft === saved}>
        Salvar
      </Button>
    </form>
  );
}

function RuntimeSection({ wsId }: { wsId: string }) {
  const runtimes = useQuery({ queryKey: extKeys.runtimes(wsId), queryFn: extApi.runtimes });
  return (
    <Section
      title="Execuções paralelas por runtime"
      description="O excedente espera na fila, sem erro. Deixe em branco para não limitar."
    >
      {runtimes.data?.length === 0 && <Empty>Nenhum runtime conectado.</Empty>}
      {runtimes.data?.map((runtime) => (
        <RuntimeRow key={runtime.id} wsId={wsId} runtime={runtime} />
      ))}
    </Section>
  );
}

/**
 * Content of the "Modelos e limites" settings tab. Each block is shown only
 * when its server-side feature flag is on.
 *
 * @param props.wsId - Current workspace id
 * @param props.config - Flags returned by GET /api/ext/config
 */
export function ExtSettingsTab({ wsId, config }: { wsId: string; config: ExtConfig }) {
  return (
    <div className="space-y-8">
      <h2 className="text-title-lg font-semibold tracking-tight">Modelos e limites</h2>
      {config.model_gateway === true && <ModelsSections wsId={wsId} />}
      {config.runtime_limits === true && <RuntimeSection wsId={wsId} />}
    </div>
  );
}
