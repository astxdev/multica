/**
 * @file reports-view.tsx
 * @description The "Relatórios" tab of the flows page.
 *
 * Responsibility: show what each flow spent, how long it took and what failed
 * in a period. Copy is pt-BR.
 * Layer: web (fork package)
 */
"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@multica/ui/components/ui/button";
import { extKeys } from "./keys";
import { durationLabel, reportsApi, summarize, usdLabel, type FlowReport, type Pricing } from "./reports-api";
import { Empty, Section } from "./shared";

const PERIODS = [7, 30, 90];

const compact = (n: number) => n.toLocaleString("pt-BR", { notation: "compact", maximumFractionDigits: 1 });
// "2026-12-25" -> "25/12", without going through a time zone.
const dayLabel = (day: string) => day.split("-").reverse().slice(0, 2).join("/");

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="rounded-xl border border-surface-border p-4">
      <p className="text-caption text-muted-foreground">{label}</p>
      <p className="mt-1 text-title-lg font-semibold tracking-tight">{value}</p>
      {hint && <p className="mt-1 text-caption text-muted-foreground">{hint}</p>}
    </div>
  );
}

function ErrorsByDay({ days }: { days: FlowReport["errors_by_day"] }) {
  const max = Math.max(1, ...days.map((d) => d.count));
  const first = days[0];
  const last = days[days.length - 1];
  return (
    <div className="p-4">
      <div className="flex h-24 items-end gap-0.5 border-b border-surface-border">
        {days.map((d) => (
          // The whole column answers the hover, not only the bar.
          <div key={d.day} className="group flex h-full flex-1 items-end justify-center" title={`${dayLabel(d.day)}: ${d.count} erro(s)`}>
            <div
              className="w-full max-w-6 rounded-t bg-destructive group-hover:opacity-70"
              style={{ height: `${(d.count / max) * 100}%` }}
            />
          </div>
        ))}
      </div>
      {first && last && (
        <div className="mt-1 flex justify-between text-caption text-muted-foreground">
          <span>{dayLabel(first.day)}</span>
          <span>maior dia: {Math.max(0, ...days.map((d) => d.count))}</span>
          <span>{dayLabel(last.day)}</span>
        </div>
      )}
    </div>
  );
}

export function FlowReportsView({ wsId, pricing }: { wsId: string; pricing: Pricing }) {
  const [days, setDays] = useState(7);
  const report = useQuery({
    queryKey: [...extKeys.flows(wsId), "report", days],
    queryFn: () => reportsApi.get(days),
  });
  const data = report.data ? summarize(report.data, pricing) : null;
  const maxCost = Math.max(0, ...(data?.rows.map((r) => r.cost) ?? []));

  return (
    <div className="space-y-8">
      <div className="flex gap-2">
        {PERIODS.map((p) => (
          <Button key={p} size="sm" variant={p === days ? "default" : "outline"} onClick={() => setDays(p)}>
            {p} dias
          </Button>
        ))}
      </div>
      {report.isLoading && <Empty>Carregando…</Empty>}
      {!report.isLoading && !data && <Empty>Não foi possível carregar o relatório.</Empty>}
      {data && report.data && (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Stat label="Custo estimado" value={usdLabel(data.total.cost)} hint={`${data.total.runs} execuções`} />
            <Stat label="Tokens" value={compact(data.total.tokens)} hint="entrada, saída e cache" />
            <Stat label="Tempo dos agentes" value={durationLabel(data.total.seconds)} />
            <Stat label="Erros" value={String(data.total.errors)} hint="contam também as tentativas refeitas" />
          </div>
          {data.unpriced.length > 0 && (
            <p className="text-caption text-warning">
              Sem preço cadastrado, fora do custo: {data.unpriced.join(", ")}.
            </p>
          )}
          <Section title="Por fluxo" description="Do mais caro para o mais barato. Loops e fluxos chamados contam no fluxo que foi iniciado.">
            {data.rows.length === 0 && <Empty>Nada rodou neste período.</Empty>}
            {data.rows.length > 0 && (
              <div className="overflow-x-auto p-1">
                <table className="w-full text-body tabular-nums">
                  <thead>
                    <tr className="text-left text-caption text-muted-foreground">
                      <th className="p-2 font-normal">Fluxo</th>
                      <th className="p-2 text-right font-normal">Execuções</th>
                      <th className="p-2 text-right font-normal">Custo</th>
                      <th className="p-2 text-right font-normal">Tokens</th>
                      <th className="p-2 text-right font-normal">Agentes</th>
                      <th className="p-2 text-right font-normal">Duração média</th>
                      <th className="p-2 text-right font-normal">Erros</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.rows.map((row) => (
                      <tr key={row.flow_id} className="border-t border-surface-border align-top">
                        <td className="p-2">
                          <span className="block max-w-56 truncate">{row.name}</span>
                          {/* Share of the most expensive flow. */}
                          <span className="mt-1 block h-1 w-40 overflow-hidden rounded-full bg-muted">
                            <span className="block h-full rounded-full bg-primary" style={{ width: `${maxCost ? (row.cost / maxCost) * 100 : 0}%` }} />
                          </span>
                        </td>
                        <td className="p-2 text-right">
                          {row.runs}
                          {row.failed > 0 && <span className="block text-caption text-destructive">{row.failed} falharam</span>}
                        </td>
                        <td className="p-2 text-right whitespace-nowrap">{usdLabel(row.cost)}</td>
                        <td className="p-2 text-right">{compact(row.tokens)}</td>
                        <td className="p-2 text-right whitespace-nowrap">{durationLabel(row.agent_seconds)}</td>
                        <td className="p-2 text-right whitespace-nowrap">{row.completed > 0 ? durationLabel(row.avg_seconds) : "—"}</td>
                        <td className="p-2 text-right">{row.errors}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Section>
          <Section title="Erros por dia" description="Etapas que falharam, mesmo que depois tenham dado certo.">
            <ErrorsByDay days={report.data.errors_by_day} />
            {report.data.recent_errors.map((e, i) => (
              <div key={`${e.at}-${i}`} className="p-3">
                <p className="text-caption text-muted-foreground">
                  {new Date(e.at).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })} · {e.flow_name} · {e.node_id}
                </p>
                <p className="text-body break-words">{e.error}</p>
              </div>
            ))}
          </Section>
        </>
      )}
    </div>
  );
}
