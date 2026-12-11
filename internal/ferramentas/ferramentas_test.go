package ferramentas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cryty13/agente-ia/internal/llm"
)

func lerJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("não é JSON: %q", s)
	}
	return m
}

func TestCalcularPeriodo(t *testing.T) {
	c := CalcularPeriodo{Agora: func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) }}
	casos := []struct {
		ini, fim, texto string
		total           float64
	}{
		{"2017-09", "2019-07", "1 ano e 10 meses", 22},
		{"2021-07", "hoje", "5 anos e 5 meses", 65},
		{"2019-07", "2019-12", "5 meses", 5},
		{"2020-07", "2021-07", "1 ano", 12},
	}
	for _, k := range casos {
		res, err := c.Executar(context.Background(), map[string]any{"inicio": k.ini, "fim": k.fim})
		if err != nil {
			t.Fatal(err)
		}
		m := lerJSON(t, res)
		if m["texto"] != k.texto || m["total_meses"] != k.total {
			t.Errorf("%s→%s: %v", k.ini, k.fim, m)
		}
	}
	if _, err := c.Executar(context.Background(), map[string]any{"inicio": "julho de 2021", "fim": "hoje"}); err == nil {
		t.Error("formato errado deveria dar erro")
	}
	if _, err := c.Executar(context.Background(), map[string]any{"inicio": "2022-01", "fim": "2021-01"}); err == nil {
		t.Error("fim antes do início deveria dar erro")
	}
}

func TestRepositoriosGitHub(t *testing.T) {
	chamadas := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		if r.URL.Path != "/users/cryty13/repos" || r.Header.Get("User-Agent") == "" {
			t.Errorf("pedido: %s ua=%q", r.URL.Path, r.Header.Get("User-Agent"))
		}
		fmt.Fprint(w, `[
		 {"name":"apps-api","description":"API dos apps","language":"Go","stargazers_count":1,"pushed_at":"2026-12-10T10:00:00Z","html_url":"https://github.com/cryty13/apps-api"},
		 {"name":"echo-teacher","description":"Professor de inglês por voz","language":"Go","stargazers_count":7,"pushed_at":"2026-11-01T10:00:00Z","html_url":"https://github.com/cryty13/echo-teacher"},
		 {"name":"um-fork","fork":true,"pushed_at":"2026-12-09T10:00:00Z"}]`)
	}))
	defer srv.Close()
	g := NovoRepositoriosGitHub("cryty13")
	g.BaseURL = srv.URL

	res, err := g.Executar(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "echo-teacher") || strings.Contains(res, "um-fork") || !strings.Contains(res, `"ultimo_commit":"2026-11-01"`) {
		t.Fatalf("resultado: %s", res)
	}
	res, _ = g.Executar(context.Background(), map[string]any{"nome": "ECHO"})
	if strings.Contains(res, "apps-api") || !strings.Contains(res, "echo-teacher") {
		t.Fatalf("filtro: %s", res)
	}
	if chamadas != 1 {
		t.Fatalf("deveria usar o cache: %d chamadas ao GitHub", chamadas)
	}
}

func TestGitHubForaDoAr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer srv.Close()
	g := NovoRepositoriosGitHub("cryty13")
	g.BaseURL = srv.URL
	if _, err := g.Executar(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "github.com/cryty13") {
		t.Fatalf("erro deveria indicar o perfil: %v", err)
	}
}

func TestRecadoPrecisaDeConfirmacaoDoVisitante(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "recados", "recados.jsonl")
	r := NovosRecados(arq, 0)
	caixa := NovaCaixa(r.Ferramentas()...)
	exec := func(pergunta, nome string, args map[string]any) map[string]any {
		ctx := ComConversa(context.Background(), "ana", pergunta)
		return lerJSON(t, caixa.Executar(ctx, llm.ChamadaFerramenta{Nome: nome, Argumentos: args}))
	}
	dados := map[string]any{"nome": "Ana Souza", "email": "ana@empresa.com", "mensagem": "Temos uma vaga de Tech Lead Go."}

	// confirmar sem ter preparado
	if m := exec("sim", "confirmar_recado", nil); m["erro"] == nil {
		t.Fatal("sem recado preparado não pode confirmar")
	}
	// e-mail inválido
	if m := exec("ana@", "deixar_recado", map[string]any{"nome": "Ana", "email": "ana@", "mensagem": "Oi, tudo bem?"}); m["status"] != "faltam_dados" || !strings.Contains(fmt.Sprint(m["avisos"]), "e-mail") {
		t.Fatalf("e-mail inválido: %v", m)
	}
	if m := exec("sim", "confirmar_recado", nil); m["erro"] == nil {
		t.Fatal("rascunho sem e-mail não pode ser confirmado")
	}
	// prepara
	if m := exec("Ana Souza, ana@empresa.com, temos uma vaga", "deixar_recado", dados); m["status"] != "aguardando_confirmacao" {
		t.Fatalf("preparar: %v", m)
	}
	// o modelo tenta confirmar sem o visitante ter dito sim
	if m := exec("qual o salário da vaga dele?", "confirmar_recado", nil); m["erro"] == nil {
		t.Fatal("confirmou sem o visitante dizer sim")
	}
	if m := exec("não, espera", "confirmar_recado", nil); m["erro"] == nil {
		t.Fatal("'não' não é confirmação")
	}
	if _, err := os.Stat(arq); err == nil {
		t.Fatal("não deveria ter salvo nada ainda")
	}
	// visitante confirma
	if m := exec("Sim, pode enviar!", "confirmar_recado", nil); m["status"] != "enviado" {
		t.Fatalf("confirmar: %v", m)
	}
	salvo, _ := os.ReadFile(arq)
	if !strings.Contains(string(salvo), `"email":"ana@empresa.com"`) || !strings.Contains(string(salvo), `"sessao":"ana"`) {
		t.Fatalf("arquivo: %s", salvo)
	}
	// segundo recado na mesma conversa
	if m := exec("outro", "deixar_recado", dados); m["erro"] == nil {
		t.Fatal("só um recado por conversa")
	}
}

