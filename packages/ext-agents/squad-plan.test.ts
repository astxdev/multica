import { describe, expect, it } from "vitest";
import type { ClientDetail } from "./clients-api";
import { brandSkill, copyFlow, roleOfAgent, slugOf, teamOf } from "./squad-plan";

const client: ClientDetail = {
  id: "c1", project_id: "", has_key: false, name: "Clínica São João", document: "", services: ["social_media"], catalog_style: "",
  brand: { segment: "Saúde", site: "", tagline: "", palette: [{ hex: "#112233", role: "primary", name: "" }], fonts: "Inter", voice: "", rules: ["Nunca prometer cura"], figma_url: "", figma_page: "" },
  folders: [], files: [], catalog: [],
};

describe("client team rules", () => {
  it("names agents from the client, without accents or symbols", () => {
    expect(slugOf("Maví [wrk]")).toBe("mavi-wrk");
    expect(teamOf(client).map((a) => a.name)).toEqual([
      "social-media-clinica-sao-joao",
      "social-media-designer-clinica-sao-joao",
      "social-video-clinica-sao-joao",
    ]);
    expect(teamOf(client)[0]?.instructions).not.toContain("ASTX_INGEST_URL");
    expect(teamOf(client)[0]?.skills).toContain("entrega-multica");
  });

  it("writes the brand skill from the record and omits empty parts", () => {
    const { content } = brandSkill(client);
    expect(content).toContain("name: brand-clinica-sao-joao");
    expect(content).toContain("- Primária: #112233");
    expect(content).toContain("- Nunca prometer cura");
    expect(content).not.toContain("## Voz");
  });

  it("tells the social roles apart", () => {
    expect(roleOfAgent("social-media-designer-x")).toBe("social-media-designer");
    expect(roleOfAgent("social-media-x")).toBe("social-media");
    expect(roleOfAgent("social-video-x")).toBe("social-video");
    expect(roleOfAgent("social-media-video-editor-x")).toBe("social-video");
    expect(roleOfAgent("Radar ASTX")).toBeNull();
  });

  it("copies a flow to the new client and keeps the agency's own name", () => {
    const { draft, warnings } = copyFlow({
      draft: {
        nodes: [
          { id: "perfil", type: "set", position: { x: 0, y: 0 }, prompt: '{"publico":"quem treina Jiu Jitsu"}' },
          { id: "reels", type: "agent", position: { x: 0, y: 0 }, agent_id: "old", prompt: "Reels da Gracie Barra, agência ASTX. --project p-old. Skill brand-gracie-barra-jardim-riacho, arquivo reel-gracie-AAAA-MM-DD.mp4" },
          { id: "news", type: "agent", position: { x: 0, y: 0 }, agent_id: "radar", prompt: "Notícias" },
        ],
        edges: [],
      },
      agents: [{ id: "old", name: "social-media-gracie" }, { id: "radar", name: "Radar" }],
      team: { "social-media": "new" },
      model: { name: "Gracie Barra Jardim Riacho", projectId: "p-old" },
      client,
      projectId: "p-new",
    });
    const [profile, reels, news] = draft.nodes;
    expect(JSON.parse(profile?.prompt ?? "")).toMatchObject({ marca: "Clínica São João. Saúde", publico: "PREENCHER", evitar: ["Nunca prometer cura"] });
    expect(profile?.prompt).not.toContain("Jiu Jitsu");
    expect(reels?.agent_id).toBe("new");
    expect(reels?.prompt).toBe("Reels da Clínica São João, agência ASTX. --project p-new. Skill brand-clinica-sao-joao, arquivo reel-clinica-sao-joao-AAAA-MM-DD.mp4");
    expect(news?.agent_id).toBe("radar");
    expect(warnings.join(" ")).toContain("Radar");
  });
});
