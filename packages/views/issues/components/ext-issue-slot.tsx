"use client";

// FORK: lets the app add a section to the issue sidebar without this package
// depending on the fork's UI package.
import { createContext, type ReactNode } from "react";

export type ExtIssueSection = (issue: { id: string; description: string; status: string }) => ReactNode;

export const ExtIssueSectionContext = createContext<ExtIssueSection | null>(null);
