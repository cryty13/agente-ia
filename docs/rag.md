# RAG

[← voltar ao README](../README.md)

| Modo | No contexto | Quando usar |
|---|---|---|
| `completo` (padrão) | a base inteira | base pequena: o modelo vê tudo, e é o que mais acerta |
| `rag` | regras + `RAG_FIXOS` + os `RAG_K` trechos mais parecidos com a pergunta | base grande, ou para respostas mais rápidas (contexto menor) |

- Cada seção `##` vira um trecho; os vetores vêm do `nomic-embed-text`, com os prefixos `search_document:` e `search_query:` que esse modelo espera.
- **Busca híbrida:** nota = cosseno + bônus por palavra rara da pergunta presente no trecho (acha "BTB", "Kafka").
- **Sem banco vetorial:** com dezenas de trechos, a busca compara com todos em memória.
- Os trechos vão **junto da pergunta**, não no system: o começo do contexto não muda e o cache do Ollama continua valendo.
- Pergunta curta de continuação ("e lá?") é buscada junto com a anterior.
- Vetores em `.cache/`: ao editar a base, só os trechos alterados são recalculados.

Comparar: `go run ./cmd/evals -modo completo` e `go run ./cmd/evals -modo rag`.
