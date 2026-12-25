/**
 * @file flow-palette.tsx
 * @description Collapsible left sidebar with the nodes that can be added to a flow.
 *
 * Responsibility: listing node kinds; click adds, dragging places on the canvas
 * Layer: web (fork package)
 */
"use client";

import { PanelLeftClose, PanelLeftOpen } from "lucide-react";
import { Button } from "@multica/ui/components/ui/button";
import { DRAG_TYPE, GROUP_LABELS, GROUP_TONE, NODE_KINDS, type NodeGroup } from "./flow-catalog";

const GROUPS: NodeGroup[] = ["ai", "logic", "data", "external", "end"];

/**
 * @param props.open - Whether names are shown; closed, only the icons are
 * @param props.onToggle - Opens or closes the sidebar
 * @param props.onAdd - Adds a node of the type in the middle of the canvas
 */
export function FlowPalette(props: { open: boolean; onToggle: () => void; onAdd: (type: string) => void }) {
  const { open } = props;
  const toggle = open ? "Recolher nós" : "Mostrar nomes dos nós";
  return (
    <nav aria-label="Nós do fluxo" className={`flex shrink-0 flex-col border-r border-surface-border transition-[width] ${open ? "w-60" : "w-14"}`}>
      <div className={`flex items-center p-2 ${open ? "justify-between" : "justify-center"}`}>
        {open && <p className="px-1 text-body font-semibold">Adicionar nó</p>}
        <Button size="icon-sm" variant="ghost" aria-label={toggle} title={toggle} onClick={props.onToggle}>
          {open ? <PanelLeftClose /> : <PanelLeftOpen />}
        </Button>
      </div>
      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto px-2 pb-3">
        {GROUPS.map((group) => (
          <div key={group} className="space-y-1">
            {open && <p className="px-1 text-caption text-muted-foreground">{GROUP_LABELS[group]}</p>}
            {NODE_KINDS.filter((k) => k.group === group).map(({ type, label, icon: Icon, hint }) => (
              <button
                key={type}
                type="button"
                draggable
                aria-label={label}
                title={open ? hint : `${label}: ${hint}`}
                onClick={() => props.onAdd(type)}
                onDragStart={(e) => {
                  e.dataTransfer.setData(DRAG_TYPE, type);
                  e.dataTransfer.effectAllowed = "move";
                }}
                className={`flex w-full cursor-grab items-center gap-2 rounded-lg p-1 text-left hover:bg-surface-hover ${open ? "" : "justify-center"}`}
              >
                <span className={`flex size-8 shrink-0 items-center justify-center rounded-lg ${GROUP_TONE[group]}`}>
                  <Icon className="size-4" />
                </span>
                {open && <span className="min-w-0 truncate text-caption">{label}</span>}
              </button>
            ))}
          </div>
        ))}
      </div>
    </nav>
  );
}
