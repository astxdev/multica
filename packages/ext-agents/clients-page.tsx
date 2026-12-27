/**
 * @file clients-page.tsx
 * @description The workspace's "Clientes" page: the agency's client records.
 *
 * Responsibility: list the clients, edit one and manage its brand files, Drive
 * folders, catalog and agent key. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <ExtClientsPage wsId={wsId} />
 */
"use client";

import { useCallback, useState, type FormEvent, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { projectListOptions } from "@multica/core/projects/queries";
import { Button } from "@multica/ui/components/ui/button";
import { Checkbox } from "@multica/ui/components/ui/checkbox";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import { NativeSelect, NativeSelectOption } from "@multica/ui/components/ui/native-select";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { clientsApi, type ClientDetail, type ClientInput, type ClientKey } from "./clients-api";
import { extKeys } from "./keys";
import { Empty, Section, useExtMutation } from "./shared";
import { TEAM_SERVICES } from "./squad-plan";
import { SquadSection } from "./squad-section";

const SERVICES = [
  ["social_media", "Mídias sociais"],
  ["website", "Site"],
  ["seo", "SEO"],
  ["branding", "Branding"],
] as const;

const EMPTY_INPUT: ClientInput = {
  project_id: "",
  name: "",
  document: "",
  services: [],
  catalog_style: "",
  brand: { segment: "", site: "", tagline: "", palette: [], fonts: "", voice: "", rules: [], figma_url: "", figma_page: "" },
};

/** @param props.wsId - Current workspace id */
export function ExtClientsPage({ wsId }: { wsId: string }) {
  // "" shows the list, "new" an empty record.
  const [selected, setSelected] = useState("");
  // Set when a save marks a new service: the record then creates its team.
  const [autoTeam, setAutoTeam] = useState("");
  const clearAutoTeam = useCallback(() => setAutoTeam(""), []);
  const clients = useQuery({ queryKey: extKeys.clients(wsId), queryFn: clientsApi.list, retry: false });

  if (selected !== "") {
    return (
      <ClientScreen
        key={selected}
        wsId={wsId}
        id={selected === "new" ? "" : selected}
        autoRun={autoTeam === selected}
        onAutoRun={clearAutoTeam}
        onSaved={(id, newService) => {
          if (newService) setAutoTeam(id);
          if (selected === "new") setSelected(newService ? id : "");
        }}
        onBack={() => setSelected("")}
      />
    );
  }
  if (clients.isError) return <Empty>Os clientes estão disponíveis para donos e administradores do workspace.</Empty>;
  return (
    <Section
      title="Clientes"
      description="Marca, pastas de fotos e vídeos, catálogo e chave de acesso dos agentes de cada cliente."
      action={<Button size="sm" onClick={() => setSelected("new")}>Novo cliente</Button>}
    >
      {clients.data?.length === 0 && <Empty>Nenhum cliente cadastrado.</Empty>}
      {clients.data?.map((client) => (
        <button key={client.id} type="button" className="flex w-full items-center gap-3 p-3 text-left hover:bg-accent" onClick={() => setSelected(client.id)}>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-body font-medium">{client.name}</span>
            <span className="block truncate text-caption text-muted-foreground">
              {SERVICES.filter(([key]) => client.services.includes(key)).map(([, label]) => label).join(", ") || "Sem serviços"}
            </span>
          </span>
          <span className="text-caption text-muted-foreground">{client.has_key ? "Com chave" : "Sem chave"}</span>
        </button>
      ))}
    </Section>
  );
}

type ClientScreenProps = {
  wsId: string;
  id: string;
  autoRun: boolean;
  onAutoRun: () => void;
  onSaved: (id: string, newService: boolean) => void;
  onBack: () => void;
};

function ClientScreen({ wsId, id, autoRun, onAutoRun, onSaved, onBack }: ClientScreenProps) {
  const detail = useQuery({ queryKey: extKeys.client(wsId, id), queryFn: () => clientsApi.get(id), enabled: id !== "" });
  return (
    <div className="space-y-8">
      <Button size="sm" variant="outline" onClick={onBack}>Voltar</Button>
      {id === "" && <ClientForm wsId={wsId} id="" initial={EMPTY_INPUT} onDone={onSaved} />}
      {detail.data && (
        <>
          {/* Remounts when the team action links a project, so saving does not undo it. */}
          <ClientForm key={detail.data.project_id} wsId={wsId} id={id} initial={detail.data} onDone={onSaved} />
          <SquadSection wsId={wsId} client={detail.data} autoRun={autoRun} onAutoRun={onAutoRun} />
          <KeySection wsId={wsId} client={detail.data} />
          <FoldersSection wsId={wsId} client={detail.data} />
          <FilesSection wsId={wsId} client={detail.data} />
          <CatalogSection wsId={wsId} client={detail.data} />
          <DeleteSection wsId={wsId} id={id} onDone={onBack} />
        </>
      )}
    </div>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Label className="flex flex-col items-stretch gap-1.5">
      <span>{label}</span>
      {children}
    </Label>
  );
}

type ClientFormProps = {
  wsId: string;
  id: string;
  initial: ClientInput;
  onDone: (id: string, newService: boolean) => void;
};

function ClientForm({ wsId, id, initial, onDone }: ClientFormProps) {
  const [form, setForm] = useState(initial);
  // Lists are edited as text: one entry per line.
  const [rules, setRules] = useState(initial.brand.rules.join("\n"));
  const [colors, setColors] = useState(initial.brand.palette.map((c) => c.hex).join(" "));
  const projects = useQuery(projectListOptions(wsId)).data ?? [];
  // Services saved before this edit: marking another one creates its team.
  const [saved, setSaved] = useState(initial.services);
  const save = useExtMutation(wsId, async (input: { id: string; data: ClientInput }) => {
    const savedId = await clientsApi.save(input);
    const newService = input.data.services.some((s) => TEAM_SERVICES.includes(s) && !saved.includes(s));
    setSaved(input.data.services);
    toast.success("Cliente salvo");
    onDone(savedId, newService && savedId !== "");
  });
  const brand = (key: "segment" | "site" | "tagline" | "fonts" | "voice" | "figma_url" | "figma_page", label: string) => (
    <Field label={label}>
      <Input value={form.brand[key]} onChange={(e) => setForm({ ...form, brand: { ...form.brand, [key]: e.target.value } })} />
    </Field>
  );
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const palette = colors.split(/[\s,;]+/).filter(Boolean).map((hex) =>
      // Keeps the role and name of a color that was not changed.
      form.brand.palette.find((c) => c.hex === hex.toUpperCase()) ?? { hex, role: "", name: "" },
    );
    const data: ClientInput = {
      project_id: form.project_id,
      name: form.name,
      document: form.document,
      services: form.services,
      catalog_style: form.catalog_style,
      brand: { ...form.brand, palette, rules: rules.split("\n") },
    };
    save.mutate({ id, data });
  };
  return (
    <form className="space-y-4" onSubmit={submit}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Nome">
          <Input required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        </Field>
        <Field label="CNPJ ou CPF">
          <Input value={form.document} onChange={(e) => setForm({ ...form, document: e.target.value })} />
        </Field>
        <Field label="Projeto no Multica">
          <NativeSelect className="w-full" value={form.project_id} onChange={(e) => setForm({ ...form, project_id: e.target.value })}>
            <NativeSelectOption value="">Sem projeto</NativeSelectOption>
            {projects.map((p) => (
              <NativeSelectOption key={p.id} value={p.id}>{p.title}</NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        <fieldset className="flex flex-wrap items-center gap-4">
          {SERVICES.map(([key, label]) => (
            <Label key={key} className="flex items-center gap-2">
              <Checkbox
                checked={form.services.includes(key)}
                onCheckedChange={(on) =>
                  setForm({ ...form, services: on === true ? [...form.services, key] : form.services.filter((s) => s !== key) })
                }
              />
              {label}
            </Label>
          ))}
        </fieldset>
        {brand("segment", "Segmento")}
        {brand("site", "Site (https://…)")}
        {brand("tagline", "Slogan")}
        {brand("fonts", "Fontes")}
        {brand("voice", "Tom de voz")}
        <Field label="Cores (#RRGGBB separadas por espaço)">
          <Input value={colors} onChange={(e) => setColors(e.target.value)} />
        </Field>
        {brand("figma_url", "Link do Figma")}
        {brand("figma_page", "Página do catálogo no Figma")}
      </div>
      <Field label="Regras da marca (uma por linha)">
        <Textarea rows={4} value={rules} onChange={(e) => setRules(e.target.value)} />
      </Field>
      <Field label="Estilo visual do catálogo">
        <Textarea rows={4} value={form.catalog_style} onChange={(e) => setForm({ ...form, catalog_style: e.target.value })} />
      </Field>
      <Button type="submit" size="sm" disabled={save.isPending}>Salvar cliente</Button>
    </form>
  );
}

function KeySection({ wsId, client }: { wsId: string; client: ClientDetail }) {
  // Kept only in memory: the server shows a key once.
  const [issued, setIssued] = useState<ClientKey | null>(null);
  const [confirm, setConfirm] = useState(false);
  const issue = useExtMutation(wsId, async (id: string) => setIssued(await clientsApi.issueKey(id)));
  const revoke = useExtMutation(wsId, clientsApi.revokeKey);
  return (
    <Section title="Chave dos agentes" description="Cada chave lê somente este cliente. Coloque os dois valores no ambiente dos agentes dele.">
      {issued && (
        <div className="space-y-2 p-3">
          <p className="text-caption text-muted-foreground">Copie agora: a chave não será mostrada de novo.</p>
          <pre className="overflow-x-auto rounded-lg bg-muted p-3 text-caption">{`ASTX_BRAND_URL=${issued.brand_url}\nASTX_INGEST_KEY=${issued.key}`}</pre>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2 p-3">
        {client.has_key && !confirm ? (
          <Button size="sm" variant="outline" onClick={() => setConfirm(true)}>Trocar chave</Button>
        ) : (
          <Button size="sm" disabled={issue.isPending} onClick={() => { setConfirm(false); issue.mutate(client.id); }}>
            {client.has_key ? "Confirmar: a chave atual deixa de funcionar" : "Gerar chave"}
          </Button>
        )}
        {client.has_key && (
          <Button size="sm" variant="outline" disabled={revoke.isPending} onClick={() => { setIssued(null); revoke.mutate(client.id); }}>
            Revogar
          </Button>
        )}
      </div>
    </Section>
  );
}

function Row({ title, subtitle, onRemove }: { title: string; subtitle: string; onRemove: () => void }) {
  const [confirm, setConfirm] = useState(false);
  return (
    <div className="flex items-center gap-3 p-3">
      <div className="min-w-0 flex-1">
        <p className="truncate text-body font-medium">{title}</p>
        <p className="truncate text-caption text-muted-foreground">{subtitle}</p>
      </div>
      <Button size="sm" variant={confirm ? "destructive" : "outline"} onClick={() => (confirm ? onRemove() : setConfirm(true))}>
        {confirm ? "Confirmar exclusão" : "Excluir"}
      </Button>
    </div>
  );
}

const EMPTY_FOLDER = { kind: "photo", label: "", drive_folder_id: "" };

function FoldersSection({ wsId, client }: { wsId: string; client: ClientDetail }) {
  const [form, setForm] = useState(EMPTY_FOLDER);
  const add = useExtMutation(wsId, clientsApi.addFolder);
  const remove = useExtMutation(wsId, clientsApi.removeChild);
  return (
    <Section title="Pastas de fotos e vídeos" description="Pastas do Google Drive com o material do próprio cliente.">
      {client.folders.map((f) => (
        <Row key={f.id} title={f.label} subtitle={f.kind === "video" ? "Vídeos" : "Fotos"} onRemove={() => remove.mutate({ id: client.id, group: "folders", child: f.id })} />
      ))}
      <form className="flex flex-wrap gap-2 p-3" onSubmit={(e) => { e.preventDefault(); add.mutate({ id: client.id, ...form }, { onSuccess: () => setForm(EMPTY_FOLDER) }); }}>
        <NativeSelect aria-label="Tipo" value={form.kind} onChange={(e) => setForm({ ...form, kind: e.target.value })}>
          <NativeSelectOption value="photo">Fotos</NativeSelectOption>
          <NativeSelectOption value="video">Vídeos</NativeSelectOption>
        </NativeSelect>
        <Input aria-label="Nome da pasta" placeholder="Nome" required className="w-40" value={form.label} onChange={(e) => setForm({ ...form, label: e.target.value })} />
        <Input aria-label="Link da pasta" placeholder="Link da pasta no Drive" required className="min-w-60 flex-1" value={form.drive_folder_id} onChange={(e) => setForm({ ...form, drive_folder_id: e.target.value })} />
        <Button type="submit" size="sm" disabled={add.isPending}>Adicionar</Button>
      </form>
    </Section>
  );
}

const FILE_KINDS = [
  ["logo:color", "Logo colorido"],
  ["logo:white", "Logo branco"],
  ["logo:black", "Logo preto"],
  ["font:", "Fonte"],
  ["graphic:", "Grafismo"],
  ["manual:", "Manual da marca"],
  ["reference:", "Referência visual"],
] as const;

function FilesSection({ wsId, client }: { wsId: string; client: ClientDetail }) {
  const [kind, setKind] = useState<string>("logo:color");
  const add = useExtMutation(wsId, clientsApi.addFile);
  const remove = useExtMutation(wsId, clientsApi.removeChild);
  const upload = (file: File) => {
    const [category = "", variant = ""] = kind.split(":");
    add.mutate({ id: client.id, file, category, variant }, { onSuccess: () => toast.success("Arquivo enviado") });
  };
  return (
    <Section title="Arquivos da marca" description="Logotipos, fontes, grafismos, manual e referências, até 25 MB cada.">
      {client.files.map((f) => (
        <Row key={f.id} title={f.name} subtitle={FILE_KINDS.find(([key]) => key === `${f.category}:${f.variant}`)?.[1] ?? f.category} onRemove={() => remove.mutate({ id: client.id, group: "files", child: f.id })} />
      ))}
      <div className="flex flex-wrap items-center gap-2 p-3">
        <NativeSelect aria-label="Tipo de arquivo" value={kind} onChange={(e) => setKind(e.target.value)}>
          {FILE_KINDS.map(([key, label]) => (
            <NativeSelectOption key={key} value={key}>{label}</NativeSelectOption>
          ))}
        </NativeSelect>
        <Input
          type="file"
          aria-label="Enviar arquivo"
          className="min-w-60 flex-1"
          disabled={add.isPending}
          onChange={(e) => {
            const file = e.target.files?.[0];
            e.target.value = "";
            if (file) upload(file);
          }}
        />
      </div>
    </Section>
  );
}

const EMPTY_MODEL = { code: "", name: "", format: "feed", figma_node_id: "" };

function CatalogSection({ wsId, client }: { wsId: string; client: ClientDetail }) {
  const [form, setForm] = useState(EMPTY_MODEL);
  const put = useExtMutation(wsId, clientsApi.putModel);
  const remove = useExtMutation(wsId, clientsApi.removeChild);
  return (
    <Section title="Catálogo editorial" description="Modelos aprovados no Figma. Os agentes também registram os modelos que desenham.">
      {client.catalog.map((m) => (
        <Row key={m.code} title={`${m.code} · ${m.name}`} subtitle={`${m.format} · frame ${m.figma_node_id}`} onRemove={() => remove.mutate({ id: client.id, group: "catalog", child: m.code })} />
      ))}
      <form className="flex flex-wrap gap-2 p-3" onSubmit={(e) => { e.preventDefault(); put.mutate({ id: client.id, ...form }, { onSuccess: () => setForm(EMPTY_MODEL) }); }}>
        <Input aria-label="Código" placeholder="S03" required className="w-24" value={form.code} onChange={(e) => setForm({ ...form, code: e.target.value.toUpperCase() })} />
        <Input aria-label="Nome do modelo" placeholder="Nome" required className="min-w-40 flex-1" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        <NativeSelect aria-label="Formato" value={form.format} onChange={(e) => setForm({ ...form, format: e.target.value })}>
          {["feed", "carousel", "story", "reels", "photo"].map((f) => (
            <NativeSelectOption key={f} value={f}>{f}</NativeSelectOption>
          ))}
        </NativeSelect>
        <Input aria-label="Frame do Figma" placeholder="3:2" required className="w-28" value={form.figma_node_id} onChange={(e) => setForm({ ...form, figma_node_id: e.target.value })} />
        <Button type="submit" size="sm" disabled={put.isPending}>Salvar modelo</Button>
      </form>
    </Section>
  );
}

function DeleteSection({ wsId, id, onDone }: { wsId: string; id: string; onDone: () => void }) {
  const [confirm, setConfirm] = useState(false);
  const remove = useExtMutation(wsId, clientsApi.remove);
  return (
    <Button size="sm" variant={confirm ? "destructive" : "outline"} disabled={remove.isPending} onClick={() => (confirm ? remove.mutate(id, { onSuccess: onDone }) : setConfirm(true))}>
      {confirm ? "Confirmar: apagar cliente, arquivos e chave" : "Excluir cliente"}
    </Button>
  );
}
