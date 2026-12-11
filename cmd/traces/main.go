// traces: lê os traces gravados pelo worker e pelo chat (logs/traces-AAAA-MM-DD.jsonl).
//
//	go run ./cmd/traces                    as últimas 20 perguntas de hoje, uma por linha
//	go run ./cmd/traces -dia 2026-12-10    outro dia
//	go run ./cmd/traces -id 3fa9c2e1b7d0   tudo o que aconteceu numa pergunta
//	go run ./cmd/traces -sessao 224c5bb6   uma conversa inteira
//	go run ./cmd/traces -problemas         só erros, cancelamentos, perto do limite ou sem trecho bom
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/config"
	"github.com/cryty13/agente-ia/internal/trace"
)

func main() {
	cfg, err := config.Load()
	sair(err)
	dia := flag.String("dia", time.Now().Format("2006-01-02"), "dia no formato AAAA-MM-DD")
	id := flag.String("id", "", "mostra um trace inteiro")
	sessao := flag.String("sessao", "", "só esta sessão (o começo do id basta)")
	problemas := flag.Bool("problemas", false, "só os que deram problema")
	n := flag.Int("n", 20, "quantos mostrar")
	flag.Parse()

	arquivo := filepath.Join(cfg.TracesDir, "traces-"+*dia+".jsonl")
	ts, err := trace.Ler(arquivo)
	if errors.Is(err, os.ErrNotExist) {
		existentes, _ := filepath.Glob(filepath.Join(cfg.TracesDir, "traces-*.jsonl"))
		msg := fmt.Sprintf("nenhum trace em %s (%s ainda não existe).\n"+
			"Os traces são gravados quando o chat ou o worker respondem uma pergunta.\n"+
			"Rode go run ./cmd/chat (ou o worker), faça uma pergunta e tente de novo.", *dia, arquivo)
		if len(existentes) > 0 {
			msg += "\nDias com traces: " + strings.Join(existentes, ", ")
		}
		sair(errors.New(msg))
	}
	sair(err)

	if *id != "" {
		for _, t := range ts {
			if strings.HasPrefix(t.ID, *id) {
				detalhe(t, cfg.Janela)
				return
			}
		}
		sair(fmt.Errorf("trace %s não encontrado em %s", *id, *dia))
	}

	var lista []trace.Trace
	for _, t := range ts {
		if *sessao != "" && !strings.HasPrefix(t.Sessao, *sessao) {
			continue
		}
		if *problemas && len(motivos(t, cfg.Janela)) == 0 {
			continue
		}
		lista = append(lista, t)
	}
	if *sessao == "" && len(lista) > *n {
		lista = lista[len(lista)-*n:]
	}
	for _, t := range lista {
		ferr := []string{}
		for _, v := range t.Voltas {
			for _, c := range v.Chamadas {
				ferr = append(ferr, c.Nome)
			}
		}
		if t.Porteiro != nil && !t.Porteiro.Dentro {
			ferr = append(ferr, "["+t.Porteiro.Decisao+"]")
		}
		alerta := ""
		if m := motivos(t, cfg.Janela); len(m) > 0 {
			alerta = "  ⚠ " + strings.Join(m, ", ")
		}
		fmt.Printf("%s %s  sessão %-8.8s  %5.1fs  %d volta(s)  %-24s %s\n      → %s%s\n",
			t.Quando.Format("15:04:05"), t.ID, t.Sessao, float64(t.TotalMs)/1000, len(t.Voltas),
			strings.Join(ferr, ","), curto(t.Pergunta, 60), curto(t.Resposta, 100), alerta)
	}
	fmt.Printf("\n%d de %d perguntas em %s · detalhe: go run ./cmd/traces -dia %s -id <id>\n", len(lista), len(ts), *dia, *dia)
}

// motivos: o que vale olhar num trace.
func motivos(t trace.Trace, janela int) []string {
	var m []string
	if t.Erro != "" {
		m = append(m, "erro")
	}
	if t.Cancelada {
		m = append(m, "cancelada")
	}
	if t.AvisoRAG != "" {
		m = append(m, "rag falhou")
	}
	if len(t.Trechos) > 0 && t.Trechos[0].Score < 0.5 {
		m = append(m, fmt.Sprintf("melhor trecho fraco (%.2f)", t.Trechos[0].Score))
	}
	if janela > 0 && t.MaiorPedido > janela*8/10 {
		m = append(m, "perto do limite da janela")
	}
	if len(t.Voltas) > 4 {
		m = append(m, "bateu o limite de voltas")
	}
	return m
}

func detalhe(t trace.Trace, janela int) {
	fmt.Printf("trace %s · %s · sessão %s · %s (%s)\n", t.ID, t.Quando.Format("2006-01-02 15:04:05"), t.Sessao, t.Modelo, t.Modo)
	fmt.Printf("\nPERGUNTA: %s\n", t.Pergunta)
	if t.Ingles {
		fmt.Println("  (detectada como inglês: recebeu o lembrete \"Answer in English\")")
	}
	if p := t.Porteiro; p != nil {
		decisao := "DENTRO do assunto"
		switch {
		case p.Decisao == "privado":
			decisao = "PRIVADO: respondeu que é pessoal, sem chamar o modelo principal"
		case !p.Dentro:
			decisao = "FORA do assunto: respondeu a recusa pronta, sem chamar o modelo principal"
		}
		fmt.Printf("\nPORTEIRO: %s (%dms)\n", decisao, p.Ms)
		if p.Erro != "" {
			fmt.Println("  falhou e deixou passar:", p.Erro)
		}
	}
	if len(t.Trechos) > 0 || t.AvisoRAG != "" {
		fmt.Println("\nRAG:")
		for _, tr := range t.Trechos {
			fmt.Printf("  %.3f  %s\n", tr.Score, tr.Fonte)
		}
		if t.AvisoRAG != "" {
			fmt.Println("  falhou:", t.AvisoRAG)
		}
	}
	for _, v := range t.Voltas {
		fmt.Printf("\nVOLTA %d · leu %d (%d do cache) · gerou %d · %.1fs\n", v.N, v.TokensLidos, v.TokensCache, v.Gerados, float64(v.Ms)/1000)
		if v.Texto != "" {
			fmt.Printf("  texto: %s\n", curto(v.Texto, 300))
		}
		for _, c := range v.Chamadas {
			args, _ := json.Marshal(c.Args)
			fmt.Printf("  ferramenta %s %s (%dms)\n    → %s\n", c.Nome, args, c.Ms, curto(c.Resultado, 300))
		}
	}
	fmt.Printf("\nRESPOSTA: %s\n", t.Resposta)
	if t.Erro != "" {
		fmt.Println("ERRO:", t.Erro)
	}
	if t.Cancelada {
		fmt.Println("CANCELADA (o visitante saiu ou o tempo acabou)")
	}
	fmt.Printf("\ntotal %.1fs · leu %d tokens · gerou %d · maior pedido %d de %d da janela\n",
		float64(t.TotalMs)/1000, t.TokensLidos, t.TokensGerados, t.MaiorPedido, janela)
	if m := motivos(t, janela); len(m) > 0 {
		fmt.Println("atenção:", strings.Join(m, ", "))
	}
}

func curto(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func sair(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
