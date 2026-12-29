/**
 * @file flow-templates.ts
 * @description The agency's standard social media and SEO flows.
 *
 * Responsibility: build the draft of a new client from its record and agents.
 * Nothing here names a real client: what changes per client comes in as input,
 * and audience and themes are edited in the flow's "perfil" node. Agent-facing
 * copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * const draft = socialFlow({ client, slug, projectId, agents, connectionId })
 */
import type { ClientDetail } from "./clients-api";
import { layoutNodes } from "./flow-import";
import type { FlowGraph } from "./flows-api";

type Node = Omit<FlowGraph["nodes"][number], "position">;

const lines = (...text: string[]) => text.join("\n\n");

const graph = (nodes: Node[], edges: [string, string][]): FlowGraph => {
  const connections = edges.map(([source, target]) => ({ source, target }));
  return { nodes: layoutNodes(nodes, connections), edges: connections };
};

/** What every step knows about the client. Unknown fields are left for the agents to infer. */
function profileOf(client: ClientDetail): string {
  const { brand } = client;
  const unknown = "a definir: deduza da skill da marca e do site";
  return JSON.stringify(
    {
      marca: [client.name, brand.segment, brand.tagline].filter(Boolean).join(". "),
      site: brand.site || unknown,
      tom_de_voz: brand.voice || unknown,
      publico: unknown,
      pilares: [unknown],
      evitar: brand.rules.filter((rule) => rule.trim()),
      cta: unknown,
    },
    null,
    2,
  );
}

export type SocialFlowInput = {
  client: ClientDetail;
  /** Client name as used in agent, skill and file names. */
  slug: string;
  projectId: string;
  agents: { social: string; designer: string; video: string };
  /** Social connection of the project; publishing steps stay unset without it. */
  connectionId?: string;
};

