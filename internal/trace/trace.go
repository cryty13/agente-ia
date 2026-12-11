// Package trace registra cada pergunta que o agente respondeu, passo a passo:
// que trechos o RAG trouxe, cada volta do loop, cada ferramenta (com argumentos,
// resultado e tempo), os tokens e a resposta final.
//
// É o que responde "por que o agente disse isso?" depois que já aconteceu.
// Um arquivo por dia em logs/traces-AAAA-MM-DD.jsonl, uma linha JSON por pergunta.
// Contém o que os visitantes escreveram (até e-mails de recado): fica só no Mac,
// fora do git, e os arquivos antigos são apagados (TRACES_DIAS).
package trace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Trace struct {
	ID       string    `json:"id"`
	Quando   time.Time `json:"quando"`
	Sessao   string    `json:"sessao"`
	Modelo   string    `json:"modelo"`
	Modo     string    `json:"modo"` // completo ou rag
	Pergunta string    `json:"pergunta"`
	Ingles   bool      `json:"ingles,omitempty"`

	Porteiro *Porteiro `json:"porteiro,omitempty"`  // a decisão de assunto, antes de responder
	Trechos  []Trecho  `json:"trechos,omitempty"`   // o que o RAG pôs no contexto (modo rag)
	AvisoRAG string    `json:"aviso_rag,omitempty"` // a busca falhou e a pergunta seguiu sem trechos
	Voltas   []Volta   `json:"voltas"`

	Resposta  string `json:"resposta"`
	Erro      string `json:"erro,omitempty"`
	Cancelada bool   `json:"cancelada,omitempty"`

	TokensLidos   int   `json:"tokens_lidos"`
	TokensGerados int   `json:"tokens_gerados"`
	MaiorPedido   int   `json:"maior_pedido"` // o que precisou caber na janela
	TotalMs       int64 `json:"total_ms"`
}

type Porteiro struct {
	Dentro  bool   `json:"dentro"`
	Decisao string `json:"decisao"` // dentro, fora ou privado
	Ms      int64  `json:"ms"`
	Erro    string `json:"erro,omitempty"` // falhou e deixou passar
}

type Trecho struct {
	Fonte string  `json:"fonte"` // arquivo · seção
	Score float64 `json:"score"`
}

// Volta é uma chamada ao modelo dentro do loop.
type Volta struct {
	N           int       `json:"n"`
	TokensLidos int       `json:"tokens_lidos"`
	TokensCache int       `json:"tokens_cache"`
	Gerados     int       `json:"tokens_gerados"`
	Ms          int64     `json:"ms"`
	Texto       string    `json:"texto,omitempty"`
	Chamadas    []Chamada `json:"chamadas,omitempty"`
}

type Chamada struct {
	Nome      string         `json:"nome"`
	Args      map[string]any `json:"args,omitempty"`
	Resultado string         `json:"resultado"`
	Ms        int64          `json:"ms"`
}

// Gravador recebe os traces prontos. O agente não sabe se vai para arquivo, banco ou lugar nenhum.
type Gravador interface {
	Gravar(Trace)
}

func NovoID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Arquivo grava em Dir/traces-AAAA-MM-DD.jsonl.
type Arquivo struct {
	Dir string
	mu  sync.Mutex
}

func (a *Arquivo) Gravar(t Trace) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(a.Dir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "trace:", err)
		return
	}
	nome := filepath.Join(a.Dir, "traces-"+t.Quando.Format("2006-01-02")+".jsonl")
	f, err := os.OpenFile(nome, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "trace:", err)
		return
	}
	defer f.Close()
	json.NewEncoder(f).Encode(t)
}

// Limpar apaga os arquivos de trace com mais de `dias` dias. Devolve quantos apagou.
func (a *Arquivo) Limpar(dias int, agora time.Time) int {
	arquivos, _ := filepath.Glob(filepath.Join(a.Dir, "traces-*.jsonl"))
	corte := agora.AddDate(0, 0, -dias)
	n := 0
	for _, arq := range arquivos {
		dia, err := time.Parse("2006-01-02", strings.TrimSuffix(strings.TrimPrefix(filepath.Base(arq), "traces-"), ".jsonl"))
		if err == nil && dia.Before(corte) && os.Remove(arq) == nil {
			n++
		}
	}
	return n
}

// Ler devolve os traces de um arquivo (para o cmd/traces).
func Ler(arquivo string) ([]Trace, error) {
	raw, err := os.ReadFile(arquivo)
	if err != nil {
		return nil, err
	}
	var out []Trace
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var t Trace
		if json.Unmarshal([]byte(l), &t) == nil {
			out = append(out, t)
		}
	}
	return out, nil
}
