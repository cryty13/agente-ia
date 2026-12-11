// Package conhecimento lê a pasta conhecimento/: tudo o que o agente sabe sobre o Willian.
//
// Passo 5: o texto inteiro vai para o system (cabe na janela de contexto).
// Passo 8: os mesmos arquivos viram trechos buscados por embeddings (RAG).
package conhecimento

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Base struct {
	Texto      string            // tudo junto, pronto para o system (modo completo)
	Arquivos   []string          // quais arquivos entraram (caminho relativo), para o log
	PorArquivo map[string]string // o texto limpo de cada arquivo
	Trechos    []Trecho          // os pedaços que o RAG indexa (modo rag)
}

// Trecho é um pedaço da base: um arquivo inteiro ou uma seção "## " dele.
// Ex.: experiencia.md vira um trecho por empresa.
type Trecho struct {
	Arquivo string // experiencia.md
	Titulo  string // "Experiência profissional › BTB Telecom — Desenvolvedor .NET"
	Texto   string // o conteúdo, já com o título no começo (o modelo sabe de onde veio)
}

func (t Trecho) Fonte() string { return t.Arquivo + " · " + t.Titulo }

// TextoDe junta só os arquivos pedidos (os fixos do modo rag), na ordem dada.
func (b Base) TextoDe(arquivos ...string) string {
	var partes []string
	for _, a := range arquivos {
		if t := b.PorArquivo[a]; t != "" {
			partes = append(partes, t)
		}
	}
	return strings.Join(partes, "\n\n")
}

// comentarios são anotações para o Willian (<!-- ... -->): não vão para o modelo.
var comentarios = regexp.MustCompile(`(?s)<!--.*?-->`)

// Carregar lê todos os .md da pasta (e subpastas), em ordem alfabética para o
// resultado ser sempre igual (o cache do Ollama depende do começo não mudar).
func Carregar(dir string) (Base, error) {
	var caminhos []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".md") {
			caminhos = append(caminhos, p)
		}
		return nil
	})
	if err != nil {
		return Base{}, fmt.Errorf("conhecimento: %w", err)
	}
	sort.Strings(caminhos)

	b := Base{PorArquivo: map[string]string{}}
	var partes []string
	for _, p := range caminhos {
		raw, err := os.ReadFile(p)
		if err != nil {
			return Base{}, fmt.Errorf("conhecimento: %w", err)
		}
		texto := limpar(string(raw))
		if texto == "" {
			continue // arquivo só com anotações
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		b.Arquivos = append(b.Arquivos, rel)
		b.PorArquivo[rel] = texto
		b.Trechos = append(b.Trechos, separar(rel, texto)...)
		partes = append(partes, texto)
	}
	if len(partes) == 0 {
		return Base{}, fmt.Errorf("conhecimento: nenhum .md com conteúdo em %s", dir)
	}
	b.Texto = strings.Join(partes, "\n\n")
	return b, nil
}

// limpar tira os comentários e as linhas em branco repetidas.
func limpar(s string) string {
	s = comentarios.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out []string
	vazia := false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, " \t")
		if l == "" {
			if vazia {
				continue
			}
			vazia = true
		} else {
			vazia = false
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// separar quebra um arquivo nas seções "## ". Sem seções, o arquivo inteiro é um trecho.
// O título do arquivo ("# ...") vai junto em cada seção, para o trecho fazer sentido sozinho.
func separar(arquivo, texto string) []Trecho {
	linhas := strings.Split(texto, "\n")
	tituloArquivo := strings.TrimSuffix(arquivo, ".md")
	if len(linhas) > 0 && strings.HasPrefix(linhas[0], "# ") {
		tituloArquivo = strings.TrimSpace(strings.TrimPrefix(linhas[0], "# "))
		linhas = linhas[1:]
	}

	type secao struct {
		titulo string
		linhas []string
	}
	var secoes []secao
	atual := secao{titulo: ""}
	for _, l := range linhas {
		if strings.HasPrefix(l, "## ") {
			if strings.TrimSpace(strings.Join(atual.linhas, "")) != "" || atual.titulo != "" {
				secoes = append(secoes, atual)
			}
			atual = secao{titulo: strings.TrimSpace(strings.TrimPrefix(l, "## "))}
			continue
		}
		atual.linhas = append(atual.linhas, l)
	}
	secoes = append(secoes, atual)

	var out []Trecho
	for _, s := range secoes {
		corpo := strings.TrimSpace(strings.Join(s.linhas, "\n"))
		if corpo == "" {
			continue
		}
		titulo := tituloArquivo
		if s.titulo != "" {
			titulo += " › " + s.titulo
		}
		out = append(out, Trecho{Arquivo: arquivo, Titulo: titulo, Texto: titulo + "\n" + corpo})
	}
	return out
}
