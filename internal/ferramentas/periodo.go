package ferramentas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/llm"
)

// CalcularPeriodo faz a conta de tempo entre dois meses. Modelo pequeno erra conta
// de datas; código não. Por isso a conta sai do modelo e vem para cá.
type CalcularPeriodo struct {
	Agora func() time.Time // trocado nos testes
}

func (CalcularPeriodo) Definicao() llm.DefinicaoFerramenta {
	return llm.DefinicaoFerramenta{
		Nome: "calcular_periodo",
		Descricao: "Calcula quanto tempo passou entre dois meses (anos e meses). Use SEMPRE que a pergunta envolver " +
			"tempo de experiência, duração de um trabalho ou há quanto tempo algo acontece. Não faça a conta de cabeça.",
		Parametros: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"inicio": map[string]any{"type": "string", "description": "mês de início no formato AAAA-MM, ex.: 2021-07"},
				"fim":    map[string]any{"type": "string", "description": "mês de fim no formato AAAA-MM, ou \"hoje\" se ainda está acontecendo"},
			},
			"required": []string{"inicio", "fim"},
		},
	}
}

func (c CalcularPeriodo) Executar(_ context.Context, args map[string]any) (string, error) {
	agora := time.Now
	if c.Agora != nil {
		agora = c.Agora
	}
	ini, err := mes(texto(args, "inicio"), agora)
	if err != nil {
		return "", fmt.Errorf("inicio: %w", err)
	}
	fim, err := mes(texto(args, "fim"), agora)
	if err != nil {
		return "", fmt.Errorf("fim: %w", err)
	}
	total := (fim.Year()-ini.Year())*12 + int(fim.Month()-ini.Month())
	if total < 0 {
		return "", fmt.Errorf("o fim (%s) vem antes do início (%s)", fim.Format("2006-01"), ini.Format("2006-01"))
	}
	return jsonTexto(map[string]any{
		"inicio": ini.Format("2006-01"), "fim": fim.Format("2006-01"),
		"anos": total / 12, "meses": total % 12, "total_meses": total,
		"texto": descrever(total/12, total%12),
	}), nil
}

func mes(s string, agora func() time.Time) (time.Time, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	switch s {
	case "hoje", "atual", "agora", "now", "today", "":
		n := agora()
		return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC), nil
	}
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return t, fmt.Errorf("use o formato AAAA-MM (recebi %q)", s)
	}
	return t, nil
}

func descrever(anos, meses int) string {
	parte := func(n int, um, varios string) string {
		if n == 1 {
			return "1 " + um
		}
		return fmt.Sprintf("%d %s", n, varios)
	}
	switch {
	case anos == 0:
		return parte(meses, "mês", "meses")
	case meses == 0:
		return parte(anos, "ano", "anos")
	default:
		return parte(anos, "ano", "anos") + " e " + parte(meses, "mês", "meses")
	}
}
