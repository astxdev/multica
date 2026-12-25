/**
 * @file help-widget.tsx
 * @description Floating help button with the flows tutorial video and a quick guide.
 *
 * Responsibility: renders the launcher stacked above the chat button and the help dialog.
 * Layer: web (fork package). The tutorial video is embedded from YouTube.
 *
 * @example
 * <ExtHelpWidget />
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { GraduationCap, Play } from "lucide-react";
import { useChatStore } from "@multica/core/chat";
import { useWorkspaceId } from "@multica/core/hooks";
import { useWorkspacePaths } from "@multica/core/paths";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@multica/ui/components/ui/dialog";
import { extApi } from "./api";
import { extKeys } from "./keys";

const VIDEO_URL = "https://www.youtube-nocookie.com/embed/RpgC8DOZtXA";

/** Chapter start times, in seconds, of the tutorial video. */
const CHAPTERS = [
  { at: 10, label: "Onde fica e como criar" },
  { at: 23, label: "As cinco peças" },
  { at: 37, label: "Configurar o agente" },
  { at: 54, label: "Passar informações" },
  { at: 76, label: "Condição e aprovação" },
  { at: 93, label: "Publicar e gatilhos" },
  { at: 114, label: "Acompanhar a execução" },
];

const TIPS = [
  {
    question: "Como uso o que chegou no gatilho?",
    answer: "Escreva na instrução do agente:",
    code: "{{entrada.mensagem}}",
  },
  {
    question: "Como uso a resposta do agente anterior?",
    answer: "Troque agent_1 pelo nome do nó:",
    code: "{{nos.agent_1.saida.texto}}",
  },
  {
    question: "Como faço o fluxo rodar todo dia às 8h?",
    answer:
      "Publique, clique numa área vazia do editor e preencha o campo Agenda (horário de São Paulo):",
    code: "0 8 * * *",
  },
  {
    question: "Como disparo por WhatsApp ou e-mail?",
    answer:
      "Publique, clique numa área vazia e em Criar webhook. Cole a URL na ferramenta que recebe a mensagem (Evolution, Z-API, n8n, Make). Ela só aparece uma vez.",
  },
  {
    question: "Publiquei, mudei algo e não valeu",
    answer:
      "O fluxo roda a última versão publicada. Depois de editar, clique em Publicar de novo.",
  },
];

function timestamp(seconds: number) {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/**
 * Help launcher for the flows feature. Uses the same config request as the
 * settings tabs, so it only shows up for people who can see the Fluxos tab.
 *
 * @returns The floating button and its dialog, or null when flows are unavailable
 */
export function ExtHelpWidget() {
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const [open, setOpen] = useState(false);
  // A new object on every click remounts the player, so clicking the same chapter twice restarts it.
  const [playback, setPlayback] = useState({ start: 0, autoplay: false, run: 0 });
  // The open chat window occupies this corner.
  const chatCoversCorner = useChatStore((s) => s.isOpen && s.floatingChatEnabled);
  const { data } = useQuery({
    queryKey: extKeys.config(wsId),
    queryFn: extApi.config,
    retry: false,
  });

  if (data?.flows !== true || (chatCoversCorner && !open)) return null;

  const playFrom = (seconds: number) =>
    setPlayback((previous) => ({ start: seconds, autoplay: true, run: previous.run + 1 }));

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        // Reopening the dialog must not autoplay the last chapter.
        if (!next) setPlayback({ start: 0, autoplay: false, run: 0 });
      }}
    >
      <DialogTrigger
        aria-label="Ajuda com fluxos"
        title="Ajuda com fluxos"
        className="absolute right-[var(--chat-launcher-inset)] bottom-[calc(var(--chat-launcher-clearance)+var(--chat-launcher-inset)/2)] z-50 flex size-[var(--chat-launcher-size)] touch-manipulation items-center justify-center rounded-full bg-surface-raised text-muted-foreground shadow-[var(--floating-shadow)] ring-1 ring-surface-border transition-[background-color,color,box-shadow] hover:bg-surface-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70 active:bg-surface-hover data-popup-open:text-foreground"
      >
        <GraduationCap className="size-5" />
      </DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] gap-6 overflow-y-auto sm:max-w-5xl">
        <DialogHeader>
          <DialogTitle>Como criar um fluxo</DialogTitle>
          <DialogDescription>
            Assista em 2 minutos, ou pule direto pro trecho que você precisa.
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_15rem]">
          <iframe
            key={playback.run}
            className="aspect-video w-full self-start rounded-xl bg-muted ring-1 ring-surface-border"
            src={`${VIDEO_URL}?rel=0&start=${playback.start}${playback.autoplay ? "&autoplay=1" : ""}`}
            title="Tutorial: como criar um fluxo"
            allow="autoplay; encrypted-media; picture-in-picture; fullscreen"
            referrerPolicy="strict-origin-when-cross-origin"
            allowFullScreen
          />
          <ul className="flex flex-col gap-0.5">
            {CHAPTERS.map((chapter) => (
              <li key={chapter.at}>
                <button
                  type="button"
                  onClick={() => playFrom(chapter.at)}
                  className="group flex w-full items-center gap-3 rounded-lg px-2.5 py-2 text-left text-body text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                >
                  <span className="w-9 shrink-0 font-mono text-caption tabular-nums">
                    {timestamp(chapter.at)}
                  </span>
                  <span className="min-w-0 flex-1">{chapter.label}</span>
                  <Play className="size-3 shrink-0 opacity-0 transition-opacity group-hover:opacity-100" />
                </button>
              </li>
            ))}
          </ul>
        </div>

        <section className="flex flex-col gap-2">
          <h3 className="text-body font-medium">Dúvidas rápidas</h3>
          {TIPS.map((tip) => (
            <details key={tip.question} className="rounded-xl bg-muted/50 px-4 py-3">
              <summary className="cursor-pointer text-body">{tip.question}</summary>
              <p className="mt-2 text-body text-muted-foreground">{tip.answer}</p>
              {tip.code ? (
                <code className="mt-2 block w-fit max-w-full select-all overflow-x-auto rounded-md bg-background px-2.5 py-1.5 font-mono text-caption">
                  {tip.code}
                </code>
              ) : null}
            </details>
          ))}
        </section>

        <a
          href={paths.settings().replace(/settings$/, "flows")}
          className="w-fit rounded-lg bg-primary px-4 py-2 text-body font-medium text-primary-foreground transition-opacity hover:opacity-90"
        >
          Abrir meus fluxos
        </a>
      </DialogContent>
    </Dialog>
  );
}
