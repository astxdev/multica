/**
 * @file figma-section.tsx
 * @description Settings section where the workspace keeps its Figma token.
 *
 * Responsibility: save, replace and forget the token. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <FigmaSection wsId={wsId} />
 */
"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { extApi } from "./api";
import { figmaApi } from "./figma-api";
import { extKeys } from "./keys";
import { Section, useExtMutation } from "./shared";

/**
 * Figma token of the workspace. Renders nothing while client approval is off,
 * which is when the server has no Figma routes.
 *
 * @param props.wsId - Current workspace id
 */
export function FigmaSection({ wsId }: { wsId: string }) {
  const config = useQuery({ queryKey: extKeys.config(wsId), queryFn: extApi.config });
  const enabled = config.data?.client_approval === true;
  const saved = useQuery({ queryKey: extKeys.figmaAccount(wsId), queryFn: figmaApi.account, enabled });
  const [token, setToken] = useState("");
  const save = useExtMutation(wsId, async (value: string) => {
    await figmaApi.saveAccount(value);
    setToken("");
    toast.success("Token salvo");
  });
  const forget = useExtMutation<void>(wsId, () => figmaApi.forgetAccount());

  if (!enabled) return null;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (token.trim()) save.mutate(token.trim());
  };

  return (
    <Section
      title="Figma"
      description="Antes de ir para o cliente, a arte é exportada dos frames ligados a cada post. Crie um token pessoal no Figma, de um assento Dev ou Full, com o escopo file_content:read."
    >
      <form onSubmit={submit} className="flex flex-wrap items-center gap-2 p-3">
        <Input
          type="password"
          autoComplete="off"
          aria-label="Token do Figma"
          placeholder={saved.data === true ? "Token salvo. Cole outro para trocar" : "Cole o token (figd_…)"}
          className="min-w-0 flex-1"
          value={token}
          onChange={(e) => setToken(e.target.value)}
        />
        <Button type="submit" size="sm" disabled={save.isPending || !token.trim()}>Salvar</Button>
        {saved.data === true && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={forget.isPending}
            onClick={() => window.confirm("Remover o token do Figma?") && forget.mutate()}
          >
            Remover
          </Button>
        )}
      </form>
    </Section>
  );
}
