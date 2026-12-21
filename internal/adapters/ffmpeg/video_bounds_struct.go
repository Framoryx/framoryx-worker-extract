package ffmpeg

type videoBounds struct {
	origin      int64
	end         int64
	last        int64
	numerator   int64
	denominator int64
	windows     []frameWindow
	cursor      int
	found       bool
}
