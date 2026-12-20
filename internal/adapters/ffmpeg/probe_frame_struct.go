package ffmpeg

type probeFrame struct {
	Timestamp      *int64 `json:"best_effort_timestamp"`
	Duration       *int64 `json:"duration"`
	PacketDuration *int64 `json:"pkt_duration"`
}
