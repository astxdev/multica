/**
 * @file shared.tsx
 * @description Small building blocks shared by the fork's settings tabs.
 *
 * Responsibility: section layout and the common mutation wrapper
 * Layer: web (fork package)
 */
"use client";

import type { ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { extKeys } from "./keys";

/**
 * Wraps a write against /api/ext: refetches every ext query of the workspace
 * on settle and surfaces failures as a toast.
 *
 * @param wsId - Workspace whose ext cache is invalidated
 * @param fn - The write to perform
 * @returns A TanStack mutation
 */
export function useExtMutation<T>(wsId: string, fn: (input: T) => Promise<void>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onError: (error) => toast.error(error instanceof Error ? error.message : "Erro inesperado"),
    onSettled: () => client.invalidateQueries({ queryKey: extKeys.all(wsId) }),
  });
}

export function Section(props: {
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

export function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="rounded-xl border border-surface-border p-4">
      <p className="text-caption text-muted-foreground">{label}</p>
      <p className="mt-1 text-title-lg font-semibold tracking-tight">{value}</p>
      {hint && <p className="mt-1 text-caption text-muted-foreground">{hint}</p>}
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="p-4 text-body text-muted-foreground">{children}</p>;
}
