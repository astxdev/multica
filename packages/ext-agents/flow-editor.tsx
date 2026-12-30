/**
 * @file flow-editor.tsx
 * @description Full-screen visual editor for one flow (RF-24, RF-27, RF-30).
 *
 * Responsibility: canvas layout, node forms, publishing, triggers and runs.
 * Copy is pt-BR (RNF-08).
 * Layer: web (fork package)
 */
"use client";

import "@xyflow/react/dist/style.css";
import { useCallback, useMemo, useState, type CSSProperties, type DragEvent } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import {
  Background,
  Controls,
  MarkerType,
  ReactFlow,
  ReactFlowProvider,
  addEdge,
  useEdgesState,
  useNodesState,
  useReactFlow,
  type Edge,
  type OnConnect,
} from "@xyflow/react";
import { PanelRightClose, PanelRightOpen, Play, X } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@multica/ui/components/ui/tabs";
import { NativeSelect, NativeSelectOption } from "@multica/ui/components/ui/native-select";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  contractWarnings,
  flowsApi,
  remapCaseEdges,
  renameInNode,
  toNodeId,
  type FlowAgent,
  type FlowDetail,
  type FlowGraph,
  type FlowNode,
  type FlowRunDetail,
} from "./flows-api";
import { extKeys } from "./keys";
import { credentialsApi, type FlowCredential } from "./credentials-api";
import { useExtMutation } from "./shared";
import { socialApi, type SocialConnection } from "./social-api";
import { availableVariables, referenceProblems, type FlowSamples, type FlowVariable } from "./flow-variables";
import { VariableField } from "./variable-field";
import { IterationList, STATUS_LABELS } from "./flow-iterations";
import { FlowNotifications } from "./flow-notifications";
import { ApprovalButtons, NodeTestDetails, StartTestDialog, TestBar } from "./flow-test-run";
import { DRAG_TYPE, GROUP_TONE, nodeKind } from "./flow-catalog";
import { CAN_FAIL, RunStatusContext, StepNodeView, TestRunContext, type StepNode, type TestControls } from "./flow-node";
import { FlowPalette } from "./flow-palette";
import { NodeRunButtons, RerunDialog, RunControlsContext, type RunControls } from "./flow-run-controls";

const SOCIAL_NODE_HELP =
  'Cada sub-issue não cancelada do passo vira um post. Com a aprovação do cliente ligada, cada post é agendado assim que o cliente aprova, sem esperar os outros, e mudanças feitas depois disso não chegam à fila. A descrição de cada uma precisa ter um bloco ```json com "legenda" e "publicar_em" (ex.: 2026-12-22T09:00:00-03:00); as imagens são as anexadas à issue. "plataformas" é opcional (["facebook", "instagram"]). No teste passo a passo nada é publicado.';

const nodeTypes = { step: StepNodeView };

const EDGE_OPTIONS = { type: "default", markerEnd: { type: MarkerType.ArrowClosed } };

/** Keeps a small flow from being blown up when framed. */
const FIT_VIEW = { maxZoom: 1, padding: 0.2 };

/** Points React Flow's own colors at the app theme, so dark mode matches. */
const CANVAS_THEME: CSSProperties & Record<`--${string}`, string> = {
  "--xy-background-color": "var(--background)",
  "--xy-controls-button-background-color": "var(--popover)",
  "--xy-controls-button-background-color-hover": "var(--muted)",
  "--xy-controls-button-color": "var(--foreground)",
  "--xy-controls-button-border-color": "var(--border)",
};

const toNodes = (graph: FlowGraph): StepNode[] =>
  graph.nodes.map((step) => ({ id: step.id, type: "step", position: step.position, data: { step } }));

const toEdges = (graph: FlowGraph): Edge[] =>
  graph.edges.map((e) => ({
    id: `${e.source}:${e.handle ?? ""}:${e.target}`,
    source: e.source,
    target: e.target,
    sourceHandle: e.handle || null,
  }));

const FIELD = "block space-y-1";
const LABEL = "text-caption text-muted-foreground";

/** Editable node id; commits on Enter, on blur or through the button. */
function NodeNameField(props: { id: string; onRename: (to: string) => boolean }) {
  const [value, setValue] = useState(props.id);
  const commit = () => {
    const to = toNodeId(value);
    if (to === props.id || !props.onRename(to)) setValue(props.id);
  };
  return (
    <form
      className={FIELD}
      onSubmit={(e) => {
        e.preventDefault();
        commit();
      }}
    >
      <label className={FIELD}>
        <span className={LABEL}>Nome do nó</span>
        <Input value={value} maxLength={64} onChange={(e) => setValue(e.target.value)} onBlur={commit} />
      </label>
      {value !== props.id && <Button size="sm" type="submit" variant="outline">Renomear</Button>}
      <span className={`block ${LABEL}`}>
        Letras minúsculas, números, _ e -. As referências a este nó são atualizadas junto.
      </span>
    </form>
  );
}

