"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, Pencil, Phone, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import {
  projectResourcesOptions,
  useCreateProjectResource,
  useDeleteProjectResource,
  useUpdateProjectResource,
} from "@multica/core/projects";
import { useWorkspaceId } from "@multica/core/hooks";
import type { ContactResourceRef, ProjectResource } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { useT } from "../../i18n";

// Project "Client contacts" sidebar section.
//
// Contacts are project resources of type `contact`: a first name tied to the
// phone/WhatsApp number an agent uses to reach that person. A project holds as
// many as it needs, and every task in the project hands them to the agent as
// context, so the agent knows who is who and which number is theirs.

type ContactResource = ProjectResource & { resource_ref: ContactResourceRef };

/** Narrows a project resource to a contact. */
export function isContactResource(r: ProjectResource): r is ContactResource {
  return r.resource_type === "contact";
}

/**
 * Formats a phone number for display. The server stores digits with the country
 * code and no "+": a Brazilian number (55 + DDD + 8 or 9 digits) gets the usual
 * mask, any other country is shown as +<digits>.
 *
 * @param phone - The number as stored by the server, e.g. "5531971304754"
 * @returns The number ready to show, e.g. "+55 (31) 97130-4754"
 */
export function formatPhoneForDisplay(phone: string): string {
  const digits = phone.replace(/\D/g, "");
  if (digits.startsWith("55") && (digits.length === 12 || digits.length === 13)) {
    const area = digits.slice(2, 4);
    const local = digits.slice(4);
    const cut = local.length - 4;
    return `+55 (${area}) ${local.slice(0, cut)}-${local.slice(cut)}`;
  }
  return digits === "" ? phone : `+${digits}`;
}

const INPUT =
  "bg-transparent text-caption px-2 py-1 outline-none placeholder:text-muted-foreground rounded-md border";

/** Name + phone form, used both to add a contact and to edit one in place. */
function ContactForm({
  initial,
  submitLabel,
  onSubmit,
  onCancel,
}: {
  initial?: ContactResourceRef;
  submitLabel: string;
  onSubmit: (value: ContactResourceRef) => Promise<void>;
  onCancel: () => void;
}) {
  const { t } = useT("projects");
  const [name, setName] = useState(initial?.name ?? "");
  const [phone, setPhone] = useState(initial?.phone ?? "");
  const [submitting, setSubmitting] = useState(false);
  const ready = name.trim() !== "" && phone.trim() !== "";

  const handle = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ready || submitting) return;
    setSubmitting(true);
    try {
      await onSubmit({ name: name.trim(), phone: phone.trim() });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handle} className="flex flex-col gap-1.5 rounded-md border p-1.5">
      <input
        type="text"
        value={name}
        maxLength={80}
        autoFocus
        onChange={(e) => setName(e.target.value)}
        aria-label={t(($) => $.contacts.name_placeholder)}
        placeholder={t(($) => $.contacts.name_placeholder)}
        className={INPUT}
      />
      <input
        type="tel"
        value={phone}
        onChange={(e) => setPhone(e.target.value)}
        aria-label={t(($) => $.contacts.phone_placeholder)}
        placeholder={t(($) => $.contacts.phone_placeholder)}
        className={INPUT}
      />
      <div className="flex justify-end gap-1">
        <Button type="button" size="sm" variant="ghost" className="h-6 px-2 text-caption" onClick={onCancel}>
          {t(($) => $.contacts.cancel)}
        </Button>
        <Button type="submit" size="sm" variant="ghost" className="h-6 px-2 text-caption" disabled={!ready || submitting}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
}

