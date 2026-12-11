// Package ponte é uma ponte de TESTE entre o site e o worker, para rodar o projeto sem outra API.
//
// Em produção, a ponte é uma API sua, na internet (a deste projeto é a apps-api,
// github.com/cryty13/apps-api). Ela existe porque o worker roda num computador
// pessoal, sem IP fixo: o worker conecta PARA FORA na ponte, e o site também conecta nela.
//
// Este pacote é a mesma lógica da apps-api (fila, limites, timeouts, repasse por session_id),
// sem banco e sem o resto da API, e serve de implementação de referência do docs/protocolo.md.
// O worker não sabe a diferença: o contrato é o mesmo.
package ponte

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Ponte guarda a configuração e o Hub. Os guardrails de USO ficam aqui e no Hub:
// quem pode conectar (origem, token), quantos ao mesmo tempo, tamanho e quantidade de perguntas,
// e por quanto tempo. Os guardrails de CONTEÚDO (o que o agente responde) ficam no internal/agente.
type Ponte struct {
	WorkerToken    string   // AGENT_WORKER_TOKEN: o worker manda em "Authorization: Bearer ..."
	AllowedOrigins []string // sites que podem abrir o chat; aceita curinga: https://*.seusite.dev
	Store          Store    // opcional
	Limites        Limites
	Log            *slog.Logger

	hub         *Hub
	conexoesIP  *limitador
	pararTicker context.CancelFunc
}

// Register coloca as rotas no mux.
//
//	GET /api/v1/agent/status   HTTP: worker online? quantos conversando e na fila
//	GET /api/v1/agent/chat     websocket do visitante (confere o Origin)
//	GET /api/v1/agent/worker   websocket do worker (confere o token)
func (p *Ponte) Register(mux *http.ServeMux) {
	if p.Log == nil {
		p.Log = slog.Default()
	}
	if p.Limites.MaxAtivos == 0 {
		p.Limites = LimitesPadrao()
	}
	p.hub = NovoHub(p.Limites, p.Store, p.Log)
	p.conexoesIP = novoLimitador(30, 10*time.Minute) // novas conexões por IP
	ctx, cancel := context.WithCancel(context.Background())
	p.pararTicker = cancel
	go p.hub.Run(ctx)

	mux.HandleFunc("GET /api/v1/agent/status", p.status)
	mux.HandleFunc("GET /api/v1/agent/chat", p.chat)
	mux.HandleFunc("GET /api/v1/agent/worker", p.worker)
}

// Shutdown fecha as conexões avisando o motivo. Chamar antes do http.Server.Shutdown:
// o Shutdown do Go não espera nem fecha websockets.
func (p *Ponte) Shutdown() {
	p.pararTicker()
	p.hub.Encerrar()
	p.hub.Wait()
}

func (p *Ponte) status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if o := r.Header.Get("Origin"); o != "" && origemPermitida(o, p.AllowedOrigins) {
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Set("Vary", "Origin")
	}
	st := p.hub.Status()
	responderJSON(w, 200, map[string]any{
		"ok": true, "online": st.Online, "ativos": st.Ativos, "espera": st.Espera, "max_ativos": st.MaxAtivos,
	})
}

func (p *Ponte) chat(w http.ResponseWriter, r *http.Request) {
	origem := r.Header.Get("Origin")
	if origem == "" || !origemPermitida(origem, p.AllowedOrigins) {
		responderErro(w, 403, "origin", "Origem não permitida.")
		return
	}
	ip := ipDoCliente(r)
	if !p.conexoesIP.permite(ip) {
		responderErro(w, 429, "rate_limited", "Muitas conexões. Tente de novo em alguns minutos.")
		return
	}

	semPrazo(w)
	// A origem já foi conferida acima (com suporte a curinga), por isso a checagem da biblioteca fica desligada.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return // Accept já respondeu o erro HTTP
	}
	c.SetReadLimit(4096)
	vis := novoWSPeer(c)

	id := novoID()
	ipHash := hashIP(ip)
	if p.Store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := p.Store.IniciarConversa(ctx, id, ipHash, origem, r.UserAgent()); err != nil {
			p.Log.Error("ponte: iniciar conversa", "err", err)
		}
		cancel()
	}

	if ok, motivo := p.hub.Entrar(id, vis, ipHash); !ok {
		if p.Store != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			p.Store.EncerrarConversa(ctx, id, motivo)
			cancel()
		}
		return
	}
	defer p.hub.Sair(id, "saiu")

	for {
		var msg Msg
		if err := wsjson.Read(r.Context(), c, &msg); err != nil {
			vis.Close("")
			return
		}
		if msg.Type == TipoQuestion {
			p.hub.Pergunta(id, msg.Text)
		}
	}
}

func (p *Ponte) worker(w http.ResponseWriter, r *http.Request) {
	tok, temBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !temBearer || tok == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(p.WorkerToken)) != 1 {
		responderErro(w, 401, "unauthorized", "Token inválido.")
		return
	}

	semPrazo(w)
	// O worker não é navegador (não manda Origin): quem protege é o token.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c.SetReadLimit(64 << 10)
	wk := novoWSPeer(c)
	p.hub.ConectarWorker(wk)
	defer p.hub.DesconectarWorker(wk)

	for {
		var msg Msg
		if err := wsjson.Read(r.Context(), c, &msg); err != nil {
			wk.Close("")
			return
		}
		p.hub.DoWorker(msg)
	}
}

// ---------- utilidades HTTP (na apps-api ficam num pacote compartilhado) ----------

func responderJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func responderErro(w http.ResponseWriter, status int, code, msg string) {
	responderJSON(w, status, map[string]any{"ok": false, "code": code, "error": msg})
}

// origemPermitida aceita entradas exatas ou com curinga de subdomínio: https://*.seusite.dev
func origemPermitida(origem string, permitidas []string) bool {
	for _, a := range permitidas {
		if a == "*" || a == origem {
			return true
		}
		if i := strings.Index(a, "://*."); i > 0 {
			esquema, sufixo := a[:i+3], a[i+4:] // "https://", ".seusite.dev"
			if strings.HasPrefix(origem, esquema) && strings.HasSuffix(origem, sufixo) &&
				!strings.Contains(strings.TrimSuffix(strings.TrimPrefix(origem, esquema), sufixo), "/") {
				return true
			}
		}
	}
	return false
}

// ipDoCliente usa o endereço da conexão. A ponte de teste não fica atrás de proxy;
// atrás de um nginx, o IP real viria no header X-Real-IP (é o que a apps-api usa).
func ipDoCliente(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// hashIP: o Hub conta conexões por IP sem guardar o IP em si.
func hashIP(ip string) string {
	h := sha256.Sum256([]byte("ponte|" + ip))
	return hex.EncodeToString(h[:])[:24]
}

func novoID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// limitador: janela fixa simples por chave (IP), em memória.
type limitador struct {
	mu     sync.Mutex
	max    int
	janela time.Duration
	hits   map[string][]time.Time
}

func novoLimitador(max int, janela time.Duration) *limitador {
	return &limitador{max: max, janela: janela, hits: map[string][]time.Time{}}
}

func (l *limitador) permite(chave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := time.Now()
	corte := agora.Add(-l.janela)
	h := l.hits[chave][:0]
	for _, t := range l.hits[chave] {
		if t.After(corte) {
			h = append(h, t)
		}
	}
	if len(l.hits) > 10000 { // não deixa crescer sem limite
		l.hits = map[string][]time.Time{}
	}
	if len(h) >= l.max {
		l.hits[chave] = h
		return false
	}
	l.hits[chave] = append(h, agora)
	return true
}
