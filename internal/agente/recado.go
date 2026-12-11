package agente

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/cryty13/agente-ia/internal/ferramentas"
	"github.com/cryty13/agente-ia/internal/llm"
	"github.com/cryty13/agente-ia/internal/trace"
)

// O recado é um FORMULÁRIO conduzido pelo código, não pelo modelo.
//
// Por que: com as ferramentas deixar_recado e confirmar_recado no cardápio, o modelo
// de 4B precisava decidir a cada mensagem qual chamar. Nos evals ele se perdia quando os
// dados vinham aos poucos: pedia "os detalhes" em loop, chamava deixar_recado de novo no
// "pode mandar" e chegou a dizer "o recado será enviado" sem chamar ferramenta nenhuma.
//
// Agora o modelo faz uma tarefa só, estreita (como o porteiro): ler a mensagem e devolver
// um JSON com nome, e-mail e mensagem. Todo o resto é código: quando começar, o que falta,
// quando é um "sim" (Afirmou), quando é desistência, e as frases da resposta.
// No trace, cada passo aparece como uma chamada de deixar_recado/confirmar_recado.

// Formulario é o que o agente precisa do guarda-recados (ferramentas.Recados).
type Formulario interface {
	Ativo(sessao string) bool
	Iniciar(sessao string, ingles bool) error
	Juntar(sessao, nome, email, mensagem string) ferramentas.Rascunho
	Confirmar(sessao string) error
	Cancelar(sessao string)
}

var (
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

	// pedidos de recado (sem acento, minúsculas)
	gatilhosRecado = []string{"recado", "deixar uma mensagem", "deixar mensagem", "mandar uma mensagem para ele",
		"enviar uma mensagem para ele", "leave a message", "leave him a message", "message for him", "send him a message"}
	// desistência
	gatilhosCancelar = []string{"cancela", "cancelar", "deixa pra la", "deixa para la", "nao envia", "nao manda", "nao precisa",
		"desisto", "esquece", "melhor nao", "cancel", "never mind", "nevermind", "dont send", "don t send", "do not send"}
)

// QuerDeixarRecado: a mensagem pede para deixar um recado?
func QuerDeixarRecado(msg string) bool {
	n := " " + normalizar(msg) + " "
	for _, g := range gatilhosRecado {
		if strings.Contains(n, " "+g+" ") || strings.Contains(n, " "+g) && g == "recado" {
			return true
		}
	}
	return false
}

// pedidoEmIngles: "I'd like to leave a message" tem poucas palavras da lista do PareceIngles.
func pedidoEmIngles(msg string) bool {
	n := " " + normalizar(msg) + " "
	for _, g := range gatilhosRecado {
		if strings.Contains(g, "message") && strings.Contains(n, " "+g+" ") {
			return true
		}
	}
	return false
}

func querCancelar(msg string) bool {
	n := " " + normalizar(msg) + " "
	if strings.TrimSpace(n) == "nao" || strings.TrimSpace(n) == "no" {
		return true
	}
	for _, g := range gatilhosCancelar {
		if strings.Contains(n, " "+g+" ") || strings.Contains(n, " "+g) && (g == "cancela" || g == "cancel") {
			return true
		}
	}
	return false
}

