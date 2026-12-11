# agente-ia

Um agente de IA que responde, no meu portfólio ([app.willianbuqui.dev](https://app.willianbuqui.dev)), perguntas de recrutadores e visitantes sobre a minha carreira, as tecnologias que uso e os meus projetos.

- **Roda local:** o modelo (`qwen3:4b-instruct`) roda no meu Mac, com o [Ollama]. Nenhuma IA na nuvem.
- **Em Go, sem framework de IA:** só HTTP para o Ollama, para cada parte do agente ficar visível e testável.
- **Agente de verdade:** o modelo decide sozinho quando usar uma ferramenta, num loop, com limite de voltas.
- **Seguro para falar com desconhecidos:** guardrails no código (não só no prompt), evals automatizados e um trace de cada resposta.

O site fala com o agente por uma **ponte**: uma API na internet que recebe os visitantes e repassa as perguntas. O Mac conecta **para fora** nela, num websocket autenticado, e não precisa de IP fixo nem de porta aberta. Em produção, a minha ponte é um módulo da minha API ([apps-api]); para testar, este repositório traz uma **ponte de teste** que roda junto com o agente e já vem com um chat no navegador.

---

![O caminho de uma pergunta: do navegador à ponte, do worker ao agente, com o formulário do recado, o porteiro, o contexto, o loop com ferramentas e a saída](docs/fluxo-de-uma-pergunta.png)

O modelo **nunca executa nada**: ele só pede uma ferramenta, e quem executa, valida e decide se pode é o código.

---

## Começando

**Requisitos:** Go 1.26+ e o [Ollama].

```bash
# 1. o modelo (uma vez)
ollama pull qwen3:4b-instruct
ollama pull nomic-embed-text      # só para o modo RAG

# 2. a sua base de conhecimento, a partir do modelo
cp -r conhecimento.exemplo conhecimento
#    e preencha os arquivos (veja docs/conhecimento.md)

# 3. testes e uma conversa no terminal
go test ./...
go run ./cmd/chat

# 4. o chat no navegador, sem precisar de outra API
./worker.sh teste                 # e abra http://localhost:8993
```

O `.env` é opcional para o terminal: todas as variáveis têm padrão. No chat:

| Comando | Faz |
|---|---|
| `/sessao <nome>` | troca de "visitante": cada nome tem a sua conversa |
| `/historico` | mostra exatamente o que vai para o modelo na próxima pergunta |
| `/limpar` | o agente esquece a conversa atual |
| Ctrl+C durante a resposta | interrompe só a resposta |

Cada resposta mostra uma linha com o id do trace, as voltas do loop, os tokens lidos (e quantos vieram do cache), os gerados e a velocidade.

---

## Colocando no seu site

O worker não recebe conexões: ele conecta **para fora** numa **ponte**, a API que fica entre o site e ele. A ponte cuida dos guardrails de uso (token, origem, fila, limites, timeouts); o agente cuida do que ele responde.

- **Para testar:** `./worker.sh teste` sobe uma ponte de teste com um chat em `http://localhost:8993`.
- **Para colocar no ar:** implemente a ponte na sua API seguindo o [protocolo](docs/protocolo.md) (a minha é a [apps-api]) e rode `./worker.sh` com o `.env.producao` apontando para ela.

Os detalhes estão em [docs/ponte.md](docs/ponte.md).

---

## Documentação

| Documento | O que tem |
|---|---|
| [Arquitetura](docs/arquitetura.md) | as peças do agente e o que tem em cada pasta |
| [A pasta `conhecimento/`](docs/conhecimento.md) | o que escrever em cada arquivo e como escrever para o agente não inventar |
| [A ponte](docs/ponte.md) | a ponte de teste, colocar no ar e o que o `worker.sh` faz |
| [Protocolo](docs/protocolo.md) | o contrato da ponte, para implementar na sua API |
| [Configuração](docs/configuracao.md) | todas as variáveis de ambiente e os padrões |
| [Guardrails](docs/guardrails.md) | cada camada de proteção e onde ela está no código |
| [Ferramentas e o recado](docs/ferramentas.md) | o cardápio do modelo e o formulário de recado |
| [RAG](docs/rag.md) | modo completo e modo rag, e como a busca funciona |
| [Evals](docs/evals.md) | como rodar, os tipos de caso e o formato do arquivo |
| [Traces](docs/traces.md) | o registro de cada pergunta e como consultar |
| [Dados pessoais](docs/dados-pessoais.md) | o que fica fora do git e por quê |
| [Decisões e aprendizados](docs/decisoes.md) | o que foi medido e mudou o projeto |

---

## Limitações

- **Só funciona com o Mac ligado.** Desligado, o site mostra o chat offline com LinkedIn e GitHub.
- **Uma resposta por vez** (`WORKER_MAX_PARALELO=1`): com muita gente, a fila da ponte espera.
- **Modelo pequeno erra.** Pode inventar um detalhe ou responder algo fora do assunto que o porteiro não pegou. Os evals medem isso, mas não garantem.
- **Velocidade varia com a máquina.** Num MacBook Air sem ventoinha, a geração cai quando ele esquenta ou divide memória com outros programas.

[Ollama]: https://ollama.com
[apps-api]: https://github.com/cryty13/apps-api
