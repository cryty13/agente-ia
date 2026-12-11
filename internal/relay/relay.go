// Package relay liga o worker à ponte (a API entre o site e o worker): conecta para fora no websocket, reconecta
// sozinho, recebe as perguntas e devolve as respostas em pedaços.
//
// É o fakeworker da apps-api "promovido": a mesma estrutura, mas em vez do eco
// chama o Responder (o agente). Não sabe nada de IA.
package relay

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/cryty13/agente-ia/internal/protocolo"
)

// Responder gera a resposta de uma pergunta, chamando aoGerar a cada pedaço.
// Deve parar quando o ctx for cancelado (visitante saiu, tempo esgotado, conexão caiu).
type Responder func(ctx context.Context, sessionID, pergunta string, aoGerar func(string)) error

type Relay struct {
	URL         string // ws://localhost:8993/api/v1/agent/worker
	Token       string // AGENT_WORKER_TOKEN (o mesmo configurado na ponte)
	Responder   Responder
	MaxParalelo int // respostas gerando ao mesmo tempo (as outras esperam a vez)
	Log         *slog.Logger

	vagas chan struct{} // semáforo: o modelo é um só, e a placa de vídeo também
}

func (r *Relay) iniciar() {
	if r.Log == nil {
		r.Log = slog.Default()
	}
	if r.MaxParalelo < 1 {
		r.MaxParalelo = 1
	}
	if r.vagas == nil {
		r.vagas = make(chan struct{}, r.MaxParalelo)
	}
}

// Rodar fica conectado até o ctx acabar, reconectando com espera crescente (1s, 2s, 4s... 30s).
func (r *Relay) Rodar(ctx context.Context) {
	r.iniciar()
	espera := time.Second
	for ctx.Err() == nil {
		conectou, err := r.conectar(ctx)
		if ctx.Err() != nil {
			return
		}
		if conectou {
			espera = time.Second
		}
		r.Log.Warn("desconectado da ponte", "err", err, "tentando_de_novo_em", espera.String())
		select {
		case <-time.After(espera):
		case <-ctx.Done():
			return
		}
		espera = min(espera*2, 30*time.Second)
	}
}

func (r *Relay) conectar(ctx context.Context) (conectou bool, err error) {
	c, resp, err := websocket.Dial(ctx, r.URL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + r.Token}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return false, errors.New("token recusado (401): confira o AGENT_WORKER_TOKEN")
		}
		return false, err
	}
	defer c.CloseNow()
	c.SetReadLimit(64 << 10)
	r.Log.Info("conectado na ponte", "url", r.URL)

	cctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Um único escritor: as respostas de todas as sessões saem por este canal.
	out := make(chan protocolo.Msg, 64)
	go func() {
		for {
			select {
			case <-cctx.Done():
				return
			case m := <-out:
				wctx, wcancel := context.WithTimeout(cctx, 10*time.Second)
				err := wsjson.Write(wctx, c, m)
				wcancel()
				if err != nil {
					cancel() // derruba a leitura também: reconecta
					return
				}
			}
		}
	}()

	ler := func(ctx context.Context) (protocolo.Msg, error) {
		var m protocolo.Msg
		err := wsjson.Read(ctx, c, &m)
		return m, err
	}
	return true, r.processar(cctx, ler, out)
}

// tarefa é uma resposta em andamento (para o cancel saber o que parar).
type tarefa struct{ cancel context.CancelFunc }

// processar é o coração do relay, sem websocket (por isso dá para testar):
// lê mensagens com ler e manda as respostas pelo canal out.
// Quando a leitura falha (conexão caiu), cancela as respostas em andamento e espera elas saírem.
func (r *Relay) processar(ctx context.Context, ler func(context.Context) (protocolo.Msg, error), out chan<- protocolo.Msg) error {
	ctx, cancel := context.WithCancel(ctx)
	var (
		mu          sync.Mutex
		emAndamento = map[string]*tarefa{}
		wg          sync.WaitGroup
	)
	defer func() {
		cancel()
		wg.Wait()
	}()

	for {
		m, err := ler(ctx)
		if err != nil {
			return err
		}
		switch m.Type {
		case protocolo.Hello:
			r.Log.Info("ponte disse olá")
		case protocolo.Closed:
			r.Log.Info("ponte vai fechar a conexão", "motivo", m.Code)
		case protocolo.Cancel:
			mu.Lock()
			if t := emAndamento[m.SessionID]; t != nil {
				t.cancel()
			}
			mu.Unlock()
		case protocolo.Question:
			if m.SessionID == "" {
				continue
			}
			rctx, rcancel := context.WithCancel(ctx)
			t := &tarefa{cancel: rcancel}
			mu.Lock()
			if antiga := emAndamento[m.SessionID]; antiga != nil {
				antiga.cancel() // a ponte não deixa, mas se vier, vale a pergunta nova
			}
			emAndamento[m.SessionID] = t
			mu.Unlock()

			wg.Add(1)
			go func(q protocolo.Msg) {
				defer wg.Done()
				defer func() {
					mu.Lock()
					if emAndamento[q.SessionID] == t {
						delete(emAndamento, q.SessionID)
					}
					mu.Unlock()
					rcancel()
				}()
				r.responder(rctx, q, out)
			}(m)
		}
	}
}

func (r *Relay) responder(ctx context.Context, q protocolo.Msg, out chan<- protocolo.Msg) {
	envia := func(m protocolo.Msg) bool {
		select {
		case out <- m:
			return true
		case <-ctx.Done():
			return false
		}
	}

	// Espera a vez no modelo. Enquanto isso o visitante vê "pensando..." (a ponte já mandou).
	select {
	case r.vagas <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-r.vagas }()

	err := r.Responder(ctx, q.SessionID, q.Text, func(p string) {
		envia(protocolo.Msg{Type: protocolo.Chunk, SessionID: q.SessionID, Text: p})
	})
	if ctx.Err() != nil {
		return // cancelado: a ponte não espera mais nada desta resposta
	}
	if err != nil {
		r.Log.Error("falha ao responder", "sessao", curto(q.SessionID), "err", err)
		envia(protocolo.Msg{Type: protocolo.Error, SessionID: q.SessionID})
		return
	}
	envia(protocolo.Msg{Type: protocolo.Done, SessionID: q.SessionID})
}

func curto(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
