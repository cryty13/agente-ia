// Package agente é o cérebro: monta o que vai para o modelo, roda o loop das
// ferramentas e decide o que guardar.
//
// Passo 5: system = regras + conhecimento (instrucoes.go).
// Passo 6: guardrails no código (saida.go, idioma.go), medidos pelos evals.
// Passo 7: o loop com ferramentas.
// Passo 8: no modo rag, cada pergunta leva só os trechos relevantes (contexto.go).
// Passo 9: cada pergunta vira um trace com tudo o que aconteceu.
// Quem chama (terminal, worker, evals) não muda.
package agente

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/ferramentas"
	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/memoria"
	"github.com/cryty13/agente-ia/internal/rag"
	"github.com/cryty13/agente-ia/internal/trace"
)

const (
	// MaxRespostaPadrao limita o tamanho de cada resposta (~300 palavras).
	MaxRespostaPadrao = 400
	// MaxVoltas: quantas vezes o modelo pode pedir ferramentas numa mesma pergunta.
	// Sem limite, um modelo confuso fica chamando ferramenta para sempre.
	MaxVoltas = 4
)

// Recuperador busca trechos da base para uma pergunta (o índice do RAG).
type Recuperador interface {
	Buscar(ctx context.Context, consulta string, k int) ([]rag.Resultado, error)
}

type Agente struct {
	LLM         llm.LLM
	Memoria     *memoria.Memoria
	Ferramentas *ferramentas.Caixa // nil = sem ferramentas (só texto)
	Instrucoes  string             // o system inteiro (MontarInstrucoes)
	Temperatura float64
	MaxResposta int // tokens; 0 = MaxRespostaPadrao

	// RAG (passo 8). Recuperador nil = modo completo (a base inteira já está no system).
	Recuperador Recuperador
	TrechosK    int // quantos trechos por pergunta

	// Porteiro: decide antes se a mensagem está no assunto. nil = sem porteiro.
	Porteiro *Porteiro

	// Recado: o formulário de recados, conduzido pelo código (recado.go). nil = sem recados.
	Recado Formulario

	// Observabilidade (passo 9). Rastro nil = não grava traces.
	Rastro     trace.Gravador
	NomeModelo string
	Modo       string

	// AoUsarFerramenta é avisado a cada ferramenta executada (para log). Pode ser nil.
	AoUsarFerramenta func(sessao string, c llm.ChamadaFerramenta, resultado string)
}

// Resultado é a resposta final de uma pergunta, somando todas as voltas do loop.
type Resultado struct {
	llm.Resposta                 // Texto final + tokens e tempos somados
	Voltas       int             // quantas chamadas ao modelo (1 = respondeu direto)
	MaiorPedido  int             // tokens da maior chamada (lidos + gerados): é o que precisa caber na janela
	Trechos      []rag.Resultado // o que o RAG pôs no contexto (modo rag)
	TraceID      string
	Bloqueada    bool   // o porteiro não deixou passar: a resposta é pronta
	Motivo       string // fora ou privado (quando Bloqueada)
}

