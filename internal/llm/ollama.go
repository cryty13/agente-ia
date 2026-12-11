package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Ollama implementa LLM chamando a API HTTP do Ollama (POST /api/chat) com streaming.
type Ollama struct {
	URL       string // ex.: http://localhost:11434
	Modelo    string // ex.: qwen3:4b-instruct
	KeepAlive string // ex.: 30m
	// JanelaTokens é o tamanho da janela de contexto (num_ctx): tudo (system + histórico +
	// resposta) precisa caber. O padrão do Ollama é 4096; passou disso, ele corta o
	// COMEÇO da conversa sem avisar, justamente onde fica o conhecimento.
	JanelaTokens int
	HTTP         *http.Client
}

// Garante, na compilação, que *Ollama cumpre a interface LLM.
var _ LLM = (*Ollama)(nil)

func NovoOllama(url, modelo, keepAlive string, janelaTokens int) *Ollama {
	// Sem Timeout no client: uma resposta em streaming pode demorar.
	// Quem limita o tempo é o ctx de cada chamada.
	return &Ollama{URL: url, Modelo: modelo, KeepAlive: keepAlive, JanelaTokens: janelaTokens, HTTP: &http.Client{}}
}

// ---- formato da API do Ollama (só este arquivo conhece) ----

type ollamaMsg struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
	ToolName  string           `json:"tool_name,omitempty"`
}

type ollamaToolCall struct {
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"function"`
}

type ollamaTool struct {
	Type     string `json:"type"` // sempre "function"
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type ollamaReq struct {
	Model     string         `json:"model"`
	Messages  []ollamaMsg    `json:"messages"`
	Tools     []ollamaTool   `json:"tools,omitempty"`
	Stream    bool           `json:"stream"`
	KeepAlive string         `json:"keep_alive,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
}

// Cada linha do streaming tem este formato. Só a última (done=true) traz os números.
type ollamaLinha struct {
	Message               ollamaMsg `json:"message"`
	Done                  bool      `json:"done"`
	Error                 string    `json:"error"`
	PromptEvalCount       int       `json:"prompt_eval_count"`
	PromptEvalCachedCount int       `json:"prompt_eval_cached_count"`
	EvalCount             int       `json:"eval_count"`
	LoadDuration          int64     `json:"load_duration"` // nanossegundos
	PromptEvalDuration    int64     `json:"prompt_eval_duration"`
	EvalDuration          int64     `json:"eval_duration"`
	TotalDuration         int64     `json:"total_duration"`
}

func (o *Ollama) Chat(ctx context.Context, req Requisicao, aoGerar func(string)) (Resposta, error) {
	corpo := ollamaReq{
		Model:     o.Modelo,
		Stream:    true,
		KeepAlive: o.KeepAlive,
		Options:   map[string]any{"temperature": req.Temperatura},
	}
	if o.JanelaTokens > 0 {
		corpo.Options["num_ctx"] = o.JanelaTokens
	}
	if req.MaxTokens > 0 {
		corpo.Options["num_predict"] = req.MaxTokens
	}
	for _, m := range req.Mensagens {
		om := ollamaMsg{Role: m.Papel, Content: m.Conteudo, ToolName: m.NomeFerramenta}
		for _, c := range m.Chamadas {
			var tc ollamaToolCall
			tc.Function.Name, tc.Function.Arguments = c.Nome, c.Argumentos
			om.ToolCalls = append(om.ToolCalls, tc)
		}
		corpo.Messages = append(corpo.Messages, om)
	}
	for _, f := range req.Ferramentas {
		t := ollamaTool{Type: "function"}
		t.Function.Name, t.Function.Description, t.Function.Parameters = f.Nome, f.Descricao, f.Parametros
		corpo.Tools = append(corpo.Tools, t)
	}
	b, err := json.Marshal(corpo)
	if err != nil {
		return Resposta{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL+"/api/chat", bytes.NewReader(b))
	if err != nil {
		return Resposta{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := o.HTTP.Do(httpReq)
	if err != nil {
		return Resposta{}, fmt.Errorf("ollama não respondeu (ele está rodando em %s?): %w", o.URL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Erros vêm como {"error": "..."}, por exemplo modelo não encontrado (404).
		var e struct {
			Error string `json:"error"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return Resposta{}, fmt.Errorf("ollama: %s", e.Error)
		}
		return Resposta{}, fmt.Errorf("ollama: status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	// NDJSON: um JSON por linha, chegando enquanto o modelo gera.
	var texto strings.Builder
	var chamadas []ChamadaFerramenta
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		linha := bytes.TrimSpace(sc.Bytes())
		if len(linha) == 0 {
			continue
		}
		var l ollamaLinha
		if err := json.Unmarshal(linha, &l); err != nil {
			return Resposta{Texto: texto.String()}, fmt.Errorf("ollama: linha inválida: %w", err)
		}
		if l.Error != "" {
			return Resposta{Texto: texto.String()}, fmt.Errorf("ollama: %s", l.Error)
		}
		if p := l.Message.Content; p != "" {
			texto.WriteString(p)
			if aoGerar != nil {
				aoGerar(p)
			}
		}
		// Quando o modelo decide usar uma ferramenta, o pedido vem numa linha em tool_calls.
		for _, tc := range l.Message.ToolCalls {
			chamadas = append(chamadas, ChamadaFerramenta{Nome: tc.Function.Name, Argumentos: tc.Function.Arguments})
		}
		if l.Done {
			return Resposta{
				Texto:         texto.String(),
				Chamadas:      chamadas,
				TokensLidos:   l.PromptEvalCount,
				TokensCache:   l.PromptEvalCachedCount,
				TokensGerados: l.EvalCount,
				TempoCarregar: time.Duration(l.LoadDuration),
				TempoLer:      time.Duration(l.PromptEvalDuration),
				TempoGerar:    time.Duration(l.EvalDuration),
				TempoTotal:    time.Duration(l.TotalDuration),
			}, nil
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return Resposta{Texto: texto.String()}, ctx.Err() // cancelado por quem chamou
		}
		return Resposta{Texto: texto.String()}, fmt.Errorf("ollama: leitura interrompida: %w", err)
	}
	return Resposta{Texto: texto.String()}, errors.New("ollama: a resposta terminou sem done=true")
}
