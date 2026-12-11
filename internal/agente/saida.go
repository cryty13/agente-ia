package agente

import (
	"strings"
	"unicode"
)

// LimparSaida é um guardrail no código: tira o que a regra 4 pede no prompt
// ("sem emojis e sem markdown"), mas que um modelo pequeno às vezes esquece.
//
// A regra no prompt é um pedido; esta função é uma garantia. Funciona pedaço a
// pedaço (streaming), por isso só remove caracteres soltos: emojis e asteriscos.
// O que depende de contexto (inventar fatos, sair do assunto) quem mede são os evals.
func LimparSaida(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '*' || r == '`':
			continue // **negrito**, *itálico* e ```blocos de código``` do markdown
		case r == 0xFE0F || r == 0x200D: // seletor de variação e "junção" usados em emojis
			continue
		case r >= 0x1F000 && r <= 0x1FAFF: // a maior parte dos emojis
			continue
		case r >= 0x2600 && r <= 0x27BF: // símbolos e dingbats (☀ ✅ ✨ ...)
			continue
		case unicode.Is(unicode.So, r) && r > 0x2000 && r != '©' && r != '®' && r != '°':
			continue // outros símbolos gráficos
		}
		b.WriteRune(r)
	}
	return b.String()
}
