/**
 * @file squad-section.tsx
 * @description "Create client team" section of the client record.
 *
 * Responsibility: preview the team, collect the options and show what was done.
 * Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import { Checkbox } from "@multica/ui/components/ui/checkbox";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import { NativeSelect, NativeSelectOption } from "@multica/ui/components/ui/native-select";
import type { ClientDetail } from "./clients-api";
import { flowsApi } from "./flows-api";
import { extKeys } from "./keys";
import { Section, useExtMutation } from "./shared";
import { createClientTeam, findRuntime, type StepStatus, type TeamReport } from "./squad-api";
import { brandSkillName, slugOf, TEAM_SERVICES, teamOf } from "./squad-plan";

const STATUS: Record<StepStatus, string> = { created: "Criado", existing: "Já existia", failed: "Falhou" };

const SECRETS = [
  ["PEXELS_API_KEY", "Chave do Pexels"],
  ["ELEVENLABS_API_KEY", "Chave da ElevenLabs"],
  ["ELEVENLABS_VOICE_ID", "Voz da ElevenLabs (ID)"],
] as const;

/** @param props.wsId - Current workspace id. @param props.client - Saved client record */
export function SquadSection({ wsId, client }: { wsId: string; client: ClientDetail }) {
  const queryClient = useQueryClient();
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [model, setModel] = useState<string | null>(null);
  const [replaceKey, setReplaceKey] = useState(false);
  const [withSeoFlow, setWithSeoFlow] = useState(true);
  const social = client.services.includes("social_media");
  const seo = client.services.includes("seo");
  const [report, setReport] = useState<TeamReport | null>(null);
  const runtime = useQuery({ queryKey: [...extKeys.runtimes(wsId), "claude"], queryFn: findRuntime });
  const flows = useQuery({ queryKey: extKeys.flows(wsId), queryFn: flowsApi.list, retry: false });
  // A social flow of another client; ASTX's own has a reel pattern no one else uses.
  const suggested = flows.data?.find((f) => f.name.startsWith("Social Media") && !/astx/i.test(f.name))?.id ?? "";
  const modelFlowId = model ?? suggested;

  const create = useExtMutation(wsId, async () => {
    if (!runtime.data) throw new Error("Nenhum runtime Claude online");
    const env = Object.fromEntries(Object.entries(social ? secrets : {}).filter(([, value]) => value.trim() !== ""));
    const result = await createClientTeam(client, { runtimeId: runtime.data.id, env, modelFlowId, seoFlow: withSeoFlow, replaceKey });
    setReport(result);
    // Projects, agents and skills live in other caches of the workspace.
    await queryClient.invalidateQueries();
    toast.success(result.steps.some((s) => s.status === "failed") ? "Terminou com falhas" : "Equipe pronta");
  });

  if (!client.services.some((s) => TEAM_SERVICES.includes(s))) {
    return (
      <Section title="Equipe do cliente" description="Marque Mídias sociais, SEO ou Site e salve a ficha para criar os agentes.">
        {null}
      </Section>
    );
  }
  const slug = slugOf(client.name);
  return (
    <Section title="Equipe do cliente" description="Cria o que falta para os serviços marcados: projeto, skill da marca, agentes, chave e rascunhos dos fluxos.">
      <ul className="space-y-1 p-3 text-caption text-muted-foreground">
        <li>{client.project_id ? "Projeto já ligado à ficha" : `Projeto "${client.name}"`}</li>
        <li>Skill {brandSkillName(slug)}</li>
        {teamOf(client).map((agent) => (
          <li key={agent.name}>Agente {agent.name}</li>
        ))}
      </ul>
      {social && (
        <div className="grid gap-3 p-3 sm:grid-cols-2">
          {SECRETS.map(([key, label]) => (
            <Label key={key} className="flex flex-col items-stretch gap-1.5">
              <span>{label} (opcional)</span>
              <Input type="password" autoComplete="off" value={secrets[key] ?? ""} onChange={(e) => setSecrets({ ...secrets, [key]: e.target.value })} />
            </Label>
          ))}
          <Label className="flex flex-col items-stretch gap-1.5">
            <span>Copiar o fluxo de</span>
            <NativeSelect className="w-full" value={modelFlowId} onChange={(e) => setModel(e.target.value)}>
              <NativeSelectOption value="">Não criar fluxo</NativeSelectOption>
              {(flows.data ?? []).map((flow) => (
                <NativeSelectOption key={flow.id} value={flow.id}>{flow.name}</NativeSelectOption>
              ))}
            </NativeSelect>
          </Label>
        </div>
      )}
      <div className="space-y-2 p-3">
        {seo && (
          <Label className="flex items-center gap-2">
            <Checkbox checked={withSeoFlow} onCheckedChange={(on) => setWithSeoFlow(on === true)} />
            Criar o rascunho do fluxo de SEO
          </Label>
        )}
        {client.has_key && (
          <Label className="flex items-center gap-2">
            <Checkbox checked={replaceKey} onCheckedChange={(on) => setReplaceKey(on === true)} />
            Trocar a chave se nenhum agente tiver como copiá-la (a atual deixa de funcionar)
          </Label>
        )}
        {!runtime.isLoading && !runtime.data && <p className="text-caption text-destructive">Nenhum runtime Claude online.</p>}
        <Button size="sm" disabled={create.isPending || !runtime.data} onClick={() => create.mutate(undefined)}>
          {create.isPending ? "Criando…" : "Criar equipe do cliente"}
        </Button>
      </div>
      {report && (
        <div className="space-y-2 p-3">
          {report.steps.map((step) => (
            <p key={step.label} className={step.status === "failed" ? "text-body text-destructive" : "text-body"}>
              {STATUS[step.status]}: {step.label}{step.detail ? ` · ${step.detail}` : ""}
            </p>
          ))}
          <p className="pt-2 text-caption font-medium">Falta fazer à mão</p>
          <ul className="list-disc pl-5 text-caption text-muted-foreground">
            {report.warnings.map((warning) => (
              <li key={warning}>{warning}</li>
            ))}
          </ul>
        </div>
      )}
    </Section>
  );
}
