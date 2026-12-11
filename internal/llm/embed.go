package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// OllamaEmbed transforma textos em vetores (embeddings) com um modelo de embeddings
// do Ollama (nomic-embed-text). Textos com sentido parecido viram vetores próximos:
// é a base da busca do RAG (passo 8).
type OllamaEmbed struct {
	URL    string
	Modelo string
	HTTP   *http.Client
}

func NovoOllamaEmbed(url, modelo string) *OllamaEmbed {
	return &OllamaEmbed{URL: url, Modelo: modelo, HTTP: &http.Client{}}
}

// Vetorizar manda vários textos de uma vez (POST /api/embed) e devolve um vetor para cada.
func (o *OllamaEmbed) Vetorizar(ctx context.Context, textos []string) ([][]float32, error) {
	b, _ := json.Marshal(map[string]any{"model": o.Modelo, "input": textos})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL+"/api/embed", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings: ollama não respondeu: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	var r struct {
		Embeddings [][]float32 `json:"embeddings"`
		Error      string      `json:"error"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("embeddings: status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if r.Error != "" {
		return nil, fmt.Errorf("embeddings: %s", r.Error)
	}
	if len(r.Embeddings) != len(textos) {
		return nil, fmt.Errorf("embeddings: pedi %d vetores e vieram %d", len(textos), len(r.Embeddings))
	}
	return r.Embeddings, nil
}
