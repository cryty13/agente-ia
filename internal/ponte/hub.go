package ponte

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Limites do chat. Os valores padrão estão em LimitesPadrao.
type Limites struct {
	MaxAtivos        int           // conversando ao mesmo tempo
	MaxEspera        int           // na fila
	MaxChars         int           // tamanho máximo de uma pergunta
	MaxPerguntas     int           // perguntas por conversa
	MaxConexoesPorIP int           // abas abertas pelo mesmo IP
	MaxResposta      int           // caracteres guardados de uma resposta (o visitante recebe tudo)
	Inatividade      time.Duration // sem conversar → libera a vaga
	DuracaoMax       time.Duration // tempo máximo de uma conversa
	TimeoutResposta  time.Duration // da pergunta até o "done"
}

func LimitesPadrao() Limites {
	return Limites{
		MaxAtivos:        10,
		MaxEspera:        50,
		MaxChars:         500,
		MaxPerguntas:     20,
		MaxConexoesPorIP: 3,
		MaxResposta:      20000,
		Inatividade:      3 * time.Minute,
		DuracaoMax:       15 * time.Minute,
		TimeoutResposta:  60 * time.Second,
	}
}

// sessao é um visitante conectado (conversando ou na fila).
type sessao struct {
	id       string
	p        peer
	ip       string // hash do IP
	admitida bool

	inicio          time.Time // quando ganhou a vaga
	ultimaAtividade time.Time
	perguntas       int

	pendente   bool // pergunta enviada ao worker, esperando o "done"
	perguntaEm time.Time
	resposta   strings.Builder
}

// Hub é o carteiro: guarda o worker, as sessões e a sala, e repassa as mensagens.
// É o mesmo Hub da apps-api (a ponte de produção), sem o banco: o Store aqui é opcional.
// Toda a lógica fica aqui e não conhece websocket (os handlers fazem essa parte).
// Uma trava (mu) protege tudo; Send nunca bloqueia, então dá para mandar com ela pega.
type Hub struct {
	mu      sync.Mutex
	lim     Limites
	store   Store
	log     *slog.Logger
	now     func() time.Time // trocado nos testes
	worker  peer
	sessoes map[string]*sessao
	porIP   map[string]int
	sala    *sala
	wg      sync.WaitGroup // gravações do Store em segundo plano
}

func NovoHub(lim Limites, store Store, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.Default()
	}
	return &Hub{
		lim:     lim,
		store:   store,
		log:     log,
		now:     time.Now,
		sessoes: map[string]*sessao{},
		porIP:   map[string]int{},
		sala:    novaSala(lim.MaxAtivos, lim.MaxEspera),
	}
}

// ---------- visitantes ----------

// Entrar coloca o visitante na conversa ou na fila. false = recusado (a conexão já foi fechada)
// e motivo diz por quê (busy ou limit), para o handler registrar.
func (h *Hub) Entrar(id string, p peer, ipHash string) (ok bool, motivo string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.lim.MaxConexoesPorIP > 0 && h.porIP[ipHash] >= h.lim.MaxConexoesPorIP {
		p.Send(Msg{Type: TipoError, Code: ErroLimite})
		p.Close(ErroLimite)
		return false, ErroLimite
	}
	e, pos := h.sala.entrar(id)
	if e == salaLotada {
		p.Send(Msg{Type: TipoBusy})
		p.Close(TipoBusy)
		return false, TipoBusy
	}

	now := h.now()
	s := &sessao{id: id, p: p, ip: ipHash, ultimaAtividade: now}
	h.sessoes[id] = s
	h.porIP[ipHash]++
	if e == entrouAtivo {
		h.admitirLocked(s, now)
	} else {
		p.Send(Msg{Type: TipoWaiting, Position: pos})
	}
	return true, ""
}

// Sair é chamado quando a conexão do visitante cai. Se a sessão já tinha saído
// (por exemplo, fechada por inatividade), não faz nada: vale o primeiro motivo.
func (h *Hub) Sair(id, motivo string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sairLocked(id, motivo)
}

