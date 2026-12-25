"use client";

// FORK: the flows of the workspace (packages/ext-agents).
import { ExtFlowsPage } from "@multica/ext-agents";
import { useWorkspaceId } from "@multica/core/hooks";
import { PageHeader } from "@multica/views/layout";

export default function Page() {
  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader>
        <h1 className="text-body font-semibold">Fluxos</h1>
      </PageHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto w-full max-w-3xl p-6">
          <ExtFlowsPage wsId={useWorkspaceId()} />
        </div>
      </div>
    </div>
  );
}
