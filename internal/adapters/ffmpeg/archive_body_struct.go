package ffmpeg

import (
	"os"
	"sync"
)

type archiveBody struct {
	file      *os.File
	workspace string
	once      sync.Once
	closeErr  error
}
