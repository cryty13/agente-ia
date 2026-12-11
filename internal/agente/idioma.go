package agente

import "strings"

// Quando uma regra falha muito num modelo pequeno, uma saída é tirar a decisão do
// modelo e passar para o código. Aqui o código detecta que a pergunta está em inglês
// e acrescenta um lembrete no fim da mensagem. O lembrete fica perto de onde o modelo
// vai começar a escrever (pesa mais que uma regra lá no começo do system) e não muda
// o system, então o cache continua valendo.
const lembreteIngles = "\n\n(Answer in English.)"

var (
	palavrasIngles = map[string]bool{
		"the": true, "does": true, "do": true, "did": true, "is": true, "are": true, "what": true, "where": true,
		"when": true, "how": true, "who": true, "which": true, "have": true, "has": true, "he": true, "his": true,
		"with": true, "work": true, "worked": true, "works": true, "experience": true, "can": true, "you": true,
		"your": true, "about": true, "any": true, "of": true, "in": true, "and": true, "or": true, "now": true,
	}
	palavrasPortugues = map[string]bool{
		"o": true, "a": true, "os": true, "as": true, "de": true, "da": true, "do": true, "que": true, "ele": true,
		"com": true, "em": true, "qual": true, "quais": true, "onde": true, "como": true, "tem": true, "já": true,
		"é": true, "trabalhou": true, "trabalha": true, "sabe": true, "não": true, "dele": true, "você": true,
	}
)

// PareceIngles diz se a pergunta está em inglês (contagem simples de palavras comuns).
func PareceIngles(pergunta string) bool {
	en, pt := 0, 0
	for _, p := range strings.FieldsFunc(strings.ToLower(pergunta), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && r != 'á' && r != 'é' && r != 'ã' && r != 'ç' && r != 'ê' && r != 'í' && r != 'ó' && r != 'õ' && r != 'ú'
	}) {
		if palavrasIngles[p] {
			en++
		}
		if palavrasPortugues[p] {
			pt++
		}
	}
	return en >= 2 && en > pt
}
