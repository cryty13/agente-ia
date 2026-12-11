// Package config lê as variáveis de ambiente (no terminal: set -a; . ./.env; set +a).
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	OllamaURL   string  // onde o Ollama responde
	Modelo      string  // qual modelo usar
	KeepAlive   string  // quanto tempo o modelo fica na memória sem uso
	Temperatura float64 // 0 a 1: quanto o modelo arrisca na escolha das palavras
	Janela      int     // janela de contexto em tokens (num_ctx)
	MaxResposta int     // limite de tokens de cada resposta (rede de segurança: corta no meio se passar)

	// Conhecimento (passo 5)
	ConhecimentoDir string // pasta com os .md sobre o Willian

	// RAG (passo 8)
	Modo      string   // "completo" (a base inteira no system) ou "rag" (só os trechos relevantes)
	RAGModelo string   // modelo de embeddings do Ollama
	RAGK      int      // trechos por pergunta
	RAGFixos  []string // arquivos que vão sempre no system, mesmo no modo rag

	// Porteiro: uma chamada curta antes de responder, que decide se a mensagem é sobre o Willian
	Porteiro bool

	// Observabilidade (passo 9)
	TracesDir  string // onde gravar os traces ("" = não grava)
	TracesDias int    // traces mais antigos que isso são apagados

	// Ferramentas (passo 7)
	GitHubUsuario  string // de quem listar os repositórios
	RecadosArquivo string // onde os recados dos visitantes são salvos
	RecadosPorDia  int    // limite de recados salvos por dia (todas as conversas somadas)

	// Memória (passo 3)
	MemoriaTrocas int // perguntas e respostas recentes que o agente lembra por conversa

	// Worker (passo 4): conexão com a ponte (a sua API, ou a cmd/ponte-teste)
	AppAPIURL   string // websocket do worker na ponte
	WorkerToken string // AGENT_WORKER_TOKEN: o mesmo configurado na ponte
	MaxParalelo int    // respostas gerando ao mesmo tempo
}

func Load() (Config, error) {
	c := Config{
		OllamaURL:       strings.TrimRight(env("OLLAMA_URL", "http://localhost:11434"), "/"),
		Modelo:          env("OLLAMA_MODELO", "qwen3:4b-instruct"),
		KeepAlive:       env("OLLAMA_KEEP_ALIVE", "30m"),
		AppAPIURL:       env("APP_API_URL", "ws://localhost:8993/api/v1/agent/worker"),
		WorkerToken:     os.Getenv("AGENT_WORKER_TOKEN"),
		ConhecimentoDir: env("CONHECIMENTO_DIR", "conhecimento"),
		Modo:            env("CONHECIMENTO_MODO", "completo"),
		RAGModelo:       env("RAG_MODELO", "nomic-embed-text"),
		TracesDir:       env("TRACES_DIR", "logs"),
		Porteiro:        env("PORTEIRO", "true") == "true",
		GitHubUsuario:   env("GITHUB_USUARIO", "cryty13"),
		RecadosArquivo:  env("RECADOS_ARQUIVO", "recados/recados.jsonl"),
	}
	t, err := strconv.ParseFloat(env("LLM_TEMPERATURA", "0.3"), 64)
	if err != nil || t < 0 || t > 2 {
		return c, fmt.Errorf("LLM_TEMPERATURA precisa ser um número entre 0 e 2")
	}
	c.Temperatura = t
	if c.Janela, err = envInt("OLLAMA_JANELA", 8192); err != nil {
		return c, err
	}
	if c.RecadosPorDia, err = envInt("RECADOS_POR_DIA", 20); err != nil {
		return c, err
	}
	if c.MaxResposta, err = envInt("LLM_MAX_RESPOSTA", 250); err != nil {
		return c, err
	}
	if c.MemoriaTrocas, err = envInt("MEMORIA_TROCAS", 4); err != nil {
		return c, err
	}
	if c.MaxParalelo, err = envInt("WORKER_MAX_PARALELO", 1); err != nil {
		return c, err
	}
	if c.Modo != "completo" && c.Modo != "rag" {
		return c, fmt.Errorf("CONHECIMENTO_MODO precisa ser completo ou rag")
	}
	if c.RAGK, err = envInt("RAG_K", 4); err != nil {
		return c, err
	}
	if c.TracesDias, err = envInt("TRACES_DIAS", 30); err != nil {
		return c, err
	}
	for _, f := range strings.Split(env("RAG_FIXOS", "sobre.md,contato-e-vagas.md,sobre-o-agente.md"), ",") {
		if f = strings.TrimSpace(f); f != "" {
			c.RAGFixos = append(c.RAGFixos, f)
		}
	}
	return c, nil
}

func envInt(k string, def int) (int, error) {
	v := env(k, "")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s precisa ser um número maior que zero", k)
	}
	return n, nil
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}
