/**
 * @file index.tsx
 * @description Entry point of the fork's agent-platform UI.
 *
 * Responsibility: exposes the settings tabs to be injected into SettingsPage.
 * Layer: web (fork package)
 *
 * @example
 * <SettingsPage extraAccountTabs={useExtSettingsTabs(wsId)} />
 */
"use client";

import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Activity, Cpu, History, Share2, ShieldCheck, Users, Workflow } from "lucide-react";
import { FlowsTab } from "./flows-tab";
import { AgentCardsTab } from "./agent-cards-tab";
import { RunsTab, SkillVersionsTab } from "./versions-tabs";
import { GuardrailsTab } from "./guardrails-tab";
import { extApi } from "./api";
import { extKeys } from "./keys";
import { ExtSettingsTab } from "./settings-tab";
import { SocialTab } from "./social-tab";

export { ExtHelpWidget } from "./help-widget";
export { renderExtIssueSection } from "./approval-section";
export { ExtAgentImportButton } from "./agent-import-dialog";

/**
 * Builds the fork's settings tabs. The server answers /api/ext only to human
 * owners/admins, so a failed config request simply means "no tab".
 *
 * @param wsId - Current workspace id
 * @returns Tabs for SettingsPage's `extraAccountTabs`; empty when unavailable
 */
export function useExtSettingsTabs(wsId: string) {
  const { data } = useQuery({
    queryKey: extKeys.config(wsId),
    queryFn: extApi.config,
    retry: false,
  });
  return useMemo(() => {
    const tabs = [];
    if (data && (data.model_gateway === true || data.runtime_limits === true)) {
      tabs.push({
        value: "ext-models",
        label: "Modelos e limites",
        icon: Cpu,
        content: <ExtSettingsTab wsId={wsId} config={data} />,
      });
    }
    if (data?.guardrails === true) {
      tabs.push({
        value: "ext-guardrails",
        label: "Guardrails",
        icon: ShieldCheck,
        content: <GuardrailsTab wsId={wsId} />,
      });
    }
    if (data?.versions === true) {
      tabs.push(
        {
          value: "ext-agent-cards",
          label: "Equipe de agentes",
          icon: Users,
          content: <AgentCardsTab wsId={wsId} />,
        },
        {
          value: "ext-skill-versions",
          label: "Versões de skills",
          icon: History,
          content: <SkillVersionsTab wsId={wsId} />,
        },
        {
          value: "ext-runs",
          label: "Execuções",
          icon: Activity,
          content: <RunsTab wsId={wsId} />,
        },
      );
    }
    if (data?.flows === true) {
      tabs.push({
        value: "ext-flows",
        label: "Fluxos",
        icon: Workflow,
        content: <FlowsTab wsId={wsId} />,
      });
      tabs.push({
        value: "ext-social",
        label: "Redes sociais",
        icon: Share2,
        content: <SocialTab wsId={wsId} />,
      });
    }
    return tabs;
  }, [data, wsId]);
}
