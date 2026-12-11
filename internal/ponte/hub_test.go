package ponte

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// ---- peças falsas: conexão, banco e relógio ----

type fakePeer struct {
	mu     sync.Mutex
	msgs   []Msg
	closed string
	morto  bool // simula conexão que já caiu (Send devolve false)
}

func (p *fakePeer) Send(m Msg) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.morto || p.closed != "" {
		return false
	}
	p.msgs = append(p.msgs, m)
	return true
}
func (p *fakePeer) Close(code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed == "" {
		p.closed = code
		if code == "" {
			p.closed = "-"
		}
	}
}

// pega e limpa as mensagens recebidas
func (p *fakePeer) take() []Msg {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.msgs
	p.msgs = nil
	return m
}

func tipos(ms []Msg) []string {
	out := []string{}
	for _, m := range ms {
		t := m.Type
		if m.Code != "" {
			t += ":" + m.Code
		}
		out = append(out, t)
	}
	return out
}

type msgSalva struct {
	session, autor, texto, erro string
	dur                         int64
}

type memStore struct {
	mu        sync.Mutex
	iniciadas []string
	fins      map[string]string
	msgs      []msgSalva
}

func (s *memStore) IniciarConversa(_ context.Context, id, _, _, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.iniciadas = append(s.iniciadas, id)
	return nil
}
func (s *memStore) EncerrarConversa(_ context.Context, id, motivo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fins == nil {
		s.fins = map[string]string{}
	}
	if _, ok := s.fins[id]; !ok {
		s.fins[id] = motivo
	}
	return nil
}
func (s *memStore) SalvarMensagem(_ context.Context, id, autor, texto string, dur int64, erro string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, msgSalva{id, autor, texto, erro, dur})
	return nil
}

type relogio struct{ t time.Time }

func (r *relogio) now() time.Time        { return r.t }
func (r *relogio) passa(d time.Duration) { r.t = r.t.Add(d) }

func novoTeste(t *testing.T, mudar func(*Limites)) (*Hub, *memStore, *relogio) {
	t.Helper()
	lim := LimitesPadrao()
	if mudar != nil {
		mudar(&lim)
	}
	st := &memStore{}
	h := NovoHub(lim, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := &relogio{t: time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)}
	h.now = r.now
	return h, st, r
}

