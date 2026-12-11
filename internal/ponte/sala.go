package ponte

// sala é a sala de espera: quem está conversando (ativos) e quem espera a vez (fila).
// Não tem lock nem conhece conexões: só decide vagas. O Hub chama com o lock dele já pego.

type entrada int

const (
	entrouAtivo entrada = iota // ganhou vaga
	entrouFila                 // foi para a fila
	salaLotada                 // ativos e fila cheios
)

type sala struct {
	maxAtivos int
	maxEspera int
	ativos    map[string]bool
	fila      []string // ordem de chegada
}

func novaSala(maxAtivos, maxEspera int) *sala {
	return &sala{maxAtivos: maxAtivos, maxEspera: maxEspera, ativos: map[string]bool{}}
}

// entrar devolve o que aconteceu e, se foi para a fila, a posição (1 = próximo).
func (s *sala) entrar(id string) (entrada, int) {
	switch {
	case len(s.ativos) < s.maxAtivos:
		s.ativos[id] = true
		return entrouAtivo, 0
	case len(s.fila) < s.maxEspera:
		s.fila = append(s.fila, id)
		return entrouFila, len(s.fila)
	default:
		return salaLotada, 0
	}
}

// sair tira o id (ativo ou da fila) e promove quem estiver esperando.
// Devolve quem ganhou vaga e a fila como ficou (posição = índice + 1),
// para o Hub avisar todo mundo.
func (s *sala) sair(id string) (promovidos []string, fila []string) {
	if s.ativos[id] {
		delete(s.ativos, id)
	} else {
		for i, f := range s.fila {
			if f == id {
				s.fila = append(s.fila[:i], s.fila[i+1:]...)
				break
			}
		}
	}
	for len(s.ativos) < s.maxAtivos && len(s.fila) > 0 {
		p := s.fila[0]
		s.fila = s.fila[1:]
		s.ativos[p] = true
		promovidos = append(promovidos, p)
	}
	return promovidos, append([]string(nil), s.fila...)
}

func (s *sala) contagem() (ativos, espera int) { return len(s.ativos), len(s.fila) }