function ContactRow({
  contact,
  onEdit,
  onRemove,
}: {
  contact: ContactResource;
  onEdit: () => void;
  onRemove: () => void;
}) {
  const { t } = useT("projects");
  const { name, phone } = contact.resource_ref;
  return (
    <div className="group flex items-center gap-2 text-caption">
      <Phone className="size-3.5 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium">{name}</p>
        <p className="truncate text-muted-foreground">{formatPhoneForDisplay(phone)}</p>
      </div>
      <button
        type="button"
        onClick={onEdit}
        className="rounded-sm p-0.5 opacity-0 transition-opacity hover:bg-accent group-hover:opacity-100 focus-visible:opacity-100"
        title={t(($) => $.contacts.edit_tooltip)}
        aria-label={t(($) => $.contacts.edit_tooltip)}
      >
        <Pencil className="size-3 text-muted-foreground" />
      </button>
      <button
        type="button"
        onClick={onRemove}
        className="rounded-sm p-0.5 opacity-0 transition-opacity hover:bg-accent group-hover:opacity-100 focus-visible:opacity-100"
        title={t(($) => $.contacts.remove_tooltip)}
        aria-label={t(($) => $.contacts.remove_tooltip)}
      >
        <Trash2 className="size-3 text-muted-foreground" />
      </button>
    </div>
  );
}

export function ProjectContactsSection({ projectId }: { projectId: string }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const [open, setOpen] = useState(true);
  const [adding, setAdding] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);

  const { data: resources = [] } = useQuery(projectResourcesOptions(wsId, projectId));
  const contacts = resources.filter(isContactResource);
  const createResource = useCreateProjectResource(wsId, projectId);
  const updateResource = useUpdateProjectResource(wsId, projectId);
  const deleteResource = useDeleteProjectResource(wsId, projectId);

  const fail = (err: unknown, fallback: string) =>
    toast.error(err instanceof Error && err.message ? err.message : fallback);

  const handleAdd = async (value: ContactResourceRef) => {
    try {
      await createResource.mutateAsync({ resource_type: "contact", resource_ref: value });
      toast.success(t(($) => $.contacts.toast_added));
      setAdding(false);
    } catch (err) {
      fail(err, t(($) => $.contacts.toast_add_failed));
    }
  };

  const handleUpdate = async (contact: ContactResource, value: ContactResourceRef) => {
    try {
      await updateResource.mutateAsync({ resourceId: contact.id, data: { resource_ref: value } });
      toast.success(t(($) => $.contacts.toast_updated));
      setEditingId(null);
    } catch (err) {
      fail(err, t(($) => $.contacts.toast_update_failed));
    }
  };

  const handleRemove = async (contact: ContactResource) => {
    try {
      await deleteResource.mutateAsync(contact.id);
      toast.success(t(($) => $.contacts.toast_removed));
    } catch (err) {
      fail(err, t(($) => $.contacts.toast_remove_failed));
    }
  };

  return (
    <div>
      <button
        type="button"
        className={`mb-2 flex w-full items-center gap-1 rounded-md px-2 py-1 text-caption font-medium transition-colors hover:bg-accent/70 ${open ? "" : "text-muted-foreground hover:text-foreground"}`}
        onClick={() => setOpen(!open)}
      >
        {t(($) => $.contacts.section_header)}
        <ChevronRight
          className={`!size-3 shrink-0 stroke-[2.5] text-muted-foreground transition-transform ${open ? "rotate-90" : ""}`}
        />
      </button>
      {open && (
        <div className="space-y-1.5 pl-2">
          {contacts.length === 0 && !adding && (
            <p className="text-caption text-muted-foreground">{t(($) => $.contacts.empty)}</p>
          )}
          {contacts.map((contact) =>
            editingId === contact.id ? (
              <ContactForm
                key={contact.id}
                initial={contact.resource_ref}
                submitLabel={t(($) => $.contacts.save)}
                onSubmit={(value) => handleUpdate(contact, value)}
                onCancel={() => setEditingId(null)}
              />
            ) : (
              <ContactRow
                key={contact.id}
                contact={contact}
                onEdit={() => {
                  setAdding(false);
                  setEditingId(contact.id);
                }}
                onRemove={() => handleRemove(contact)}
              />
            ),
          )}
          {adding ? (
            <ContactForm
              submitLabel={t(($) => $.contacts.submit)}
              onSubmit={handleAdd}
              onCancel={() => setAdding(false)}
            />
          ) : (
            <Button
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-caption text-muted-foreground hover:text-foreground"
              onClick={() => {
                setEditingId(null);
                setAdding(true);
              }}
            >
              <Plus className="size-3" />
              {t(($) => $.contacts.add_button)}
            </Button>
          )}
          <p className="px-0.5 text-micro text-muted-foreground">{t(($) => $.contacts.hint)}</p>
        </div>
      )}
    </div>
  );
}
