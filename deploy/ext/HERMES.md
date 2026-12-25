# Aprovação do cliente por WhatsApp (Hermes)

O Multica envia o link assinando uma chamada a um webhook do Hermes. O Hermes só entrega o texto (`deliver_only`), sem passar pela IA. Os dois falam por uma rede Docker interna: **não crie rota no Traefik para a porta 8644**.

Pré-requisito: a imagem do Multica em execução precisa ser a deste fork (ver "Subir com o fork" no `FORK.md`).

## 1. Segredo

```bash
openssl rand -hex 32
```

Use o mesmo valor nos dois lados. Não o coloque no Git.

## 2. Hermes: `config.yaml`

Faça uma cópia do arquivo antes. Se já existir um bloco `platforms` ou `whatsapp`, acrescente as chaves a ele em vez de repetir o bloco.

```yaml
platforms:
  webhook:
    enabled: true
    extra:
      port: 8644
      routes:
        multica-aprovacao:
          secret: "COLE_O_SEGREDO"
          deliver: whatsapp
          deliver_only: true
          prompt: "{message}"
          deliver_extra:
            chat_id: "{phone}"

# Quem não está autorizado e responde a mensagem não recebe código de pareamento.
whatsapp:
  unauthorized_dm_behavior: ignore
```

Confira também a lista `WHATSAPP_ALLOWED_USERS`: ela deve ter só a equipe. Um número de cliente nela (ou `*`) faz o Hermes conversar com o cliente usando a IA.

Reinicie o Hermes.

## 3. Rede entre os projetos

Nomes desta VPS: projetos `multica-boqu` (serviço `backend`) e `hermes-agent-yni1` (serviço `hermes-agent`).

Crie a rede uma vez:

```bash
docker network create multica-hermes
```

Em `/docker/hermes-agent-yni1/docker-compose.yml`, acrescente (mantendo o resto do serviço):

```yaml
services:
  hermes-agent:
    networks:
      default:
      multica-hermes:
        aliases: [hermes-webhook]
networks:
  multica-hermes:
    external: true
```

## 4. Multica

Em `/docker/multica-boqu/docker-compose.override.yml`, acrescente ao serviço `backend` (se as chaves `services` e `backend` já existirem, não as repita):

```yaml
services:
  backend:
    networks:
      default:
      multica-hermes:
    environment:
      FF_EXT_CLIENT_APPROVAL: "true"
      EXT_HERMES_WEBHOOK_URL: http://hermes-webhook:8644/webhooks/multica-aprovacao
      EXT_HERMES_WEBHOOK_SECRET: "COLE_O_SEGREDO"
networks:
  multica-hermes:
    external: true
```

O `MULTICA_APP_URL` do backend precisa ser o endereço público (ex.: `https://app.seudominio.com`): é com ele que o link é montado.

Aplique os dois:

```bash
cd /docker/hermes-agent-yni1 && docker compose up -d
cd /docker/multica-boqu && docker compose up -d
```

## 5. Testar

Em `WHATSAPP_MODE=bot`, o seu próprio número serve para o teste.

1. Num projeto de teste, cadastre **o seu próprio número** como contato.
2. Numa issue com o bloco do post e uma imagem, clique em **Enviar no WhatsApp**.
3. Confira se a mensagem chegou e se o link abre no celular.

**Nono dígito:** o Hermes envia para o número exatamente como está no contato, e responde "entregue" mesmo que ele não exista no WhatsApp. Muitas contas brasileiras estão registradas sem o 9: cadastre o número como ele aparece no WhatsApp.

## Regras do lembrete

Um único lembrete, 24h depois do envio, de segunda a sexta, das 9h às 18h (Brasília), só para links enviados pelo botão e ainda sem resposta. Feriados não são considerados. Sem resposta, o post não é publicado.
