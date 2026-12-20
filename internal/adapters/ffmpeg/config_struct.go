package ffmpeg

// Config defines executable locations and explicit workspace resource budgets.
type Config struct {
	Executable      string
	ProbeExecutable string
	Workspace       string
	MaxInputBytes   int64
	MaxFrames       int64
}