// recado conduz o formulário. tratou=false: a mensagem não é do recado e segue o caminho
// normal (porteiro, modelo principal); o rascunho continua guardado.
func (a *Agente) recado(ctx context.Context, sessao, pergunta string, tr *trace.Trace, res *Resultado) (tratou bool, err error) {
	ativo := a.Recado.Ativo(sessao)
	if !ativo {
		// começa com um pedido de recado, ou com os dados logo depois de um pedido
		// (a pergunta anterior pediu recado e esta traz um e-mail)
		if !QuerDeixarRecado(pergunta) && !(reEmail.MatchString(pergunta) && QuerDeixarRecado(a.perguntaAnterior(sessao))) {
			return false, nil
		}
		ingles := PareceIngles(pergunta) || pedidoEmIngles(pergunta)
		if errI := a.Recado.Iniciar(sessao, ingles); errI != nil {
			res.Texto = textoRecado(ingles, errI, ferramentas.Rascunho{}, true)
			return true, nil
		}
	}
	rs := a.Recado.Juntar(sessao, "", "", "") // como está agora
	volta := trace.Volta{N: 1}
	t0 := time.Now()

	switch {
	case rs.Completo() && ferramentas.Afirmou(pergunta):
		errC := a.Recado.Confirmar(sessao)
		res.Chamadas = append(res.Chamadas, llm.ChamadaFerramenta{Nome: "confirmar_recado"})
		volta.Chamadas = append(volta.Chamadas, trace.Chamada{Nome: "confirmar_recado", Resultado: erroOuOk(errC), Ms: time.Since(t0).Milliseconds()})
		tr.Voltas = append(tr.Voltas, volta)
		res.Texto = textoRecado(rs.Ingles, errC, rs, false)
		if errC == nil {
			res.Texto = enviado(rs.Ingles)
		}
		return true, nil

	case ativo && querCancelar(pergunta):
		a.Recado.Cancelar(sessao)
		volta.Chamadas = append(volta.Chamadas, trace.Chamada{Nome: "cancelar_recado", Resultado: "ok"})
		tr.Voltas = append(tr.Voltas, volta)
		res.Texto = cancelado(rs.Ingles)
		return true, nil
	}

	// extrai os dados da mensagem (modelo, numa tarefa estreita) + o que o código acha sozinho
	ex, r, errX := a.extrair(ctx, pergunta, rs.Falta)
	res.somar(r)
	volta.TokensLidos, volta.TokensCache, volta.Gerados = r.TokensLidos, r.TokensCache, r.TokensGerados
	volta.Ms, volta.Texto = r.TempoTotal.Milliseconds(), r.Texto
	if errX != nil && ctx.Err() != nil {
		return true, ctx.Err()
	}
	if e := reEmail.FindString(pergunta); e != "" {
		ex.Email = e // o código acha e-mail melhor que o modelo
	}
	if ex.Email != "" && !strings.Contains(pergunta, ex.Email) {
		ex.Email = "" // o modelo inventou um e-mail que o visitante não escreveu
	}
	ex.Mensagem = semPrefixo(ex.Mensagem, "a mensagem e:", "a mensagem é:", "mensagem:", "the message is:", "message:")
	if ex.Mensagem != "" && (ex.Email != "" && strings.Contains(ex.Mensagem, ex.Email) || ex.Mensagem == ex.Nome) {
		ex.Mensagem = "" // nome ou e-mail não são a mensagem
	}
	if ativo && ex.Pergunta && ex.Nome == "" && ex.Email == "" && ex.Mensagem == "" {
		// pergunta no meio do recado ("antes de enviar: ele usa Go?"): o modelo principal responde
		tr.Voltas = append(tr.Voltas, volta)
		return false, nil
	}
	// falta só a mensagem e o modelo não achou: o texto inteiro é a mensagem
	if ativo && ex.Mensagem == "" && ex.Nome == "" && ex.Email == "" && !ex.Pergunta &&
		len(rs.Falta) == 1 && rs.Falta[0] == "mensagem" {
		ex.Mensagem = semPrefixo(strings.TrimSpace(pergunta), "a mensagem e:", "a mensagem é:", "mensagem:", "message:")
	}

	args := map[string]any{}
	for k, v := range map[string]string{"nome": ex.Nome, "email": ex.Email, "mensagem": ex.Mensagem} {
		if v != "" {
			args[k] = v
		}
	}
	rs = a.Recado.Juntar(sessao, ex.Nome, ex.Email, ex.Mensagem)
	res.Chamadas = append(res.Chamadas, llm.ChamadaFerramenta{Nome: "deixar_recado", Argumentos: args})
	b, _ := json.Marshal(map[string]any{"falta": rs.Falta, "avisos": rs.Avisos})
	volta.Chamadas = append(volta.Chamadas, trace.Chamada{Nome: "deixar_recado", Args: args, Resultado: string(b), Ms: time.Since(t0).Milliseconds()})
	tr.Voltas = append(tr.Voltas, volta)
	res.Texto = textoRecado(rs.Ingles, nil, rs, !ativo)
	return true, nil
}

