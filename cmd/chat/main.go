// chat: conversar com o agente no terminal, sem ponte nem site.
//
//	go run ./cmd/chat
//
// Comandos: /sessao <nome>  /historico  /limpar  /ajuda  /sair
// Ctrl+C durante a resposta: interrompe só a resposta.
//
// Usa o mesmo agente e a mesma memória do worker. O /sessao simula visitantes
// diferentes: cada nome tem a sua conversa, como cada session_id na ponte.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/agente"
	"github.com/cryty13/agente-ia/internal/config"
	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/montagem"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ag, info, err := montagem.Agente(context.Background(), cfg, time.Hour)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sessao := "voce"
	ag.AoUsarFerramenta = func(_ string, c llm.ChamadaFerramenta, resultado string) {
		if r := []rune(resultado); len(r) > 160 {
			resultado = string(r[:160]) + "…"
		}
		fmt.Printf("\n  [ferramenta %s %v → %s]\n", c.Nome, c.Argumentos, resultado)
	}

	fmt.Printf("modelo %s · temperatura %.1f · lembra %d trocas · janela %d tokens\n", cfg.Modelo, cfg.Temperatura, cfg.MemoriaTrocas, cfg.Janela)
	fmt.Printf("conhecimento: %s\n", info.Resumo)
	if r, err := ag.Aquecer(context.Background()); err != nil {
		fmt.Println("aquecimento falhou:", err)
	} else {
		fmt.Printf("system com %d tokens (%d%% da janela) · modelo carregado em %.1fs · /ajuda para os comandos\n\n",
			r.TokensLidos, r.TokensLidos*100/cfg.Janela, r.TempoCarregar.Seconds())
	}
	entrada := bufio.NewScanner(os.Stdin)
	for {
		fmt.Printf("[%s] você> ", sessao)
		if !entrada.Scan() {
			fmt.Println()
			return // Ctrl+D
		}
		pergunta := strings.TrimSpace(entrada.Text())
		switch {
		case pergunta == "":
			continue
		case pergunta == "/sair":
			return
		case pergunta == "/ajuda":
			fmt.Println("  /sessao <nome>  troca de visitante (cada nome tem a sua conversa)\n  /historico      mostra o que vai para o modelo na próxima pergunta\n  /limpar         apaga a conversa desta sessão\n  /sair           sai\n  Ctrl+C durante a resposta interrompe a resposta")
			continue
		case strings.HasPrefix(pergunta, "/sessao"):
			if nome := strings.TrimSpace(strings.TrimPrefix(pergunta, "/sessao")); nome != "" {
				sessao = nome
			}
			fmt.Printf("  agora você é %q (%d conversas na memória)\n", sessao, ag.Memoria.Quantas())
			continue
		case pergunta == "/limpar":
			ag.Memoria.Apagar(sessao)
			fmt.Println("  conversa apagada: o agente esqueceu esta sessão")
			continue
		case pergunta == "/historico":
			mostrar(ag.Montar(sessao, "(próxima pergunta)", nil))
			continue
		}

		// Ctrl+C enquanto o modelo escreve cancela o ctx, igual ao "cancel" da ponte.
		ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt)
		fmt.Print("agente> ")
		r, err := ag.Responder(ctx, sessao, pergunta, func(p string) { fmt.Print(p) })
		parar()
		fmt.Println()

		if err != nil {
			if errors.Is(err, context.Canceled) {
				fmt.Println("  (resposta interrompida: não entrou na memória)")
			} else {
				fmt.Println("  erro:", err)
			}
			continue
		}
		if r.Bloqueada {
			fmt.Printf("  [porteiro: %s · resposta pronta, o modelo principal não foi chamado]\n", strings.ToUpper(r.Motivo))
		}
		for _, t := range r.Trechos {
			fmt.Printf("  [rag %.2f %s]\n", t.Score, t.Fonte())
		}
		fmt.Printf("  [trace %s · %d volta(s) · leu %d tokens (%d do cache) · gerou %d · %.0f tokens/s · total %.1fs]\n",
			r.TraceID, r.Voltas, r.TokensLidos, r.TokensCache, r.TokensGerados, r.TokensPorSegundo(), r.TempoTotal.Seconds())
		if agente.PertoDoLimite(r, cfg.Janela) {
			fmt.Println("  aviso: a conversa está passando de 80% da janela; use /limpar")
		}
		fmt.Println()
	}
}

func mostrar(msgs []llm.Mensagem) {
	total := 0
	fmt.Printf("  %d mensagens vão para o modelo na próxima pergunta:\n", len(msgs))
	for i, m := range msgs {
		total += len([]rune(m.Conteudo))
		texto := strings.ReplaceAll(m.Conteudo, "\n", " ")
		if m.Papel == llm.PapelSystem {
			texto = fmt.Sprintf("(regras + conhecimento: %d caracteres)", len([]rune(m.Conteudo)))
		}
		if r := []rune(texto); len(r) > 70 {
			texto = string(r[:70]) + "…"
		}
		fmt.Printf("  %2d. %-9s %s\n", i+1, m.Papel, texto)
	}
	fmt.Printf("  (%d caracteres; as trocas mais antigas saem depois de MEMORIA_TROCAS)\n", total)
}
