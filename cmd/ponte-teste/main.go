// ponte-teste: a ponte entre o site e o worker, para TESTAR o projeto sem outra API.
//
// Em produção, a ponte é uma API sua na internet (a deste projeto é a apps-api).
// Esta aqui tem a mesma lógica (fila, limites, timeouts, repasse), roda no seu computador
// e ainda serve uma página de chat para conversar com o agente pelo navegador.
//
// O jeito mais fácil é pelo worker.sh, que sobe tudo junto:
//
//	./worker.sh teste              e abra http://localhost:8993
//
// Ou separado, em dois terminais (o token tem que ser o mesmo nos dois):
//
//	AGENT_WORKER_TOKEN=um-token-qualquer go run ./cmd/ponte-teste
//	AGENT_WORKER_TOKEN=um-token-qualquer go run ./cmd/worker
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cryty13/agente-ia/internal/ponte"
)

//go:embed chat.html
var paginaChat []byte

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))

	porta := env("PONTE_PORTA", "8993")
	token := os.Getenv("AGENT_WORKER_TOKEN")
	if token == "" {
		log.Error("defina AGENT_WORKER_TOKEN: o worker precisa mandar o mesmo valor para conectar")
		os.Exit(1)
	}
	origens := strings.Split(env("PONTE_ORIGENS",
		"http://localhost:"+porta+",http://127.0.0.1:"+porta+",http://localhost:5173"), ",")

	lim := ponte.LimitesPadrao()
	lim.MaxAtivos = envInt("PONTE_MAX_ATIVOS", lim.MaxAtivos)
	lim.MaxEspera = envInt("PONTE_MAX_ESPERA", lim.MaxEspera)
	lim.MaxConexoesPorIP = envInt("PONTE_MAX_POR_IP", lim.MaxConexoesPorIP)

	p := &ponte.Ponte{WorkerToken: token, AllowedOrigins: origens, Limites: lim, Log: log}
	mux := http.NewServeMux()
	p.Register(mux)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(paginaChat)
	})

	srv := &http.Server{
		// Só o próprio computador acessa. ":"+porta abriria para a rede (Wi-Fi do café inclusive).
		Addr:              env("PONTE_HOST", "127.0.0.1") + ":" + porta,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,  // os websockets tiram estes prazos (semPrazo)
		WriteTimeout:      120 * time.Second, // e ficam abertos enquanto a conversa durar
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		p.Shutdown() // fecha os websockets avisando o motivo (o Shutdown do Go não fecha)
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()

	log.Info("ponte de teste no ar",
		"chat", fmt.Sprintf("http://localhost:%s", porta),
		"worker", fmt.Sprintf("ws://localhost:%s/api/v1/agent/worker", porta),
		"vagas", lim.MaxAtivos, "fila", lim.MaxEspera)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("ponte", "err", err)
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	n, err := strconv.Atoi(env(k, strconv.Itoa(def)))
	if err != nil || n < 1 {
		return def
	}
	return n
}
