# Treinamento: como puxar dados entre os nós de um fluxo

Este guia usa um fluxo de SEO como exemplo, do começo ao fim:

```
┌─────────┐    ┌─────────────────┐    ┌────────────────┐    ┌────────────┐    ┌───────┐
│ Gatilho │───▶│     Agente      │───▶│     Agente     │───▶│  Condição  │───▶│ Saída │
│ inicio  │    │ analista_de_seo │    │ copywriter_seo │    │  aprovado  │    │ final │
└─────────┘    └─────────────────┘    └────────────────┘    └────────────┘    └───────┘
```

---

## 1. A ideia em 30 segundos

Cada nó, quando termina, **guarda uma saída**. Os nós seguintes leem essa saída escrevendo o caminho dela entre chaves duplas.

Só existem duas origens de dados:

| Quero ler | Escrevo |
| --- | --- |
| O que entrou no fluxo (gatilho) | `{{entrada.campo}}` |
| O que um nó anterior respondeu | `{{nos.NOME_DO_NO.saida.campo}}` |

E o caminho se lê da esquerda para a direita:

```
{{ nos . analista_de_seo . saida . texto }}
   ───   ───────────────   ─────   ─────
    │           │            │       └── qual campo
    │           │            └────────── sempre "saida"
    │           └─────────────────────── o nome do nó, igual ao do canvas
    └─────────────────────────────────── sempre "nos" (sem acento)
```

---

## 2. Puxar dados do gatilho

A entrada é um JSON. Para testar, você digita ele no campo **Entrada (JSON)** e clica em **Rodar agora**. No webhook, é o corpo da requisição.

Se a entrada for:

```json
{
  "tema": "jiu-jitsu para iniciantes",
  "cliente": "Gameplanbjj",
  "publico": {
    "idade": "25 a 40",
    "cidade": "São Paulo"
  },
  "concorrentes": ["site-a.com", "site-b.com"]
}
```

Então:

| Você escreve | O agente recebe |
| --- | --- |
| `{{entrada.tema}}` | `jiu-jitsu para iniciantes` |
| `{{entrada.cliente}}` | `Gameplanbjj` |
| `{{entrada.publico.cidade}}` | `São Paulo` |
| `{{entrada.concorrentes.0}}` | `site-a.com` (listas começam no **0**) |
| `{{entrada.concorrentes.1}}` | `site-b.com` |
| `{{entrada.concorrentes}}` | `["site-a.com","site-b.com"]` |
| `{{entrada.publico}}` | `{"cidade":"São Paulo","idade":"25 a 40"}` |
| `{{entrada}}` | a entrada inteira, em JSON |

Regra: **ponto entra um nível**. Objeto, usa o nome do campo. Lista, usa o número da posição.

---

## 3. Puxar a saída de um agente em texto

Se o agente respondeu em texto normal, a resposta inteira fica em `saida.texto`.

**Nó `analista_de_seo`**, instrução:

```
Faça uma pesquisa de palavras-chave sobre {{entrada.tema}}
para o público de {{entrada.publico.cidade}}.
```

**Nó `copywriter_seo`**, instrução:

```
Escreva um artigo de blog com base nesta pesquisa:

{{nos.analista_de_seo.saida.texto}}
```

Isso já resolve a maioria dos fluxos. Use JSON (próxima seção) só quando precisar de **pedaços** da resposta.

---

## 4. Puxar a saída de um agente em JSON

Para puxar campo por campo, você precisa fazer duas coisas.

### Passo 1: peça o JSON na instrução do nó

**Nó `analista_de_seo`**, instrução:

```
Faça uma pesquisa de palavras-chave sobre {{entrada.tema}}.

Responda SOMENTE com um JSON, sem nenhum texto antes ou depois, neste formato:

{
  "palavra_principal": "string",
  "volume": 0,
  "secundarias": ["string", "string"],
  "titulo": {
    "sugestao": "string",
    "alternativa": "string"
  }
}
```

O agente vai responder algo assim:

