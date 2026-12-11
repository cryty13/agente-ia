package ponte

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	intervaloPing = 30 * time.Second // mantém a conexão viva no nginx e descobre quem caiu
	prazoEscrita  = 10 * time.Second
	tamanhoFila   = 64 // mensagens esperando para sair; passou disso, a conexão está lenta demais
)

// wsPeer liga uma conexão websocket à interface peer do Hub.
//
// Um websocket não aceita duas escritas ao mesmo tempo. Por isso só a goroutine
// escritor() escreve: todo o resto põe a mensagem no canal out e segue a vida.
type wsPeer struct {
	c    *websocket.Conn
	out  chan Msg
	quit chan struct{}
	once sync.Once
	code string // motivo do fechamento (lido pelo escritor depois de quit fechar)
}

func novoWSPeer(c *websocket.Conn) *wsPeer {
	p := &wsPeer{c: c, out: make(chan Msg, tamanhoFila), quit: make(chan struct{})}
	go p.escritor()
	return p
}

func (p *wsPeer) Send(m Msg) bool {
	select {
	case <-p.quit:
		return false
	default:
	}
	select {
	case p.out <- m:
		return true
	default: // fila cheia: quem está do outro lado não está lendo
		p.Close(FimLento)
		return false
	}
}

func (p *wsPeer) Close(code string) {
	p.once.Do(func() {
		p.code = code
		close(p.quit)
	})
}

func (p *wsPeer) escritor() {
	ping := time.NewTicker(intervaloPing)
	defer ping.Stop()
	for {
		select {
		case m := <-p.out:
			if p.escrever(m) != nil {
				p.Close("")
				p.c.CloseNow()
				return
			}
		case <-ping.C:
			ctx, cancel := context.WithTimeout(context.Background(), prazoEscrita)
			err := p.c.Ping(ctx) // a resposta (pong) é lida pelo loop de leitura do handler
			cancel()
			if err != nil {
				p.Close("")
				p.c.CloseNow()
				return
			}
		case <-p.quit:
			// entrega o que ainda estava na fila, avisa o motivo e fecha educadamente
			for {
				select {
				case m := <-p.out:
					if p.escrever(m) != nil {
						p.c.CloseNow()
						return
					}
					continue
				default:
				}
				break
			}
			if p.code != "" {
				p.escrever(Msg{Type: TipoClosed, Code: p.code})
			}
			p.c.Close(websocket.StatusNormalClosure, "")
			return
		}
	}
}

func (p *wsPeer) escrever(m Msg) error {
	ctx, cancel := context.WithTimeout(context.Background(), prazoEscrita)
	defer cancel()
	return wsjson.Write(ctx, p.c, m)
}

// semPrazo tira os prazos de leitura/escrita que o http.Server (ReadTimeout e WriteTimeout,
// ver cmd/ponte-teste) coloca na conexão. Sem isso, todo websocket cairia
// depois desses tempos, mesmo com a conversa acontecendo.
func semPrazo(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Time{})
	rc.SetWriteDeadline(time.Time{})
}