/** Weekly posts and voice-over reels, designed, reviewed, approved by the client and published. */
export function socialFlow({ client, slug, projectId, agents, connectionId }: SocialFlowInput): FlowGraph {
  const name = client.name;
  const brand = `brand-${slug}`;
  const noIssue =
    "IMPORTANTE: não crie issue, subtarefa nem comentário com o resultado. O texto final da sua resposta é o próprio JSON completo, sem resumo.";
  const subIssue = (title: string, file: string) =>
    `multica issue create --parent <id desta issue> --project ${projectId} --status in_review_internal --title "${title}" --description-file ${file}`;
  const block = (date: string) =>
    `\`\`\`json\n{"legenda": "legenda final com CTA e hashtags", "publicar_em": "${date}", "plataformas": ["facebook", "instagram"]}\n\`\`\``;
  const publish = (id: string, field: string): Node => ({ id, type: "publish_social", field, value: connectionId });

  return graph(
    [
      { id: "gatilho", type: "trigger" },
      { id: "perfil", type: "set", prompt: profileOf(client) },
      {
        id: "noticias",
        type: "agent",
        agent_id: agents.social,
        retries: "1",
        prompt: lines(
          `Busque notícias dos últimos 7 dias relevantes para o setor em que ${name} atua e para o público dela.`,
          "Perfil: {{nos.perfil.saida}}",
          'Responda SOMENTE com um JSON:\n{"noticias":[{"titulo":"string","fonte":"string","link":"string","por_que_importa":"string","angulo":"string"}]}',
          "Máximo de 4 itens, com buscas curtas e objetivas, só fontes confiáveis e com link verificável. Sem nada relevante, devolva a lista vazia.",
          noIssue,
        ),
      },
      {
        id: "calendario",
        type: "agent",
        agent_id: agents.social,
        retries: "1",
        prompt: lines(
          `Monte o calendário editorial de ${name} começando na próxima segunda-feira (nunca antes de 3 dias a partir de hoje, para o cliente ter tempo de aprovar).`,
          "Período e orientação extra do gatilho (pode estar vazio): {{entrada}}\nPerfil: {{nos.perfil.saida}}\nNotícias: {{nos.noticias.saida}}",
          'PERÍODO: use o número de dias pedido no gatilho (ex.: "30 dias"). Sem pedido, 7 dias.',
          "QUANTIDADE: de 3 a 4 posts (post ou carrossel) por semana, equilibrando os pilares, com no máximo 1 carrossel por semana. Além deles, 1 reel por semana completa do período: 7 dias = 1, 15 dias = 2, 30 dias = 4. No mínimo 1.",
          "QUAIS PAUTAS VIRAM REEL: escolha as que ganham com voz, movimento e cena real: erro comum, pergunta frequente, como fazer algo, bastidor, história. Não vira reel: lista ou comparação que a pessoa precisa parar para ler, aviso de data, ideia sem cena concreta. O reel é uma pauta própria, não repete o tema de um post.",
          'FOTO DA CAPA: marque cada item de "pautas" com "foto": "propria" (banco de fotos do cliente) ou "banco" (Pexels). Na ordem de publicar_em, alterne as duas, começando por "propria". Pauta sobre pessoas, bastidor, opinião ou história pede "propria"; dado ou conceito abstrato pede "banco". Nunca mais de 2 seguidas iguais.',
          "Considere datas comemorativas, sazonalidade e eventos do setor no período, pelo que você já sabe, sem fazer buscas. Só use uma data se tiver relação real com o público. Não repita temas recentes do projeto.",
          "Aviso de horário, evento, depoimento ou preço só entra se a informação estiver na orientação do gatilho ou em uma issue do projeto.",
          'Responda SOMENTE com um JSON:\n{"pautas":[{"tema":"string","pilar":"string","reflexao":"string","formato":"post|carrossel","foto":"propria|banco","publicar_em":"AAAA-MM-DDT09:00:00-03:00","fonte_link":"string ou vazio"}],\n"reels":[{"tema":"string","pilar":"string","por_que_reel":"string","gancho":"string","publicar_em":"AAAA-MM-DDT18:00:00-03:00","fonte_link":"string ou vazio"}],\n"nao_viraram_reel":[{"tema":"string","motivo":"string"}]}',
          noIssue,
        ),
      },
      {
        id: "posts",
        type: "agent",
        agent_id: agents.social,
        prompt: lines(
          `Escreva os posts de ${name} seguindo este perfil: {{nos.perfil.saida}}`,
          'Calendário (use SOMENTE a lista "pautas"; os reels são escritos em outro passo): {{nos.calendario.saida}}',
          "Crie CADA post como uma sub-issue da issue deste passo:",
          subIssue("<tema>", "post.md"),
          'A descrição tem só o conteúdo da arte: rótulo do assunto (até 3 palavras), manchete (até 12 palavras, uma ideia), apoio (até 30 palavras) e fonte, se houver. No carrossel, o texto de cada um dos 5 slides: capa, três de conteúdo e chamada. Depois, uma linha "FOTO: propria" ou "FOTO: banco", copiada da pauta, e uma ideia de foto em uma frase. NÃO defina composição, cores, fontes, tamanhos nem modelo: isso é do designer.',
          "Não invente horário, preço, nome, depoimento nem resultado. Sem a informação, escreva por outro ângulo, sem deixar campo entre colchetes.",
          "No FINAL, exatamente um bloco assim, que é o que será aprovado e publicado (use o publicar_em da pauta):",
          block("2027-01-04T09:00:00-03:00"),
          "Não atribua as sub-issues a ninguém e não publique nada.",
          "Se as pautas acima vierem como resumo citando uma issue, leia os comentários dessa issue e use as pautas completas antes de escrever.",
        ),
      },
      {
        id: "reels",
        type: "agent",
        agent_id: agents.social,
        prompt: lines(
          `Escreva os roteiros dos reels de ${name} seguindo este perfil: {{nos.perfil.saida}}`,
          'Calendário (use SOMENTE a lista "reels"): {{nos.calendario.saida}}',
          "São reels com locução (voice over), sem ninguém falando para a câmera. Crie CADA reel como uma sub-issue da issue deste passo:",
          subIssue("Reel: <tema>", "reel.md"),
          "A descrição tem:\n1. POR QUE É REEL: uma frase.\n2. CAPA: a manchete da capa, com até 7 palavras.\n3. LOCUÇÃO: o texto exato que será narrado, de 25 a 60 segundos, frases curtas. Estrutura: gancho nos 2 primeiros segundos, resposta mostrada em cena e fecho com convite. Escreva números e siglas como se falam.\n4. CENAS: para cada trecho da locução, o que a pessoa vê e a palavra ou frase curta na tela.\n5. FONTES: link de todo número ou fato citado. Sem fonte, não cite.\n6. No FINAL, exatamente um bloco assim, que é o que será aprovado e publicado (use o publicar_em da pauta):",
          block("2027-01-07T18:00:00-03:00"),
          "NÃO defina cores, fontes nem tamanhos: isso é do editor de vídeo. Não invente horário, preço, nome nem depoimento. Não atribua as sub-issues a ninguém e não publique nada.",
        ),
      },
      {
        id: "arte",
        type: "comment_children",
        field: "posts",
        agent_id: agents.designer,
        prompt: lines(
          "faça a arte deste post ignorando qualquer direção de arte que esteja na descrição.",
          `CATÁLOGO E MARCA: consulte o catálogo do cliente (GET em brand-catalog) e a skill ${brand}. Com catálogo, abra o arquivo do Figma (FIGMA_BRAND_FILE ou o link da skill), escolha o modelo que melhor combine com o conteúdo e desenhe em um frame novo, sem alterar os modelos. O catálogo vence a skill em cores e fontes. Sem catálogo ou sem Figma, siga a skill da marca e diga isso na issue. O texto dos modelos é exemplo: nunca copie dele horário, preço, nome ou depoimento.`,
          "FOTO: a linha FOTO da descrição define a origem.\n- FOTO: propria. Use o banco de fotos do cliente: rode `astx-video media-ls --kind photo`, depois `astx-video media-sheet --kind photo --out previews` (mais páginas com --page 2), olhe as miniaturas e baixe só a escolhida com `astx-video media-get <id> --out midia`.\n- FOTO: banco. Use foto do Pexels.\nSe o banco do cliente estiver vazio, der erro ou não tiver foto que combine, use o Pexels e diga isso na issue. Nunca apresente pessoa de banco de imagem como alguém da empresa e não altere rosto nem corpo de ninguém. Não repita foto nem modelo dos outros posts desta semana.",
          "Formato: 1080x1350 (no carrossel, um PNG por slide, na ordem). Antes de anexar, olhe a imagem exportada e corrija: logotipo presente, nada cortado, nada sobre rosto, acentos certos, nenhum texto de exemplo sobrando.",
          "Anexe os PNGs em um comentário nesta issue, com o código do modelo e a origem de cada foto.",
          'LINKS DO FIGMA: no bloco json da descrição, grave o campo "figma" com o link de cada frame, na ordem dos slides, assim: "figma": ["https://www.figma.com/design/<arquivo>/<nome>?node-id=<id>"]. Não altere os outros campos. Numa revisão, altere o mesmo frame; se criar outro, troque o link. A arte que vai ao cliente é exportada desses frames. Se desenhou sem Figma, não inclua o campo.',
          "Não publique nada. Ao terminar, deixe a issue em revisão interna.",
        ),
      },
      {
        id: "video",
        type: "comment_children",
        field: "reels",
        agent_id: agents.video,
        prompt: lines(
          `produza este reel em MP4 (1080x1920) seguindo a skill astx-video e a skill ${brand}. A CAPA, a LOCUÇÃO e as CENAS estão na descrição. Aqui a entrega é SÓ nesta issue: não use a ingestão nem o Drive para entregar. Se a skill astx-video não estiver disponível para você, avise nesta issue e pare.`,
          'LOCUÇÃO: gere pela API da ElevenLabs (POST https://api.elevenlabs.io/v1/text-to-speech/$ELEVENLABS_VOICE_ID/with-timestamps, cabeçalho xi-api-key: $ELEVENLABS_API_KEY, corpo com "text" e "model_id":"eleven_multilingual_v2"). O áudio vem em audio_base64 e o tempo de cada caractere em alignment: use esses tempos para sincronizar cenas e legendas. Envie o texto exatamente como está, uma vez só (cada chamada gasta crédito); guarde o JSON e reaproveite nas revisões sem texto novo. Se as variáveis não existirem, avise nesta issue e pare: não entregue reel sem locução.',
          "CAPA: o primeiro quadro é a capa, com a manchete de CAPA, no estilo de um modelo de reel do catálogo quando houver. Texto entre y 250 e 1620.",
          "MÍDIA, nesta ordem:\n1. Vídeos e fotos do próprio cliente (astx-video media-ls, ou a pasta do Drive citada na issue). Olhe os quadros antes de escolher e corte só o trecho útil.\n2. Pexels, para o que o cliente não cobre.\n3. Imagem estática com zoom ou movimento, para diagrama ou ilustração.\nNão gere pessoas com IA e nunca apresente pessoa de banco como alguém da empresa. Não simule com texto na tela uma ferramenta que não está disponível: use a próxima da lista e diga na issue.",
          "DIREÇÃO: modo DOCUMENTAL da skill astx-video: imagem real em tela cheia, cortes no ritmo da fala, texto curto na tela e no máximo um recurso gráfico por cena, na identidade da marca. Legenda da locução sempre legível na zona segura. Música só a da pasta da agência, a 10% sob a voz.",
          `Faça o rascunho, confira os quadros e só então o render final. Um render por vez. Nomeie o arquivo reel-${slug}-AAAA-MM-DD-tema.mp4 (data do publicar_em, tema curto em minúsculas, sem acento, com hífen) e anexe o MP4 final em um comentário nesta issue, com a lista das mídias usadas e suas origens. O último vídeo anexado por você é o que o cliente aprova e o que é publicado: não anexe rascunho, e numa revisão anexe o MP4 novo. Entre 3 e 90 segundos, H.264 com AAC. Não altere o bloco json, deixe a issue em revisão interna e não publique nada.`,
        ),
      },
      { id: "producao", type: "join" },
      {
        id: "revisao",
        type: "approval",
        prompt:
          "Revisão interna (espere o designer e o editor terminarem, ou o envio falha). Confira: arte, vídeo e legenda; horários e preços; autorização de imagem; datas de publicação. Para ajustar uma arte, altere o frame no Figma antes de aprovar: ao aprovar, a arte é exportada de lá. Ao aprovar aqui, posts e reels seguem para o cliente no mesmo link do WhatsApp.\nPosts: {{nos.arte.saida.issues}}\nReels: {{nos.video.saida.issues}}",
      },
      { id: "enviar_cliente", type: "send_approval", field: "posts", value: "30" },
      { id: "enviar_reels", type: "send_approval", field: "reels", value: "30" },
      publish("publicar", "posts"),
      publish("publicar_reels", "reels"),
      { id: "juntar", type: "join" },
      {
        id: "saida",
        type: "output",
        prompt: "Aprovado pelo cliente. Posts agendados: {{nos.publicar.saida.enfileirados}}. Reels agendados: {{nos.publicar_reels.saida.enfileirados}}.",
      },
    ],
    [
      ["gatilho", "perfil"],
      ["perfil", "noticias"],
      ["noticias", "calendario"],
      ["calendario", "posts"],
      ["posts", "arte"],
      ["arte", "producao"],
      ["calendario", "reels"],
      ["reels", "video"],
      ["video", "producao"],
      ["producao", "revisao"],
      ["revisao", "enviar_cliente"],
      ["enviar_cliente", "publicar"],
      ["publicar", "juntar"],
      ["revisao", "enviar_reels"],
      ["enviar_reels", "publicar_reels"],
      ["publicar_reels", "juntar"],
      ["juntar", "saida"],
    ],
  );
}

