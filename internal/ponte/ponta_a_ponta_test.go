package ponte

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/cryty13/agente-ia/internal/relay"
)

// Ponta a ponta com websocket de verdade: visitante → ponte → relay do worker (o mesmo
// do cmd/worker, com um "agente" de eco) → ponte → visitante.
// Se este teste passa, o worker e a ponte falam o mesmo protocolo.
func TestPontaAPonta(t *testing.T) {
	silencio := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := &Ponte{
		WorkerToken:    "token-do-worker-com-24-caracteres",
		AllowedOrigins: []string{"http://teste.local"},
		Log:            silencio,
	}
	mux := http.NewServeMux()
	p.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer p.Shutdown()
	ws := "ws" + strings.TrimPrefix(srv.URL, "http")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// worker
	r := &relay.Relay{
		URL:   ws + "/api/v1/agent/worker",
		Token: p.WorkerToken,
		Log:   silencio,
		Responder: func(ctx context.Context, _, pergunta string, aoGerar func(string)) error {
			aoGerar("eco: ")
			aoGerar(pergunta)
			return nil
		},
	}
	go r.Rodar(ctx)
	for !p.hub.Status().Online {
		if ctx.Err() != nil {
			t.Fatal("o worker não conectou na ponte")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// visitante
	c, _, err := websocket.Dial(ctx, ws+"/api/v1/agent/chat", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://teste.local"}},
	})
	if err != nil {
		t.Fatalf("visitante não conectou: %v", err)
	}
	defer c.CloseNow()

	ler := func() Msg {
		t.Helper()
		var m Msg
		if err := wsjson.Read(ctx, c, &m); err != nil {
			t.Fatalf("ler: %v", err)
		}
		return m
	}
	if m := ler(); m.Type != TipoAdmitted {
		t.Fatalf("primeira mensagem: %+v", m)
	}
	if err := wsjson.Write(ctx, c, Msg{Type: TipoQuestion, Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	var resposta strings.Builder
	for {
		m := ler()
		switch m.Type {
		case TipoThinking:
		case TipoChunk:
			if m.SessionID != "" {
				t.Fatal("o visitante não deve ver session_id")
			}
			resposta.WriteString(m.Text)
		case TipoDone:
			if resposta.String() != "eco: oi" {
				t.Fatalf("resposta %q", resposta.String())
			}
			return
		default:
			t.Fatalf("mensagem inesperada: %+v", m)
		}
	}
}