// O visitante dá os dados em mensagens separadas (e corrige um): o rascunho junta tudo.
func TestRecadoAosPoucos(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "recados.jsonl")
	caixa := NovaCaixa(NovosRecados(arq, 0).Ferramentas()...)
	deixar := func(args map[string]any) map[string]any {
		ctx := ComConversa(context.Background(), "wilson", "...")
		return lerJSON(t, caixa.Executar(ctx, llm.ChamadaFerramenta{Nome: "deixar_recado", Argumentos: args}))
	}
	falta := func(m map[string]any) string { return fmt.Sprint(m["falta"]) }

	m := deixar(map[string]any{"nome": "Wilson", "email": "wilson@exemplo.com.br"})
	if m["status"] != "faltam_dados" || falta(m) != "[mensagem]" {
		t.Fatalf("nome e e-mail: %v", m)
	}
	m = deixar(map[string]any{"mensagem": "gostaria de conversar sobre uma vaga de Go"})
	if m["status"] != "aguardando_confirmacao" || !strings.Contains(fmt.Sprint(m["resumo"]), "wilson@exemplo.com.br") {
		t.Fatalf("mensagem: %v", m)
	}
	// corrige o e-mail: o resto continua
	m = deixar(map[string]any{"email": "wilson@empresa.com"})
	if m["status"] != "aguardando_confirmacao" || !strings.Contains(fmt.Sprint(m["resumo"]), "wilson@empresa.com") ||
		!strings.Contains(fmt.Sprint(m["resumo"]), "vaga de Go") {
		t.Fatalf("correção: %v", m)
	}
	ctx := ComConversa(context.Background(), "wilson", "sim, pode enviar")
	if m := lerJSON(t, caixa.Executar(ctx, llm.ChamadaFerramenta{Nome: "confirmar_recado"})); m["status"] != "enviado" {
		t.Fatalf("confirmar: %v", m)
	}
	salvo, _ := os.ReadFile(arq)
	if !strings.Contains(string(salvo), `"email":"wilson@empresa.com"`) || !strings.Contains(string(salvo), `"nome":"Wilson"`) {
		t.Fatalf("arquivo: %s", salvo)
	}
}

func TestRecadoLimiteDiario(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "recados.jsonl")
	hoje := time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local)
	novo := func() *Caixa {
		r := NovosRecados(arq, 2)
		r.agora = func() time.Time { return hoje }
		return NovaCaixa(r.Ferramentas()...)
	}
	dados := map[string]any{"nome": "Ana Souza", "email": "ana@empresa.com", "mensagem": "Temos uma vaga de Tech Lead Go."}
	recado := func(caixa *Caixa, sessao string) map[string]any {
		ctx := ComConversa(context.Background(), sessao, "Ana Souza, ana@empresa.com, temos uma vaga")
		if m := lerJSON(t, caixa.Executar(ctx, llm.ChamadaFerramenta{Nome: "deixar_recado", Argumentos: dados})); m["erro"] != nil {
			return m
		}
		ctx = ComConversa(context.Background(), sessao, "sim, pode enviar")
		return lerJSON(t, caixa.Executar(ctx, llm.ChamadaFerramenta{Nome: "confirmar_recado"}))
	}

	caixa := novo()
	for _, s := range []string{"s1", "s2"} {
		if m := recado(caixa, s); m["status"] != "enviado" {
			t.Fatalf("%s: %v", s, m)
		}
	}
	if m := recado(caixa, "s3"); !strings.Contains(fmt.Sprint(m["erro"]), "limite") {
		t.Fatalf("terceiro recado do dia deveria ser recusado: %v", m)
	}
	// reiniciar o worker não zera o limite: ele conta o que já está no arquivo
	if m := recado(novo(), "s4"); !strings.Contains(fmt.Sprint(m["erro"]), "limite") {
		t.Fatalf("depois de reiniciar, deveria continuar no limite: %v", m)
	}
	// no dia seguinte, libera
	hoje = hoje.Add(24 * time.Hour)
	if m := recado(caixa, "s5"); m["status"] != "enviado" {
		t.Fatalf("dia seguinte: %v", m)
	}
}

func TestFerramentaInexistente(t *testing.T) {
	m := lerJSON(t, NovaCaixa().Executar(context.Background(), llm.ChamadaFerramenta{Nome: "apagar_tudo"}))
	if !strings.Contains(fmt.Sprint(m["erro"]), "não existe") {
		t.Fatalf("%v", m)
	}
}

func TestDefinicoesEmOrdem(t *testing.T) {
	c := NovaCaixa(append([]Ferramenta{CalcularPeriodo{}, NovoRepositoriosGitHub("x")}, NovosRecados("x", 0).Ferramentas()...)...)
	var nomes []string
	for _, d := range c.Definicoes() {
		nomes = append(nomes, d.Nome)
	}
	if strings.Join(nomes, ",") != "calcular_periodo,confirmar_recado,deixar_recado,repositorios_github" {
		t.Fatalf("%v", nomes)
	}
}
