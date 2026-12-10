package coordination

import "errors"

// ErrInvalidConfig indicates an unusable client configuration.
var ErrInvalidConfig = errors.New("configuração do cliente de coordenação inválida")

// ErrInvalidInput indicates a request rejected locally before any HTTP call.
var ErrInvalidInput = errors.New("entrada da coordenação inválida")

// ErrOutcomeUncertain indicates that the remote effect may or may not have been committed.
var ErrOutcomeUncertain = errors.New("resultado da coordenação incerto")

// ErrRejected indicates a 4xx answer from the coordination service.
var ErrRejected = errors.New("chamada de coordenação rejeitada pelo serviço")

// ErrInvalidResponse indicates a 200 response that violates the coordination contract.
var ErrInvalidResponse = errors.New("resposta de coordenação inválida")

// ErrResponseTooLarge indicates a response body above the configured limit.
var ErrResponseTooLarge = errors.New("resposta de coordenação acima do limite configurado")

var (
	errMissingField        = errors.New("campo obrigatório ausente")
	errUnexpectedField     = errors.New("campo não permitido para o tipo de resposta")
	errUnexpectedKind      = errors.New("tipo de resposta inesperado")
	errIdentityMismatch    = errors.New("identidade divergente da solicitação")
	errSameLocation        = errors.New("destino coincide com o vídeo original")
	errResultMismatch      = errors.New("resultado confirmado diverge do enviado")
	errFailureMismatch     = errors.New("falha registrada diverge da informada")
	errInvalidTimestamp    = errors.New("instante inválido")
	errUnexpectedMediaType = errors.New("tipo de conteúdo inesperado")
	errTruncatedJSON       = errors.New("JSON incompleto")
	errMalformedJSON       = errors.New("JSON malformado")
	errInvalidJSONType     = errors.New("tipo JSON inválido")
	errUnknownField        = errors.New("campo desconhecido")
	errTrailingData        = errors.New("dados após o objeto JSON")
	errServerFailure       = errors.New("falha do serviço de coordenação")
	errUnexpectedStatus    = errors.New("status HTTP inesperado")
)
