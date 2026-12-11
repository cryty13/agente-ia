package rag

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cryty13/agente-ia/internal/conhecimento"
)

// vetorizadorFalso: cada "assunto" é uma dimensão. Simples, mas imita o essencial:
// textos sobre o mesmo assunto ficam próximos, mesmo sem a mesma palavra.
type vetorizadorFalso struct{ chamadas, textos int }

var assuntos = [][]string{
	{"nuvem", "aws", "ec2", "s3", "amazon"},
	{"app", "aplicativo", "ios", "android", "pelada"},
	{"emprego", "trabalhou", "empresa", "cargo", "telecom"},
}

func (v *vetorizadorFalso) Vetorizar(_ context.Context, textos []string) ([][]float32, error) {
	v.chamadas++
	v.textos += len(textos)
	out := make([][]float32, len(textos))
	for i, t := range textos {
		vet := make([]float32, len(assuntos))
		t = strings.ToLower(t)
		for d, ws := range assuntos {
			for _, w := range ws {
				if strings.Contains(t, w) {
					vet[d]++
				}
			}
		}
		out[i] = vet
	}
	return out, nil
}

var base = []conhecimento.Trecho{
	{Arquivo: "habilidades.md", Titulo: "Nuvem", Texto: "Nuvem: AWS (EC2, S3)."},
	{Arquivo: "apps/gols.md", Titulo: "Gols", Texto: "App Gols para iOS e Android: pelada."},
	{Arquivo: "experiencia.md", Titulo: "BTB", Texto: "Trabalhou na empresa BTB Telecom, cargo .NET."},
	{Arquivo: "experiencia.md", Titulo: "IBM", Texto: "Trabalhou na empresa IBM, cargo Angular."},
}

func TestBuscarPorSignificado(t *testing.T) {
	ix, err := Novo(context.Background(), &vetorizadorFalso{}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := ix.Buscar(context.Background(), "Ele conhece a nuvem da Amazon?", 2)
	if len(r) != 2 || r[0].Titulo != "Nuvem" {
		t.Fatalf("resultado: %+v", r)
	}
}

func TestPalavraRaraDesempata(t *testing.T) {
	ix, _ := Novo(context.Background(), &vetorizadorFalso{}, base, "")
	// "empresa" deixa BTB e IBM com o mesmo cosseno; "BTB" decide
	r, _ := ix.Buscar(context.Background(), "Quanto tempo ele trabalhou na empresa BTB?", 1)
	if r[0].Titulo != "BTB" || r[0].Palavras == 0 {
		t.Fatalf("resultado: %+v", r)
	}
}

func TestCacheSoRecalculaOQueMudou(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "cache", "embeddings.json")
	v := &vetorizadorFalso{}
	Novo(context.Background(), v, base, arq)
	if v.textos != 4 {
		t.Fatalf("1ª vez: %d textos", v.textos)
	}
	v2 := &vetorizadorFalso{}
	novaBase := append(append([]conhecimento.Trecho{}, base...), conhecimento.Trecho{Arquivo: "x.md", Titulo: "Novo", Texto: "App novo."})
	Novo(context.Background(), v2, novaBase, arq)
	if v2.textos != 1 {
		t.Fatalf("2ª vez deveria vetorizar só o trecho novo, vetorizou %d", v2.textos)
	}
}
