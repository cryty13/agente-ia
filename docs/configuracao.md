# Configuração

[← voltar ao README](../README.md)

Todas as variáveis estão comentadas no [`.env.example`](../.env.example).

| Variável | Padrão | Para quê |
|---|---|---|
| `OLLAMA_URL` | `http://localhost:11434` | onde o Ollama responde |
| `OLLAMA_MODELO` | `qwen3:4b-instruct` | o modelo de conversa |
| `OLLAMA_KEEP_ALIVE` | `30m` | quanto tempo o modelo fica na memória sem uso |
| `OLLAMA_JANELA` | `8192` | janela de contexto em tokens (`num_ctx`) |
| `LLM_TEMPERATURA` | `0.3` | quanto o modelo "arrisca" na escolha das palavras |
| `LLM_MAX_RESPOSTA` | `250` | limite de tokens por resposta (rede de segurança) |
| `MEMORIA_TROCAS` | `4` | perguntas e respostas que cada conversa lembra |
| `CONHECIMENTO_DIR` | `conhecimento` | a pasta da base |
| `CONHECIMENTO_MODO` | `completo` | `completo` (base inteira) ou `rag` (só os trechos relevantes) |
| `RAG_MODELO` | `nomic-embed-text` | modelo de embeddings |
| `RAG_K` | `4` | trechos por pergunta |
| `RAG_FIXOS` | `sobre.md,contato-e-vagas.md,sobre-o-agente.md` | arquivos que vão sempre, mesmo no modo rag |
| `PORTEIRO` | `true` | classificação de assunto antes de responder |
| `GITHUB_USUARIO` | `cryty13` | de quem listar os repositórios |
| `RECADOS_ARQUIVO` | `recados/recados.jsonl` | onde os recados são salvos |
| `RECADOS_POR_DIA` | `20` | máximo de recados salvos por dia, somando todas as conversas |
| `TRACES_DIR` | `logs` | onde os traces são gravados (`""` desliga) |
| `TRACES_DIAS` | `30` | traces mais antigos são apagados quando o worker sobe |
| `APP_API_URL` | `ws://localhost:8993/api/v1/agent/worker` | websocket do worker na ponte |
| `AGENT_WORKER_TOKEN` | (obrigatório no worker) | o mesmo configurado na ponte (no modo `teste`, opcional) |
| `WORKER_MAX_PARALELO` | `1` | respostas gerando ao mesmo tempo |
| `PONTE_PORTA` | `8993` | porta da ponte de teste |
| `PONTE_HOST` | `127.0.0.1` | onde a ponte de teste escuta; o padrão só aceita o próprio computador |
| `PONTE_ORIGENS` | `http://localhost:8993,http://127.0.0.1:8993,http://localhost:5173` | sites que podem abrir o chat na ponte de teste |
| `PONTE_MAX_ATIVOS` / `PONTE_MAX_ESPERA` / `PONTE_MAX_POR_IP` | `10` / `50` / `3` | vagas, fila e abas por IP na ponte de teste |
