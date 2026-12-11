package agente

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cryty13/agente-ia/internal/ferramentas"
	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/memoria"
)

// extratorFalso faz o papel do modelo: no pedido de extração, devolve o JSON combinado
// para a mensagem (ou um JSON vazio); em qualquer outro pedido, responde "resposta do agente".
type extratorFalso struct {
	json      map[string]string // mensagem → JSON
	principal int               // quantas vezes o modelo principal foi chamado
}

func (f *extratorFalso) Chat(_ context.Context, req llm.Requisicao, aoGerar func(string)) (llm.Resposta, error) {
	if req.Mensagens[0].Conteudo == promptExtrator {
		u := req.Mensagens[1].Conteudo
		msg := u[strings.Index(u, "MENSAGEM: ")+len("MENSAGEM: "):]
		if j, ok := f.json[msg]; ok {
			return llm.Resposta{Texto: j}, nil
		}
		return llm.Resposta{Texto: `{"nome": "", "email": "", "mensagem": "", "pergunta": false}`}, nil
	}
	f.principal++
	if aoGerar != nil {
		aoGerar("resposta do agente")
	}
	return llm.Resposta{Texto: "resposta do agente"}, nil
}

func novoComRecado(t *testing.T, f *extratorFalso) (*Agente, string) {
	t.Helper()
	arq := filepath.Join(t.TempDir(), "recados.jsonl")
	return &Agente{LLM: f, Memoria: memoria.Nova(4, time.Hour), Instrucoes: "sys",
		Recado: ferramentas.NovosRecados(arq, 0)}, arq
}

type passo struct {
	msg        string
	contem     string // a resposta precisa ter isto
	ferramenta string // chamada registrada ("" = nenhuma do recado)
}

func conversar(t *testing.T, a *Agente, sessao string, passos []passo) {
	t.Helper()
	for i, p := range passos {
		r, err := a.Responder(context.Background(), sessao, p.msg, nil)
		if err != nil {
			t.Fatalf("passo %d: %v", i+1, err)
		}
		if !strings.Contains(r.Texto, p.contem) {
			t.Fatalf("passo %d (%q): resposta %q não tem %q", i+1, p.msg, r.Texto, p.contem)
		}
		got := ""
		if len(r.Chamadas) > 0 {
			got = r.Chamadas[0].Nome
		}
		if got != p.ferramenta {
			t.Fatalf("passo %d (%q): ferramenta %q, queria %q", i+1, p.msg, got, p.ferramenta)
		}
	}
}

func recadosSalvos(t *testing.T, arq string) string {
	t.Helper()
	b, _ := os.ReadFile(arq)
	return string(b)
}

// O caso que travava em produção: os dados chegam aos poucos e a mensagem é curta.
func TestRecadoAosPoucosComoOWilson(t *testing.T) {
	f := &extratorFalso{json: map[string]string{
		"wilson, wilson@exemplo.com.br": `{"nome": "wilson", "email": "wilson@exemplo.com.br", "mensagem": "", "pergunta": false}`,
		// o extrator não achou a mensagem: o código usa o texto inteiro, porque só falta ela
	}}
	a, arq := novoComRecado(t, f)
	conversar(t, a, "w", []passo{
		{"como eu deixo um recado pra ele ?", "seu nome, seu e-mail e a mensagem", "deixar_recado"},
		{"wilson, wilson@exemplo.com.br", "a mensagem para o Willian", "deixar_recado"},
		{"gostaria de conversar com voce sobre uma oportunidade", "Posso enviar?", "deixar_recado"},
		{"sim", "Recado enviado", "confirmar_recado"},
	})
	if s := recadosSalvos(t, arq); !strings.Contains(s, `"nome":"wilson"`) || !strings.Contains(s, "sobre uma oportunidade") {
		t.Fatalf("salvo: %s", s)
	}
	if f.principal != 0 {
		t.Fatalf("o modelo principal não devia ser chamado no recado (%d vezes)", f.principal)
	}
}