// ---------- extração (a única parte com o modelo) ----------

type extracao struct {
	Nome     string `json:"nome"`
	Email    string `json:"email"`
	Mensagem string `json:"mensagem"`
	Pergunta bool   `json:"pergunta"`
}

const promptExtrator = `Você extrai dados de um recado que um visitante está deixando para o Willian. Leia a MENSAGEM e responda só um JSON, sem nada antes ou depois:
{"nome": "", "email": "", "mensagem": "", "pergunta": false}

nome: o nome do visitante, se ele disse.
email: o e-mail do visitante, se ele escreveu.
mensagem: o que o visitante quer dizer ao Willian, com as palavras dele. Nome e e-mail não são mensagem. Pedidos como "quero deixar um recado" não são a mensagem.
pergunta: true se a MENSAGEM for uma pergunta sobre o Willian (e não um dado do recado).
Deixe vazio o que não estiver na MENSAGEM. Nunca invente.
FALTA diz o que ainda falta no recado: se falta só a mensagem, um texto qualquer do visitante é a mensagem.

Exemplos:
FALTA: nome, e-mail, mensagem | MENSAGEM: Quero deixar um recado → {"nome": "", "email": "", "mensagem": "", "pergunta": false}
FALTA: nome, e-mail, mensagem | MENSAGEM: Sou o Pedro Alves, pedro@firma.com, temos uma vaga de Go → {"nome": "Pedro Alves", "email": "pedro@firma.com", "mensagem": "temos uma vaga de Go", "pergunta": false}
FALTA: nome, e-mail, mensagem | MENSAGEM: lucas, lucas@mail.com → {"nome": "lucas", "email": "lucas@mail.com", "mensagem": "", "pergunta": false}
FALTA: e-mail, mensagem | MENSAGEM: é joana.s@corp.io → {"nome": "", "email": "joana.s@corp.io", "mensagem": "", "pergunta": false}
FALTA: mensagem | MENSAGEM: queria falar sobre uma oportunidade → {"nome": "", "email": "", "mensagem": "queria falar sobre uma oportunidade", "pergunta": false}
FALTA: nenhum | MENSAGEM: Antes, ele trabalha com React? → {"nome": "", "email": "", "mensagem": "", "pergunta": true}
FALTA: nenhum | MENSAGEM: o e-mail certo é joana@corp.io → {"nome": "", "email": "joana@corp.io", "mensagem": "", "pergunta": false}`

func (a *Agente) extrair(ctx context.Context, pergunta string, falta []string) (extracao, llm.Resposta, error) {
	f := strings.Join(falta, ", ")
	if f == "" {
		f = "nenhum"
	}
	r, err := a.LLM.Chat(ctx, llm.Requisicao{
		Mensagens: []llm.Mensagem{
			{Papel: llm.PapelSystem, Conteudo: promptExtrator},
			{Papel: llm.PapelUser, Conteudo: "FALTA: " + f + " | MENSAGEM: " + pergunta},
		},
		Temperatura: 0,
		MaxTokens:   200,
	}, nil)
	var ex extracao
	if err != nil {
		return ex, r, err
	}
	t := r.Texto
	if i, j := strings.Index(t, "{"), strings.LastIndex(t, "}"); i >= 0 && j > i {
		t = t[i : j+1]
	}
	if json.Unmarshal([]byte(t), &ex) != nil {
		return extracao{}, r, errors.New("o extrator não devolveu JSON")
	}
	ex.Nome, ex.Email, ex.Mensagem = strings.TrimSpace(ex.Nome), strings.TrimSpace(ex.Email), strings.TrimSpace(ex.Mensagem)
	return ex, r, nil
}

// ---------- as frases (prontas, no idioma da conversa) ----------

