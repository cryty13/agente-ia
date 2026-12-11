package agente

import (
	"strings"

	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/rag"
)

// Montar devolve a lista que vai para o modelo na primeira volta:
//
//	[system] + [histórico da sessão] + [trechos do RAG + pergunta]
//
// O system vem sempre primeiro e igual (o cache do Ollama aproveita o começo).
// Por isso os trechos, que mudam a cada pergunta, vão JUNTO da pergunta e não no
// system: se fossem no system, o cache se perderia a cada pergunta.
func (a *Agente) Montar(sessionID, pergunta string, trechos []rag.Resultado) []llm.Mensagem {
	msgs := []llm.Mensagem{{Papel: llm.PapelSystem, Conteudo: a.Instrucoes}}
	msgs = append(msgs, a.Memoria.Historico(sessionID)...)

	conteudo := pergunta
	if len(trechos) > 0 {
		var b strings.Builder
		b.WriteString("TRECHOS DAS INFORMAÇÕES SOBRE O WILLIAN (use só o que for relevante para a pergunta):\n\n")
		for i, t := range trechos {
			if i > 0 {
				b.WriteString("\n\n---\n\n")
			}
			b.WriteString(t.Texto)
		}
		b.WriteString("\n\nPERGUNTA DO VISITANTE:\n")
		b.WriteString(pergunta)
		conteudo = b.String()
	}
	if PareceIngles(pergunta) {
		conteudo += lembreteIngles
	}
	// a memória guarda só a pergunta original: os trechos são desta pergunta
	return append(msgs, llm.Mensagem{Papel: llm.PapelUser, Conteudo: conteudo})
}

// consulta é o texto usado na busca do RAG. Pergunta curta de continuação
// ("E o que ele fazia lá?") não diz sobre o que é; junto da pergunta anterior, diz.
func (a *Agente) consulta(sessionID, pergunta string) string {
	if len(strings.Fields(pergunta)) >= 8 {
		return pergunta
	}
	if ant := a.perguntaAnterior(sessionID); ant != "" {
		return ant + " " + pergunta
	}
	return pergunta
}

// perguntaAnterior é a última pergunta do visitante nesta conversa ("" se for a primeira).
func (a *Agente) perguntaAnterior(sessionID string) string {
	h := a.Memoria.Historico(sessionID)
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Papel == llm.PapelUser {
			return h[i].Conteudo
		}
	}
	return ""
}
