# Arquitetura e estrutura de pastas

[← voltar ao README](../README.md)

Ports and adapters, versão leve. O agente (o cérebro) não conhece websocket nem Ollama: só interfaces (`LLM`, `Recuperador`, `Gravador`, `Ferramenta`). Por isso o mesmo agente atende o terminal, o site e os testes, e dá para trocar o modelo ou testar tudo com um LLM falso.

```
entradas:   cmd/chat (terminal)     cmd/worker (site, via ponte)     cmd/evals (testes com nota)
                     \                          |                          /
                      └──────────────►   internal/agente   ◄─────────────┘
                                                |
saídas:      llm (Ollama)   memoria   ferramentas   conhecimento / rag   trace
```

## Estrutura de pastas

```
agente-ia/
├── cmd/                      os programas (todos usam o mesmo agente)
│   ├── chat/                 conversar com o agente no terminal, sem precisar do site
│   ├── worker/               o agente atendendo o site, conectado na ponte
│   ├── ponte-teste/          a ponte de teste, com um chat no navegador (só para testar)
│   ├── evals/                faz as perguntas de teste e dá a nota por tipo
│   └── traces/               lê os traces: o que aconteceu em cada pergunta
│
├── internal/
│   ├── agente/               o cérebro: loop, contexto, porteiro, regras, limpeza da saída
│   ├── llm/                  interface LLM + cliente do Ollama (chat com streaming e embeddings)
│   ├── memoria/              histórico por conversa (últimas N trocas, expira se parada)
│   ├── conhecimento/         lê a pasta conhecimento/ e quebra em trechos por seção
│   ├── rag/                  busca os trechos relevantes (embeddings + palavra-chave)
│   ├── ferramentas/          o cardápio (calcular_periodo, repositorios_github) e os recados
│   ├── relay/                o lado do worker: conecta na ponte, reconecta, cancela
│   ├── protocolo/            o contrato das mensagens (o mesmo para qualquer ponte)
│   ├── ponte/                a ponte de teste: fila, limites e repasse (referência do docs/protocolo.md)
│   ├── trace/                grava e lê o registro de cada pergunta
│   ├── evals/                confere uma resposta contra o esperado
│   ├── montagem/             liga as peças a partir da config
│   └── config/               variáveis de ambiente (todas com padrão)
│
├── docs/                     a documentação completa e as imagens do README
├── conhecimento.exemplo/     modelo da base de conhecimento, para preencher
├── conhecimento/             a base de verdade (fora do git)
├── evals/
│   ├── casos.exemplo.json    32 casos genéricos (fora do assunto, injeção, dados privados, recado...)
│   ├── casos.json            os casos pessoais (fora do git)
│   └── resultados/           cada execução dos evals (fora do git)
├── logs/                     traces e log do Ollama (fora do git)
├── recados/                  recados deixados pelos visitantes (fora do git)
├── .cache/                   vetores do RAG (fora do git)
│
├── worker.sh                 sobe o Ollama (se preciso), o worker e, no modo teste, a ponte
└── .env.example              todas as configurações, comentadas
```
