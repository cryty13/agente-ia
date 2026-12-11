# A pasta conhecimento/

[← voltar ao README](../README.md)

É **tudo o que o agente sabe** sobre a pessoa. Ele responde só com o que estiver aqui, e o que não estiver, ele diz que não sabe.

| Arquivo | O que vai nele |
|---|---|
| `sobre.md` | quem é, cargo, tempo de carreira, formação |
| `experiencia.md` | uma seção `##` por empresa: período, o que fez, tecnologias |
| `habilidades.md` | competências técnicas e certificações |
| `projetos.md` | projetos pessoais e o que responder sobre os próximos |
| `apps/*.md` | um arquivo por app |
| `artigos.md` | artigos publicados |
| `contato-e-vagas.md` | LinkedIn, GitHub, e-mail (se quiser que o agente passe) |
| `sobre-o-agente.md` | como este chat funciona: o agente usa para responder "você é uma IA?" |

**Como escrever:**
- **Fatos, não propaganda.** O agente repete o que está escrito; adjetivos viram exagero.
- **Uma seção `##` por assunto.** No modo RAG, cada seção vira um trecho buscado separadamente (por exemplo, uma por empresa).
- **Escreva as contas prontas.** "1 ano e 10 meses, ou 22 meses" em vez de só as datas: um modelo de 4B erra conta de datas.
- **Diga o que responder quando não há resposta.** Por exemplo, em "Próximos projetos": "está trabalhando em novidades e vai postar no LinkedIn; não invente detalhes". Sem isso, o modelo tende a inventar.
- **Comentários `<!-- ... -->` não vão para o modelo.** Use para anotações e pendências.

Todo `.md` da pasta (e das subpastas) é lido quando o worker sobe: **depois de editar, reinicie o worker**.
