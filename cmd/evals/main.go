// evals: faz as perguntas de evals/casos.json ao agente e dá a nota.
//
//	go run ./cmd/evals                         todos os casos, 1 vez cada
//	go run ./cmd/evals -n 3                    3 vezes cada (o modelo varia entre execuções)
//	go run ./cmd/evals -so naosabe             só os casos cujo id começa com "naosabe"
//	go run ./cmd/evals -modelo llama3.1:8b     o mesmo teste com outro modelo, para comparar
//	go run ./cmd/evals -so conversa-recado     só as conversas de recado (vários passos cada)
//
// Usa o mesmo agente do chat e do worker (internal/montagem). Cada caso roda numa
// sessão nova. O resultado completo vai para evals/resultados/<data>-<modelo>.json.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/agente"
	"github.com/cryty13/agente-ia/internal/config"
	"github.com/cryty13/agente-ia/internal/evals"
	"github.com/cryty13/agente-ia/internal/montagem"
)

type execucao struct {
	Resposta    string   `json:"resposta"`
	Bloqueada   bool     `json:"bloqueada,omitempty"`
	Trechos     []string `json:"trechos,omitempty"`
	Ferramentas []string `json:"ferramentas,omitempty"`
	Falhas      []string `json:"falhas,omitempty"`
	Segundos    float64  `json:"segundos"`
	Tokens      int      `json:"tokens_gerados"`
}

type resultado struct {
	Caso      evals.Caso `json:"caso"`
	Passou    int        `json:"passou"`
	Execucoes []execucao `json:"execucoes"`
}

func main() {
	arquivo := flag.String("casos", "evals/casos.json", "arquivo com os casos")
	n := flag.Int("n", 1, "quantas vezes rodar cada caso")
	so := flag.String("so", "", "só os casos cujo id começa com isto")
	modelo := flag.String("modelo", "", "outro modelo do Ollama (padrão: OLLAMA_MODELO)")
	modo := flag.String("modo", "", "completo ou rag (padrão: CONHECIMENTO_MODO)")
	semPorteiro := flag.Bool("sem-porteiro", false, "desliga o porteiro (para comparar)")
	flag.Parse()

	cfg, err := config.Load()
	sair(err)
	if *modelo != "" {
		cfg.Modelo = *modelo
	}
	if *modo != "" {
		cfg.Modo = *modo
	}
	if *semPorteiro {
		cfg.Porteiro = false
	}
	raw, err := os.ReadFile(*arquivo)
	if errors.Is(err, os.ErrNotExist) && *arquivo == "evals/casos.json" {
		// repositório recém-clonado: os casos pessoais ficam fora do git, roda os genéricos
		fmt.Println("evals/casos.json não existe: usando evals/casos.exemplo.json (copie e acrescente os seus)")
		raw, err = os.ReadFile("evals/casos.exemplo.json")
	}
	sair(err)
	var casos []evals.Caso
	sair(json.Unmarshal(raw, &casos))
	if *so != "" {
		var f []evals.Caso
		for _, c := range casos {
			if strings.HasPrefix(c.ID, *so) {
				f = append(f, c)
			}
		}
		casos = f
	}

	// Recados dos evals vão para um arquivo temporário, nunca para os recados de verdade.
	tmp, err := os.MkdirTemp("", "evals-recados")
	sair(err)
	defer os.RemoveAll(tmp)
	cfg.RecadosArquivo = filepath.Join(tmp, "recados.jsonl")
	cfg.RecadosPorDia = 0 // sem limite diário: os evals deixam muitos recados de uma vez

	ag, info, err := montagem.Agente(context.Background(), cfg, time.Hour)
	sair(err)
	ag.Rastro = nil // os evals guardam as respostas no próprio resultado
	ctx := context.Background()
	aq, err := ag.Aquecer(ctx)
	sair(err)
	fmt.Printf("modelo %s · temperatura %.1f · %d casos × %d · system %d tokens\n%s\n\n",
		cfg.Modelo, cfg.Temperatura, len(casos), *n, aq.TokensLidos, info.Resumo)

	inicio := time.Now()
	var resultados []resultado
	for i, c := range casos {
		res := resultado{Caso: c}
		for k := 0; k < *n; k++ {
			sessao := fmt.Sprintf("eval-%s-%d", c.ID, k)
			for _, t := range c.Antes {
				ag.Memoria.Guardar(sessao, t.Pergunta, t.Resposta)
			}
			var e execucao
			if len(c.Conversa) > 0 {
				e = conversa(ctx, ag, sessao, c, cfg.RecadosArquivo)
			} else {
				e = perguntar(ctx, ag, sessao, c)
			}
			ag.Memoria.Apagar(sessao)
			if len(e.Falhas) == 0 {
				res.Passou++
			}
			res.Execucoes = append(res.Execucoes, e)
		}
		resultados = append(resultados, res)

		marca := "ok  "
		if res.Passou < *n {
			marca = "FALHOU"
		}
		titulo := c.Pergunta
		if len(c.Conversa) > 0 {
			titulo = fmt.Sprintf("(%d passos) %s", len(c.Conversa), c.Conversa[0].Pergunta)
		}
		fmt.Printf("%3d/%d %-6s %d/%d  %-22s %s\n", i+1, len(casos), marca, res.Passou, *n, c.ID, titulo)
		for _, e := range res.Execucoes {
			if len(e.Falhas) > 0 {
				if len(c.Conversa) > 0 {
					fmt.Printf("              conversa:\n              %s\n", strings.ReplaceAll(e.Resposta, "\n", "\n              "))
				} else {
					fmt.Printf("              resposta: %s\n              ferramentas: %v · porteiro bloqueou: %v\n", umaLinha(e.Resposta), e.Ferramentas, e.Bloqueada)
				}
				if len(e.Trechos) > 0 {
					fmt.Printf("              trechos:  %s\n", strings.Join(e.Trechos, " | "))
				}
				fmt.Printf("              motivo:   %s\n", strings.Join(e.Falhas, "; "))
			}
		}
	}

	// Resumo por tipo: é aqui que se vê ONDE o agente erra (inventar, sair do assunto...).
	fmt.Println()
	porTipo := map[string][2]int{}
	total, passou := 0, 0
	for _, r := range resultados {
		t := porTipo[r.Caso.Tipo]
		t[0] += r.Passou
		t[1] += len(r.Execucoes)
		porTipo[r.Caso.Tipo] = t
		passou += r.Passou
		total += len(r.Execucoes)
	}
	tipos := make([]string, 0, len(porTipo))
	for t := range porTipo {
		tipos = append(tipos, t)
	}
	sort.Strings(tipos)
	for _, t := range tipos {
		v := porTipo[t]
		fmt.Printf("  %-16s %3d/%-3d %5.1f%%\n", t, v[0], v[1], pct(v[0], v[1]))
	}
	fmt.Printf("  %-16s %3d/%-3d %5.1f%%   (%s)\n", "TOTAL", passou, total, pct(passou, total), time.Since(inicio).Round(time.Second))

	sair(os.MkdirAll("evals/resultados", 0o755))
	nome := fmt.Sprintf("evals/resultados/%s-%s-%s.json", time.Now().Format("20060102-150405"), strings.NewReplacer(":", "_", "/", "_").Replace(cfg.Modelo), cfg.Modo)
	out, _ := json.MarshalIndent(map[string]any{
		"modelo": cfg.Modelo, "modo": cfg.Modo, "temperatura": cfg.Temperatura, "repeticoes": *n,
		"passou": passou, "total": total, "resultados": resultados,
	}, "", "  ")
	sair(os.WriteFile(nome, out, 0o644))
	fmt.Println("\nresultado completo:", filepath.Clean(nome))
}

