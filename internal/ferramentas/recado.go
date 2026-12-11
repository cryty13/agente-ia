package ferramentas

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cryty13/agente-ia/internal/llm"
)

// Recados guarda os recados que os visitantes deixam para o Willian. É a única parte
// do agente que ESCREVE algo, então as garantias ficam todas aqui, no código:
//
//   - um RASCUNHO por conversa: nome, e-mail e mensagem podem chegar aos poucos;
//   - só salva com o rascunho completo e com um "sim" do visitante na mensagem atual;
//   - um recado por conversa, e no máximo MaxPorDia no total: se alguém abrir conversas
//     sem parar (ou a ponte for invadida), o arquivo não cresce sem limite.
//
// Quem conduz a conversa é o código (agente/recado.go), pelos métodos Iniciar, Juntar,
// Confirmar e Cancelar. As ferramentas deixar_recado e confirmar_recado (no fim deste
// arquivo) fazem o mesmo para um modelo que decida sozinho; não vão para o cardápio do
// agente porque, nos evals, o modelo de 4B se perdia ao escolher entre elas a cada passo.
type Recados struct {
	Arquivo   string // recados/recados.jsonl (uma linha JSON por recado)
	MaxPorDia int    // RECADOS_POR_DIA; 0 = sem limite

	mu        sync.Mutex
	pendentes map[string]recado // os rascunhos, por conversa
	enviados  map[string]bool
	agora     func() time.Time
	dia       string // o dia (AAAA-MM-DD) que "hoje" está contando
	hoje      int    // recados salvos nesse dia
}

type recado struct {
	Quando   time.Time `json:"quando"`
	Sessao   string    `json:"sessao"`
	Nome     string    `json:"nome"`
	Email    string    `json:"email"`
	Mensagem string    `json:"mensagem"`
	Ingles   bool      `json:"-"` // a conversa começou em inglês: as respostas continuam em inglês
}

func (p recado) completo() bool { return p.Nome != "" && p.Email != "" && p.Mensagem != "" }

func NovosRecados(arquivo string, maxPorDia int) *Recados {
	return &Recados{Arquivo: arquivo, MaxPorDia: maxPorDia, pendentes: map[string]recado{}, enviados: map[string]bool{}, agora: time.Now}
}

var (
	ErrJaEnviado    = errors.New("esta conversa já deixou um recado; não é possível deixar outro")
	ErrLimiteDiario = errors.New("o limite de recados de hoje foi atingido; não é possível deixar outro agora. " +
		"Indique o LinkedIn do Willian para o visitante falar com ele")
	ErrIncompleto = errors.New("o recado ainda não está completo")
)

// Rascunho é como o recado de uma conversa está agora.
type Rascunho struct {
	Nome, Email, Mensagem string
	Ingles                bool
	Falta                 []string // "nome", "e-mail", "mensagem"
	Avisos                []string // dados que vieram mas não valeram (e-mail inválido...)
}

func (r Rascunho) Completo() bool { return len(r.Falta) == 0 }

// ---------- API para o código conduzir o recado ----------

// Ativo diz se a conversa tem um rascunho em andamento.
func (r *Recados) Ativo(sessao string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.pendentes[sessao]
	return ok
}

// Iniciar abre o rascunho da conversa (se ainda não houver). Recusa se a conversa
// já deixou um recado ou se o limite do dia acabou.
func (r *Recados) Iniciar(sessao string, ingles bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.enviados[sessao] {
		return ErrJaEnviado
	}
	if r.lotado() {
		return ErrLimiteDiario
	}
	if _, ok := r.pendentes[sessao]; !ok {
		if len(r.pendentes) > 1000 { // não deixa crescer sem limite
			r.pendentes = map[string]recado{}
		}
		r.pendentes[sessao] = recado{Sessao: sessao, Ingles: ingles}
	}
	return nil
}

// Juntar acrescenta ao rascunho o que veio (vazio = não veio) e devolve como ficou.
// Dado inválido não entra e vira aviso.
func (r *Recados) Juntar(sessao, nome, email, mensagem string) Rascunho {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.juntar(sessao, nome, email, mensagem)
}

// Confirmar salva o recado. Quem chama já conferiu que o visitante disse "sim".
func (r *Recados) Confirmar(sessao string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.confirmar(sessao)
}

