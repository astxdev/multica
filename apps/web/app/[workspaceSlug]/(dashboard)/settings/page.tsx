"use client";

// FORK: injects the fork's "Modelos e limites" tab (packages/ext-agents).
import { useExtSettingsTabs } from "@multica/ext-agents";
import { useWorkspaceId } from "@multica/core/hooks";
import { SettingsPage } from "@multica/views/settings";

export default function Page() {
  return <SettingsPage extraAccountTabs={useExtSettingsTabs(useWorkspaceId())} />;
}
