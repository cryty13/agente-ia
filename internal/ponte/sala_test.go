package ponte

import "testing"

func TestSala(t *testing.T) {
	s := novaSala(2, 2)
	for _, id := range []string{"a", "b"} {
		if e, _ := s.entrar(id); e != entrouAtivo {
			t.Fatalf("%s deveria ganhar vaga", id)
		}
	}
	if e, pos := s.entrar("c"); e != entrouFila || pos != 1 {
		t.Fatalf("c: %v %d", e, pos)
	}
	if e, pos := s.entrar("d"); e != entrouFila || pos != 2 {
		t.Fatalf("d: %v %d", e, pos)
	}
	if e, _ := s.entrar("e"); e != salaLotada {
		t.Fatal("e deveria encontrar a sala lotada")
	}

	// alguém da fila desiste: ninguém é promovido, d vira o 1º
	prom, fila := s.sair("c")
	if len(prom) != 0 || len(fila) != 1 || fila[0] != "d" {
		t.Fatalf("prom=%v fila=%v", prom, fila)
	}
	// um ativo sai: d ganha a vaga
	prom, fila = s.sair("a")
	if len(prom) != 1 || prom[0] != "d" || len(fila) != 0 {
		t.Fatalf("prom=%v fila=%v", prom, fila)
	}
	if a, e := s.contagem(); a != 2 || e != 0 {
		t.Fatalf("ativos=%d espera=%d", a, e)
	}
	// sair com id desconhecido não quebra
	s.sair("ninguem")
}