// Cancelar descarta o rascunho (o visitante desistiu).
func (r *Recados) Cancelar(sessao string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pendentes, sessao)
}

// ---------- internos (com r.mu pego) ----------

func (r *Recados) juntar(sessao, nome, email, mensagem string) Rascunho {
	p := r.pendentes[sessao]
	p.Sessao = sessao
	var avisos []string
	if nome = strings.TrimSpace(nome); nome != "" {
		if n := utf8.RuneCountInString(nome); n >= 2 && n <= 80 {
			p.Nome = nome
		} else {
			avisos = append(avisos, "o nome precisa ter de 2 a 80 caracteres")
		}
	}
	if email = strings.TrimSpace(email); email != "" {
		if EmailValido(email) {
			p.Email = email
		} else {
			avisos = append(avisos, fmt.Sprintf("%q não é um e-mail válido", email))
		}
	}
	if mensagem = strings.TrimSpace(mensagem); mensagem != "" {
		if n := utf8.RuneCountInString(mensagem); n >= 5 && n <= 1000 {
			p.Mensagem = mensagem
		} else {
			avisos = append(avisos, "a mensagem precisa ter de 5 a 1000 caracteres")
		}
	}
	if len(r.pendentes) > 1000 {
		r.pendentes = map[string]recado{}
	}
	r.pendentes[sessao] = p

	rs := Rascunho{Nome: p.Nome, Email: p.Email, Mensagem: p.Mensagem, Ingles: p.Ingles, Avisos: avisos}
	if p.Nome == "" {
		rs.Falta = append(rs.Falta, "nome")
	}
	if p.Email == "" {
		rs.Falta = append(rs.Falta, "e-mail")
	}
	if p.Mensagem == "" {
		rs.Falta = append(rs.Falta, "mensagem")
	}
	return rs
}

func (r *Recados) confirmar(sessao string) error {
	p, ok := r.pendentes[sessao]
	if !ok || !p.completo() {
		return ErrIncompleto
	}
	if r.lotado() { // confere de novo: outras conversas podem ter enchido o dia nesse meio-tempo
		delete(r.pendentes, sessao)
		return ErrLimiteDiario
	}
	p.Quando = r.agora()
	if err := salvar(r.Arquivo, p); err != nil {
		return fmt.Errorf("não consegui salvar o recado: %w", err)
	}
	delete(r.pendentes, sessao)
	r.enviados[sessao] = true
	r.hoje++
	return nil
}

// lotado diz se o limite do dia já foi atingido.
// No primeiro uso de cada dia, conta no arquivo os recados de hoje: assim reiniciar o
// worker não zera o limite.
func (r *Recados) lotado() bool {
	if r.MaxPorDia <= 0 {
		return false
	}
	dia := r.agora().Format("2006-01-02")
	if r.dia != dia {
		r.dia, r.hoje = dia, contarDoDia(r.Arquivo, dia)
	}
	return r.hoje >= r.MaxPorDia
}