func igual(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// ---- testes ----

func TestEntrarSemWorkerAvisaOffline(t *testing.T) {
	h, _, _ := novoTeste(t, nil)
	v := &fakePeer{}
	if ok, _ := h.Entrar("a", v, "ip1"); !ok {
		t.Fatal("deveria entrar")
	}
	igual(t, tipos(v.take()), "admitted", "offline")

	w := &fakePeer{}
	h.ConectarWorker(w)
	igual(t, tipos(w.take()), "hello")
	igual(t, tipos(v.take()), "online")
}

func TestPerguntaVaiAoWorkerERespostaVoltaParaQuemPerguntou(t *testing.T) {
	h, st, r := novoTeste(t, nil)
	w := &fakePeer{}
	h.ConectarWorker(w)
	ana, bruno := &fakePeer{}, &fakePeer{}
	h.Entrar("ana", ana, "ip1")
	h.Entrar("bruno", bruno, "ip2")
	ana.take()
	bruno.take()
	w.take()

	h.Pergunta("ana", "  Já trabalhou com AWS?  ")
	h.Pergunta("bruno", "Usa Go?")
	got := w.take()
	if len(got) != 2 || got[0].SessionID != "ana" || got[0].Text != "Já trabalhou com AWS?" || got[1].SessionID != "bruno" {
		t.Fatalf("worker recebeu %+v", got)
	}
	igual(t, tipos(ana.take()), "thinking")

	// respostas misturadas no tempo: cada uma vai para o dono do session_id
	h.DoWorker(Msg{Type: TipoChunk, SessionID: "bruno", Text: "Uso Go"})
	h.DoWorker(Msg{Type: TipoChunk, SessionID: "ana", Text: "Sim, "})
	h.DoWorker(Msg{Type: TipoChunk, SessionID: "ana", Text: "uso AWS."})
	r.passa(1500 * time.Millisecond)
	h.DoWorker(Msg{Type: TipoDone, SessionID: "ana"})

	a := ana.take()
	igual(t, tipos(a), "chunk", "chunk", "done")
	if a[0].SessionID != "" {
		t.Fatal("o visitante não deve ver session_id")
	}
	b := bruno.take()
	igual(t, tipos(b), "thinking", "chunk")
	if b[1].Text != "Uso Go" {
		t.Fatalf("bruno recebeu %q", b[1].Text)
	}

	h.Wait()
	var achou bool
	for _, m := range st.msgs {
		if m.session == "ana" && m.autor == autorAgente {
			achou = true
			if m.texto != "Sim, uso AWS." || m.dur != 1500 {
				t.Fatalf("resposta salva: %+v", m)
			}
		}
	}
	if !achou {
		t.Fatal("resposta da ana não foi salva")
	}
}

func TestValidacoesDaPergunta(t *testing.T) {
	h, _, _ := novoTeste(t, func(l *Limites) { l.MaxChars = 10; l.MaxPerguntas = 1 })
	w := &fakePeer{}
	h.ConectarWorker(w)
	v := &fakePeer{}
	h.Entrar("a", v, "ip")
	v.take()

	h.Pergunta("a", "   ")
	h.Pergunta("a", "pergunta grande demais")
	h.Pergunta("a", "oi")
	h.Pergunta("a", "de novo") // ainda pendente
	igual(t, tipos(v.take()), "error:empty", "error:too_long", "thinking", "error:pending")

	h.DoWorker(Msg{Type: TipoDone, SessionID: "a"})
	v.take()
	h.Pergunta("a", "outra") // passou de MaxPerguntas
	igual(t, tipos(v.take()), "error:limit")
}

func TestPerguntaSemWorker(t *testing.T) {
	h, _, _ := novoTeste(t, nil)
	v := &fakePeer{}
	h.Entrar("a", v, "ip")
	v.take()
	h.Pergunta("a", "oi")
	igual(t, tipos(v.take()), "offline")
}

func TestSalaDeEsperaPromoveEAtualizaPosicoes(t *testing.T) {
	h, st, _ := novoTeste(t, func(l *Limites) { l.MaxAtivos = 1; l.MaxEspera = 2 })
	h.ConectarWorker(&fakePeer{})
	a, b, c, d := &fakePeer{}, &fakePeer{}, &fakePeer{}, &fakePeer{}
	h.Entrar("a", a, "1")
	h.Entrar("b", b, "2")
	h.Entrar("c", c, "3")
	ok, motivo := h.Entrar("d", d, "4")
	if ok || motivo != TipoBusy || d.closed != TipoBusy {
		t.Fatalf("d deveria ser recusado: ok=%v motivo=%s closed=%s", ok, motivo, d.closed)
	}
	igual(t, tipos(a.take()), "admitted")
	if m := b.take(); m[0].Type != TipoWaiting || m[0].Position != 1 {
		t.Fatalf("b: %+v", m)
	}
	if m := c.take(); m[0].Position != 2 {
		t.Fatalf("c: %+v", m)
	}

	// b na fila tenta perguntar
	h.Pergunta("b", "oi")
	igual(t, tipos(b.take()), "error:not_admitted")

	h.Sair("a", "saiu")
	igual(t, tipos(b.take()), "admitted")
	if m := c.take(); len(m) != 1 || m[0].Position != 1 {
		t.Fatalf("c deveria virar o 1º: %+v", m)
	}
	h.Wait()
	if st.fins["a"] != "saiu" {
		t.Fatalf("fim de a: %q", st.fins["a"])
	}
	if s := h.Status(); s.Ativos != 1 || s.Espera != 1 || !s.Online {
		t.Fatalf("status %+v", s)
	}
}

func TestLimiteDeConexoesPorIP(t *testing.T) {
	h, _, _ := novoTeste(t, func(l *Limites) { l.MaxConexoesPorIP = 2 })
	h.Entrar("a", &fakePeer{}, "mesmo")
	h.Entrar("b", &fakePeer{}, "mesmo")
	c := &fakePeer{}
	if ok, motivo := h.Entrar("c", c, "mesmo"); ok || motivo != ErroLimite {
		t.Fatal("terceira aba do mesmo IP deveria ser recusada")
	}
	h.Sair("a", "saiu")
	if ok, _ := h.Entrar("d", &fakePeer{}, "mesmo"); !ok {
		t.Fatal("depois que uma saiu, deveria entrar")
	}
}

func TestWorkerCaiNoMeioDaResposta(t *testing.T) {
	h, _, _ := novoTeste(t, nil)
	w := &fakePeer{}
	h.ConectarWorker(w)
	v := &fakePeer{}
	h.Entrar("a", v, "ip")
	h.Pergunta("a", "oi")
	v.take()

	h.DesconectarWorker(w)
	igual(t, tipos(v.take()), "error:offline", "offline")
	h.DoWorker(Msg{Type: TipoChunk, SessionID: "a", Text: "atrasado"}) // ignorado
	if len(v.take()) != 0 {
		t.Fatal("chunk depois da queda não deveria chegar")
	}
}

func TestWorkerNovoSubstituiOAntigo(t *testing.T) {
	h, _, _ := novoTeste(t, nil)
	velho, novo := &fakePeer{}, &fakePeer{}
	h.ConectarWorker(velho)
	h.ConectarWorker(novo)
	if velho.closed != FimSubstituido {
		t.Fatalf("velho: %q", velho.closed)
	}
	h.DesconectarWorker(velho) // a queda do velho chega depois: não pode derrubar o novo
	if !h.Status().Online {
		t.Fatal("o novo deveria continuar online")
	}
}

func TestVisitanteSaiComPerguntaPendenteCancelaNoWorker(t *testing.T) {
	h, _, _ := novoTeste(t, nil)
	w := &fakePeer{}
	h.ConectarWorker(w)
	h.Entrar("a", &fakePeer{}, "ip")
	h.Pergunta("a", "oi")
	w.take()
	h.Sair("a", "saiu")
	got := w.take()
	if len(got) != 1 || got[0].Type != TipoCancel || got[0].SessionID != "a" {
		t.Fatalf("worker recebeu %+v", got)
	}
}

func TestPrazos(t *testing.T) {
	h, st, r := novoTeste(t, nil)
	w := &fakePeer{}
	h.ConectarWorker(w)
	v := &fakePeer{}
	h.Entrar("a", v, "ip")
	h.Pergunta("a", "oi")
	v.take()
	w.take()

	// resposta não chegou em 60s
	r.passa(61 * time.Second)
	h.Tick()
	igual(t, tipos(v.take()), "error:timeout")
	igual(t, tipos(w.take()), "cancel")

	// 3 minutos parado → libera a vaga
	r.passa(3*time.Minute + time.Second)
	h.Tick()
	if v.closed != FimIdle {
		t.Fatalf("closed=%q", v.closed)
	}
	h.Wait()
	if st.fins["a"] != FimIdle {
		t.Fatalf("fim=%q", st.fins["a"])
	}
	h.Sair("a", "saiu") // a conexão caindo depois não muda o motivo
	h.Wait()
	if st.fins["a"] != FimIdle {
		t.Fatal("motivo foi sobrescrito")
	}
}

func TestDuracaoMaxima(t *testing.T) {
	h, _, r := novoTeste(t, nil)
	h.ConectarWorker(&fakePeer{})
	v := &fakePeer{}
	h.Entrar("a", v, "ip")
	for i := 0; i < 8; i++ { // conversa ativa, mas longa demais
		r.passa(2 * time.Minute)
		h.Pergunta("a", "oi")
		h.DoWorker(Msg{Type: TipoDone, SessionID: "a"})
		h.Tick()
	}
	if v.closed != FimDuracaoMax {
		t.Fatalf("closed=%q", v.closed)
	}
}

func TestEncerrarFechaTodos(t *testing.T) {
	h, _, _ := novoTeste(t, nil)
	w, v := &fakePeer{}, &fakePeer{}
	h.ConectarWorker(w)
	h.Entrar("a", v, "ip")
	h.Encerrar()
	if v.closed != FimShutdown || w.closed != FimShutdown {
		t.Fatalf("v=%q w=%q", v.closed, w.closed)
	}
	if s := h.Status(); s.Online || s.Ativos != 0 {
		t.Fatalf("status %+v", s)
	}
}