// Pergunta no meio: o modelo principal responde e o rascunho continua; "antes de enviar"
// tem "enviar", mas pergunta não é confirmação.
func TestRecadoPerguntaNoMeioNaoEnvia(t *testing.T) {
	f := &extratorFalso{json: map[string]string{
		"Quero deixar um recado. Sou a Bia, bia@x.io, temos uma vaga": `{"nome": "Bia", "email": "bia@x.io", "mensagem": "temos uma vaga", "pergunta": false}`,
		"Antes de enviar: ele usa Go?":                                `{"nome": "", "email": "", "mensagem": "", "pergunta": true}`,
	}}
	a, arq := novoComRecado(t, f)
	conversar(t, a, "b", []passo{
		{"Quero deixar um recado. Sou a Bia, bia@x.io, temos uma vaga", "Posso enviar?", "deixar_recado"},
		{"Antes de enviar: ele usa Go?", "resposta do agente", ""},
		{"ok, pode mandar", "Recado enviado", "confirmar_recado"},
	})
	if f.principal != 1 || recadosSalvos(t, arq) == "" {
		t.Fatalf("principal=%d salvo=%q", f.principal, recadosSalvos(t, arq))
	}
}

func TestRecadoDesisteECorrige(t *testing.T) {
	f := &extratorFalso{json: map[string]string{
		"Recado: sou a Bia, bia@x, temos uma vaga": `{"nome": "Bia", "email": "bia@x", "mensagem": "temos uma vaga", "pergunta": false}`,
		"o certo é bia@x.io":                       `{"nome": "", "email": "bia@x.io", "mensagem": "", "pergunta": false}`,
	}}
	a, arq := novoComRecado(t, f)
	conversar(t, a, "c", []passo{
		{"Recado: sou a Bia, bia@x, temos uma vaga", "Esse e-mail não parece válido", "deixar_recado"},
		{"o certo é bia@x.io", "Posso enviar?", "deixar_recado"},
		{"Melhor não, cancela esse recado.", "cancelei", ""},
		{"sim", "resposta do agente", ""}, // sem rascunho, "sim" é uma mensagem comum
	})
	if s := recadosSalvos(t, arq); s != "" {
		t.Fatalf("não devia salvar: %s", s)
	}
}

func TestRecadoEmInglesEUmPorConversa(t *testing.T) {
	f := &extratorFalso{json: map[string]string{
		"I'm John, john@co.com. We have a Go role.": `{"nome": "John", "email": "john@co.com", "mensagem": "We have a Go role.", "pergunta": false}`,
	}}
	a, _ := novoComRecado(t, f)
	conversar(t, a, "j", []passo{
		{"I'd like to leave a message for him.", "your name, your email and the message", "deixar_recado"},
		{"I'm John, john@co.com. We have a Go role.", "Can I send it?", "deixar_recado"},
		{"Yes, send it.", "Message sent", "confirmar_recado"},
		{"I want to leave a message for him again", "already left a message", ""},
	})
}

func TestEmailInventadoPeloExtratorNaoEntra(t *testing.T) {
	f := &extratorFalso{json: map[string]string{
		"Quero deixar um recado, sou o Rui": `{"nome": "Rui", "email": "rui@inventado.com", "mensagem": "", "pergunta": false}`,
	}}
	a, _ := novoComRecado(t, f)
	conversar(t, a, "r", []passo{
		{"Quero deixar um recado, sou o Rui", "seu e-mail e a mensagem", "deixar_recado"},
	})
}

func TestGatilhosDoRecado(t *testing.T) {
	for _, s := range []string{"Quero deixar um recado", "como eu deixo um recado pra ele ?", "Posso deixar recados?", "I'd like to leave a message for him"} {
		if !QuerDeixarRecado(s) {
			t.Errorf("devia reconhecer %q", s)
		}
	}
	for _, s := range []string{"Ele já trabalhou com AWS?", "Qual o e-mail dele?", "mensagem de erro em Go"} {
		if QuerDeixarRecado(s) {
			t.Errorf("não devia reconhecer %q", s)
		}
	}
}
