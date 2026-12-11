package memoria

import (
	"testing"
	"time"
)

func TestSessoesNaoSeMisturam(t *testing.T) {
	m := Nova(5, time.Hour)
	m.Guardar("ana", "Já usou AWS?", "Sim.")
	m.Guardar("bruno", "Usa Go?", "Uso.")

	a := m.Historico("ana")
	if len(a) != 2 || a[0].Conteudo != "Já usou AWS?" || a[1].Conteudo != "Sim." || a[0].Papel != "user" || a[1].Papel != "assistant" {
		t.Fatalf("ana: %+v", a)
	}
	if b := m.Historico("bruno"); len(b) != 2 || b[0].Conteudo != "Usa Go?" {
		t.Fatalf("bruno: %+v", b)
	}
	if c := m.Historico("carla"); c != nil {
		t.Fatalf("sessão nova deveria vir vazia: %+v", c)
	}
}

func TestLimiteCortaAsMaisAntigasAosPares(t *testing.T) {
	m := Nova(2, time.Hour)
	m.Guardar("a", "p1", "r1")
	m.Guardar("a", "p2", "r2")
	m.Guardar("a", "p3", "r3")
	h := m.Historico("a")
	if len(h) != 4 || h[0].Conteudo != "p2" || h[3].Conteudo != "r3" {
		t.Fatalf("histórico: %+v", h)
	}
}

func TestExpirarEApagar(t *testing.T) {
	agora := time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)
	m := Nova(5, 20*time.Minute)
	m.now = func() time.Time { return agora }

	m.Guardar("parada", "oi", "olá")
	agora = agora.Add(15 * time.Minute)
	m.Guardar("ativa", "oi", "olá")
	agora = agora.Add(10 * time.Minute) // "parada" está há 25 min sem uso; "ativa" há 10

	if n := m.Expirar(); n != 1 || m.Quantas() != 1 || m.Historico("parada") != nil {
		t.Fatalf("expirou %d, sobraram %d", n, m.Quantas())
	}
	m.Apagar("ativa")
	if m.Quantas() != 0 {
		t.Fatal("Apagar não apagou")
	}
}
