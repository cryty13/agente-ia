package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Um Ollama de mentira: confere o que recebeu e responde no formato NDJSON,
// linha por linha, como o de verdade. Assim o teste não precisa do Ollama rodando.
func ollamaFalso(t *testing.T, linhas []string, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" || r.Method != http.MethodPost {
			t.Errorf("chamada inesperada: %s %s", r.Method, r.URL.Path)
		}
		var req ollamaReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("corpo inválido: %v", err)
		}
		if !req.Stream || req.Model != "modelo-teste" || req.KeepAlive != "30m" || req.Options["temperature"] != 0.3 ||
			req.Options["num_ctx"] != 8192.0 || req.Options["num_predict"] != 300.0 {
			t.Errorf("requisição inesperada: %+v", req)
		}
		if len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Content != "Oi?" {
			t.Errorf("mensagens: %+v", req.Messages)
		}
		w.WriteHeader(status)
		for _, l := range linhas {
			fmt.Fprintln(w, l)
			w.(http.Flusher).Flush()
		}
	}))
}

func req() Requisicao {
	return Requisicao{
		Temperatura: 0.3,
		MaxTokens:   300,
		Mensagens: []Mensagem{
			{Papel: PapelSystem, Conteudo: "Responda curto."},
			{Papel: PapelUser, Conteudo: "Oi?"},
		},
	}
}

func TestChatStreaming(t *testing.T) {
	srv := ollamaFalso(t, []string{
		`{"message":{"role":"assistant","content":"Olá"},"done":false}`,
		`{"message":{"role":"assistant","content":", tudo"},"done":false}`,
		``,
		`{"message":{"role":"assistant","content":" bem!"},"done":false}`,
		`{"message":{"role":"assistant","content":""},"done":true,"prompt_eval_count":37,"prompt_eval_cached_count":36,"eval_count":4,"load_duration":500000,"prompt_eval_duration":50000000,"eval_duration":200000000,"total_duration":260000000}`,
	}, 200)
	defer srv.Close()

	var pedacos []string
	r, err := NovoOllama(srv.URL, "modelo-teste", "30m", 8192).Chat(context.Background(), req(), func(p string) {
		pedacos = append(pedacos, p)
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pedacos, "|") != "Olá|, tudo| bem!" {
		t.Fatalf("pedaços: %q", pedacos)
	}
	if r.Texto != "Olá, tudo bem!" || r.TokensLidos != 37 || r.TokensCache != 36 || r.TokensGerados != 4 {
		t.Fatalf("resposta: %+v", r)
	}
	if r.TempoGerar != 200*time.Millisecond || r.TokensPorSegundo() != 20 {
		t.Fatalf("tempo %v, velocidade %v", r.TempoGerar, r.TokensPorSegundo())
	}
}

func TestChatModeloNaoEncontrado(t *testing.T) {
	srv := ollamaFalso(t, []string{`{"error":"model 'modelo-teste' not found"}`}, 404)
	defer srv.Close()
	_, err := NovoOllama(srv.URL, "modelo-teste", "30m", 8192).Chat(context.Background(), req(), nil)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("erro: %v", err)
	}
}

func TestChatErroNoMeio(t *testing.T) {
	srv := ollamaFalso(t, []string{
		`{"message":{"role":"assistant","content":"Começou"},"done":false}`,
		`{"error":"sem memória"}`,
	}, 200)
	defer srv.Close()
	r, err := NovoOllama(srv.URL, "modelo-teste", "30m", 8192).Chat(context.Background(), req(), nil)
	if err == nil || !strings.Contains(err.Error(), "sem memória") || r.Texto != "Começou" {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestChatTerminaSemDone(t *testing.T) {
	srv := ollamaFalso(t, []string{`{"message":{"role":"assistant","content":"meio"},"done":false}`}, 200)
	defer srv.Close()
	if _, err := NovoOllama(srv.URL, "modelo-teste", "30m", 8192).Chat(context.Background(), req(), nil); err == nil {
		t.Fatal("deveria dar erro quando a resposta acaba sem done")
	}
}

func TestChatOllamaDesligado(t *testing.T) {
	_, err := NovoOllama("http://127.0.0.1:1", "modelo-teste", "30m", 8192).Chat(context.Background(), req(), nil)
	if err == nil || !strings.Contains(err.Error(), "está rodando") {
		t.Fatalf("erro: %v", err)
	}
}

func TestChatComFerramentas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ollamaReq
		json.NewDecoder(r.Body).Decode(&req)
		// o cardápio foi no formato do Ollama
		if len(req.Tools) != 1 || req.Tools[0].Type != "function" || req.Tools[0].Function.Name != "calcular_periodo" {
			t.Errorf("tools: %+v", req.Tools)
		}
		// a volta anterior (pedido + resultado) foi junto
		if len(req.Messages) != 3 || len(req.Messages[1].ToolCalls) != 1 || req.Messages[2].Role != "tool" || req.Messages[2].ToolName != "calcular_periodo" {
			t.Errorf("mensagens: %+v", req.Messages)
		}
		fmt.Fprintln(w, `{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"calcular_periodo","arguments":{"inicio":"2017-09","fim":"2019-07"}}}]},"done":false}`)
		fmt.Fprintln(w, `{"message":{"role":"assistant","content":""},"done":true,"eval_count":20}`)
	}))
	defer srv.Close()

	req := Requisicao{
		Mensagens: []Mensagem{
			{Papel: PapelUser, Conteudo: "Quanto tempo?"},
			{Papel: PapelAssistant, Chamadas: []ChamadaFerramenta{{Nome: "calcular_periodo", Argumentos: map[string]any{"inicio": "2021-07"}}}},
			{Papel: PapelTool, NomeFerramenta: "calcular_periodo", Conteudo: `{"texto":"5 anos"}`},
		},
		Ferramentas: []DefinicaoFerramenta{{Nome: "calcular_periodo", Descricao: "conta", Parametros: map[string]any{"type": "object"}}},
	}
	r, err := NovoOllama(srv.URL, "m", "", 0).Chat(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Chamadas) != 1 || r.Chamadas[0].Nome != "calcular_periodo" || r.Chamadas[0].Argumentos["fim"] != "2019-07" {
		t.Fatalf("chamadas: %+v", r.Chamadas)
	}
}

func TestVetorizar(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if r.URL.Path != "/api/embed" || req.Model != "nomic-embed-text" || len(req.Input) != 2 {
			t.Errorf("pedido: %s %+v", r.URL.Path, req)
		}
		fmt.Fprint(w, `{"embeddings":[[0.1,0.2],[0.3,0.4]]}`)
	}))
	defer srv.Close()
	v, err := NovoOllamaEmbed(srv.URL, "nomic-embed-text").Vetorizar(context.Background(), []string{"a", "b"})
	if err != nil || len(v) != 2 || v[1][1] != 0.4 {
		t.Fatalf("v=%v err=%v", v, err)
	}
}
