import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@multica/core/i18n/react";
import type { ProjectResource } from "@multica/core/types";
import { RESOURCES } from "../../locales";

vi.mock("@multica/core/hooks", () => ({
  useWorkspaceId: () => "ws-1",
}));

vi.mock("@multica/core/paths", () => ({
  useCurrentWorkspace: () => undefined,
}));

vi.mock("../../platform", () => ({
  isDesktopShell: () => false,
  pickDirectory: vi.fn(),
  useLocalDaemonStatus: () => ({ daemonId: null, deviceName: null, running: false }),
  validateLocalDirectory: vi.fn(),
}));

const mockListResources = vi.hoisted(() => vi.fn());
const mockCreateResource = vi.hoisted(() => vi.fn());
const mockUpdateResource = vi.hoisted(() => vi.fn());
const mockDeleteResource = vi.hoisted(() => vi.fn());

vi.mock("@multica/core/api", () => ({
  api: {
    listProjectResources: (...args: unknown[]) => mockListResources(...args),
    createProjectResource: (...args: unknown[]) => mockCreateResource(...args),
    updateProjectResource: (...args: unknown[]) => mockUpdateResource(...args),
    deleteProjectResource: (...args: unknown[]) => mockDeleteResource(...args),
  },
}));

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
}));

// Import AFTER mocks are registered.
import { toast } from "sonner";
import { ProjectContactsSection, formatPhoneForDisplay } from "./project-contacts-section";
import { ProjectResourcesSection } from "./project-resources-section";

function renderWith(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <I18nProvider locale="en" resources={RESOURCES}>
        {ui}
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function contact(id: string, name: string, phone: string): ProjectResource {
  return {
    id,
    project_id: "proj-1",
    workspace_id: "ws-1",
    resource_type: "contact",
    resource_ref: { name, phone },
    label: null,
    position: 0,
    created_at: new Date(0).toISOString(),
    created_by: null,
  };
}

describe("formatPhoneForDisplay", () => {
  it.each([
    ["5531971304754", "+55 (31) 97130-4754"],
    ["553133334444", "+55 (31) 3333-4444"],
    ["14155552671", "+14155552671"],
    ["351912345678", "+351912345678"],
  ])("formats %s as %s", (input, expected) => {
    expect(formatPhoneForDisplay(input)).toBe(expected);
  });
});

describe("ProjectContactsSection", () => {
  beforeEach(() => {
    mockListResources.mockReset();
    mockCreateResource.mockReset();
    mockUpdateResource.mockReset();
    mockDeleteResource.mockReset();
    vi.mocked(toast.success).mockClear();
    vi.mocked(toast.error).mockClear();
  });

  it("lists every contact with its own number", async () => {
    mockListResources.mockResolvedValue({
      resources: [contact("c1", "Maria", "5511999998888"), contact("c2", "João", "14155552671")],
      total: 2,
    });
    renderWith(<ProjectContactsSection projectId="proj-1" />);

    const maria = (await screen.findByText("Maria")).closest("div.group") as HTMLElement;
    expect(within(maria).getByText("+55 (11) 99999-8888")).toBeInTheDocument();
    const joao = screen.getByText("João").closest("div.group") as HTMLElement;
    expect(within(joao).getByText("+14155552671")).toBeInTheDocument();
  });

  it("keeps the add button disabled until name and phone are filled, then creates a contact resource", async () => {
    mockListResources.mockResolvedValue({ resources: [], total: 0 });
    mockCreateResource.mockResolvedValue(contact("c9", "Ana", "5511988887777"));
    renderWith(<ProjectContactsSection projectId="proj-1" />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole("button", { name: /Add contact/ }));
    const name = screen.getByPlaceholderText("First name");
    const form = name.closest("form") as HTMLFormElement;
    const submit = within(form).getByRole("button", { name: "Add" });
    expect(submit).toBeDisabled();

    await user.type(name, "  Ana ");
    expect(submit).toBeDisabled();
    await user.type(within(form).getByPlaceholderText(/Phone/), "(11) 98888-7777");
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() => expect(mockCreateResource).toHaveBeenCalledTimes(1));
    expect(mockCreateResource).toHaveBeenCalledWith("proj-1", {
      resource_type: "contact",
      resource_ref: { name: "Ana", phone: "(11) 98888-7777" },
    });
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("Contact added"));
  });

  it("shows the server's message when the phone is rejected", async () => {
    mockListResources.mockResolvedValue({ resources: [], total: 0 });
    mockCreateResource.mockRejectedValue(new Error("contact: phone must have 10 to 15 digits, including the area code"));
    renderWith(<ProjectContactsSection projectId="proj-1" />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole("button", { name: /Add contact/ }));
    await user.type(screen.getByPlaceholderText("First name"), "Ana");
    await user.type(screen.getByPlaceholderText(/Phone/), "123");
    await user.click(screen.getByRole("button", { name: "Add" }));

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining("phone must have")));
  });

  it("edits a contact in place, keeping the type", async () => {
    mockListResources.mockResolvedValue({ resources: [contact("c1", "Maria", "5511999998888")], total: 1 });
    mockUpdateResource.mockResolvedValue(contact("c1", "Maria", "5511977776666"));
    renderWith(<ProjectContactsSection projectId="proj-1" />);
    const user = userEvent.setup();

    await screen.findByText("Maria");
    await user.click(screen.getByRole("button", { name: "Edit" }));
    const phone = screen.getByPlaceholderText(/Phone/);
    await user.clear(phone);
    await user.type(phone, "11977776666");
    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(mockUpdateResource).toHaveBeenCalledTimes(1));
    expect(mockUpdateResource).toHaveBeenCalledWith("proj-1", "c1", {
      resource_ref: { name: "Maria", phone: "11977776666" },
    });
  });

  it("removes a contact", async () => {
    mockListResources.mockResolvedValue({ resources: [contact("c1", "Maria", "5511999998888")], total: 1 });
    mockDeleteResource.mockResolvedValue(undefined);
    renderWith(<ProjectContactsSection projectId="proj-1" />);
    const user = userEvent.setup();

    await screen.findByText("Maria");
    await user.click(screen.getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(mockDeleteResource).toHaveBeenCalledWith("proj-1", "c1"));
  });

  it("does not leak contacts into the Resources section", async () => {
    mockListResources.mockResolvedValue({ resources: [contact("c1", "Maria", "5511999998888")], total: 1 });
    renderWith(<ProjectResourcesSection projectId="proj-1" />);

    await screen.findByText("No resources attached.");
    expect(screen.queryByText("Maria")).not.toBeInTheDocument();
    expect(screen.queryByText("contact")).not.toBeInTheDocument();
  });
});
