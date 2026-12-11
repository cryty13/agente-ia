package config

import "testing"

func TestPadroes(t *testing.T) {
	for _, k := range []string{"OLLAMA_URL", "OLLAMA_MODELO", "OLLAMA_KEEP_ALIVE", "LLM_TEMPERATURA", "OLLAMA_JANELA",
		"CONHECIMENTO_DIR", "MEMORIA_TROCAS", "LLM_MAX_RESPOSTA", "PORTEIRO", "APP_API_URL", "AGENT_WORKER_TOKEN", "WORKER_MAX_PARALELO",
		"CONHECIMENTO_MODO", "RAG_MODELO", "RAG_K", "RAG_FIXOS", "TRACES_DIR", "TRACES_DIAS", "RECADOS_POR_DIA"} {
		t.Setenv(k, "")
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.OllamaURL != "http://localhost:11434" || c.Modelo != "qwen3:4b-instruct" || c.KeepAlive != "30m" ||
		c.Temperatura != 0.3 || c.Janela != 8192 || c.ConhecimentoDir != "conhecimento" || c.MemoriaTrocas != 4 || c.MaxResposta != 250 ||
		c.AppAPIURL != "ws://localhost:8993/api/v1/agent/worker" || c.MaxParalelo != 1 ||
		c.Modo != "completo" || c.RAGModelo != "nomic-embed-text" || c.RAGK != 4 || len(c.RAGFixos) != 3 ||
		c.TracesDir != "logs" || c.TracesDias != 30 || c.RecadosPorDia != 20 {
		t.Fatalf("padrões errados: %+v", c)
	}
}

func TestInvalidos(t *testing.T) {
	t.Setenv("LLM_TEMPERATURA", "quente")
	if _, err := Load(); err == nil {
		t.Fatal("temperatura inválida deveria dar erro")
	}
	t.Setenv("LLM_TEMPERATURA", "")
	t.Setenv("OLLAMA_JANELA", "0")
	if _, err := Load(); err == nil {
		t.Fatal("janela 0 deveria dar erro")
	}
}
