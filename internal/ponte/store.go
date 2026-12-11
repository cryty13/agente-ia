package ponte

import "context"

// Store grava as conversas. É opcional: a ponte de teste roda sem (nil).
// Na apps-api, a implementação grava em MySQL; numa ponte sua, pode ser o banco que você já usa.
// O chat continua funcionando se a gravação falhar: os erros só vão para o log.
type Store interface {
	IniciarConversa(ctx context.Context, sessionID, ipHash, origem, userAgent string) error
	EncerrarConversa(ctx context.Context, sessionID, motivo string) error
	// autor: "visitante" ou "agente". duracaoMs e erro só fazem sentido para o agente (0 / "" = vazio).
	SalvarMensagem(ctx context.Context, sessionID, autor, texto string, duracaoMs int64, erro string) error
}

const (
	autorVisitante = "visitante"
	autorAgente    = "agente"
)
