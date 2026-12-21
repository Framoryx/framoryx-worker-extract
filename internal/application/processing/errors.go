package processing

import "errors"

// ErrInvalidConfig indicates missing dependencies or nonpositive execution budgets.
var ErrInvalidConfig = errors.New("configuração de processamento inválida")

// ErrInvalidReservation indicates inconsistent authorization or terminal evidence.
var ErrInvalidReservation = errors.New("reserva de processamento inválida")

// ErrLeaseLost indicates that execution authorization can no longer be guaranteed.
var ErrLeaseLost = errors.New("autorização de execução não está garantida")
