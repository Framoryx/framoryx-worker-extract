package ffmpeg

type probeDocument struct {
	Streams []probeStream `json:"streams"`
}
