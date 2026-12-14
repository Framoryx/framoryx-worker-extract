package localstorage

import "errors"

// ErrInvalidInput identifies invalid local storage configuration or arguments.
var ErrInvalidInput = errors.New("argumentos de armazenamento local inválidos")

// ErrInvalidReference identifies an invalid object reference.
var ErrInvalidReference = errors.New("referência de objeto local inválida")

// ErrConflict indicates that a destination already contains different bytes.
var ErrConflict = errors.New("o destino local já contém outro conteúdo")
