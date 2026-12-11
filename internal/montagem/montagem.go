// Package montagem liga as peças do agente a partir da config. Os três programas
// (cmd/chat, cmd/worker e cmd/evals) usam esta mesma função, para o agente testado
// no terminal ser exatamente o que responde no portfólio.
package montagem

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/agente"
	"github.com/cryty13/agente-ia/internal/config"
	"github.com/cryty13/agente-ia/internal/conhecimento"
	"github.com/cryty13/agente-ia/internal/ferramentas"
	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/memoria"
	"github.com/cryty13/agente-ia/internal/rag"
	"github.com/cryty13/agente-ia/internal/trace"
)

// Info é o que vale mostrar no log quando o agente sobe.
type Info struct {
	Base   conhecimento.Base
	Modo   string
	Fixos  []string // modo rag: arquivos que ficam no system
	Indice int      // modo rag: trechos indexados
	Resumo string   // uma linha para o log
}

// Agente monta o agente: Ollama, memória, conhecimento (completo ou rag), ferramentas e traces.
// validadeMemoria: quanto tempo uma conversa parada fica guardada.
func Agente(ctx context.Context, cfg config.Config, validadeMemoria time.Duration) (*agente.Agente, Info, error) {
	base, err := conhecimento.Carregar(cfg.ConhecimentoDir)
	info := Info{Base: base, Modo: cfg.Modo}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, info, fmt.Errorf("a pasta %s não existe: crie a partir do modelo com  cp -r conhecimento.exemplo %s  e preencha com os seus dados", cfg.ConhecimentoDir, cfg.ConhecimentoDir)
	}
	if err != nil {
		return nil, info, err
	}

	caixa := ferramentas.NovaCaixa(
		ferramentas.CalcularPeriodo{},
		ferramentas.NovoRepositoriosGitHub(cfg.GitHubUsuario),
	)

	ag := &agente.Agente{
		LLM:         llm.NovoOllama(cfg.OllamaURL, cfg.Modelo, cfg.KeepAlive, cfg.Janela),
		Memoria:     memoria.Nova(cfg.MemoriaTrocas, validadeMemoria),
		Ferramentas: caixa,
		Recado:      ferramentas.NovosRecados(cfg.RecadosArquivo, cfg.RecadosPorDia), // formulário conduzido pelo código
		Temperatura: cfg.Temperatura,
		MaxResposta: cfg.MaxResposta,
		NomeModelo:  cfg.Modelo,
		Modo:        cfg.Modo,
	}
	if cfg.TracesDir != "" {
		ag.Rastro = &trace.Arquivo{Dir: cfg.TracesDir}
	}
	if cfg.Porteiro {
		ag.Porteiro = &agente.Porteiro{LLM: ag.LLM}
	}

	if cfg.Modo != "rag" {
		ag.Instrucoes = agente.MontarInstrucoes(base.Texto)
		info.Resumo = fmt.Sprintf("modo completo: %d arquivos no system", len(base.Arquivos))
		return ag, info, nil
	}

	// Modo rag: os fixos ficam no system; o resto vira trechos buscados a cada pergunta.
	fixo := map[string]bool{}
	for _, f := range cfg.RAGFixos {
		fixo[f] = true
	}
	var trechos []conhecimento.Trecho
	for _, t := range base.Trechos {
		if !fixo[t.Arquivo] {
			trechos = append(trechos, t)
		}
	}
	cache := ".cache/embeddings-" + strings.NewReplacer(":", "_", "/", "_").Replace(cfg.RAGModelo) + ".json"
	t0 := time.Now()
	ix, err := rag.Novo(ctx, llm.NovoOllamaEmbed(cfg.OllamaURL, cfg.RAGModelo), trechos, cache)
	if err != nil {
		return nil, info, fmt.Errorf("rag: montar o índice (o %s está baixado? ollama pull %s): %w", cfg.RAGModelo, cfg.RAGModelo, err)
	}
	ag.Instrucoes = agente.MontarInstrucoes(base.TextoDe(cfg.RAGFixos...))
	ag.Recuperador = ix
	ag.TrechosK = cfg.RAGK
	info.Fixos, info.Indice = cfg.RAGFixos, ix.Tamanho()
	info.Resumo = fmt.Sprintf("modo rag: %d trechos indexados em %s, %d por pergunta, fixos no system: %s",
		ix.Tamanho(), time.Since(t0).Round(10*time.Millisecond), cfg.RAGK, strings.Join(cfg.RAGFixos, ", "))
	return ag, info, nil
}
