// Package memoria guarda o histórico de cada conversa, separado por session_id.
//
// O modelo não lembra de nada: quem lembra é esta memória, que o agente usa para
// montar a lista de mensagens a cada pergunta.
package memoria

import (
	"context"
	"sync"
	"time"

	"github.com/cryty13/agente-ia/internal/llm"
)

// troca é uma pergunta com a sua resposta. Guardamos aos pares para que o corte
// por tamanho nunca deixe uma pergunta sem resposta (o modelo se confunde com isso).
type troca struct {
	pergunta, resposta string
}

type conversa struct {
	trocas    []troca
	ultimoUso time.Time
}

type Memoria struct {
	mu        sync.Mutex // várias perguntas (goroutines) mexem aqui ao mesmo tempo
	maxTrocas int
	validade  time.Duration
	now       func() time.Time // trocado nos testes
	conversas map[string]*conversa
}

// Nova cria a memória. maxTrocas: quantas perguntas e respostas recentes ficam
// (as mais antigas saem). validade: conversa parada por mais tempo que isso é apagada.
func Nova(maxTrocas int, validade time.Duration) *Memoria {
	return &Memoria{maxTrocas: maxTrocas, validade: validade, now: time.Now, conversas: map[string]*conversa{}}
}

// Historico devolve as trocas da sessão como mensagens user/assistant, em ordem.
// Não inclui o system: quem monta a conversa completa é o agente.
func (m *Memoria) Historico(id string) []llm.Mensagem {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conversas[id]
	if c == nil {
		return nil
	}
	c.ultimoUso = m.now()
	out := make([]llm.Mensagem, 0, len(c.trocas)*2)
	for _, t := range c.trocas {
		out = append(out,
			llm.Mensagem{Papel: llm.PapelUser, Conteudo: t.pergunta},
			llm.Mensagem{Papel: llm.PapelAssistant, Conteudo: t.resposta},
		)
	}
	return out
}

// Guardar adiciona uma troca e corta as mais antigas se passar do limite.
func (m *Memoria) Guardar(id, pergunta, resposta string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conversas[id]
	if c == nil {
		c = &conversa{}
		m.conversas[id] = c
	}
	c.trocas = append(c.trocas, troca{pergunta, resposta})
	if len(c.trocas) > m.maxTrocas {
		c.trocas = append([]troca(nil), c.trocas[len(c.trocas)-m.maxTrocas:]...)
	}
	c.ultimoUso = m.now()
}

// Apagar esquece a sessão.
func (m *Memoria) Apagar(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.conversas, id)
}

// Expirar apaga as conversas paradas há mais que a validade e diz quantas apagou.
// É a garantia contra conversas "mortas": a ponte não avisa o worker quando um
// visitante sai sem pergunta pendente, então sem isto a memória só cresceria.
func (m *Memoria) Expirar() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	corte := m.now().Add(-m.validade)
	n := 0
	for id, c := range m.conversas {
		if c.ultimoUso.Before(corte) {
			delete(m.conversas, id)
			n++
		}
	}
	return n
}

// Quantas conversas estão na memória agora.
func (m *Memoria) Quantas() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.conversas)
}

// RodarLimpeza chama Expirar de tempos em tempos até o ctx acabar.
func (m *Memoria) RodarLimpeza(ctx context.Context, intervalo time.Duration) {
	t := time.NewTicker(intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.Expirar()
		}
	}
}
