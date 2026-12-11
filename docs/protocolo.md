# Protocolo da ponte

[← voltar ao README](../README.md)

A **ponte** é a API que fica entre o site e o worker. O worker roda num computador pessoal, sem IP fixo e sem porta aberta, então ele **conecta para fora** na ponte, e o site também conecta nela. A ponte recebe os visitantes, controla a fila e repassa as mensagens.

```
navegador ──ws──► PONTE ◄──ws── worker (cmd/worker) ──► agente
                (sua API)          conecta para fora
```

Há duas formas de ter uma ponte:

- **Testar:** `./worker.sh teste` sobe a ponte de teste deste repositório (`cmd/ponte-teste`) com um chat no navegador. Nada para implementar.
- **Produção:** um módulo na **sua** API, seguindo este documento. A ponte de teste (`internal/ponte`) é a implementação de referência; a deste projeto em produção é a [apps-api](https://github.com/cryty13/apps-api).

O worker não sabe qual das duas está do outro lado: o contrato é o mesmo, e os tipos em Go estão em `internal/protocolo`.

---

## Mensagens

Toda mensagem é um JSON com o mesmo formato:

```json
{ "type": "...", "session_id": "...", "text": "...", "position": 0, "code": "..." }
```

Campos vazios não são enviados. O visitante **nunca** vê `session_id`: quem cuida disso é a ponte.

## Rotas

| Rota | Quem | Como entra |
|---|---|---|
| `GET /api/v1/agent/chat` (websocket) | visitante | o header `Origin` precisa ser um site permitido |
| `GET /api/v1/agent/worker` (websocket) | worker | header `Authorization: Bearer <AGENT_WORKER_TOKEN>` |
| `GET /api/v1/agent/status` | site | HTTP comum: `{online, ativos, espera, max_ativos}` |

Os caminhos podem ser outros: o worker usa o que estiver no `APP_API_URL`.

Só existe **um** worker por vez. Se outro conectar, o anterior recebe `closed: replaced`.

## Visitante ↔ ponte

O visitante manda só uma coisa:

| type | campos | quando |
|---|---|---|
| `question` | `text` | depois de `admitted` e quando não há resposta em andamento |

A ponte manda ao visitante:

| type | campos | significado |
|---|---|---|
| `admitted` | | ganhou a vaga, pode perguntar |
| `waiting` | `position` | está na fila (1 = próximo). Chega de novo sempre que a posição muda |
| `busy` | | fila cheia; a conexão fecha em seguida |
| `online` / `offline` | | o worker conectou / caiu (também chega logo após `admitted` se ele estiver fora) |
| `thinking` | | pergunta aceita e entregue ao worker |
| `chunk` | `text` | pedaço da resposta (concatenar) |
| `done` | | resposta terminou; pode perguntar de novo |
| `error` | `code` | ver tabela de códigos |
| `closed` | `code` | última mensagem antes de a ponte fechar |

## Ponte ↔ worker

A ponte manda ao worker:

| type | campos | o que o worker faz |
|---|---|---|
| `hello` | | conexão aceita |
| `question` | `session_id`, `text` | responder com `chunk`... e `done` |
| `cancel` | `session_id` | parar a resposta dessa sessão (visitante saiu ou estourou o tempo) |
| `closed` | `code` | a ponte vai fechar (`replaced`, `shutdown`) |

O worker manda à ponte (sempre com `session_id`):

| type | campos | |
|---|---|---|
| `chunk` | `text` | pedaço da resposta |
| `done` | | fim da resposta |
| `error` | | não conseguiu responder (o visitante recebe `error: worker_error`) |

O worker já faz a parte dele (`internal/relay`): histórico por `session_id`, uma só goroutine escrevendo na conexão, cancelamento e reconexão com espera crescente (1 s, 2 s, 4 s... até 30 s).

## Códigos

| code | onde | significado |
|---|---|---|
| `empty` | error | pergunta vazia |
| `too_long` | error | passou de 500 caracteres |
| `pending` | error | já tem uma resposta em andamento |
| `limit` | error / closed | passou de 20 perguntas na conversa, ou de 3 abas no mesmo IP |
| `not_admitted` | error | ainda está na fila |
| `timeout` | error | o worker não terminou em 60 s |
| `offline` | error | o worker caiu no meio da resposta |
| `worker_error` | error | o worker avisou que falhou |
| `busy` | closed | fila cheia |
| `idle` | closed | 3 minutos sem conversar |
| `max_duration` | closed | conversa passou de 15 minutos |
| `replaced` | closed (worker) | outro worker conectou |
| `shutdown` | closed | a ponte está desligando |
| `slow` | closed | a conexão não estava recebendo as mensagens |

Os números são os padrões de `LimitesPadrao()` em `internal/ponte/hub.go`.

## Exemplo

```
visitante → {"type":"question","text":"Já trabalhou com AWS?"}
ponte → visitante {"type":"thinking"}
ponte → worker    {"type":"question","session_id":"9f2c...","text":"Já trabalhou com AWS?"}
worker → ponte    {"type":"chunk","session_id":"9f2c...","text":"Sim, "}
ponte → visitante {"type":"chunk","text":"Sim, "}
worker → ponte    {"type":"chunk","session_id":"9f2c...","text":"usa S3 e CloudFront..."}
ponte → visitante {"type":"chunk","text":"usa S3 e CloudFront..."}
worker → ponte    {"type":"done","session_id":"9f2c..."}
ponte → visitante {"type":"done"}
```

---

## Implementando na sua API

O mínimo para o chat funcionar:

1. **As três rotas** acima, em qualquer linguagem que tenha websocket.
2. **Repasse por `session_id`:** gerar um id para cada visitante, mandar ao worker `question` com ele e devolver cada `chunk` e `done` ao visitante certo, **sem** o `session_id`.
3. **Avisar o worker** com `cancel` quando o visitante sair ou a resposta passar do tempo.

E os **guardrails de uso**, que protegem o seu computador (o agente gera uma resposta por vez):

| Guardrail | Por quê | Na referência |
|---|---|---|
| Token do worker, comparado em tempo constante | só o seu worker pode responder no seu nome | `ponte.go`, `worker()` |
| `Origin` permitido no chat | outro site não usa o seu agente | `ponte.go`, `chat()` |
| Limite de novas conexões e de abas por IP | uma pessoa não ocupa todas as vagas | `ponte.go` e `Hub.Entrar` |
| Vagas e fila (10 conversando, 50 esperando) | o modelo não atende todo mundo ao mesmo tempo | `sala.go` |
| Tamanho da pergunta e perguntas por conversa | prompts enormes ficam lentos e caros | `Hub.Pergunta` |
| Uma resposta por vez por visitante | ninguém enfileira 20 perguntas | `Hub.Pergunta` (`pending`) |
| Timeout da resposta, inatividade e duração máxima | vaga presa libera sozinha | `Hub.Tick` |
| Tamanho máximo das mensagens no websocket | ninguém manda megabytes | `SetReadLimit` |
| Um só escritor por conexão e fila de saída limitada | conexão lenta não trava a ponte | `ws.go` |

Os guardrails de **conteúdo** (o que o agente responde) não são da ponte: ficam no worker, em `internal/agente`.

Se a ponte ficar atrás de um nginx, ele precisa repassar o upgrade do websocket e não derrubar conexões paradas:

```nginx
location /api/v1/agent/ {
    proxy_pass http://127.0.0.1:8993;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_read_timeout 1h;
    proxy_send_timeout 1h;
}
```

Para conferir a sua implementação, rode o worker apontando para ela (`./worker.sh local`, com o `APP_API_URL` da sua API) e converse pelo seu site, ou adapte o teste `internal/ponte/ponta_a_ponta_test.go`.