```json
{
  "palavra_principal": "jiu jitsu para iniciantes",
  "volume": 4400,
  "secundarias": ["aula de jiu jitsu", "faixa branca"],
  "titulo": {
    "sugestao": "Jiu-jitsu para iniciantes: por onde começar",
    "alternativa": "Seu primeiro mês no tatame"
  }
}
```

### Passo 2: puxe os campos no nó seguinte

**Nó `copywriter_seo`**, instrução:

```
Escreva um artigo de blog.

- Título: {{nos.analista_de_seo.saida.titulo.sugestao}}
- Palavra-chave principal: {{nos.analista_de_seo.saida.palavra_principal}}
- Volume de busca: {{nos.analista_de_seo.saida.volume}}
- Use também: {{nos.analista_de_seo.saida.secundarias}}
```

O que o copywriter recebe de verdade:

```
Escreva um artigo de blog.

- Título: Jiu-jitsu para iniciantes: por onde começar
- Palavra-chave principal: jiu jitsu para iniciantes
- Volume de busca: 4400
- Use também: ["aula de jiu jitsu","faixa branca"]
```

### Texto ou JSON: um ou outro

| O agente respondeu | `saida.texto` | `saida.titulo` |
| --- | --- | --- |
| Texto normal | funciona | não existe |
| Só um JSON | **não existe** | funciona |
| "Claro! Aqui está:" + um JSON | funciona (vem tudo como texto) | **não existe** |

Por isso o "SOMENTE com um JSON, sem nenhum texto antes ou depois" é importante. Uma frase antes e a resposta inteira vira texto.

Quer passar o JSON inteiro adiante, sem escolher campo? Use `{{nos.analista_de_seo.saida}}`.

---

## 5. O que cada tipo de nó devolve

| Nó | Saída | Como puxar |
| --- | --- | --- |
| **Gatilho** | A própria entrada | `{{entrada.campo}}` |
| **Agente** (respondeu texto) | `{"texto": "..."}` | `{{nos.nome.saida.texto}}` |
| **Agente** (respondeu JSON) | O JSON dele | `{{nos.nome.saida.campo}}` |
| **Condição** | `{"resultado": true}` ou `false` | `{{nos.nome.saida.resultado}}` |
| **Aprovação humana** | `{"aprovado": true}` | `{{nos.nome.saida.aprovado}}` |
| **Saída** | É o resultado final do fluxo | não tem nó depois dela |

Você pode puxar de **qualquer nó que já rodou**, não só do imediatamente anterior. O nó `final` pode ler o `analista_de_seo` mesmo com outros no meio.

---

## 6. Condição: aqui é SEM chaves

No campo **Campo** da condição você escreve o caminho **sem** `{{ }}`.

| Campo | Operador | Valor | Segue pelo "sim" quando |
| --- | --- | --- | --- |
| `nos.analista_de_seo.saida.volume` | é maior que | `1000` | o volume passa de 1000 |
| `nos.analista_de_seo.saida.palavra_principal` | contém | `jiu` | a palavra tem "jiu" |
| `nos.copywriter_seo.saida.status` | é igual a | `pronto` | o status é exatamente "pronto" |
| `entrada.cliente` | é diferente de | `Gameplanbjj` | é qualquer outro cliente |
| `entrada.publico.cidade` | existe | (vazio) | o campo veio preenchido na entrada |

Cuidados:

- **é maior que** e **é menor que** só funcionam com número.
- **é igual a** diferencia maiúscula de minúscula: `Pronto` é diferente de `pronto`.
- As **duas** saídas (sim e não) precisam estar conectadas para o fluxo publicar.

---

## 7. O nó de Saída

O que você escreve nele é o resultado final do fluxo. A sintaxe é a mesma:

```
Artigo pronto para {{entrada.cliente}}:

{{nos.copywriter_seo.saida.texto}}
```

Se deixar o nó de Saída **em branco**, o resultado do fluxo é a entrada original, o que quase nunca é o que você quer.

---

## 8. Erros comuns