// Responder é o loop do agente:
//
//  0. (modo rag) busca os trechos relevantes para a pergunta
//  1. manda a conversa + o cardápio de ferramentas para o modelo
//  2. se ele respondeu em texto: fim
//  3. se pediu ferramentas: o NOSSO código executa, devolve o resultado e volta ao 1
//
// O texto vai para aoGerar em pedaços (streaming), passando pelo LimparSaida.
// Só a pergunta e a resposta final entram na memória; trechos e ferramentas não.
// Tudo o que aconteceu vai para o trace (Rastro).
func (a *Agente) Responder(ctx context.Context, sessionID, pergunta string, aoGerar func(string)) (res Resultado, err error) {
	inicio := time.Now()
	tr := trace.Trace{
		ID: trace.NovoID(), Quando: inicio, Sessao: sessionID, Modelo: a.NomeModelo, Modo: a.Modo,
		Pergunta: pergunta, Ingles: PareceIngles(pergunta),
	}
	res.TraceID = tr.ID
	defer func() { a.gravar(&tr, res, err, inicio) }()

	filtrado := func(p string) {
		if p = LimparSaida(p); p != "" && aoGerar != nil {
			aoGerar(p)
		}
	}
	ctx = ferramentas.ComConversa(ctx, sessionID, pergunta) // as ferramentas sabem de quem é a chamada

	// Recado: se a mensagem é do formulário, o código responde (o porteiro não entra:
	// nome e e-mail soltos parecem "fora do assunto" para ele).
	if a.Recado != nil {
		tratou, errR := a.recado(ctx, sessionID, pergunta, &tr, &res)
		if errR != nil {
			return res, errR
		}
		if tratou {
			res.Texto = LimparSaida(res.Texto)
			filtrado(res.Texto)
			a.Memoria.Guardar(sessionID, pergunta, res.Texto)
			return res, nil
		}
	}

	// Porteiro: fora do assunto, o código responde e o modelo principal nem é chamado.
	if a.Porteiro != nil {
		decisao, ms, errP := a.Porteiro.Avaliar(ctx, a.perguntaAnterior(sessionID), pergunta)
		tr.Porteiro = &trace.Porteiro{Dentro: decisao == Dentro, Decisao: decisao, Ms: ms}
		if errP != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			tr.Porteiro.Erro = errP.Error()
		}
		if decisao != Dentro {
			res.Bloqueada, res.Motivo = true, decisao
			res.Texto = respostaPronta(decisao, pergunta)
			filtrado(res.Texto)
			a.Memoria.Guardar(sessionID, pergunta, res.Texto)
			return res, nil
		}
	}

	if a.Recuperador != nil {
		trechos, errRAG := a.Recuperador.Buscar(ctx, a.consulta(sessionID, pergunta), a.TrechosK)
		if errRAG != nil {
			tr.AvisoRAG = errRAG.Error() // segue sem trechos: o modelo vai dizer que não sabe
		}
		res.Trechos = trechos
		for _, t := range trechos {
			tr.Trechos = append(tr.Trechos, trace.Trecho{Fonte: t.Fonte(), Score: arredondar(t.Score)})
		}
	}
	msgs := a.Montar(sessionID, pergunta, res.Trechos)

	var texto strings.Builder
	for {
		req := a.requisicao(msgs)
		ultima := res.Voltas >= MaxVoltas // na última volta, sem cardápio: tem que responder em texto
		if a.Ferramentas != nil && !ultima {
			req.Ferramentas = a.Ferramentas.Definicoes()
		}
		r, errChat := a.LLM.Chat(ctx, req, filtrado)
		res.somar(r)
		texto.WriteString(r.Texto)
		volta := trace.Volta{N: res.Voltas, TokensLidos: r.TokensLidos, TokensCache: r.TokensCache,
			Gerados: r.TokensGerados, Ms: r.TempoTotal.Milliseconds(), Texto: LimparSaida(r.Texto)}
		if errChat != nil {
			tr.Voltas = append(tr.Voltas, volta)
			res.Texto = strings.TrimSpace(LimparSaida(texto.String()))
			return res, errChat
		}
		if len(r.Chamadas) == 0 || ultima {
			tr.Voltas = append(tr.Voltas, volta)
			break // respondeu em texto: acabou
		}

		// O modelo pediu ferramentas: o pedido e cada resultado entram na conversa desta pergunta.
		msgs = append(msgs, llm.Mensagem{Papel: llm.PapelAssistant, Conteudo: r.Texto, Chamadas: r.Chamadas})
		for _, c := range r.Chamadas {
			t0 := time.Now()
			resultado := "{}"
			if a.Ferramentas != nil {
				resultado = a.Ferramentas.Executar(ctx, c)
			}
			volta.Chamadas = append(volta.Chamadas, trace.Chamada{Nome: c.Nome, Args: c.Argumentos, Resultado: resultado, Ms: time.Since(t0).Milliseconds()})
			if a.AoUsarFerramenta != nil {
				a.AoUsarFerramenta(sessionID, c, resultado)
			}
			res.Chamadas = append(res.Chamadas, c)
			msgs = append(msgs, llm.Mensagem{Papel: llm.PapelTool, NomeFerramenta: c.Nome, Conteudo: resultado})
		}
		tr.Voltas = append(tr.Voltas, volta)
	}

	res.Texto = strings.TrimSpace(LimparSaida(texto.String()))
	a.Memoria.Guardar(sessionID, pergunta, res.Texto)
	return res, nil
}

func (a *Agente) gravar(tr *trace.Trace, res Resultado, err error, inicio time.Time) {
	if a.Rastro == nil {
		return
	}
	tr.Resposta = res.Texto
	tr.TokensLidos, tr.TokensGerados, tr.MaiorPedido = res.TokensLidos, res.TokensGerados, res.MaiorPedido
	tr.TotalMs = time.Since(inicio).Milliseconds()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			tr.Cancelada = true
		} else {
			tr.Erro = err.Error()
		}
	}
	a.Rastro.Gravar(*tr)
}

func (res *Resultado) somar(r llm.Resposta) {
	res.Voltas++
	res.TokensLidos += r.TokensLidos
	res.TokensCache += r.TokensCache
	res.TokensGerados += r.TokensGerados
	res.TempoCarregar += r.TempoCarregar
	res.TempoLer += r.TempoLer
	res.TempoGerar += r.TempoGerar
	res.TempoTotal += r.TempoTotal
	if n := r.TokensLidos + r.TokensGerados; n > res.MaiorPedido {
		res.MaiorPedido = n
	}
}

// Aquecer manda só o system (e o cardápio) e pede 1 token de resposta. Serve para:
//   - carregar o modelo na memória antes do primeiro visitante;
//   - deixar o system no cache do Ollama (as próximas perguntas não releem tudo);
//   - medir quantos tokens o system ocupa (TokensLidos), para comparar com a janela.
func (a *Agente) Aquecer(ctx context.Context) (llm.Resposta, error) {
	req := a.requisicao([]llm.Mensagem{
		{Papel: llm.PapelSystem, Conteudo: a.Instrucoes},
		{Papel: llm.PapelUser, Conteudo: "ok"},
	})
	if a.Ferramentas != nil {
		req.Ferramentas = a.Ferramentas.Definicoes()
	}
	req.MaxTokens = 1
	return a.LLM.Chat(ctx, req, nil)
}

func (a *Agente) requisicao(msgs []llm.Mensagem) llm.Requisicao {
	max := a.MaxResposta
	if max == 0 {
		max = MaxRespostaPadrao
	}
	return llm.Requisicao{Mensagens: msgs, Temperatura: a.Temperatura, MaxTokens: max}
}

// PertoDoLimite diz se o maior pedido ao modelo passou de 80% da janela. Passou da
// janela, o Ollama corta o começo (o conhecimento!) e o agente volta a inventar.
func PertoDoLimite(r Resultado, janela int) bool {
	return janela > 0 && r.MaiorPedido > janela*8/10
}

func arredondar(f float64) float64 { return float64(int(f*1000+0.5)) / 1000 }
