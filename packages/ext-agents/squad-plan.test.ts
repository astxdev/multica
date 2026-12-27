import { describe, expect, it } from "vitest";
import type { ClientDetail } from "./clients-api";
import { parseFlowJson } from "./flow-import";
import { seoFlow, socialFlow } from "./flow-templates";
import { brandSkill, isSameAgent, isSeoFlowOf, isSocialFlowOf, slugOf, teamOf } from "./squad-plan";

const client: ClientDetail = {
  id: "c1", project_id: "", has_key: false, name: "Clínica São João", document: "", services: ["social_media"], catalog_style: "",
  brand: { segment: "Saúde", site: "", tagline: "", palette: [{ hex: "#112233", role: "primary", name: "" }], fonts: "Inter", voice: "", rules: ["Nunca prometer cura"], figma_url: "", figma_page: "" },
  folders: [], files: [], catalog: [],
};

describe("client team rules", () => {
  it("names agents from the client, without accents or symbols", () => {
    expect(slugOf("Café [wrk]")).toBe("cafe-wrk");
    expect(teamOf(client).map((a) => a.name)).toEqual([
      "social-media-clinica-sao-joao",
      "social-media-designer-clinica-sao-joao",
      "social-video-clinica-sao-joao",
    ]);
    expect(teamOf(client)[0]?.instructions).not.toContain("ASTX_INGEST_URL");
    expect(teamOf(client)[0]?.skills).toContain("entrega-multica");
  });

  it("creates agents only for the contracted services", () => {
    const team = teamOf({ name: "ACME", services: ["seo", "website", "branding"] });
    expect(team.map((a) => a.name)).toEqual(["seo-analyst-acme", "seo-writer-acme", "website-acme"]);
    expect(team[0]?.skills).not.toContain("design-acme");
    expect(team[0]?.instructions).not.toContain("brand-catalog");
  });

  it("recognizes older agents and SEO flows of the same client", () => {
    const writer = { name: "seo-writer-cafe-wrk", role: "seo-writer" as const };
    expect(isSameAgent("seo-writer-café", writer, "Café [wrk]")).toBe(true);
    expect(isSameAgent("seo-writer-loja", writer, "Café [wrk]")).toBe(false);
    expect(isSeoFlowOf("Café_SEO_V1.2", "Café [wrk]")).toBe(true);
    expect(isSeoFlowOf("SEO | ACME", "ACME")).toBe(true);
    expect(isSeoFlowOf("Social Media | ACME", "ACME")).toBe(false);
  });

  it("builds the standard flows around the client's project and agents", () => {
    const seo = seoFlow({ projectId: "p1", analystId: "a", writer: { id: "w", name: "seo-writer-acme" } });
    expect(seo.nodes[1]?.prompt).toContain('--project p1 --assignee "seo-writer-acme"');
    expect(seo.nodes[2]).toMatchObject({ type: "comment_children", field: "analista_de_seo", agent_id: "w" });

    const social = socialFlow({ client, slug: "clinica-sao-joao", projectId: "p1", agents: { social: "s", designer: "d", video: "v" }, connectionId: "c" });
    expect(social.nodes).toHaveLength(16);
    expect(JSON.parse(social.nodes[1]?.prompt ?? "")).toMatchObject({ marca: "Clínica São João. Saúde", evitar: ["Nunca prometer cura"] });
    expect(social.nodes.filter((n) => n.type === "publish_social").map((n) => n.value)).toEqual(["c", "c"]);
    for (const draft of [seo, social]) expect(parseFlowJson(JSON.stringify(draft), "x").ok).toBe(true);
    expect(isSocialFlowOf("Social Media | Padaria Sol V1.3", "Padaria Sol Nascente")).toBe(true);
    expect(isSocialFlowOf("Social Media | ASTX V1.3", "Loja")).toBe(false);
  });

  it("writes the brand skill from the record and omits empty parts", () => {
    const { content } = brandSkill(client);
    expect(content).toContain("name: brand-clinica-sao-joao");
    expect(content).toContain("- Primária: #112233");
    expect(content).toContain("- Nunca prometer cura");
    expect(content).not.toContain("## Voz");
  });


});
