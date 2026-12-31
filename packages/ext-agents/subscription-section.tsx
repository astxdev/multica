/**
 * @file subscription-section.tsx
 * @description The Claude subscription part of the "Relatórios" tab.
 *
 * Responsibility: show how much of each usage limit is left and how much of the
 * monthly price each client takes. Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { cn } from "@multica/ui/lib/utils";
import { extKeys } from "./keys";
import { usdLabel, type Pricing } from "./reports-api";
import { Empty, Section, useExtMutation } from "./shared";
import {
  subscriptionApi,
  summarizeSubscription,
  type ClientShare,
  type LimitWindow,
  type SubscriptionSetting,
} from "./subscription-api";

const WINDOW_NAMES: Record<string, string> = { five_hour: "Sessão de 5 horas", seven_day: "Semana" };

const brlLabel = (value: number) => value.toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
const percentLabel = (share: number) => share.toLocaleString("pt-BR", { style: "percent", maximumFractionDigits: 1 });
const timeLabel = (at: string) =>
  new Date(at).toLocaleString("pt-BR", { weekday: "short", day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" });

/** What is left of one limit window. */
function LimitCard({ window }: { window: LimitWindow }) {
  const used = Math.min(1, Math.max(0, window.used));
  return (
    <div className="space-y-2 rounded-xl border border-surface-border p-4">
      <p className="text-caption text-muted-foreground">{WINDOW_NAMES[window.key] ?? window.key}</p>
      <p className="text-title-lg font-semibold tracking-tight">
        {window.expired ? "Reiniciada" : `${percentLabel(1 - used)} livre`}
      </p>
      <span className="block h-1.5 overflow-hidden rounded-full bg-muted">
        <span
          className={cn("block h-full rounded-full", used >= 0.8 ? "bg-destructive" : "bg-primary")}
          style={{ width: `${window.expired ? 0 : used * 100}%` }}
        />
      </span>
      <p className="text-caption text-muted-foreground">
        {window.expired ? "Aguardando a próxima leitura" : `${percentLabel(used)} usado · reinicia ${timeLabel(window.resetsAt)}`}
      </p>
      <p className={cn("text-caption", window.stale ? "text-warning" : "text-muted-foreground")}>
        {window.stale ? "Leitura antiga, de " : "Medido em "}
        {timeLabel(window.measuredAt)}
      </p>
    </div>
  );
}

function ShareRow({ line, strong }: { line: ClientShare; strong?: boolean }) {
  return (
    <tr className={cn("border-t border-surface-border", strong && "font-semibold")}>
      <td className="p-2">
        <span className="block max-w-56 truncate">{line.name}</span>
      </td>
      <td className="p-2 text-right whitespace-nowrap">{usdLabel(line.cost)}</td>
      <td className="p-2 text-right whitespace-nowrap">{line.price > 0 ? brlLabel(line.price) : "—"}</td>
      <td className="p-2 text-right whitespace-nowrap">{line.limitShare === null ? "—" : percentLabel(line.limitShare)}</td>
    </tr>
  );
}

/** Monthly price and share used outside Multica, which the server cannot see. */
function SettingForm({ wsId, setting }: { wsId: string; setting: SubscriptionSetting | null }) {
  const [price, setPrice] = useState(setting ? String(setting.monthly_price) : "");
  const [outside, setOutside] = useState(setting ? String(setting.outside_percent) : "0");
  const save = useExtMutation(wsId, subscriptionApi.save);
  return (
    <form
      className="flex flex-wrap items-end gap-3 p-3"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate({ monthly_price: Number(price), outside_percent: Number(outside) });
      }}
    >
      <label className="space-y-1 text-caption text-muted-foreground">
        <span className="block">Mensalidade (R$)</span>
        <Input type="number" min={0} step="0.01" required value={price} onChange={(e) => setPrice(e.target.value)} className="w-32" />
      </label>
      <label className="space-y-1 text-caption text-muted-foreground">
        <span className="block">Uso fora do Multica (%)</span>
        <Input type="number" min={0} max={95} step={1} required value={outside} onChange={(e) => setOutside(e.target.value)} className="w-32" />
      </label>
      <Button type="submit" size="sm" variant="outline" disabled={save.isPending}>
        Salvar
      </Button>
    </form>
  );
}

/**
 * Limits of the subscription and its price split by client.
 *
 * @param props.wsId - Current workspace id
 * @param props.pricing - The app's model prices
 * @param props.days - Period picked on the tab
 */
export function SubscriptionSection({ wsId, pricing, days }: { wsId: string; pricing: Pricing; days: number }) {
  const report = useQuery({
    queryKey: extKeys.subscription(wsId, days),
    queryFn: () => subscriptionApi.get(days),
    // The server probe reports twice an hour.
    refetchInterval: 5 * 60_000,
  });
  if (report.isLoading) return <Empty>Carregando a assinatura…</Empty>;
  if (!report.data) return <Empty>Não foi possível carregar a assinatura.</Empty>;
  const data = summarizeSubscription(report.data, pricing, days, Date.now());
  const { setting } = report.data;

  return (
    <>
      <Section title="Limite da assinatura Claude" description="Quanto resta da conta que os agentes usam, incluindo o uso fora do Multica.">
        {data.windows.length === 0 && <Empty>Ainda não há leitura do limite. Ela é feita pelo timer no servidor.</Empty>}
        {data.windows.length > 0 && (
          <div className="grid gap-3 p-3 sm:grid-cols-2">
            {data.windows.map((w) => (
              <LimitCard key={w.key} window={w} />
            ))}
          </div>
        )}
      </Section>
      <Section
        title="Custo por cliente"
        description={`A mensalidade dos últimos ${days} dias dividida pelo consumo de cada cliente a preço de API. O % do limite é uma estimativa.`}
      >
        {data.rows.length === 0 && <Empty>Nenhum consumo do Claude neste período.</Empty>}
        {data.rows.length > 0 && (
          <div className="overflow-x-auto p-1">
            <table className="w-full text-body tabular-nums">
              <thead>
                <tr className="text-left text-caption text-muted-foreground">
                  <th className="p-2 font-normal">Cliente</th>
                  <th className="p-2 text-right font-normal">Preço de API</th>
                  <th className="p-2 text-right font-normal">Parte da assinatura</th>
                  <th className="p-2 text-right font-normal">% do limite</th>
                </tr>
              </thead>
              <tbody>
                {data.rows.map((line) => (
                  <ShareRow key={line.id} line={line} />
                ))}
                <ShareRow line={data.total} strong />
              </tbody>
            </table>
          </div>
        )}
        <p className="p-3 text-caption text-muted-foreground">
          {data.outsidePrice > 0 && `Fora do Multica: ${brlLabel(data.outsidePrice)}. `}
          {data.weekCapacity === null
            ? "Sem estimativa da capacidade: falta uma leitura semanal com pelo menos 10% de uso."
            : `Capacidade estimada: ${usdLabel(data.weekCapacity)} por semana a preço de API.`}
          {!setting && " Informe a mensalidade para ver os valores em reais."}
        </p>
        {data.unpriced.length > 0 && (
          <p className="p-3 text-caption text-warning">Sem preço cadastrado, fora do custo: {data.unpriced.join(", ")}.</p>
        )}
        {/* Remounts when the saved values arrive. */}
        <SettingForm key={`${setting?.monthly_price}/${setting?.outside_percent}`} wsId={wsId} setting={setting} />
      </Section>
    </>
  );
}