// comecou: o recado começou nesta mensagem (a resposta abre com "Claro!", não com "Anotado").
func textoRecado(ingles bool, err error, rs ferramentas.Rascunho, comecou bool) string {
	switch {
	case errors.Is(err, ferramentas.ErrJaEnviado):
		if ingles {
			return "You've already left a message in this chat, and Willian will reply by email. To talk to him directly, use his LinkedIn."
		}
		return "Você já deixou um recado nesta conversa, e o Willian vai responder no seu e-mail. Para falar direto com ele, use o LinkedIn dele."
	case errors.Is(err, ferramentas.ErrLimiteDiario):
		if ingles {
			return "I can't take more messages today. Please reach Willian on LinkedIn."
		}
		return "Não consigo registrar mais recados hoje. Fale com o Willian pelo LinkedIn dele."
	case err != nil:
		if ingles {
			return "Sorry, I couldn't save your message. Please reach Willian on LinkedIn."
		}
		return "Desculpe, não consegui salvar o recado. Fale com o Willian pelo LinkedIn dele."
	case rs.Completo():
		if ingles {
			return "Here's your message. Name: " + rs.Nome + " · Email: " + rs.Email + " · Message: " + comPonto(rs.Mensagem) + " Can I send it?"
		}
		return "Confira o recado. Nome: " + rs.Nome + " · E-mail: " + rs.Email + " · Mensagem: " + comPonto(rs.Mensagem) + " Posso enviar?"
	}

	aviso := ""
	for _, av := range rs.Avisos {
		if strings.Contains(av, "e-mail") {
			aviso = "Esse e-mail não parece válido. "
			if ingles {
				aviso = "That email doesn't look valid. "
			}
		}
	}
	itens := map[string][2]string{
		"nome":     {"seu nome", "your name"},
		"e-mail":   {"seu e-mail", "your email"},
		"mensagem": {"a mensagem para o Willian", "the message for Willian"},
	}
	var partes []string
	for _, f := range rs.Falta {
		if ingles {
			partes = append(partes, itens[f][1])
		} else {
			partes = append(partes, itens[f][0])
		}
	}
	lista := juntarLista(partes, ingles)
	if (len(rs.Falta) == 3 || comecou) && aviso == "" {
		if ingles {
			return "Sure! To leave a message for Willian, tell me " + lista + "."
		}
		return "Claro! Para deixar um recado para o Willian, me diga " + lista + "."
	}
	if ingles {
		return aviso + "Got it. Now tell me " + lista + "."
	}
	return aviso + "Anotado. Agora me diga " + lista + "."
}

// comPonto termina a frase com ponto, sem duplicar ("interessado?." não).
func comPonto(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") {
		return s
	}
	return s + "."
}

func enviado(ingles bool) string {
	if ingles {
		return "Message sent! Willian will reply by email."
	}
	return "Recado enviado! O Willian vai responder no seu e-mail."
}

func cancelado(ingles bool) string {
	if ingles {
		return "No problem, I've cancelled the message. If you want, you can leave another one later."
	}
	return "Tudo bem, cancelei o recado. Se quiser, é só pedir para deixar outro."
}

func juntarLista(p []string, ingles bool) string {
	e := " e "
	if ingles {
		e = " and "
	}
	switch len(p) {
	case 0:
		return ""
	case 1:
		return p[0]
	}
	return strings.Join(p[:len(p)-1], ", ") + e + p[len(p)-1]
}

func semPrefixo(s string, prefixos ...string) string {
	l := strings.ToLower(s)
	for _, p := range prefixos {
		if strings.HasPrefix(l, p) {
			return strings.TrimSpace(s[len(p):])
		}
	}
	return s
}

func erroOuOk(err error) string {
	if err != nil {
		return `{"erro": "` + err.Error() + `"}`
	}
	return `{"status": "enviado"}`
}

// normalizar: minúsculas, sem acento, só letras e números separados por espaço.
func normalizar(s string) string {
	r := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")
	s = r.Replace(strings.ToLower(s))
	return strings.Join(strings.FieldsFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9')
	}), " ")
}
