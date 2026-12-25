"use client";

import { DashboardLayout, ExtNavContext } from "@multica/views/layout";
import { MulticaIcon } from "@multica/ui/components/common/multica-icon";
import { SearchCommand, SearchTrigger } from "@multica/views/search";
import { FloatingChat } from "@multica/views/chat";
// FORK: floating help button, issue sidebar section and menu items (packages/ext-agents).
import { ExtHelpWidget, renderExtIssueSection, useExtNavItems } from "@multica/ext-agents";
import { ExtIssueSectionContext } from "@multica/views/issues/components";
import { WebNotificationBridge } from "@/components/web-notification-bridge";

export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <ExtNavContext.Provider value={useExtNavItems}>
      <ExtIssueSectionContext.Provider value={renderExtIssueSection}>
        <DashboardLayout
          loadingIndicator={<MulticaIcon className="size-6" />}
          searchSlot={<SearchTrigger />}
          extra={
            <>
              <SearchCommand />
              <WebNotificationBridge />
              <FloatingChat />
              <ExtHelpWidget />
            </>
          }
        >
          {children}
        </DashboardLayout>
      </ExtIssueSectionContext.Provider>
    </ExtNavContext.Provider>
  );
}
