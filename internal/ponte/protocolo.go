package ponte

import "github.com/cryty13/agente-ia/internal/protocolo"

// Nomes curtos para o contrato de internal/protocolo (o mesmo que o worker usa),
// para o Hub ler como o da apps-api.

type Msg = protocolo.Msg

const (
	TipoQuestion = protocolo.Question
	TipoAdmitted = protocolo.Admitted
	TipoWaiting  = protocolo.Waiting
	TipoBusy     = protocolo.Busy
	TipoOnline   = protocolo.Online
	TipoOffline  = protocolo.Offline
	TipoThinking = protocolo.Thinking
	TipoError    = protocolo.Error
	TipoClosed   = protocolo.Closed
	TipoChunk    = protocolo.Chunk
	TipoDone     = protocolo.Done
	TipoHello    = protocolo.Hello
	TipoCancel   = protocolo.Cancel

	ErroVazia       = protocolo.ErroVazia
	ErroLonga       = protocolo.ErroLonga
	ErroPendente    = protocolo.ErroPendente
	ErroLimite      = protocolo.ErroLimite
	ErroNaoAdmitido = protocolo.ErroNaoAdmitido
	ErroTimeout     = protocolo.ErroTimeout
	ErroOffline     = protocolo.ErroOffline
	ErroWorker      = protocolo.ErroWorker

	FimIdle        = protocolo.FimIdle
	FimDuracaoMax  = protocolo.FimDuracaoMax
	FimSubstituido = protocolo.FimSubstituido
	FimShutdown    = protocolo.FimShutdown
	FimLento       = protocolo.FimLento
)

// peer é uma ponta conectada (visitante ou worker). O Hub só conversa com esta interface,
// o que permite testar toda a lógica sem websocket de verdade (ver hub_test.go).
type peer interface {
	// Send entrega sem bloquear. false = a conexão já fechou ou está entupida.
	Send(Msg) bool
	// Close manda {type: closed, code} e fecha. Pode ser chamado mais de uma vez.
	Close(code string)
}
