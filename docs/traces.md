# Traces

[← voltar ao README](../README.md)

Cada pergunta respondida pelo worker ou pelo chat vira uma linha em `logs/traces-AAAA-MM-DD.jsonl`: a decisão do porteiro, os trechos do RAG com a nota, cada volta do loop (tokens, cache, tempo, texto), cada ferramenta (argumentos, resultado, tempo), a resposta, erro ou cancelamento.

```bash
go run ./cmd/traces                   # as últimas 20 perguntas de hoje
go run ./cmd/traces -problemas        # erro, cancelada, trecho fraco, perto do limite da janela
go run ./cmd/traces -id <id>          # tudo o que aconteceu numa pergunta
go run ./cmd/traces -sessao <início>  # uma conversa inteira
go run ./cmd/traces -dia 2026-12-10   # outro dia
```

O id aparece no chat (`[trace ...]`) e no log do worker (`trace=...`). O agente não sabe para onde o trace vai (interface `Gravador`): hoje é um arquivo, amanhã pode ser outro destino sem mexer nele.