| Você escreveu | Problema | O certo |
| --- | --- | --- |
| `{{nós.analista_de_seo.saida.texto}}` | `nós` com acento | `{{nos.analista_de_seo.saida.texto}}` |
| `{{nos.analista_de_seo.saída.texto}}` | `saída` com acento | `{{nos.analista_de_seo.saida.texto}}` |
| `{{nos.analista_de_seo.texto}}` | faltou o `saida` | `{{nos.analista_de_seo.saida.texto}}` |
| `{{nos.Analista de SEO.saida.texto}}` | nome diferente do canvas, com espaço | `{{nos.analista_de_seo.saida.texto}}` |
| `{nos.analista_de_seo.saida.texto}` | uma chave só | `{{nos.analista_de_seo.saida.texto}}` |
| `{{entrada.concorrentes.[0]}}` | colchete | `{{entrada.concorrentes.0}}` |
| `{{nos.copywriter_seo.saida.texto}}` dentro do `analista_de_seo` | o copywriter ainda não rodou | só puxe de nós **anteriores** |

Quando um caminho não existe, o fluxo **para** e mostra `campo não encontrado: ...` com o caminho que falhou. Ele nunca manda o campo vazio para o agente.

Outros dois casos que dão esse erro:

- **Nó que ficou no outro lado de uma condição.** Se o fluxo foi pelo "sim", os nós do "não" não rodaram e não têm saída.
- **Fluxo disparado por agenda** que usa `{{entrada.tema}}`. A agenda não tem ninguém para preencher o tema. Em fluxo agendado, escreva o tema direto na instrução.

---

## 9. Como descobrir o que um nó devolveu

Na dúvida, não adivinhe:

1. Rode o fluxo uma vez.
2. Clique fora dos nós, no fundo do canvas.
3. No painel da direita, em **Execuções**, clique na execução.
4. Abra o nó: você vê a **Entrada** (o texto já com os dados trocados) e a **Saída** (o que ele devolveu).

Se na Saída aparece `{"texto": "..."}`, puxe com `saida.texto`. Se aparecem outros campos, puxe pelo nome deles.

---

## 10. Comentar nas issues que um agente criou (ex.: agendar artigos)

Quando um agente cria várias issues (um artigo cada) e você quer acionar outro agente em cada uma depois que terminarem, use o nó **Comentar nas sub-issues**.

Como configurar:

1. No prompt do agente que cria os artigos (ex.: `analista_de_seo`), peça para criar **cada artigo como sub-issue da issue do próprio passo**: `multica issue create --parent <issue deste passo>`. Sem isso o nó não acha as issues e o fluxo falha com uma mensagem explicando.
2. Ligue o nó **Comentar nas sub-issues** depois desse agente (e antes da saída).
3. Em **Passo que cria as sub-issues**, escolha o agente do passo 1.
4. Em **Agente a mencionar**, escolha quem vai agir (ex.: o SEO Writer).
5. Escreva o comentário, por exemplo: `agende esse artigo para a próxima data que ainda não tiver artigo agendado. Use as credenciais do CMS.` A menção ao agente é colocada na frente sozinha.

O que acontece: o fluxo fica parado nesse nó até **todas** as sub-issues terminarem, ou seja, estarem em *Em revisão (interna)*, *Em revisão*, *Concluída* ou *Cancelada*. Enquanto alguma estiver em backlog, a fazer, em andamento ou bloqueada, ele espera. Então comenta em cada sub-issue que não foi cancelada e o agente mencionado recebe uma tarefa em cada uma. Cada issue é comentada uma única vez, mesmo se o servidor reiniciar.

A saída do nó é `{{nos.nome_do_no.saida.comentadas}}` (quantas) e `{{nos.nome_do_no.saida.issues}}` (os ids).

---

## 11. Publicar no Facebook e no Instagram

O nó **Publicar no Facebook/Instagram** pega os posts que um agente criou como sub-issues e os coloca na fila de publicação. Ele não usa agente: fala direto com a API da Meta.

### Antes de tudo (uma vez)