// Pergunta valida e manda a pergunta ao worker.
func (h *Hub) Pergunta(id, texto string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessoes[id]
	if s == nil {
		return
	}
	texto = strings.TrimSpace(texto)
	erro := ""
	switch {
	case !s.admitida:
		erro = ErroNaoAdmitido
	case texto == "":
		erro = ErroVazia
	case utf8.RuneCountInString(texto) > h.lim.MaxChars:
		erro = ErroLonga
	case s.pendente:
		erro = ErroPendente
	case s.perguntas >= h.lim.MaxPerguntas:
		erro = ErroLimite
	}
	if erro != "" {
		s.p.Send(Msg{Type: TipoError, Code: erro})
		return
	}
	now := h.now()
	s.ultimaAtividade = now
	if h.worker == nil || !h.worker.Send(Msg{Type: TipoQuestion, SessionID: id, Text: texto}) {
		s.p.Send(Msg{Type: TipoOffline})
		return
	}
	s.perguntas++
	s.pendente = true
	s.perguntaEm = now
	s.resposta.Reset()
	s.p.Send(Msg{Type: TipoThinking})
	h.salvar(id, autorVisitante, texto, 0, "")
}

// ---------- worker ----------

// ConectarWorker registra o worker. Se já havia um, ele é fechado (replaced):
// normalmente é o mesmo PC reconectando depois de uma queda que a API ainda não tinha percebido.
func (h *Hub) ConectarWorker(p peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.worker != nil {
		h.worker.Close(FimSubstituido)
		h.falharPendentesLocked(ErroOffline)
	}
	h.worker = p
	p.Send(Msg{Type: TipoHello})
	h.avisarAtivosLocked(Msg{Type: TipoOnline})
	h.log.Info("worker conectado")
}

// DesconectarWorker: a conexão do worker caiu. Ignora se ele já tinha sido substituído.
func (h *Hub) DesconectarWorker(p peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.worker != p {
		return
	}
	h.worker = nil
	h.falharPendentesLocked(ErroOffline)
	h.avisarAtivosLocked(Msg{Type: TipoOffline})
	h.log.Info("worker desconectado")
}

// DoWorker recebe uma mensagem do worker e entrega ao visitante certo pelo session_id.
func (h *Hub) DoWorker(m Msg) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessoes[m.SessionID]
	if s == nil || !s.pendente {
		return // visitante saiu, resposta estourou o tempo ou mensagem fora de hora
	}
	now := h.now()
	s.ultimaAtividade = now
	switch m.Type {
	case TipoChunk:
		if s.resposta.Len() < h.lim.MaxResposta {
			s.resposta.WriteString(m.Text)
		}
		s.p.Send(Msg{Type: TipoChunk, Text: m.Text})
	case TipoDone:
		s.pendente = false
		s.p.Send(Msg{Type: TipoDone})
		h.salvar(s.id, autorAgente, s.resposta.String(), now.Sub(s.perguntaEm).Milliseconds(), "")
	case TipoError:
		s.pendente = false
		s.p.Send(Msg{Type: TipoError, Code: ErroWorker})
		h.salvar(s.id, autorAgente, s.resposta.String(), now.Sub(s.perguntaEm).Milliseconds(), ErroWorker)
	}
}

// ---------- tempo ----------

// Run chama Tick a cada 5 segundos até o ctx acabar.
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.Tick()
		}
	}
}

