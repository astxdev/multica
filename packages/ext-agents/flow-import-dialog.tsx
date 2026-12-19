/**
 * @file flow-import-dialog.tsx
 * @description Dialog that imports a flow from a JSON file or pasted JSON.
 *
 * Responsibility: input (file or paste), live validation, and the report of what needs
 * attention after the import. Format rules live in flow-import.ts. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <FlowImportDialog wsId={wsId} onClose={close} onImported={(id) => setOpenId(id)} />
 */
"use client";

import { useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { importFlow, parseFlowJson } from "./flow-import";
import { flowsApi } from "./flows-api";
import { extKeys } from "./keys";
import { socialApi } from "./social-api";

const FIELD = "block space-y-1";
const LABEL = "text-caption text-muted-foreground";
const EXAMPLE = `{
  "name": "Planejamento mensal",
  "nodes": [
    { "id": "inicio", "type": "trigger" },
    { "id": "analise", "type": "agent", "agent": "nome-do-agente", "prompt": "Analise {{entrada}}" },
    { "id": "fim", "type": "output" }
  ],
  "edges": [
    { "source": "inicio", "target": "analise" },
    { "source": "analise", "target": "fim" }
  ]
}`;

/**
 * @param props.wsId - Current workspace id
 * @param props.onClose - Called when the dialog should disappear
 * @param props.onImported - Called with the new flow's id once the user is done reading the report
 */
export function FlowImportDialog(props: { wsId: string; onClose: () => void; onImported: (flowId: string) => void }) {
  const client = useQueryClient();
  const picker = useRef<HTMLInputElement>(null);
  const [raw, setRaw] = useState("");
  const [name, setName] = useState("");
  const [running, setRunning] = useState(false);
  const [done, setDone] = useState<{ id: string; warnings: string[] } | null>(null);

  // Nothing is shown while the box is empty: an error before the first keystroke is noise.
  const parsed = useMemo(() => (raw.trim() === "" ? null : parseFlowJson(raw, "Fluxo importado")), [raw]);
  const doc = parsed?.ok === true ? parsed.doc : null;

  const readFile = async (file: File) => {
    setRaw(await file.text());
    setName("");
  };

  const run = async () => {
    if (!doc) return;
    setRunning(true);
    try {
      const result = await importFlow(
        { ...doc, name: name.trim() || doc.name },
        {
          create: flowsApi.createWithId,
          agents: async (id) => {
            const detail = await flowsApi.get(id);
            if (!detail) throw new Error("O servidor não devolveu o fluxo criado");
            return detail.agents;
          },
          connections: socialApi.connections,
          save: flowsApi.save,
          remove: flowsApi.remove,
        },
      );
      await client.invalidateQueries({ queryKey: extKeys.all(props.wsId) });
      if (result.warnings.length === 0) {
        toast.success("Fluxo importado como rascunho");
        props.onImported(result.id);
        props.onClose();
      } else {
        setDone(result);
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Não foi possível importar o fluxo");
    } finally {
      setRunning(false);
    }
  };

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !running) props.onClose(); }}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Importar fluxo</DialogTitle>
          <DialogDescription>
            Escolha um arquivo .json ou cole o conteúdo. O fluxo entra como rascunho; agenda e webhook são configurados depois de publicar.
          </DialogDescription>
        </DialogHeader>
        {done ? (
          <div className="space-y-2 text-caption">
            <p className="text-success">Fluxo importado como rascunho.</p>
            <p className="text-muted-foreground">Ajuste o que falta no editor antes de publicar:</p>
            {done.warnings.map((warning) => <p key={warning} className="break-words text-warning">{warning}</p>)}
          </div>
        ) : (
          <>
            <input
              ref={picker}
              type="file"
              accept=".json,application/json"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0];
                // Reset so picking the same file again fires onChange.
                e.target.value = "";
                if (file) void readFile(file);
              }}
            />
            <Button size="sm" variant="outline" className="w-fit" disabled={running} onClick={() => picker.current?.click()}>
              Escolher arquivo .json
            </Button>
            <label className={FIELD}>
              <span className={LABEL}>JSON do fluxo</span>
              <Textarea rows={10} className="font-mono" value={raw} placeholder={EXAMPLE} disabled={running} onChange={(e) => setRaw(e.target.value)} />
            </label>
            {parsed?.ok === false && (
              <div className="space-y-1">
                {parsed.errors.map((error) => <p key={error} className="text-caption break-words text-destructive">{error}</p>)}
              </div>
            )}
            {doc && (
              <>
                <label className={FIELD}>
                  <span className={LABEL}>Nome do fluxo</span>
                  <Input value={name} placeholder={doc.name} disabled={running} onChange={(e) => setName(e.target.value)} />
                </label>
                <p className="text-caption text-muted-foreground">
                  {doc.nodes.length} nós e {doc.edges.length} conexões. Agentes escritos pelo nome são ligados aos do workspace.
                </p>
              </>
            )}
          </>
        )}
        <DialogFooter>
          {done ? (
            <Button size="sm" onClick={() => { props.onImported(done.id); props.onClose(); }}>Abrir no editor</Button>
          ) : (
            <>
              <Button size="sm" variant="outline" disabled={running} onClick={props.onClose}>Cancelar</Button>
              <Button size="sm" disabled={!doc || running} onClick={() => void run()}>
                {running ? "Importando..." : "Importar"}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
