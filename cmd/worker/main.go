// worker: o agente atendendo os visitantes do site, pela ponte (a sua API, ou a cmd/ponte-teste).
//
//	set -a; . ./.env; set +a      (precisa do AGENT_WORKER_TOKEN, o mesmo configurado na ponte)
//	go run ./cmd/worker
//
// Liga as peças: relay (websocket com a ponte) → agente → memória + Ollama.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cryty13/agente-ia/internal/agente"
	"github.com/cryty13/agente-ia/internal/config"
	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/montagem"
	"github.com/cryty13/agente-ia/internal/relay"
	"github.com/cryty13/agente-ia/internal/trace"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	if cfg.WorkerToken == "" {
		log.Error("defina AGENT_WORKER_TOKEN (o mesmo configurado na ponte)")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Validade da memória: um pouco mais que a conversa máxima na ponte (15 min).
	ag, info, err := montagem.Agente(ctx, cfg, 20*time.Minute)
	if err != nil {
		log.Error("conhecimento", "err", err)
		os.Exit(1)
	}
	if t, ok := ag.Rastro.(*trace.Arquivo); ok {
		if n := t.Limpar(cfg.TracesDias, time.Now()); n > 0 {
			log.Info("traces antigos apagados", "arquivos", n, "mais_de_dias", cfg.TracesDias)
		}
		log.Info("traces em", "pasta", cfg.TracesDir)
	}
	mem := ag.Memoria
	go mem.RodarLimpeza(ctx, time.Minute)
	ag.AoUsarFerramenta = func(sessao string, c llm.ChamadaFerramenta, resultado string) {
		log.Info("ferramenta", "sessao", sessao[:min(8, len(sessao))], "nome", c.Nome, "args", c.Argumentos, "resultado", curto(resultado, 200))
	}

	// Aquecimento: carrega o modelo, deixa o system no cache e mede quanto ele ocupa.
	if r, err := ag.Aquecer(ctx); err != nil {
		log.Warn("aquecimento falhou (o Ollama está rodando?); sigo e tento na primeira pergunta", "err", err)
	} else {
		log.Info("conhecimento carregado", "resumo", info.Resumo, "tokens_system", r.TokensLidos,
			"janela", cfg.Janela, "ocupa", fmt.Sprintf("%d%%", r.TokensLidos*100/cfg.Janela),
			"carregar_modelo", r.TempoCarregar.Round(100*time.Millisecond).String())
	}

	// O relay só sabe chamar uma função; aqui ela vira "agente responde + log".
	responder := func(ctx context.Context, sessao, pergunta string, aoGerar func(string)) error {
		r, err := ag.Responder(ctx, sessao, pergunta, aoGerar)
		if err != nil {
			return err
		}
		log.Info("respondeu",
			"sessao", sessao[:min(8, len(sessao))],
			"leu", r.TokensLidos, "cache", r.TokensCache, "gerou", r.TokensGerados,
			"tokens_s", int(r.TokensPorSegundo()), "voltas", r.Voltas, "trechos", len(r.Trechos), "bloqueada", r.Motivo, "trace", r.TraceID, "total", r.TempoTotal.Round(100*time.Millisecond).String(),
			"conversas_na_memoria", mem.Quantas())
		if agente.PertoDoLimite(r, cfg.Janela) {
			log.Warn("conversa perto do limite da janela: aumente OLLAMA_JANELA ou diminua MEMORIA_TROCAS",
				"sessao", sessao[:min(8, len(sessao))], "tokens", r.MaiorPedido, "janela", cfg.Janela)
		}
		return nil
	}

	log.Info("worker iniciando", "modelo", cfg.Modelo, "app_api", cfg.AppAPIURL, "max_paralelo", cfg.MaxParalelo, "memoria_trocas", cfg.MemoriaTrocas)
	(&relay.Relay{
		URL:         cfg.AppAPIURL,
		Token:       cfg.WorkerToken,
		Responder:   responder,
		MaxParalelo: cfg.MaxParalelo,
		Log:         log,
	}).Rodar(ctx)
	log.Info("worker parado")
}

func curto(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
