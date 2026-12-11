# A ponte: testar e colocar no ar

[← voltar ao README](../README.md)

O worker não recebe conexões: ele **conecta para fora** numa ponte, que fica entre o site e ele. A ponte cuida dos **guardrails de uso** (quem pode conectar, fila, limites por IP, tamanho das perguntas, timeouts); o agente cuida dos **guardrails de conteúdo** (o que ele responde). O contrato entre os dois está no [protocolo](protocolo.md).

## Testar: a ponte de teste

```bash
./worker.sh teste        # e abra http://localhost:8993
```

Sobe tudo no seu computador: o Ollama (se preciso), a ponte de teste (`cmd/ponte-teste`) e o worker conectado nela, com o mesmo token gerado na hora. Em `http://localhost:8993` tem uma página de chat para conversar com o agente como um visitante do site.

A ponte de teste tem a mesma lógica da ponte de produção (fila, limites, timeouts, repasse por `session_id`), só que sem banco e sem estar na internet. Para ver a fila, abra várias abas com menos vagas:

```bash
PONTE_MAX_ATIVOS=1 PONTE_MAX_POR_IP=10 ./worker.sh teste
```

Para ligar o seu próprio site na ponte de teste, a origem dele precisa estar em `PONTE_ORIGENS` (o padrão já aceita `http://localhost:5173`, do Vite).

## Colocar no ar: a ponte na sua API

Para o chat funcionar num site de verdade, a ponte precisa estar na internet. Você tem duas opções:

- **Implementar na sua API**, seguindo o [protocolo](protocolo.md): três rotas, o repasse por `session_id` e a lista de guardrails de uso. O pacote `internal/ponte` é a implementação de referência, em Go, com testes. Foi o que eu fiz na [apps-api].
- **Subir a própria ponte de teste num servidor**, atrás de um nginx com HTTPS. Funciona, mas ela foi feita para teste: não grava as conversas e conta os limites por IP pelo endereço da conexão (atrás de proxy, todos teriam o mesmo IP).

Com a ponte no ar:

```bash
cp .env.example .env.producao
# no .env.producao:
#   APP_API_URL=wss://<sua-api>/api/v1/agent/worker
#   AGENT_WORKER_TOKEN=<o mesmo token configurado na ponte>

./worker.sh            # produção (.env.producao)
./worker.sh local      # desenvolvimento (.env, a sua ponte rodando local)
```

O `worker.sh`:
1. carrega a config e confere o token (no modo `teste`, gera um);
2. **sobe o Ollama** se ele não estiver rodando (com 2 vagas de cache: uma para o porteiro, outra para o agente) e espera ele responder;
3. confere se os modelos estão baixados;
4. no modo `teste`, sobe a ponte de teste;
5. sobe o worker; em produção, com `caffeinate`, para o Mac não dormir e o chat não ficar offline;
6. ao sair (Ctrl+C), para a ponte de teste e o Ollama **só se foi ele que subiu**.

O worker reconecta sozinho (1 s, 2 s, 4 s... até 30 s) se a conexão cair ou a ponte reiniciar num deploy.

[apps-api]: https://github.com/cryty13/apps-api
