// Package llm é a porta entre o agente e o modelo de linguagem.
//
// O agente só conhece a interface LLM. O Ollama (ollama.go) é uma implementação;
// amanhã pode existir outra (Claude, OpenAI) sem mexer em quem usa.
package llm

import (
	"context"
	"time"
)

// Papéis de uma mensagem na conversa.
const (
	PapelSystem    = "system"    // instruções: quem o agente é, regras
	PapelUser      = "user"      // o que a pessoa escreveu
	PapelAssistant = "assistant" // o que o modelo respondeu antes
	PapelTool      = "tool"      // o resultado de uma ferramenta que o modelo pediu
)

// ChamadaFerramenta é o "formulário preenchido": o modelo pede, o nosso código executa.
type ChamadaFerramenta struct {
	Nome       string
	Argumentos map[string]any
}

// DefinicaoFerramenta é um item do cardápio que vai para o modelo.
type DefinicaoFerramenta struct {
	Nome       string
	Descricao  string         // o que faz e QUANDO usar: é o que o modelo lê para escolher
	Parametros map[string]any // JSON Schema dos argumentos
}

// Mensagem é uma fala da conversa. O modelo não lembra de nada:
// a cada chamada mandamos a lista inteira de mensagens.
type Mensagem struct {
	Papel    string
	Conteudo string

	Chamadas       []ChamadaFerramenta // assistant: as ferramentas que ele pediu
	NomeFerramenta string              // tool: de qual ferramenta é este resultado
}

type Requisicao struct {
	Mensagens   []Mensagem
	Temperatura float64
	MaxTokens   int                   // limite de tokens da resposta (0 = sem limite): evita resposta que não acaba
	Ferramentas []DefinicaoFerramenta // o cardápio (vazio = o modelo só pode responder em texto)
}

// Resposta é o texto completo e os números da geração.
type Resposta struct {
	Texto    string
	Chamadas []ChamadaFerramenta // se não vier vazio, o modelo quer usar ferramentas antes de responder

	TokensLidos   int // tudo que o modelo leu (system + histórico + pergunta)
	TokensCache   int // desses, quantos vieram do cache (começo igual ao da chamada anterior)
	TokensGerados int // quantos ele escreveu

	TempoCarregar time.Duration // carregar o modelo na memória (quase zero se já estava)
	TempoLer      time.Duration // processar os tokens lidos
	TempoGerar    time.Duration // escrever a resposta: a parte cara
	TempoTotal    time.Duration
}

// TokensPorSegundo é a velocidade de geração: o número que diz quanto o Mac aguenta.
func (r Resposta) TokensPorSegundo() float64 {
	if r.TempoGerar <= 0 {
		return 0
	}
	return float64(r.TokensGerados) / r.TempoGerar.Seconds()
}

// LLM gera uma resposta para a conversa.
//
// aoGerar é chamado a cada pedaço de texto, enquanto o modelo escreve (streaming).
// Quem chama decide o que fazer com o pedaço: imprimir no terminal, mandar como
// "chunk" para a ponte ou só acumular num teste. Pode ser nil.
//
// Cancelar o ctx interrompe a geração (visitante saiu, Ctrl+C no terminal).
type LLM interface {
	Chat(ctx context.Context, req Requisicao, aoGerar func(pedaco string)) (Resposta, error)
}
