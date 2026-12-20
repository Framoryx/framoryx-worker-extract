package ffmpeg

func (o *errorOutput) Write(data []byte) (int, error) {
	o.seen = o.seen || len(data) > 0
	return len(data), nil
}