export type SeoFlowInput = { projectId: string; analystId: string; writer: { id: string; name: string } };

/** An analyst opens one sub-issue per article and the writer schedules each. */
export function seoFlow({ projectId, analystId, writer }: SeoFlowInput): FlowGraph {
  return graph(
    [
      { id: "inicio", type: "trigger" },
      {
        id: "analista_de_seo",
        type: "agent",
        agent_id: analystId,
        prompt: lines(
          "Você decide a pauta de artigos do blog. Levante as palavras-chave e defina o tema e o contexto de cada artigo.",
          "Orientação extra do gatilho, se houver (pode estar vazia): {{entrada}}",
          `Crie EXATAMENTE 5 artigos. Para CADA um, crie uma sub-issue DESTA issue (a issue em que você está rodando agora), atribuída ao agente ${writer.name} e ao projeto desta issue, com o comando:`,
          `multica issue create --parent <id desta issue> --project ${projectId} --assignee "${writer.name}" --title "<título sugerido>" --description "<palavra-chave principal, palavras-chave secundárias, volume de busca, intenção de busca, contexto do tema e o roteiro (H2/H3) do artigo>"`,
          "Não use aspas duplas dentro do título nem da descrição.",
          "Use sempre --parent com o id desta issue: sem isso o fluxo não encontra os artigos. Não crie nenhuma issue fora dela.",
          "No fim, responda só com um resumo: quantos artigos criou e o título de cada um.",
        ),
      },
      {
        id: "agendar_artigos",
        type: "comment_children",
        field: "analista_de_seo",
        agent_id: writer.id,
        prompt: "agende esse artigo para a próxima data que ainda não tiver artigo agendado. Use as credenciais do CMS.",
      },
      { id: "fim", type: "output", prompt: "{{nos.agendar_artigos.saida.comentadas}} artigos enviados para agendamento." },
    ],
    [
      ["inicio", "analista_de_seo"],
      ["analista_de_seo", "agendar_artigos"],
      ["agendar_artigos", "fim"],
    ],
  );
}
