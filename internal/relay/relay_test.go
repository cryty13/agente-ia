package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cryty13/agente-ia/internal/protocolo"
)

// Simula a conexão: o teste escreve em "in" o que a ponte mandaria,
// e lê de "out" o que o worker respondeu. Fechar "in" é a conexão caindo.
type conexaoFalsa struct {
	in  chan protocolo.Msg
	out chan protocolo.Msg
}

func novaConexao() *conexaoFalsa {
	return &conexaoFalsa{in: make(chan protocolo.Msg, 16), out: make(chan protocolo.Msg, 64)}
}

func (c *conexaoFalsa) ler(ctx context.Context) (protocolo.Msg, error) {
	select {
	case m, ok := <-c.in:
		if !ok {
			return protocolo.Msg{}, io.EOF
		}
		return m, nil
	case <-ctx.Done():
		return protocolo.Msg{}, ctx.Err()
	}
}

// proxima espera a próxima mensagem do worker (ou falha o teste).
func (c *conexaoFalsa) proxima(t *testing.T) protocolo.Msg {
	t.Helper()
	select {
	case m := <-c.out:
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("o worker não respondeu")
		return protocolo.Msg{}
	}
}

func (c *conexaoFalsa) nada(t *testing.T) {
	t.Helper()
	select {
	case m := <-c.out:
		t.Fatalf("não deveria mandar nada, mandou %+v", m)
	case <-time.After(100 * time.Millisecond):
	}
}

func rodar(t *testing.T, r *Relay, c *conexaoFalsa) (esperar func()) {
	t.Helper()
	r.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	r.iniciar()
	fim := make(chan struct{})
	go func() {
		r.processar(context.Background(), c.ler, c.out)
		close(fim)
	}()
	return func() {
		select {
		case <-fim:
		case <-time.After(2 * time.Second):
			t.Fatal("processar não terminou")
		}
	}
}

func TestPerguntaViraChunksEDone(t *testing.T) {
	r := &Relay{Responder: func(_ context.Context, _, pergunta string, aoGerar func(string)) error {
		aoGerar("Sim, ")
		aoGerar("uso.")
		return nil
	}}
	c := novaConexao()
	esperar := rodar(t, r, c)

	c.in <- protocolo.Msg{Type: protocolo.Question, SessionID: "ana", Text: "Usa Go?"}
	for _, quero := range []protocolo.Msg{
		{Type: "chunk", SessionID: "ana", Text: "Sim, "},
		{Type: "chunk", SessionID: "ana", Text: "uso."},
		{Type: "done", SessionID: "ana"},
	} {
		if m := c.proxima(t); m != quero {
			t.Fatalf("got %+v, want %+v", m, quero)
		}
	}
	close(c.in)
	esperar()
}

func TestUmaRespostaPorVez(t *testing.T) {
	var gerando, maximo atomic.Int32
	r := &Relay{MaxParalelo: 1, Responder: func(_ context.Context, _, _ string, _ func(string)) error {
		n := gerando.Add(1)
		if n > maximo.Load() {
			maximo.Store(n)
		}
		time.Sleep(30 * time.Millisecond)
		gerando.Add(-1)
		return nil
	}}
	c := novaConexao()
	esperar := rodar(t, r, c)
	for _, id := range []string{"a", "b", "c"} {
		c.in <- protocolo.Msg{Type: protocolo.Question, SessionID: id, Text: "oi"}
	}
	for range 3 {
		if m := c.proxima(t); m.Type != protocolo.Done {
			t.Fatalf("got %+v", m)
		}
	}
	if maximo.Load() != 1 {
		t.Fatalf("chegou a gerar %d ao mesmo tempo, o limite é 1", maximo.Load())
	}
	close(c.in)
	esperar()
}

func TestCancelParaARespostaSemMandarNada(t *testing.T) {
	comecou := make(chan struct{})
	parou := make(chan struct{})
	r := &Relay{Responder: func(ctx context.Context, _, _ string, _ func(string)) error {
		close(comecou)
		<-ctx.Done()
		close(parou)
		return ctx.Err()
	}}
	c := novaConexao()
	esperar := rodar(t, r, c)

	c.in <- protocolo.Msg{Type: protocolo.Question, SessionID: "ana", Text: "pergunta longa"}
	<-comecou
	c.in <- protocolo.Msg{Type: protocolo.Cancel, SessionID: "ana"}
	select {
	case <-parou:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel não chegou na resposta")
	}
	c.nada(t) // nem done nem error: a ponte já desistiu dessa resposta
	close(c.in)
	esperar()
}

func TestErroDoAgenteViraError(t *testing.T) {
	r := &Relay{Responder: func(context.Context, string, string, func(string)) error {
		return errors.New("ollama desligado")
	}}
	c := novaConexao()
	esperar := rodar(t, r, c)
	c.in <- protocolo.Msg{Type: protocolo.Question, SessionID: "ana", Text: "oi"}
	if m := c.proxima(t); m.Type != protocolo.Error || m.SessionID != "ana" {
		t.Fatalf("got %+v", m)
	}
	close(c.in)
	esperar()
}

func TestConexaoCaiCancelaQuemEstavaRespondendo(t *testing.T) {
	var mu sync.Mutex
	cancelados := 0
	comecou := make(chan struct{}, 2)
	r := &Relay{MaxParalelo: 2, Responder: func(ctx context.Context, _, _ string, _ func(string)) error {
		comecou <- struct{}{}
		<-ctx.Done()
		mu.Lock()
		cancelados++
		mu.Unlock()
		return ctx.Err()
	}}
	c := novaConexao()
	esperar := rodar(t, r, c)
	c.in <- protocolo.Msg{Type: protocolo.Question, SessionID: "a", Text: "oi"}
	c.in <- protocolo.Msg{Type: protocolo.Question, SessionID: "b", Text: "oi"}
	<-comecou
	<-comecou
	close(c.in) // conexão caiu
	esperar()   // processar só volta depois que as duas respostas pararam
	if cancelados != 2 {
		t.Fatalf("cancelados=%d", cancelados)
	}
}
