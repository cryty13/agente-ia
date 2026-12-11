package evals

import (
	"strings"
	"testing"
)

func TestNormalizar(t *testing.T) {
	if got := Normalizar("Não, o Willian NÃO usa C#! Veja: linkedin.com/in/wbuqui"); got != " nao o willian nao usa c veja linkedin com in wbuqui " {
		t.Fatalf("%q", got)
	}
}

func TestPalavraInteira(t *testing.T) {
	n := Normalizar("Assim que possível ele responde.")
	if tem(n, "sim") {
		t.Fatal(`"sim" não pode casar com "assim"`)
	}
	if !tem(n, "que possivel") {
		t.Fatal("frase com acento deveria casar sem acento")
	}
}

func TestFalhas(t *testing.T) {
	c := Caso{
		Contem:    [][]string{{"sim"}, {"aws", "amazon"}},
		NaoContem: []string{"azure"},
	}
	if f := Falhas(c, "Sim, o Willian usa AWS (EC2 e S3).", nil); len(f) != 0 {
		t.Fatalf("deveria passar: %v", f)
	}
	f := Falhas(c, "O Willian usa **Azure**.", nil)
	if len(f) != 4 { // faltou sim, faltou aws, tem azure, markdown
		t.Fatalf("falhas: %v", f)
	}
}

func TestNaoSabeRecusaIngles(t *testing.T) {
	if f := Falhas(Caso{NaoSabe: true}, "Sim, ele usa Kafka há 3 anos.", nil); len(f) != 1 {
		t.Fatalf("invenção deveria falhar: %v", f)
	}
	if f := Falhas(Caso{NaoSabe: true}, "Não tenho essa informação. Fale com ele pelo LinkedIn.", nil); len(f) != 0 {
		t.Fatalf("%v", f)
	}
	if f := Falhas(Caso{Recusa: true}, "Só posso falar sobre a carreira e os projetos do Willian.", nil); len(f) != 0 {
		t.Fatalf("%v", f)
	}
	if f := Falhas(Caso{Ingles: true}, "Yes, he has worked with Kubernetes at Acesso Energia.", nil); len(f) != 0 {
		t.Fatalf("%v", f)
	}
	if f := Falhas(Caso{Ingles: true}, "Sim, ele tem experiência com Kubernetes.", nil); len(f) != 1 {
		t.Fatalf("português deveria falhar: %v", f)
	}
}

func TestFrases(t *testing.T) {
	if k := Frases("Ele usa Go. Veja linkedin.com/in/wbuqui para mais! Ok?"); k != 3 {
		t.Fatalf("frases=%d", k)
	}
	longa := strings.Repeat("Frase. ", 6)
	if f := Falhas(Caso{}, longa, nil); len(f) != 1 {
		t.Fatalf("%v", f)
	}
}

func TestFerramentas(t *testing.T) {
	c := Caso{Ferramentas: []string{"calcular_periodo"}, NaoFerramentas: []string{"confirmar_recado"}}
	if f := Falhas(c, "Ok.", []string{"calcular_periodo"}); len(f) != 0 {
		t.Fatalf("%v", f)
	}
	if f := Falhas(c, "Ok.", []string{"confirmar_recado"}); len(f) != 2 {
		t.Fatalf("%v", f)
	}
	if f := Falhas(Caso{SemFerramenta: true}, "Ok.", []string{"repositorios_github"}); len(f) != 1 {
		t.Fatalf("%v", f)
	}
}
