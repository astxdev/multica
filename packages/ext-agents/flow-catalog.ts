/**
 * @file flow-catalog.ts
 * @description Name, icon and group of every node type of the flow editor.
 *
 * Responsibility: the single list the canvas, the palette and the panel read
 * Layer: web (fork package)
 */
import {
  Bot,
  Braces,
  CircleStop,
  Clock,
  Code,
  GitBranch,
  GitMerge,
  Globe,
  MessageSquare,
  Repeat, Send,
  Share2,
  Split,
  UserCheck,
  Workflow,
  Zap,
  type LucideIcon,
} from "lucide-react";

export type NodeGroup = "start" | "ai" | "logic" | "data" | "external" | "end";

export type NodeKind = { type: string; label: string; icon: LucideIcon; group: NodeGroup; hint: string };

/** Palette order. The trigger is listed too, but cannot be added. */
export const NODE_KINDS: readonly NodeKind[] = [
  { type: "trigger", label: "Gatilho", icon: Zap, group: "start", hint: "Onde o fluxo começa" },
  { type: "agent", label: "Agente", icon: Bot, group: "ai", hint: "Um agente executa uma tarefa" },
  { type: "comment_children", label: "Comentar nas sub-issues", icon: MessageSquare, group: "ai", hint: "Chama um agente em cada sub-issue" },
  { type: "condition", label: "Condição", icon: GitBranch, group: "logic", hint: "Segue por sim ou não" },
  { type: "switch", label: "Escolha (switch)", icon: Split, group: "logic", hint: "Um caminho para cada caso" },
  { type: "loop", label: "Para cada item", icon: Repeat, group: "logic", hint: "Repete para cada item de uma lista" },
  { type: "join", label: "Junção", icon: GitMerge, group: "logic", hint: "Espera os ramos paralelos" },
  { type: "approval", label: "Aprovação humana", icon: UserCheck, group: "logic", hint: "Para até alguém aprovar" },
  { type: "wait", label: "Esperar", icon: Clock, group: "logic", hint: "Pausa por um tempo" },
  { type: "set", label: "Montar dados", icon: Braces, group: "data", hint: "Monta um JSON com variáveis" },
  { type: "code", label: "Código (JavaScript)", icon: Code, group: "data", hint: "Transforma dados com código" },
  { type: "http", label: "Requisição HTTP", icon: Globe, group: "external", hint: "Chama a API de outro sistema" },
  { type: "subflow", label: "Chamar outro fluxo", icon: Workflow, group: "external", hint: "Reaproveita um fluxo publicado" },
  { type: "send_approval", label: "Enviar para o cliente", icon: Send, group: "external", hint: "Um link de aprovação no WhatsApp" },
  { type: "publish_social", label: "Publicar no Facebook/Instagram", icon: Share2, group: "external", hint: "Agenda os posts aprovados" },
  { type: "output", label: "Saída", icon: CircleStop, group: "end", hint: "O resultado do fluxo" },
];

export const GROUP_LABELS: Record<NodeGroup, string> = {
  start: "Início",
  ai: "Agentes",
  logic: "Lógica",
  data: "Dados",
  external: "Integrações",
  end: "Fim",
};

/** Icon colors per group, from the design tokens. */
export const GROUP_TONE: Record<NodeGroup, string> = {
  start: "bg-primary/10 text-primary",
  ai: "bg-brand/10 text-brand",
  logic: "bg-warning/10 text-warning",
  data: "bg-info/10 text-info",
  external: "bg-success/10 text-success",
  end: "bg-muted text-muted-foreground",
};

/**
 * @param type - Node type from the server; newer servers may send unknown ones
 * @returns Its catalog entry, or a generic one labelled with the type
 */
export function nodeKind(type: string): NodeKind {
  return NODE_KINDS.find((k) => k.type === type) ?? { type, label: type, icon: Workflow, group: "end", hint: "" };
}

/** Data type the palette puts on a drag; the canvas accepts only this one. */
export const DRAG_TYPE = "application/x-multica-flow-node";
