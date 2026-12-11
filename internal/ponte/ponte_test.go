package ponte

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Estes testes cobrem o que acontece ANTES do websocket abrir (token, origem, status).
// A troca de mensagens em si é testada no hub_test.go.

func novoModulo(t *testing.T) *http.ServeMux {
	t.Helper()
	m := &Ponte{
		WorkerToken:    "token-do-worker-com-24-caracteres",
		AllowedOrigins: []string{"https://*.seusite.dev"},
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	m.Register(mux)
	t.Cleanup(m.Shutdown)
	return mux
}

func TestStatus(t *testing.T) {
	mux := novoModulo(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/agent/status", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	var body struct {
		Online    bool `json:"online"`
		MaxAtivos int  `json:"max_ativos"`
	}
	json.NewDecoder(rec.Body).Decode(&body)
	if body.Online || body.MaxAtivos != 10 {
		t.Fatalf("body %+v", body)
	}
}

func TestWorkerSemTokenOuComTokenErrado(t *testing.T) {
	mux := novoModulo(t)
	for _, auth := range []string{"", "Bearer errado", "token-do-worker-com-24-caracteres"} {
		req := httptest.NewRequest("GET", "/api/v1/agent/worker", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("auth=%q: status %d, queria 401", auth, rec.Code)
		}
	}
}

func TestChatRecusaOrigemDeFora(t *testing.T) {
	mux := novoModulo(t)
	for _, origem := range []string{"", "https://site-qualquer.com", "https://seusite.dev.golpe.com"} {
		req := httptest.NewRequest("GET", "/api/v1/agent/chat", nil)
		if origem != "" {
			req.Header.Set("Origin", origem)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatalf("origem=%q: status %d, queria 403", origem, rec.Code)
		}
	}
}