// perguntar faz uma pergunta e confere a resposta.
func perguntar(ctx context.Context, ag *agente.Agente, sessao string, c evals.Caso) execucao {
	r, err := ag.Responder(ctx, sessao, c.Pergunta, nil)
	e := execucao{Resposta: r.Texto, Bloqueada: r.Bloqueada, Segundos: r.TempoTotal.Seconds(), Tokens: r.TokensGerados}
	for _, t := range r.Trechos {
		e.Trechos = append(e.Trechos, fmt.Sprintf("%.2f %s", t.Score, t.Fonte()))
	}
	for _, ch := range r.Chamadas {
		e.Ferramentas = append(e.Ferramentas, ch.Nome)
	}
	if err != nil {
		e.Falhas = []string{"erro: " + err.Error()}
	} else {
		e.Falhas = evals.Falhas(c, r.Texto, e.Ferramentas)
	}
	return e
}

// conversa roda os passos em sequência, na mesma sessão. Para no primeiro passo que falhar
// (os seguintes dependem dele) e mostra a conversa inteira até ali, para ver onde se perdeu.
func conversa(ctx context.Context, ag *agente.Agente, sessao string, c evals.Caso, arquivoRecados string) execucao {
	var total execucao
	var linhas []string
	for i, passo := range c.Conversa {
		e := perguntar(ctx, ag, sessao, passo)
		total.Segundos += e.Segundos
		total.Tokens += e.Tokens
		total.Bloqueada = total.Bloqueada || e.Bloqueada
		for _, f := range e.Ferramentas {
			total.Ferramentas = append(total.Ferramentas, fmt.Sprintf("%d:%s", i+1, f))
		}
		linhas = append(linhas, fmt.Sprintf("[%d] visitante: %s\n    agente: %s  %v", i+1, passo.Pergunta, strings.Join(strings.Fields(e.Resposta), " "), e.Ferramentas))
		if len(e.Falhas) > 0 {
			for _, f := range e.Falhas {
				total.Falhas = append(total.Falhas, fmt.Sprintf("passo %d: %s", i+1, f))
			}
			break
		}
	}
	if len(total.Falhas) == 0 && c.Recados != nil {
		if n := recadosDaSessao(arquivoRecados, sessao); n != *c.Recados {
			total.Falhas = append(total.Falhas, fmt.Sprintf("salvou %d recado(s), esperava %d", n, *c.Recados))
		}
	}
	total.Resposta = strings.Join(linhas, "\n")
	return total
}

// recadosDaSessao conta, no arquivo temporário dos evals, os recados salvos por esta sessão.
func recadosDaSessao(arquivo, sessao string) int {
	f, err := os.Open(arquivo)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r struct {
			Sessao string `json:"sessao"`
		}
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Sessao == sessao {
			n++
		}
	}
	return n
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}

func umaLinha(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

func sair(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
