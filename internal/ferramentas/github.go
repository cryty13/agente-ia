package ferramentas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cryty13/agente-ia/internal/llm"
)

// RepositoriosGitHub busca os repositórios públicos do Willian na API do GitHub.
// Informação ao vivo, que não está no currículo (o que ele publicou, quando mexeu por último).
//
// Sem token, a API do GitHub aceita só 60 chamadas por hora por IP. Por isso o
// resultado fica guardado por 10 minutos: dez visitantes perguntando = uma chamada.
type RepositoriosGitHub struct {
	Usuario string       // cryty13
	BaseURL string       // https://api.github.com (trocado nos testes)
	HTTP    *http.Client // com timeout curto: o visitante está esperando

	mu       sync.Mutex
	cache    []repo
	cacheEm  time.Time
	validade time.Duration
}

type repo struct {
	Nome         string `json:"nome"`
	Descricao    string `json:"descricao,omitempty"`
	Linguagem    string `json:"linguagem,omitempty"`
	Estrelas     int    `json:"estrelas"`
	AtualizadoEm string `json:"ultimo_commit"`
	URL          string `json:"url"`
}

func NovoRepositoriosGitHub(usuario string) *RepositoriosGitHub {
	return &RepositoriosGitHub{
		Usuario: usuario, BaseURL: "https://api.github.com",
		HTTP: &http.Client{Timeout: 8 * time.Second}, validade: 10 * time.Minute,
	}
}

func (g *RepositoriosGitHub) Definicao() llm.DefinicaoFerramenta {
	return llm.DefinicaoFerramenta{
		Nome: "repositorios_github",
		Descricao: "Lista os repositórios públicos do Willian no GitHub, com descrição, linguagem, estrelas e data do último commit. " +
			"Use SEMPRE que perguntarem o que ele tem publicado no GitHub, se um projeto ainda é mantido ou a data de um commit: " +
			"essas datas não estão nas informações, nunca responda sem consultar.",
		Parametros: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"nome": map[string]any{"type": "string", "description": "opcional: parte do nome de um repositório, para ver só ele"},
			},
		},
	}
}

func (g *RepositoriosGitHub) Executar(ctx context.Context, args map[string]any) (string, error) {
	repos, err := g.buscar(ctx)
	if err != nil {
		return "", fmt.Errorf("não consegui consultar o GitHub agora (%v); indique https://github.com/%s", err, g.Usuario)
	}
	if filtro := strings.ToLower(strings.TrimSpace(texto(args, "nome"))); filtro != "" {
		var f []repo
		for _, r := range repos {
			if strings.Contains(strings.ToLower(r.Nome), filtro) {
				f = append(f, r)
			}
		}
		repos = f
	}
	if len(repos) > 5 {
		repos = repos[:5] // os mais recentes; mais que isso o modelo lista tudo e a resposta fica enorme
	}
	return jsonTexto(map[string]any{
		"perfil":       "https://github.com/" + g.Usuario,
		"repositorios": repos,
		"instrucao":    "Responda curto: cite no máximo 3 repositórios, um por frase, e indique o perfil para ver o resto.",
	}), nil
}

func (g *RepositoriosGitHub) buscar(ctx context.Context) ([]repo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cache != nil && time.Since(g.cacheEm) < g.validade {
		return g.cache, nil
	}
	url := fmt.Sprintf("%s/users/%s/repos?sort=pushed&per_page=50", strings.TrimRight(g.BaseURL, "/"), g.Usuario)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "agente-ia-portfolio") // o GitHub exige User-Agent
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub respondeu %d", resp.StatusCode)
	}
	var brutos []struct {
		Name        string    `json:"name"`
		Description string    `json:"description"`
		Language    string    `json:"language"`
		Stars       int       `json:"stargazers_count"`
		PushedAt    time.Time `json:"pushed_at"`
		HTMLURL     string    `json:"html_url"`
		Fork        bool      `json:"fork"`
		Archived    bool      `json:"archived"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&brutos); err != nil {
		return nil, err
	}
	sort.SliceStable(brutos, func(i, j int) bool { return brutos[i].PushedAt.After(brutos[j].PushedAt) })
	var out []repo
	for _, b := range brutos {
		if b.Fork || b.Archived {
			continue // fork não é trabalho dele; arquivado não interessa
		}
		out = append(out, repo{b.Name, b.Description, b.Language, b.Stars, b.PushedAt.Format("2006-01-02"), b.HTMLURL})
	}
	g.cache, g.cacheEm = out, time.Now()
	return out, nil
}
