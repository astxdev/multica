"use client";

// FORK: lets the app add items to the sidebar's workspace menu without this
// package depending on the fork's UI package.
import { createContext } from "react";
import type { LucideIcon } from "lucide-react";

export interface ExtNavItem {
  /** Route below the workspace, e.g. "flows". */
  segment: string;
  label: string;
  icon: LucideIcon;
}

/**
 * A hook returning the extra items of a workspace. The provided function must
 * be stable, since the sidebar calls it as a hook.
 */
export type UseExtNavItems = (wsId: string) => ExtNavItem[];

export const ExtNavContext = createContext<UseExtNavItems>(() => []);
