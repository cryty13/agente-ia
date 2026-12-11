// Package protocolo é o contrato das mensagens entre o visitante (site), a ponte e o worker.
//
// A ponte é a API que fica entre o site e o worker: recebe os visitantes, controla a fila
// e repassa as mensagens. Em produção, a ponte deste projeto é a apps-api
// (github.com/cryty13/apps-api); para testar sem ela, existe a cmd/ponte-teste.
// Quem for usar a própria API como ponte implementa este contrato: ver docs/protocolo.md.
//
// O worker (internal/relay) e a ponte de teste (internal/ponte) usam estes mesmos tipos.
package protocolo

// Msg é o único formato que trafega nos websockets (sempre JSON). Campos vazios não são enviados.
type Msg struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id,omitempty"`
	Text      string `json:"text,omitempty"`
	Position  int    `json:"position,omitempty"`
	Code      string `json:"code,omitempty"`
}

// Ponte → worker.
const (
	Hello    = "hello"    // conexão aceita
	Question = "question" // {session_id, text}: responder com chunk... e done (o visitante também manda, só com text)
	Cancel   = "cancel"   // {session_id}: parar a resposta dessa sessão
	Closed   = "closed"   // {code}: a ponte vai fechar (replaced, shutdown). O visitante também recebe
)

// Worker → ponte (sempre com session_id). A ponte repassa chunk e done ao visitante, sem o session_id.
const (
	Chunk = "chunk" // {text}: pedaço da resposta
	Done  = "done"  // fim da resposta
	Error = "error" // não conseguiu responder. Ponte → visitante: {code}
)

// Ponte → visitante.
const (
	Admitted = "admitted" // ganhou a vaga, pode perguntar
	Waiting  = "waiting"  // na fila: {position}, 1 = próximo
	Busy     = "busy"     // fila cheia: a conexão fecha em seguida
	Online   = "online"   // o worker conectou
	Offline  = "offline"  // o worker não está conectado
	Thinking = "thinking" // pergunta aceita e entregue ao worker
)

// Códigos de erro (type=error) que a ponte manda ao visitante.
const (
	ErroVazia       = "empty"        // pergunta vazia
	ErroLonga       = "too_long"     // pergunta grande demais
	ErroPendente    = "pending"      // já existe uma resposta em andamento
	ErroLimite      = "limit"        // passou do limite de perguntas ou de conexões por IP
	ErroNaoAdmitido = "not_admitted" // ainda está na fila
	ErroTimeout     = "timeout"      // o worker não terminou a resposta a tempo
	ErroOffline     = "offline"      // o worker caiu no meio da resposta
	ErroWorker      = "worker_error" // o worker mandou type=error
)

// Códigos de fechamento (type=closed).
const (
	FimIdle        = "idle"         // muito tempo sem conversar
	FimDuracaoMax  = "max_duration" // conversa passou do tempo máximo
	FimSubstituido = "replaced"     // (worker) outro worker conectou no lugar
	FimShutdown    = "shutdown"     // a ponte está desligando
	FimLento       = "slow"         // a conexão não estava dando conta de receber
)
