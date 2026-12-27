/**
 * @file flows-page.tsx
 * @description The workspace's "Fluxos" page and its item in the sidebar.
 *
 * Responsibility: tell whether flows are available and show them. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <ExtNavContext.Provider value={useExtNavItems}>…</ExtNavContext.Provider>
 */
"use client";

import { useQuery } from "@tanstack/react-query";
import { Building2, Workflow } from "lucide-react";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@multica/ui/components/ui/tabs";
import { FlowCostsView } from "./costs-view";
import type { Pricing } from "./reports-api";
import { FlowReportsView } from "./reports-view";
import { extApi } from "./api";
import { FlowsTab } from "./flows-tab";
import { extKeys } from "./keys";
import { Empty } from "./shared";

// The server answers /api/ext only to owners and admins, so a failed request
// means the same as flows being off.
function useExtConfig(wsId: string) {
  return useQuery({ queryKey: extKeys.config(wsId), queryFn: extApi.config, retry: false, enabled: wsId !== "" });
}

const FLOWS_ITEM = [{ segment: "flows", label: "Fluxos", icon: Workflow }];
const CLIENTS_ITEM = [{ segment: "clients", label: "Clientes", icon: Building2 }];
// The sidebar calls this as a hook, so every combination is a stable reference.
const BOTH_ITEMS = [...CLIENTS_ITEM, ...FLOWS_ITEM];
const NO_ITEMS: typeof FLOWS_ITEM = [];

/**
 * Sidebar items of the fork.
 *
 * @param wsId - Current workspace id, empty while loading
 * @returns "Clientes" and "Fluxos", as far as this person can use them
 */
export function useExtNavItems(wsId: string) {
  const data = useExtConfig(wsId).data;
  if (data?.clients === true) return data.flows === true ? BOTH_ITEMS : CLIENTS_ITEM;
  return data?.flows === true ? FLOWS_ITEM : NO_ITEMS;
}

/**
 * Body of the flows page, below its header.
 *
 * @param props.wsId - Current workspace id
 * @param props.pricing - The app's model prices, for the reports and costs
 */
export function ExtFlowsPage({ wsId, pricing }: { wsId: string; pricing: Pricing }) {
  const config = useExtConfig(wsId);
  if (config.isLoading) return null;
  if (config.data?.flows !== true) {
    return <Empty>Os fluxos estão disponíveis para donos e administradores do workspace.</Empty>;
  }
  return (
    <Tabs defaultValue="flows" className="gap-6">
      <TabsList>
        <TabsTrigger value="flows">Fluxos</TabsTrigger>
        <TabsTrigger value="reports">Relatórios</TabsTrigger>
        <TabsTrigger value="costs">Custos</TabsTrigger>
      </TabsList>
      <TabsContent value="flows">
        <FlowsTab wsId={wsId} />
      </TabsContent>
      <TabsContent value="reports">
        <FlowReportsView wsId={wsId} pricing={pricing} />
      </TabsContent>
      <TabsContent value="costs">
        <FlowCostsView wsId={wsId} pricing={pricing} />
      </TabsContent>
    </Tabs>
  );
}
