package trace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGravarLerLimpar(t *testing.T) {
	dir := t.TempDir()
	a := &Arquivo{Dir: dir}
	hoje := time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	a.Gravar(Trace{ID: "1", Quando: hoje, Pergunta: "Usa Go?", Voltas: []Volta{{N: 1, Gerados: 10}}})
	a.Gravar(Trace{ID: "2", Quando: hoje, Pergunta: "E AWS?"})
	a.Gravar(Trace{ID: "velho", Quando: hoje.AddDate(0, 0, -40)})

	ts, err := Ler(filepath.Join(dir, "traces-2026-12-10.jsonl"))
	if err != nil || len(ts) != 2 || ts[0].Pergunta != "Usa Go?" || ts[0].Voltas[0].Gerados != 10 {
		t.Fatalf("lidos: %+v err=%v", ts, err)
	}
	if n := a.Limpar(30, hoje); n != 1 {
		t.Fatalf("apagou %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "traces-2026-12-10.jsonl")); err != nil {
		t.Fatal("apagou o de hoje")
	}
}