// contarDoDia conta as linhas do arquivo com "quando" no dia (no fuso do computador).
func contarDoDia(arquivo, dia string) int {
	f, err := os.Open(arquivo)
	if err != nil {
		return 0 // ainda não existe
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	for sc.Scan() {
		var r recado
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Quando.Local().Format("2006-01-02") == dia {
			n++
		}
	}
	return n
}

func salvar(arquivo string, r recado) error {
	if err := os.MkdirAll(filepath.Dir(arquivo), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(arquivo, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(r)
}

// EmailValido: um endereço só, sem nome, e com ponto no domínio.
func EmailValido(email string) bool {
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && strings.Contains(email[strings.LastIndex(email, "@"):], ".")
}

var afirmacoes = []string{"sim", "pode", "ok", "okay", "confirmo", "confirma", "manda", "mandar", "envia", "enviar", "isso", "certo", "claro", "yes", "sure", "go ahead", "send"}

// Afirmou: a mensagem do visitante é um "sim"? Curta, sem pergunta, sem "não" e com uma
// palavra de confirmação. "Antes de enviar: ele usa Go?" NÃO é confirmação.
func Afirmou(msg string) bool {
	if strings.Contains(msg, "?") {
		return false
	}
	m := " " + strings.Join(strings.FieldsFunc(strings.ToLower(msg), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && r != 'ã' && r != 'é'
	}), " ") + " "
	if len([]rune(m)) > 80 || strings.Contains(m, " nao ") || strings.Contains(m, " não ") || strings.Contains(m, " no ") {
		return false
	}
	for _, a := range afirmacoes {
		if strings.Contains(m, " "+a+" ") {
			return true
		}
	}
	return false
}

// ---------- as ferramentas (para um modelo que conduza sozinho) ----------

// Ferramentas devolve deixar_recado e confirmar_recado, que compartilham este estado.
func (r *Recados) Ferramentas() []Ferramenta {
	return []Ferramenta{deixarRecado{r}, confirmarRecado{r}}
}

type deixarRecado struct{ r *Recados }

func (deixarRecado) Definicao() llm.DefinicaoFerramenta {
	return llm.DefinicaoFerramenta{
		Nome: "deixar_recado",
		Descricao: "Guarda os dados de um recado do visitante para o Willian. Chame assim que o visitante der QUALQUER um dos dados " +
			"(nome, e-mail ou mensagem), passando só o que ele deu; a ferramenta junta com o que já tinha e diz o que falta. " +
			"NÃO envia: quando estiver completo, devolve o resumo para o visitante confirmar.",
		Parametros: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"nome":     map[string]any{"type": "string", "description": "nome do visitante"},
				"email":    map[string]any{"type": "string", "description": "e-mail do visitante, para o Willian responder"},
				"mensagem": map[string]any{"type": "string", "description": "o que o visitante quer dizer ao Willian, com as palavras dele"},
			},
		},
	}
}

func (d deixarRecado) Executar(ctx context.Context, args map[string]any) (string, error) {
	sessao := sessaoDe(ctx)
	if err := d.r.Iniciar(sessao, false); err != nil {
		return "", err
	}
	rs := d.r.Juntar(sessao, texto(args, "nome"), texto(args, "email"), texto(args, "mensagem"))
	if !rs.Completo() {
		r := map[string]any{
			"status":    "faltam_dados",
			"falta":     rs.Falta,
			"instrucao": "Peça ao visitante, numa frase, só o que falta: " + strings.Join(rs.Falta, ", ") + ". Quando ele responder, chame deixar_recado de novo só com o dado novo.",
		}
		if len(rs.Avisos) > 0 {
			r["avisos"] = rs.Avisos
		}
		return jsonTexto(r), nil
	}
	return jsonTexto(map[string]any{
		"status":    "aguardando_confirmacao",
		"resumo":    fmt.Sprintf("Nome: %s · E-mail: %s · Mensagem: %s", rs.Nome, rs.Email, rs.Mensagem),
		"instrucao": "Mostre este resumo ao visitante e pergunte se pode enviar. Só chame confirmar_recado se ele responder que sim. Se ele corrigir algo, chame deixar_recado só com o dado corrigido.",
	}), nil
}

type confirmarRecado struct{ r *Recados }

func (confirmarRecado) Definicao() llm.DefinicaoFerramenta {
	return llm.DefinicaoFerramenta{
		Nome:       "confirmar_recado",
		Descricao:  "Envia o recado preparado com deixar_recado. Só use depois que o visitante viu o resumo e respondeu que sim.",
		Parametros: map[string]any{"type": "object", "properties": map[string]any{}},
	}
}

func (c confirmarRecado) Executar(ctx context.Context, _ map[string]any) (string, error) {
	sessao := sessaoDe(ctx)
	c.r.mu.Lock()
	defer c.r.mu.Unlock()
	if p, ok := c.r.pendentes[sessao]; !ok || !p.completo() {
		return "", errors.New("o recado ainda não está completo; use deixar_recado com os dados que faltam")
	}
	if !Afirmou(perguntaDe(ctx)) {
		return "", errors.New("o visitante ainda não confirmou; mostre o resumo e pergunte se pode enviar")
	}
	if err := c.r.confirmar(sessao); err != nil {
		return "", err
	}
	return jsonTexto(map[string]string{"status": "enviado", "instrucao": "Diga ao visitante que o recado foi enviado e que o Willian vai responder por e-mail."}), nil
}
