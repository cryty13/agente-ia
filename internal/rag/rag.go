// Package rag busca os trechos da base mais parecidos com a pergunta (passo 8).
//
// Em vez de pôr a base inteira no contexto, cada pergunta leva só os K trechos
// mais relevantes. Como a base é pequena (dezenas de trechos), o índice fica em
// memória e a busca compara a pergunta com todos: sem banco vetorial.
//
// A nota de cada trecho junta duas buscas (busca híbrida):
//   - por significado: cosseno entre os embeddings (acha "rescisão" para "cancelar")
//   - por palavra: termos raros da pergunta que aparecem no trecho (acha "BTB", "Kafka")
package rag

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/cryty13/agente-ia/internal/conhecimento"
)

// Vetorizador transforma textos em vetores (implementado por llm.OllamaEmbed).
type Vetorizador interface {
	Vetorizar(ctx context.Context, textos []string) ([][]float32, error)
}

// O nomic-embed-text foi treinado com estes prefixos: um para o que é guardado,
// outro para a pergunta. Sem eles a busca piora.
const (
	prefixoDocumento = "search_document: "
	prefixoConsulta  = "search_query: "
	pesoPalavra      = 0.15 // quanto a busca por palavra soma na nota
)

type Resultado struct {
	conhecimento.Trecho
	Score    float64 // nota final (cosseno + bônus de palavra)
	Cosseno  float64
	Palavras int // termos da pergunta encontrados no trecho
}

type Indice struct {
	vet     Vetorizador
	trechos []conhecimento.Trecho
	vetores [][]float32
	termos  []map[string]bool // palavras de cada trecho (para a busca por palavra)
}

// Novo vetoriza todos os trechos. Com cacheArquivo, vetores já calculados são
// reaproveitados (chave = hash do texto): só o que mudou na base é recalculado.
func Novo(ctx context.Context, vet Vetorizador, trechos []conhecimento.Trecho, cacheArquivo string) (*Indice, error) {
	cache := lerCache(cacheArquivo)
	ix := &Indice{vet: vet, trechos: trechos, vetores: make([][]float32, len(trechos))}

	var faltam []int
	var textos []string
	for i, t := range trechos {
		ix.termos = append(ix.termos, palavras(t.Texto))
		if v, ok := cache[chave(t.Texto)]; ok {
			ix.vetores[i] = v
			continue
		}
		faltam = append(faltam, i)
		textos = append(textos, prefixoDocumento+t.Texto)
	}
	if len(textos) > 0 {
		vs, err := vet.Vetorizar(ctx, textos)
		if err != nil {
			return nil, err
		}
		for k, i := range faltam {
			ix.vetores[i] = normalizar(vs[k])
			cache[chave(trechos[i].Texto)] = ix.vetores[i]
		}
		gravarCache(cacheArquivo, cache, trechos)
	}
	return ix, nil
}

func (ix *Indice) Tamanho() int { return len(ix.trechos) }

// Buscar devolve os k trechos com maior nota para a consulta, do melhor para o pior.
func (ix *Indice) Buscar(ctx context.Context, consulta string, k int) ([]Resultado, error) {
	vs, err := ix.vet.Vetorizar(ctx, []string{prefixoConsulta + consulta})
	if err != nil {
		return nil, err
	}
	q := normalizar(vs[0])
	termosQ := raros(palavras(consulta))

	res := make([]Resultado, len(ix.trechos))
	for i, t := range ix.trechos {
		cos := produto(q, ix.vetores[i])
		n := 0
		for w := range termosQ {
			if ix.termos[i][w] {
				n++
			}
		}
		bonus := 0.0
		if len(termosQ) > 0 {
			bonus = pesoPalavra * float64(n) / float64(len(termosQ))
		}
		res[i] = Resultado{Trecho: t, Score: cos + bonus, Cosseno: cos, Palavras: n}
	}
	sort.SliceStable(res, func(a, b int) bool { return res[a].Score > res[b].Score })
	if k > 0 && len(res) > k {
		res = res[:k]
	}
	return res, nil
}

// ---- vetores ----

func normalizar(v []float32) []float32 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	n := math.Sqrt(s)
	out := make([]float32, len(v))
	if n == 0 {
		return out
	}
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

// produto de vetores já normalizados = cosseno (1 = mesmo sentido, 0 = nada a ver).
func produto(a, b []float32) float64 {
	var s float64
	for i := range a {
		if i < len(b) {
			s += float64(a[i]) * float64(b[i])
		}
	}
	return s
}

// ---- palavras ----

var comuns = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`o a os as um uma de da do das dos e em no na nos nas que com por para pra
		ele ela dele dela ja ja tem teve foi era sao ser esta isso qual quais quanto quantos quando onde como
		quem se ou mais muito sobre ate seu sua willian the a an of in on is are does do did he his has have
		with what where when how who which and or to for at`) {
		comuns[w] = true
	}
}

var semAcento = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")

func palavras(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(semAcento.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		out[w] = true
	}
	return out
}

// raros: tira palavras comuns e muito curtas; sobra o que identifica o assunto ("btb", "kafka", "aws").
func raros(ws map[string]bool) map[string]bool {
	out := map[string]bool{}
	for w := range ws {
		if len(w) >= 2 && !comuns[w] {
			out[w] = true
		}
	}
	return out
}

// ---- cache em disco ----

func chave(texto string) string {
	h := sha256.Sum256([]byte(texto))
	return hex.EncodeToString(h[:16])
}

func lerCache(arquivo string) map[string][]float32 {
	c := map[string][]float32{}
	if arquivo == "" {
		return c
	}
	if raw, err := os.ReadFile(arquivo); err == nil {
		json.Unmarshal(raw, &c)
	}
	return c
}

// gravarCache guarda só os vetores dos trechos atuais (o que saiu da base sai do cache).
func gravarCache(arquivo string, c map[string][]float32, trechos []conhecimento.Trecho) {
	if arquivo == "" {
		return
	}
	atual := map[string][]float32{}
	for _, t := range trechos {
		if v, ok := c[chave(t.Texto)]; ok {
			atual[chave(t.Texto)] = v
		}
	}
	os.MkdirAll(filepath.Dir(arquivo), 0o755)
	raw, _ := json.Marshal(atual)
	if err := os.WriteFile(arquivo, raw, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "rag: cache:", err)
	}
}
