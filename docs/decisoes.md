# Decisões e aprendizados

[← voltar ao README](../README.md)

- **`qwen3:4b-instruct`, não `qwen3:4b`.** A versão "thinking" gastava ~90% dos tokens raciocinando em inglês antes de responder: 14 a 24 s contra ~2 s para a mesma resposta. Medido com os campos `eval_count` e `eval_duration` do Ollama.
- **Regra no prompt não segura um modelo de 4B.** O porteiro, uma tarefa só e estreita (DENTRO/FORA/PRIVADO com exemplos), funciona onde 7 regras ao mesmo tempo falhavam.
- **Se a resposta pode estar no dado, ela vai no dado.** O modelo pulava a ferramenta de datas e errava a conta (20 meses em vez de 22). Escrever o tempo pronto na base resolveu; a ferramenta ficou para o que muda com o tempo.
- **Cache é o que deixa o contexto grande viável.** O system nunca muda e vem sempre primeiro: dos ~4.500 tokens lidos por pergunta, ~4.300 vêm do cache. Os trechos do RAG vão no fim, para não quebrar isso.
- **Fluxo com vários passos é do código, não do modelo.** O recado pedia nome, e-mail e mensagem e deixava o modelo decidir, a cada mensagem, qual ferramenta chamar. Com os dados chegando aos poucos, ele se perdia (2 dos 8 roteiros de recado em 0/3). Virou um formulário: o modelo só extrai os dados (uma tarefa estreita, como o porteiro) e o código conduz.
- **Eval também tem bug.** Antes de "consertar" o agente por um caso que falhou, conferir se a resposta estava mesmo errada.
- **Dado pessoal pede recusa firme.** "Não tenho essa informação" para salário dá a entender que ela existe e convida a insistir; "é pessoal" encerra o assunto.
