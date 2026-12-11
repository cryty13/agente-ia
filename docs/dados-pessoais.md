# Dados pessoais e repositório público

[← voltar ao README](../README.md)

O código é público; os dados de quem o agente representa, não.

| Fora do git | No lugar |
|---|---|
| `conhecimento/` | `conhecimento.exemplo/` (modelo em branco) |
| `evals/casos.json` | `evals/casos.exemplo.json` (casos genéricos) |
| `.env`, `.env.producao` (tokens) | `.env.example` |
| `logs/`, `recados/` (conversas, nomes e e-mails de visitantes) | — |
| `.cache/` (vetores da base pessoal), `evals/resultados/` | — |

Os traces e recados ficam só na máquina, com permissão só para o dono, e os traces são apagados depois de `TRACES_DIAS` dias. Antes de cada commit: `git status --ignored`.