1. No servidor, defina `EXT_SECRETS_KEY` (32 caracteres ou mais; `openssl rand -hex 32`). É a chave que criptografa os tokens. Se perdê-la ou trocá-la, recrie as conexões.
2. O servidor precisa ter `MULTICA_PUBLIC_URL` com o endereço público em **https**. O Instagram só publica imagem que a Meta consegue baixar.
3. Em **Configurações → Redes sociais → Nova conexão**, cole o token de acesso da Página do Facebook do cliente. O Instagram ligado à Página é encontrado sozinho. Clique em **Testar** para confirmar.

O token precisa das permissões `pages_manage_posts`, `pages_read_engagement` e `pages_show_list` (Facebook) e `instagram_basic` e `instagram_content_publish` (Instagram). O Instagram precisa ser conta profissional ligada à Página.

### Como o nó lê cada post

Cada sub-issue **não cancelada** do passo escolhido vira um post. O nó lê:

- **Texto e horário**: um bloco `json` na descrição da sub-issue:

  ```json
  {
    "legenda": "Texto do post, com hashtags",
    "publicar_em": "2026-12-22T09:00:00-03:00",
    "plataformas": ["facebook", "instagram"]
  }
  ```

  `publicar_em` precisa ter o fuso (`-03:00`). `plataformas` é opcional: sem ele vai para tudo que a conexão tem. `imagens` (opcional) aceita URLs https públicas extras.
- **Imagens**: os arquivos de imagem **anexados à issue ou aos comentários dela**, na ordem em que foram anexados. Uma imagem é um post simples; de 2 a 10 viram carrossel. O designer anexa com `multica issue comment add <issue> --content "Arte pronta" --attachment ./arte.jpg`.

Exporte a arte do Figma em **JPG**. O Instagram não aceita PNG de forma confiável.

### Reprovar um post

Cancele a sub-issue dele antes de aprovar o lote. O nó ignora sub-issues canceladas.

### O que acontece depois

| | Facebook | Instagram |
| --- | --- | --- |
| Como agenda | A Meta guarda o post e publica na hora (de 10 minutos a 30 dias à frente) | O servidor guarda o post e publica no horário marcado (a API não agenda) |
| Atraso possível | nenhum | até cerca de 30 segundos |

O nó completa assim que os posts entram na fila. Quem acompanha o resultado é a lista **Posts**, na mesma aba de Redes sociais: *na fila*, *agendado na Meta*, *publicado* ou *falhou* (com o motivo e o botão **Tentar de novo**). Falhas temporárias da Meta são tentadas de novo sozinhas, até 5 vezes. Token expirado não: troque o token em **Editar** e os posts que falharam por isso voltam para a fila.

Se algum post estiver incompleto (sem bloco, sem imagem para o Instagram, horário que já passou), o nó **falha sem enfileirar nenhum** e a mensagem diz qual issue corrigir. Corrija e use **Tentar de novo** na execução.

O **teste passo a passo nunca publica**: o nó só valida e mostra o que seria enviado.

A saída do nó é `{{nos.nome_do_no.saida.enfileirados}}` (quantos envios) e `{{nos.nome_do_no.saida.posts}}`.

Um exemplo completo, com pesquisa de notícias, arte e aprovação, está em `docs/fluxos/social-media-semanal.json`. No import, `"connection": "Cliente X"` é resolvido pelo nome da conexão.

---

## 12. Cola rápida

```
ENTRADA
{{entrada.campo}}                      um campo
{{entrada.objeto.campo}}               campo dentro de objeto
{{entrada.lista.0}}                    primeiro item de uma lista
{{entrada}}                            tudo

AGENTE QUE RESPONDEU TEXTO
{{nos.nome_do_no.saida.texto}}         a resposta inteira

AGENTE QUE RESPONDEU JSON
{{nos.nome_do_no.saida.campo}}         um campo
{{nos.nome_do_no.saida.campo.sub}}     campo aninhado
{{nos.nome_do_no.saida.lista.0}}       primeiro item
{{nos.nome_do_no.saida}}               o JSON inteiro

CONDIÇÃO E APROVAÇÃO
{{nos.nome_do_no.saida.resultado}}     true ou false
{{nos.nome_do_no.saida.aprovado}}      true

NO CAMPO DA CONDIÇÃO (sem chaves)
nos.nome_do_no.saida.campo
entrada.campo
```
