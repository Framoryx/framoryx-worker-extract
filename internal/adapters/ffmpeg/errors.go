package ffmpeg

import "errors"

// ErrInvalidConfig indicates unusable executable locations or resource budgets.
var ErrInvalidConfig = errors.New("configuração de processamento inválida")

// ErrInvalidSource indicates unreadable video data or unsupported timestamps.
var ErrInvalidSource = errors.New("vídeo de origem inválido ou não suportado")

// ErrProcessing indicates a failed extraction or archive operation.
var ErrProcessing = errors.New("falha no processamento do vídeo")

// ErrResourceLimit indicates an exhausted operational processing budget.
var ErrResourceLimit = errors.New("limite operacional de processamento atingido")

// ErrEmptySegment indicates a requested segment that cannot be fulfilled.
var ErrEmptySegment = errors.New("trecho solicitado sem frames ou além do vídeo")