function NodePanel(props: {
  step: FlowNode;
  agents: FlowAgent[];
  connections: SocialConnection[];
  credentials: FlowCredential[];
  /** Published flows that can be called, this one excluded. */
  callable: { id: string; name: string }[];
  graph: FlowGraph;
  variables: FlowVariable[];
  onRename: (to: string) => boolean;
  onChange: (patch: Partial<FlowNode>) => void;
  onDelete: () => void;
}) {
  const { step, onChange } = props;
  const promptLabel =
    step.type === "agent" ? "Instrução para o agente"
    : step.type === "approval" ? "O que a pessoa vai aprovar"
    : step.type === "comment_children" ? "Comentário (a menção ao agente é adicionada sozinha)"
    : "Resultado do fluxo";
  return (
    <div className="space-y-4">
      <NodeNameField id={step.id} onRename={props.onRename} />
      {step.type === "comment_children" && (
        <label className={FIELD}>
          <span className={LABEL}>Passo que cria as sub-issues</span>
          <NativeSelect size="sm" value={step.field ?? ""} onChange={(e) => onChange({ field: e.target.value })}>
            <NativeSelectOption value="">Escolha um passo de agente</NativeSelectOption>
            {props.graph.nodes.filter((n) => n.type === "agent").map((n) => (
              <NativeSelectOption key={n.id} value={n.id}>{n.id}</NativeSelectOption>
            ))}
          </NativeSelect>
          <span className="text-caption text-muted-foreground">
            O fluxo espera todas as sub-issues desse passo terminarem e então comenta em cada uma. O prompt do agente precisa mandar criar cada item como sub-issue da própria issue.
          </span>
        </label>
      )}
      {step.type === "send_approval" && (
        <>
          <label className={FIELD}>
            <span className={LABEL}>Passo que cria os posts</span>
            <NativeSelect size="sm" value={step.field ?? ""} onChange={(e) => onChange({ field: e.target.value })}>
              <NativeSelectOption value="">Escolha um passo de agente</NativeSelectOption>
              {props.graph.nodes.filter((n) => n.type === "agent").map((n) => (
                <NativeSelectOption key={n.id} value={n.id}>{n.id}</NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
          <label className={FIELD}>
            <span className={LABEL}>Esperar por outros posts (minutos)</span>
            <Input type="number" min={0} max={1440} placeholder="30" value={step.value ?? ""} onChange={(e) => onChange({ value: e.target.value })} />
          </label>
          <p className="text-caption text-muted-foreground">
            Manda ao contato do projeto um link só, pelo WhatsApp, com os posts deste passo e os outros do mesmo projeto que estão em revisão externa e ainda não foram enviados. Envia de segunda a sexta, das 9h às 18h. Em teste, nada é enviado.
          </p>
        </>
      )}
      {step.type === "publish_social" && (
        <>
          <label className={FIELD}>
            <span className={LABEL}>Passo que cria os posts</span>
            <NativeSelect size="sm" value={step.field ?? ""} onChange={(e) => onChange({ field: e.target.value })}>
              <NativeSelectOption value="">Escolha um passo de agente</NativeSelectOption>
              {props.graph.nodes.filter((n) => n.type === "agent").map((n) => (
                <NativeSelectOption key={n.id} value={n.id}>{n.id}</NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
          <label className={FIELD}>
            <span className={LABEL}>Conexão (cliente)</span>
            <NativeSelect size="sm" value={step.value ?? ""} onChange={(e) => onChange({ value: e.target.value })}>
              <NativeSelectOption value="">Escolha uma conexão</NativeSelectOption>
              {props.connections.map((c) => (
                <NativeSelectOption key={c.id} value={c.id}>{c.name}</NativeSelectOption>
              ))}
            </NativeSelect>
            {props.connections.length === 0 && (
              <span className="text-caption text-warning">Nenhuma conexão ainda: crie uma em Configurações → Redes sociais.</span>
            )}
          </label>
          <p className="text-caption text-muted-foreground">
            {SOCIAL_NODE_HELP}
          </p>
        </>
      )}
      {(step.type === "agent" || step.type === "comment_children") && (
        <label className={FIELD}>
          <span className={LABEL}>{step.type === "agent" ? "Agente" : "Agente a mencionar"}</span>
          <NativeSelect size="sm" value={step.agent_id ?? ""} onChange={(e) => onChange({ agent_id: e.target.value })}>
            <NativeSelectOption value="">Escolha um agente</NativeSelectOption>
            {props.agents.map((a) => (
              <NativeSelectOption key={a.id} value={a.id}>{a.name}</NativeSelectOption>
            ))}
          </NativeSelect>
        </label>
      )}
      {(step.type === "agent" || step.type === "approval" || step.type === "output" || step.type === "comment_children") && (
        <VariableField
          label={promptLabel}
          mode="template"
          value={step.prompt ?? ""}
          onChange={(prompt) => onChange({ prompt })}
          variables={props.variables}
          problems={referenceProblems(step.prompt ?? "", "template", props.graph, step.id)}
          hint="Digite {{ para escolher um dado do gatilho ou a saída de um nó anterior."
        />
      )}
      {step.type === "condition" && (
        <>
          <VariableField
            label="Campo"
            mode="path"
            value={step.field ?? ""}
            placeholder="nos.resumo.saida.palavras"
            onChange={(field) => onChange({ field })}
            variables={props.variables}
            problems={referenceProblems(step.field ?? "", "path", props.graph, step.id)}
          />
          <label className={FIELD}>
            <span className={LABEL}>Operador</span>
            <NativeSelect size="sm" value={step.operator ?? ""} onChange={(e) => onChange({ operator: e.target.value })}>
              <NativeSelectOption value="">Escolha</NativeSelectOption>
              <NativeSelectOption value="equals">é igual a</NativeSelectOption>
              <NativeSelectOption value="not_equals">é diferente de</NativeSelectOption>
              <NativeSelectOption value="contains">contém</NativeSelectOption>
              <NativeSelectOption value="greater_than">é maior que</NativeSelectOption>
              <NativeSelectOption value="less_than">é menor que</NativeSelectOption>
              <NativeSelectOption value="exists">existe</NativeSelectOption>
            </NativeSelect>
          </label>
          {step.operator !== "exists" && (
            <label className={FIELD}>
              <span className={LABEL}>Valor</span>
              <Input value={step.value ?? ""} onChange={(e) => onChange({ value: e.target.value })} />
            </label>
          )}
        </>
      )}
      {step.type === "join" && (
        <p className="text-caption text-muted-foreground">
          Espera todos os ramos ligados a ele e reúne as saídas. Use nos.{step.id}.saida.nome_do_no para ler a de cada um.
        </p>
      )}
      {step.type === "switch" && (
        <>
          <VariableField
            label="Campo"
            mode="path"
            value={step.field ?? ""}
            placeholder="nos.triagem.saida.tipo"
            onChange={(field) => onChange({ field })}
            variables={props.variables}
            problems={referenceProblems(step.field ?? "", "path", props.graph, step.id)}
          />
          <label className={FIELD}>
            <span className={LABEL}>Casos (um por linha, até 10)</span>
            <Textarea rows={5} value={step.value ?? ""} onChange={(e) => onChange({ value: e.target.value })} />
            <span className="block text-caption text-muted-foreground">
              Cada caso vira uma saída. O fluxo segue pela que for igual ao campo, ou por “nenhum dos casos”.
            </span>
          </label>
        </>
      )}
      {step.type === "set" && (
        <VariableField
          label="Dados (JSON)"
          mode="template"
          value={step.prompt ?? ""}
          onChange={(prompt) => onChange({ prompt })}
          variables={props.variables}
          problems={referenceProblems(step.prompt ?? "", "template", props.graph, step.id)}
          hint={'Ex.: {"nome": "{{entrada.nome}}"}. Deixe a variável entre aspas; se o texto for só ela, o tipo (número, lista) é mantido.'}
        />
      )}
      {step.type === "wait" && (
        <div className="flex items-end gap-2">
          <label className={FIELD}>
            <span className={LABEL}>Esperar</span>
            <Input type="number" min={1} value={step.value ?? ""} onChange={(e) => onChange({ value: e.target.value })} />
          </label>
          <NativeSelect size="sm" aria-label="Unidade" value={step.operator ?? ""} onChange={(e) => onChange({ operator: e.target.value })}>
            <NativeSelectOption value="">escolha</NativeSelectOption>
            <NativeSelectOption value="minutes">minutos</NativeSelectOption>
            <NativeSelectOption value="hours">horas</NativeSelectOption>
            <NativeSelectOption value="days">dias</NativeSelectOption>
          </NativeSelect>
        </div>
      )}
      {step.type === "http" && (
        <>
          <label className={FIELD}>
            <span className={LABEL}>Método</span>
            <NativeSelect size="sm" value={step.operator || "GET"} onChange={(e) => onChange({ operator: e.target.value })}>
              {["GET", "POST", "PUT", "PATCH", "DELETE"].map((method) => (
                <NativeSelectOption key={method} value={method}>{method}</NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
          <VariableField
            label="Endereço (URL)"
            mode="template"
            value={step.value ?? ""}
            onChange={(value) => onChange({ value })}
            variables={props.variables}
            problems={referenceProblems(step.value ?? "", "template", props.graph, step.id)}
          />
          <VariableField
            label="Cabeçalhos (um por linha, Nome: valor)"
            mode="template"
            value={step.headers ?? ""}
            onChange={(headers) => onChange({ headers })}
            variables={props.variables}
            problems={referenceProblems(step.headers ?? "", "template", props.graph, step.id)}
          />
          <VariableField
            label="Corpo"
            mode="template"
            value={step.prompt ?? ""}
            onChange={(prompt) => onChange({ prompt })}
            variables={props.variables}
            problems={referenceProblems(step.prompt ?? "", "template", props.graph, step.id)}
            hint={'Em JSON, deixe cada variável entre aspas: {"nome": "{{entrada.nome}}"}.'}
          />
          <label className={FIELD}>
            <span className={LABEL}>Credencial</span>
            <NativeSelect size="sm" value={step.field ?? ""} onChange={(e) => onChange({ field: e.target.value })}>
              <NativeSelectOption value="">Nenhuma</NativeSelectOption>
              {props.credentials.map((c) => (
                <NativeSelectOption key={c.id} value={c.id}>{c.name} ({c.host})</NativeSelectOption>
              ))}
            </NativeSelect>
            <span className="block text-caption text-muted-foreground">
              Cadastre na página Fluxos, no menu lateral. Não cole tokens nos cabeçalhos: eles ficam salvos no fluxo, visíveis a quem o edita.
            </span>
          </label>
          <p className="text-caption text-muted-foreground">
            A saída tem status, corpo e tipo. Uma resposta fora de 2xx faz o nó falhar. Endereços da rede interna são recusados. Não guarde segredos no endereço nem no corpo: eles ficam no histórico das execuções.
          </p>
        </>
      )}
      {step.type === "code" && (
        <label className={FIELD}>
          <span className={LABEL}>Código</span>
          <Textarea
            rows={14}
            className="font-mono text-caption"
            spellCheck={false}
            placeholder={"return { total: entrada.valores.length };"}
            value={step.prompt ?? ""}
            onChange={(e) => onChange({ prompt: e.target.value })}
          />
          <span className="block text-caption text-muted-foreground">
            O que o código devolver com return é a saída do nó. Ele recebe entrada, nos (ex.: nos.busca.saida) e, dentro de um loop, item e indice. Não tem acesso a rede nem a arquivos; limite de 3 segundos e 128 MB.
          </span>
        </label>
      )}
      {step.type === "loop" && (
        <>
          <VariableField
            label="Lista a percorrer"
            mode="path"
            value={step.field ?? ""}
            placeholder="nos.busca.saida.itens"
            onChange={(field) => onChange({ field })}
            variables={props.variables}
            problems={referenceProblems(step.field ?? "", "path", props.graph, step.id)}
          />
          <label className={FIELD}>
            <span className={LABEL}>Execução</span>
            <NativeSelect size="sm" value={step.operator ?? ""} onChange={(e) => onChange({ operator: e.target.value })}>
              <NativeSelectOption value="">um item de cada vez</NativeSelectOption>
              <NativeSelectOption value="parallel">todos ao mesmo tempo</NativeSelectOption>
            </NativeSelect>
          </label>
          <label className={FIELD}>
            <span className={LABEL}>Limite de itens (até 100)</span>
            <Input type="number" min={1} max={100} placeholder="20" value={step.value ?? ""} onChange={(e) => onChange({ value: e.target.value })} />
          </label>
          <p className="text-caption text-muted-foreground">
            O que estiver ligado à saída “item” roda uma vez para cada item, lendo {"{{item}}"}. Depois de todos, o fluxo segue pela saída “depois”. Cada agente dentro do loop cria uma issue por item.
          </p>
        </>
      )}
      {step.type === "subflow" && (
        <>
          <label className={FIELD}>
            <span className={LABEL}>Fluxo (usa a versão publicada)</span>
            <NativeSelect size="sm" value={step.field ?? ""} onChange={(e) => onChange({ field: e.target.value })}>
              <NativeSelectOption value="">Escolha um fluxo publicado</NativeSelectOption>
              {props.callable.map((f) => (
                <NativeSelectOption key={f.id} value={f.id}>{f.name}</NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
          <VariableField
            label="Entrada (JSON)"
            mode="template"
            value={step.prompt ?? ""}
            onChange={(prompt) => onChange({ prompt })}
            variables={props.variables}
            problems={referenceProblems(step.prompt ?? "", "template", props.graph, step.id)}
            hint={'Vazio repassa a entrada deste fluxo. Ex.: {"nome": "{{entrada.nome}}"}'}
          />
          <p className="text-caption text-muted-foreground">
            O fluxo espera o outro terminar e usa o resultado dele. São no máximo 3 níveis de fluxos dentro de fluxos.
          </p>
        </>
      )}
      {CAN_FAIL.has(step.type) && (
        <>
          <label className={FIELD}>
            <span className={LABEL}>Novas tentativas se falhar</span>
            <NativeSelect size="sm" value={step.retries ?? ""} onChange={(e) => onChange({ retries: e.target.value })}>
              <NativeSelectOption value="">nenhuma</NativeSelectOption>
              {["1", "2", "3"].map((n) => (
                <NativeSelectOption key={n} value={n}>{n}</NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
          <p className="text-caption text-muted-foreground">
            Cada nova tentativa repete a ação (um agente cria outra issue; uma requisição é enviada de novo). Ligue a saída “erro” para o fluxo continuar quando todas falharem, lendo {`{{nos.${step.id}.saida.erro}}`}.
          </p>
        </>
      )}
      {step.type !== "trigger" && (
        <Button size="sm" variant="outline" onClick={props.onDelete}>Remover nó</Button>
      )}
    </div>
  );
}

function RunPanel(props: { wsId: string; run: FlowRunDetail; triggerId: string | undefined }) {
  const { run } = props;
  const decide = useExtMutation(props.wsId, (input: { approve: boolean; nodeId: string; runId: string }) =>
    flowsApi.decide(input.runId, input.approve, input.nodeId),
  );
  const retry = useExtMutation(props.wsId, () => flowsApi.retry(run.id));
  const cancel = useExtMutation(props.wsId, () => flowsApi.cancel(run.id));
  const show = (value: unknown) => (typeof value === "string" ? value : JSON.stringify(value, null, 2));
  return (
    <div className="space-y-3">
      <p className="text-body font-medium">{STATUS_LABELS[run.status] ?? run.status}</p>
      {run.error && <p className="text-caption break-words text-destructive">{run.error}</p>}
      <div className="flex flex-wrap gap-2">
        <ApprovalButtons run={run} busy={decide.isPending} onDecide={(approve, nodeId, runId) => decide.mutate({ approve, nodeId, runId })} />
        {run.status === "failed" && (
          <Button size="sm" title="Usa a versão publicada do fluxo" disabled={retry.isPending} onClick={() => retry.mutate(undefined)}>Tentar de novo</Button>
        )}
        {(run.status === "running" || run.status === "waiting_approval") && (
          <Button size="sm" variant="outline" disabled={cancel.isPending} onClick={() => cancel.mutate(undefined)}>Cancelar</Button>
        )}
      </div>
      {run.nodes.map((node) => (
        <details key={node.node_id} className="rounded-lg border border-surface-border p-2" open={node.status !== "completed" && node.status !== "skipped"}>
          <summary className="cursor-pointer text-caption">
            {node.node_id} · {STATUS_LABELS[node.status] ?? node.status}
            {node.cost_usd !== null && ` · US$ ${node.cost_usd.toFixed(2)}`}
          </summary>
          <div className="mt-2 space-y-2 text-caption break-words whitespace-pre-wrap">
            {node.models && <p className="text-muted-foreground">{node.models} · {node.input_tokens} entrada / {node.output_tokens} saída</p>}
            {node.input != null && <p><span className="text-muted-foreground">Entrada: </span>{show(node.input)}</p>}
            {node.output != null && <p><span className="text-muted-foreground">Saída: </span>{show(node.output)}</p>}
            {node.error && <p className="text-destructive">{node.error}</p>}
            <IterationList wsId={props.wsId} items={node.iterations} />
          </div>
          <NodeRunButtons nodeId={node.node_id} isTrigger={node.node_id === props.triggerId} />
        </details>
      ))}
    </div>
  );
}

function TriggersPanel(props: {
  wsId: string;
  detail: FlowDetail;
  input: string;
  onInputChange: (value: string) => void;
  onStarted: (runId: string) => void;
}) {
  const { flow } = props.detail;
  const [cron, setCron] = useState(flow.service?.cron ?? "");
  const [active, setActive] = useState(flow.service?.active ?? true);
  const { input, onInputChange: setInput } = props;
  const [webhookUrl, setWebhookUrl] = useState("");
  const save = useExtMutation(props.wsId, () =>
    flowsApi.service(flow.id, { active, cron, timezone: flow.service?.timezone || "America/Sao_Paulo" }),
  );
  const start = useExtMutation(props.wsId, async (value: unknown) => {
    const id = await flowsApi.start(flow.id, value);
    toast.success("Execução iniciada");
    props.onStarted(id);
  });
  const webhook = useExtMutation(props.wsId, async () => {
    setWebhookUrl(window.location.origin + (await flowsApi.webhook(flow.id)));
  });
  // The input is shown before publishing too: step-by-step tests run on the draft.
  const inputField = (
    <label className={FIELD}>
      <span className={LABEL}>Entrada (JSON)</span>
      <Textarea rows={3} className="font-mono" value={input} onChange={(e) => setInput(e.target.value)} />
    </label>
  );
  if (!flow.service) {
    return (
      <div className="space-y-4">
        {inputField}
        <p className={LABEL}>Use esta entrada em “Testar passo a passo”. Publique o fluxo para liberar os gatilhos.</p>
      </div>
    );
  }
  const run = () => {
    try {
      start.mutate(JSON.parse(input));
    } catch {
      toast.error("A entrada não é um JSON válido");
    }
  };
  return (
    <div className="space-y-4">
      {inputField}
      <Button size="sm" disabled={start.isPending} onClick={run}>Rodar agora</Button>
      <label className={FIELD}>
        <span className={LABEL}>Agenda (cron, vazio = sem agenda)</span>
        <Input value={cron} placeholder="0 8 * * 1-5" onChange={(e) => setCron(e.target.value)} />
      </label>
      <label className="flex items-center gap-2 text-caption">
        <input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} />
        Serviço ativo
      </label>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" disabled={save.isPending} onClick={() => save.mutate(undefined, { onSuccess: () => toast.success("Gatilhos salvos") })}>Salvar gatilhos</Button>
        <Button size="sm" variant="outline" disabled={webhook.isPending} onClick={() => webhook.mutate(undefined)}>
          {flow.service.has_webhook ? "Gerar nova URL de webhook" : "Criar webhook"}
        </Button>
      </div>
      {webhookUrl && (
        <div className="space-y-1">
          <p className={LABEL}>Copie agora: a URL não será mostrada de novo.</p>
          <code className="block text-caption break-all select-all">{webhookUrl}</code>
        </div>
      )}
    </div>
  );
}

/** Icon, kind and close button above the form of the selected node. */
function NodeHeader(props: { type: string; onClose: () => void }) {
  const { icon: Icon, label, group, hint } = nodeKind(props.type);
  return (
    <div className="flex items-center gap-3">
      <span className={`flex size-10 shrink-0 items-center justify-center rounded-xl ${GROUP_TONE[group]}`}>
        <Icon className="size-5" />
      </span>
      <div className="min-w-0 flex-1">
        <p className="truncate text-body font-semibold">{label}</p>
        <p className={LABEL}>{hint}</p>
      </div>
      <Button size="icon-sm" variant="ghost" aria-label="Fechar nó" onClick={props.onClose}><X /></Button>
    </div>
  );
}

function Canvas(props: { wsId: string; detail: FlowDetail; onClose: () => void }) {
  const { wsId, detail } = props;
  const { flow, agents } = detail;
  const [name, setName] = useState(flow.name);
  const [nodes, setNodes, onNodesChange] = useNodesState<StepNode>(toNodes(flow.draft));
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>(toEdges(flow.draft));
  const [runId, setRunId] = useState("");
  // Lives here and not in TriggersPanel: it also feeds the {{entrada.*}} suggestions.
  const [testInput, setTestInput] = useState("{}");

  const graph = useMemo<FlowGraph>(
    () => ({
      nodes: nodes.map((n) => ({ ...n.data.step, position: n.position })),
      edges: edges.map((e) => ({ source: e.source, target: e.target, handle: e.sourceHandle ?? undefined })),
    }),
    [nodes, edges],
  );
  const warnings = useMemo(() => contractWarnings(graph, agents), [graph, agents]);
  const connections = useQuery({ queryKey: extKeys.socialConnections(wsId), queryFn: socialApi.connections });
  const credentials = useQuery({ queryKey: extKeys.flowCredentials(wsId), queryFn: credentialsApi.list });
  const flows = useQuery({ queryKey: extKeys.flows(wsId), queryFn: flowsApi.list });
  const selected = nodes.find((n) => n.selected);

  const onConnect: OnConnect = useCallback((c) => setEdges((all) => addEdge(c, all)), [setEdges]);

  const { screenToFlowPosition } = useReactFlow();
  const [paletteOpen, setPaletteOpen] = useState(true);
  const [panelOpen, setPanelOpen] = useState(true);
  const [tab, setTab] = useState("triggers");
  const [canvas, setCanvas] = useState<HTMLDivElement | null>(null);
  const deselect = () => setNodes((all) => all.map((n) => (n.selected ? { ...n, selected: false } : n)));
  // Without a point (a click on the palette) the node goes to the middle of
  // what is on screen, stepping aside from nodes already there.
  const addNode = (type: string, at?: { x: number; y: number }) => {
    let i = nodes.length;
    while (nodes.some((n) => n.id === `${type}_${i}`)) i += 1;
    const box = canvas?.getBoundingClientRect();
    const position = screenToFlowPosition(at ?? { x: (box?.x ?? 0) + (box?.width ?? 0) / 2, y: (box?.y ?? 0) + (box?.height ?? 0) / 2 });
    while (!at && nodes.some((n) => Math.abs(n.position.x - position.x) < 120 && Math.abs(n.position.y - position.y) < 140)) {
      position.x += 160;
    }
    const step: FlowNode = { id: `${type}_${i}`, type, position };
    setNodes((all) => [...all.map((n) => ({ ...n, selected: false })), { id: step.id, type: "step", position, data: { step }, selected: true }]);
    setPanelOpen(true);
  };
  const onDrop = (e: DragEvent) => {
    const type = e.dataTransfer.getData(DRAG_TYPE);
    if (!type) return;
    e.preventDefault();
    // The pointer holds the middle of the 112x130 node, not its corner.
    addNode(type, { x: e.clientX - 56, y: e.clientY - 48 });
  };
  const patchNode = (id: string, patch: Partial<FlowNode>) => {
    const step = nodes.find((n) => n.id === id)?.data.step;
    if (step?.type === "switch" && patch.value !== undefined) {
      const after = patch.value;
      setEdges((all) =>
        remapCaseEdges(all, id, step.value ?? "", after).map((e) => ({ ...e, id: `${e.source}:${e.sourceHandle ?? ""}:${e.target}` })),
      );
    }
    setNodes((all) => all.map((n) => (n.id === id ? { ...n, data: { step: { ...n.data.step, ...patch } } } : n)));
  };
  // The id is also the node's visible name, so a rename has to carry over to
  // edges and to the references other nodes hold. Returns false when rejected.
  const renameNode = (from: string, to: string): boolean => {
    if (!to) {
      toast.error("O nome do nó não pode ficar vazio");
      return false;
    }
    if (nodes.some((n) => n.id === to)) {
      toast.error(`Já existe um nó chamado "${to}"`);
      return false;
    }
    const joins = new Set(nodes.filter((n) => n.data.step.type === "join").map((n) => n.id));
    setNodes((all) =>
      all.map((n) => {
        const step = renameInNode(n.data.step, from, to, joins);
        return { ...n, id: step.id, data: { step } };
      }),
    );
    setEdges((all) =>
      all.map((e) => {
        if (e.source !== from && e.target !== from) return e;
        const source = e.source === from ? to : e.source;
        const target = e.target === from ? to : e.target;
        return { ...e, id: `${source}:${e.sourceHandle ?? ""}:${target}`, source, target };
      }),
    );
    return true;
  };
  const deleteNode = (id: string) => {
    setNodes((all) => all.filter((n) => n.id !== id));
    setEdges((all) => all.filter((e) => e.source !== id && e.target !== id));
  };

  const save = useExtMutation(wsId, () => flowsApi.save(flow.id, name, graph));
  const publish = useExtMutation(wsId, async () => {
    await flowsApi.save(flow.id, name, graph);
    await flowsApi.publish(flow.id);
  });

  const runs = useQuery({
    queryKey: extKeys.flowRuns(wsId, flow.id),
    queryFn: () => flowsApi.runs(flow.id),
    refetchInterval: 5000,
  });
  const run = useQuery({
    queryKey: extKeys.flowRun(wsId, runId),
    queryFn: () => flowsApi.run(runId),
    enabled: runId !== "",
    refetchInterval: 1500,
  });
  // The latest runs provide real field names and values for the autocomplete.
  // Several, because the newest one may have failed early or taken another branch.
  const recentRuns = useQueries({
    queries: (runs.data ?? []).slice(0, 5).map((r) => ({
      queryKey: extKeys.flowRun(wsId, r.id),
      queryFn: () => flowsApi.run(r.id),
    })),
  });
  const samples: FlowSamples = { entrada: [], outputs: {} };
  try {
    samples.entrada.push(JSON.parse(testInput));
  } catch {
    // Still being typed; suggestions fall back to past runs.
  }
  const triggerId = nodes.find((n) => n.data.step.type === "trigger")?.id;
  for (const query of recentRuns) {
    for (const record of query.data?.nodes ?? []) {
      if (record.status !== "completed" || record.output == null) continue;
      if (record.node_id === triggerId) samples.entrada.push(record.output);
      else (samples.outputs[record.node_id] ??= []).push(record.output);
    }
  }
  const [confirmTest, setConfirmTest] = useState(false);
  const startTest = useExtMutation(wsId, async (input: unknown) => {
    setRunId(await flowsApi.startTest(flow.id, input, graph));
    setConfirmTest(false);
    // Deselect, so the side panel shows the run instead of a node form.
    deselect();
    setTab("runs");
  });
  const beginTest = () => {
    let input: unknown;
    try {
      input = JSON.parse(testInput);
    } catch {
      toast.error("A entrada não é um JSON válido");
      return;
    }
    startTest.mutate(input);
  };
  const stepTest = useExtMutation(wsId, (untilEnd: boolean) => flowsApi.stepTest(runId, graph, untilEnd));
  const rerunTest = useExtMutation(wsId, (nodeId: string) => flowsApi.rerunTest(runId, graph, nodeId));
  const decideTest = useExtMutation(wsId, (input: { approve: boolean; nodeId: string; runId: string }) =>
    flowsApi.decide(input.runId, input.approve, input.nodeId),
  );
  const cancelTest = useExtMutation(wsId, () => flowsApi.cancel(runId));
  const testRun = run.data?.trigger === "test" ? run.data : null;
  const testBusy = stepTest.isPending || rerunTest.isPending || decideTest.isPending || cancelTest.isPending;
  const testControls: TestControls | null = testRun
    ? { run: testRun, busy: testBusy, step: () => stepTest.mutate(false), rerun: (id) => rerunTest.mutate(id) }
    : null;
  const stopNode = useExtMutation(wsId, (nodeId: string) => flowsApi.stopNode(runId, nodeId));
  const rerunNode = useExtMutation(wsId, async (nodeId: string) => {
    await flowsApi.retry(runId, nodeId);
    setRerunId("");
  });
  const [rerunId, setRerunId] = useState("");
  const runControls: RunControls | null = run.data
    ? { run: run.data, busy: stopNode.isPending || rerunNode.isPending, stop: (id) => stopNode.mutate(id), rerun: setRerunId }
    : null;
  const selectedRecord = selected ? run.data?.nodes.find((n) => n.node_id === selected.id) : undefined;
  const statuses = useMemo(
    () => Object.fromEntries((run.data?.nodes ?? []).map((n) => [n.node_id, n.status])),
    [run.data],
  );

  return (
    <RunControlsContext.Provider value={runControls}>
    <div className="fixed inset-0 z-50 flex flex-col bg-background">
      <header className="flex flex-wrap items-center gap-2 border-b border-surface-border p-3">
        <Button size="sm" variant="outline" onClick={props.onClose}>Voltar</Button>
        <Input className="w-64" aria-label="Nome do fluxo" value={name} onChange={(e) => setName(e.target.value)} />
        <span className={LABEL}>{flow.service ? `Publicado: v${flow.service.version}` : "Nunca publicado"}</span>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Button size="sm" variant="outline" disabled={save.isPending} onClick={() => save.mutate(undefined, { onSuccess: () => toast.success("Rascunho salvo") })}>Salvar rascunho</Button>
          <Button size="sm" variant="outline" onClick={() => setConfirmTest(true)}><Play />Testar passo a passo</Button>
          <Button size="sm" disabled={publish.isPending} onClick={() => publish.mutate(undefined, { onSuccess: () => toast.success("Fluxo publicado") })}>Publicar</Button>
          <Button size="icon-sm" variant="ghost" aria-label={panelOpen ? "Fechar painel" : "Abrir painel"} aria-expanded={panelOpen} onClick={() => setPanelOpen(!panelOpen)}>
            {panelOpen ? <PanelRightClose /> : <PanelRightOpen />}
          </Button>
        </div>
      </header>
      <div className="flex min-h-0 flex-1">
        <FlowPalette open={paletteOpen} onToggle={() => setPaletteOpen(!paletteOpen)} onAdd={addNode} />
        <div ref={setCanvas} className="relative min-w-0 flex-1">
          {testRun && (
            <TestBar
              run={testRun}
              busy={testBusy}
              onStep={(untilEnd) => stepTest.mutate(untilEnd)}
              onDecide={(approve, nodeId, id) => decideTest.mutate({ approve, nodeId, runId: id })}
              onCancel={() => cancelTest.mutate(undefined)}
              onClose={() => setRunId("")}
            />
          )}
          {warnings.length > 0 && (
            <div className="absolute right-3 bottom-3 z-10 max-h-32 max-w-sm space-y-1 overflow-y-auto rounded-lg border border-surface-border bg-popover p-2 shadow-md">
              {warnings.map((w) => (
                <p key={w} className="text-caption text-warning">{w}</p>
              ))}
            </div>
          )}
          <TestRunContext.Provider value={testControls}>
          <RunStatusContext.Provider value={statuses}>
            <ReactFlow
              nodes={nodes}
              edges={edges}
              nodeTypes={nodeTypes}
              onNodesChange={onNodesChange}
              onEdgesChange={onEdgesChange}
              onConnect={onConnect}
              onNodeClick={() => setPanelOpen(true)}
              onDrop={onDrop}
              onDragOver={(e) => e.preventDefault()}
              defaultEdgeOptions={EDGE_OPTIONS}
              style={CANVAS_THEME}
              fitView
              fitViewOptions={FIT_VIEW}
            >
              <Background />
              <Controls fitViewOptions={FIT_VIEW} />
            </ReactFlow>
          </RunStatusContext.Provider>
          </TestRunContext.Provider>
        </div>
        {/* Hidden rather than unmounted, so half-filled forms survive closing it. */}
        <aside aria-label="Painel do fluxo" className={`w-96 max-w-[40vw] shrink-0 overflow-y-auto border-l border-surface-border p-4 ${panelOpen ? "" : "hidden"}`}>
          {selected && (
            <div className="space-y-4">
              <NodeHeader type={selected.data.step.type} onClose={deselect} />
              <NodePanel
                key={selected.id}
                step={selected.data.step}
                agents={agents}
                connections={connections.data ?? []}
                credentials={credentials.data ?? []}
                callable={(flows.data ?? []).filter((f) => f.id !== flow.id && f.service !== null)}
                graph={graph}
                variables={availableVariables(graph, selected.id, agents, samples)}
                onRename={(to) => renameNode(selected.id, to)}
                onChange={(patch) => patchNode(selected.id, patch)}
                onDelete={() => deleteNode(selected.id)}
              />
              {selectedRecord && <NodeTestDetails wsId={wsId} record={selectedRecord} />}
            </div>
          )}
          <Tabs value={tab} onValueChange={(value) => setTab(String(value))} className={selected ? "hidden" : ""}>
            <TabsList className="w-full">
              <TabsTrigger value="triggers">Gatilhos</TabsTrigger>
              {flow.notify && <TabsTrigger value="notify">Avisos</TabsTrigger>}
              <TabsTrigger value="runs">Execuções</TabsTrigger>
            </TabsList>
            <TabsContent value="triggers" keepMounted className="pt-2">
              <TriggersPanel
                wsId={wsId}
                detail={detail}
                input={testInput}
                onInputChange={setTestInput}
                onStarted={(id) => {
                  setRunId(id);
                  deselect();
                  setTab("runs");
                }}
              />
            </TabsContent>
            {flow.notify && (
              <TabsContent value="notify" keepMounted className="pt-2">
                <FlowNotifications wsId={wsId} flowId={flow.id} notify={flow.notify} />
              </TabsContent>
            )}
            <TabsContent value="runs" keepMounted className="space-y-4 pt-2">
              <div className="space-y-2">
                {runs.data?.length === 0 && <p className={LABEL}>Nenhuma execução ainda.</p>}
                {runs.data?.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    className={`block w-full rounded-lg border p-2 text-left text-caption ${r.id === runId ? "border-primary" : "border-surface-border"}`}
                    onClick={() => setRunId(r.id === runId ? "" : r.id)}
                  >
                    {new Date(r.created_at).toLocaleString("pt-BR")} · {r.trigger === "test" && "teste · "}{STATUS_LABELS[r.status] ?? r.status}
                  </button>
                ))}
              </div>
              {run.data && <RunPanel wsId={wsId} run={run.data} triggerId={triggerId} />}
            </TabsContent>
          </Tabs>
        </aside>
      </div>
      <StartTestDialog open={confirmTest} busy={startTest.isPending} onCancel={() => setConfirmTest(false)} onConfirm={beginTest} />
      <RerunDialog nodeId={rerunId} busy={rerunNode.isPending} onCancel={() => setRerunId("")} onConfirm={() => rerunNode.mutate(rerunId)} />
    </div>
    </RunControlsContext.Provider>
  );
}

/**
 * Loads a flow and opens it in the full-screen editor.
 *
 * @param props.wsId - Current workspace id
 * @param props.flowId - Flow to edit
 * @param props.onClose - Called when the user leaves the editor
 */
export function FlowEditor(props: { wsId: string; flowId: string; onClose: () => void }) {
  const detail = useQuery({
    queryKey: extKeys.flow(props.wsId, props.flowId),
    queryFn: () => flowsApi.get(props.flowId),
  });
  if (!detail.data) return null;
  return (
    <ReactFlowProvider>
      <Canvas wsId={props.wsId} detail={detail.data} onClose={props.onClose} />
    </ReactFlowProvider>
  );
}