// Tick aplica os prazos: resposta que demorou demais, vaga parada e conversa longa demais.
func (h *Hub) Tick() {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	type saida struct{ id, motivo string }
	var sair []saida
	for _, s := range h.sessoes {
		if s.pendente && now.Sub(s.perguntaEm) > h.lim.TimeoutResposta {
			s.pendente = false
			s.p.Send(Msg{Type: TipoError, Code: ErroTimeout})
			if h.worker != nil {
				h.worker.Send(Msg{Type: TipoCancel, SessionID: s.id})
			}
			h.salvar(s.id, autorAgente, s.resposta.String(), now.Sub(s.perguntaEm).Milliseconds(), ErroTimeout)
			continue
		}
		if !s.admitida || s.pendente {
			continue // quem está na fila não perde a vez; quem espera resposta não é cortado
		}
		switch {
		case now.Sub(s.ultimaAtividade) > h.lim.Inatividade:
			sair = append(sair, saida{s.id, FimIdle})
		case now.Sub(s.inicio) > h.lim.DuracaoMax:
			sair = append(sair, saida{s.id, FimDuracaoMax})
		}
	}
	for _, x := range sair {
		h.sessoes[x.id].p.Close(x.motivo)
		h.sairLocked(x.id, x.motivo)
	}
}

// ---------- consulta e desligamento ----------

type Status struct {
	Online    bool `json:"online"`
	Ativos    int  `json:"ativos"`
	Espera    int  `json:"espera"`
	MaxAtivos int  `json:"max_ativos"`
}

func (h *Hub) Status() Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	a, e := h.sala.contagem()
	return Status{Online: h.worker != nil, Ativos: a, Espera: e, MaxAtivos: h.lim.MaxAtivos}
}

// Encerrar fecha todas as conexões (a ponte está desligando).
func (h *Hub) Encerrar() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, s := range h.sessoes {
		s.p.Close(FimShutdown)
		h.sairLocked(id, FimShutdown)
	}
	if h.worker != nil {
		h.worker.Close(FimShutdown)
		h.worker = nil
	}
}

// Wait espera as gravações do Store que ainda estão em andamento.
func (h *Hub) Wait() { h.wg.Wait() }

// ---------- internos (chamar com h.mu pego) ----------

func (h *Hub) admitirLocked(s *sessao, now time.Time) {
	s.admitida = true
	s.inicio = now
	s.ultimaAtividade = now
	s.p.Send(Msg{Type: TipoAdmitted})
	if h.worker == nil {
		s.p.Send(Msg{Type: TipoOffline})
	}
}

func (h *Hub) sairLocked(id, motivo string) {
	s := h.sessoes[id]
	if s == nil {
		return
	}
	delete(h.sessoes, id)
	if h.porIP[s.ip]--; h.porIP[s.ip] <= 0 {
		delete(h.porIP, s.ip)
	}
	if s.pendente && h.worker != nil {
		h.worker.Send(Msg{Type: TipoCancel, SessionID: id})
	}
	promovidos, fila := h.sala.sair(id)
	now := h.now()
	for _, pid := range promovidos {
		if ps := h.sessoes[pid]; ps != nil {
			h.admitirLocked(ps, now)
		}
	}
	for i, fid := range fila {
		if fs := h.sessoes[fid]; fs != nil {
			fs.p.Send(Msg{Type: TipoWaiting, Position: i + 1})
		}
	}
	h.async(func(ctx context.Context) error { return h.store.EncerrarConversa(ctx, id, motivo) })
}

func (h *Hub) falharPendentesLocked(code string) {
	now := h.now()
	for _, s := range h.sessoes {
		if s.pendente {
			s.pendente = false
			s.p.Send(Msg{Type: TipoError, Code: code})
			h.salvar(s.id, autorAgente, s.resposta.String(), now.Sub(s.perguntaEm).Milliseconds(), code)
		}
	}
}

func (h *Hub) avisarAtivosLocked(m Msg) {
	for _, s := range h.sessoes {
		if s.admitida {
			s.p.Send(m)
		}
	}
}

func (h *Hub) salvar(id, autor, texto string, durMs int64, erro string) {
	h.async(func(ctx context.Context) error {
		return h.store.SalvarMensagem(ctx, id, autor, texto, durMs, erro)
	})
}

// async grava no Store sem segurar o chat. Erro só vai para o log. Sem Store, não faz nada.
func (h *Hub) async(f func(ctx context.Context) error) {
	if h.store == nil {
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := f(ctx); err != nil {
			h.log.Error("ponte: gravar conversa", "err", err)
		}
	}()
}
