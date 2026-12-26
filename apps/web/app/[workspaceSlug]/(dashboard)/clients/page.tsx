"use client";

// FORK: the agency's client records (packages/ext-agents).
import { ExtClientsPage } from "@multica/ext-agents";
import { useWorkspaceId } from "@multica/core/hooks";
import { PageHeader } from "@multica/views/layout";

export default function Page() {
  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader>
        <h1 className="text-body font-semibold">Clientes</h1>
      </PageHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto w-full max-w-4xl p-6">
          <ExtClientsPage wsId={useWorkspaceId()} />
        </div>
      </div>
    </div>
  );
}
