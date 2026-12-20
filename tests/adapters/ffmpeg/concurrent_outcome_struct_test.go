package ffmpeg_test

type concurrentOutcome struct {
	data  []byte
	count int64
	err   error
}
