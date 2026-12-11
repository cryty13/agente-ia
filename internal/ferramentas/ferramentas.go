// Package ferramentas tem o cardápio do agente: cada ferramenta diz o que faz
// (para o modelo escolher) e sabe se executar (o nosso código, nunca o modelo).
//
// Para criar uma ferramenta nova: um arquivo aqui implementando Ferramenta e
// registrar em internal/montagem. O loop do agente não muda.
package ferramentas

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/cryty13/agente-ia/internal/llm"
)

type Ferramenta interface {
	Definicao() llm.DefinicaoFerramenta
	// Executar devolve o texto que volta para o modelo (de preferência JSON).
	// Erro aqui vira uma mensagem para o modelo, que pode tentar de novo ou explicar.
	Executar(ctx context.Context, args map[string]any) (string, error)
}

// Caixa é o registro das ferramentas disponíveis.
type Caixa struct {
	lista map[string]Ferramenta
}

func NovaCaixa(fs ...Ferramenta) *Caixa {
	c := &Caixa{lista: map[string]Ferramenta{}}
	for _, f := range fs {
		c.lista[f.Definicao().Nome] = f
	}
	return c
}

// Definicoes é o cardápio, sempre na mesma ordem (o pedido ao Ollama fica igual
// entre chamadas e o cache continua valendo).
func (c *Caixa) Definicoes() []llm.DefinicaoFerramenta {
	nomes := make([]string, 0, len(c.lista))
	for n := range c.lista {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	out := make([]llm.DefinicaoFerramenta, 0, len(nomes))
	for _, n := range nomes {
		out = append(out, c.lista[n].Definicao())
	}
	return out
}

// Executar roda a chamada que o modelo pediu. Nunca devolve erro: tudo vira texto
// para o modelo ler, inclusive "essa ferramenta não existe".
func (c *Caixa) Executar(ctx context.Context, ch llm.ChamadaFerramenta) string {
	f := c.lista[ch.Nome]
	if f == nil {
		return erroJSON(fmt.Sprintf("a ferramenta %q não existe", ch.Nome))
	}
	res, err := f.Executar(ctx, ch.Argumentos)
	if err != nil {
		return erroJSON(err.Error())
	}
	return res
}

// ---- o que o agente põe no ctx para as ferramentas saberem de quem é a chamada ----

type chave int

const (
	chaveSessao chave = iota
	chavePergunta
)

// ComConversa guarda no ctx a sessão e a mensagem atual do visitante.
func ComConversa(ctx context.Context, sessao, pergunta string) context.Context {
	ctx = context.WithValue(ctx, chaveSessao, sessao)
	return context.WithValue(ctx, chavePergunta, pergunta)
}

func sessaoDe(ctx context.Context) string   { s, _ := ctx.Value(chaveSessao).(string); return s }
func perguntaDe(ctx context.Context) string { s, _ := ctx.Value(chavePergunta).(string); return s }

// ---- auxiliares ----

func jsonTexto(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func erroJSON(msg string) string { return jsonTexto(map[string]string{"erro": msg}) }

func texto(args map[string]any, k string) string {
	if v, ok := args[k].(string); ok {
		return v
	}
	return ""
}
