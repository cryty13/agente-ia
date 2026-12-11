# Ferramentas e o recado

[← voltar ao README](../README.md)

| Ferramenta | Para quê | Guardrails |
|---|---|---|
| `calcular_periodo` | conta de tempo exata (até "hoje") | valida o formato `AAAA-MM` e a ordem das datas |
| `repositorios_github` | repositórios públicos e último commit, ao vivo | timeout de 8 s, cache de 10 min (a API sem token aceita 60/h), sem forks, no máximo 5 |
| recado (formulário) | o visitante deixa nome, e-mail e mensagem para o dono do portfólio | não é uma ferramenta do modelo: ver abaixo |

**O recado não é uma ferramenta do cardápio.** Com `deixar_recado` e `confirmar_recado` no cardápio, o modelo precisava escolher qual chamar a cada mensagem, e nos evals se perdia (pedia "os detalhes" em loop, repetia o resumo no "pode mandar" e chegou a dizer "o recado será enviado" sem salvar nada). Agora é um formulário em `internal/agente/recado.go`: o código percebe o pedido de recado, uma chamada curta ao modelo (temperatura 0, só JSON) extrai os dados da mensagem, e o código decide o resto (o que falta, se é um "sim", se é desistência, se é uma pergunta no meio) e responde com frases prontas. As ferramentas continuam em `internal/ferramentas/recado.go`, para quem quiser comparar com um modelo maior.

Para criar uma ferramenta: um arquivo em `internal/ferramentas` implementando a interface `Ferramenta` (`Definicao()` e `Executar()`) e uma linha em `internal/montagem`. O loop não muda. Erros de ferramenta não derrubam o agente: viram um JSON `{"erro": "..."}` que o modelo lê e pode corrigir.
