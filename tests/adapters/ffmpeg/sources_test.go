package ffmpeg_test

import (
	"bytes"
	"time"
)

func newTrackingSource(data []byte) *trackingSource {
	return &trackingSource{reader: bytes.NewReader(data)}
}

func (s *trackingSource) Read(data []byte) (int, error) {
	s.reads.Add(1)
	return s.reader.Read(data)
}

func (s *trackingSource) Close() error {
	s.closed.Store(true)
	return nil
}

func (s failingSource) Read([]byte) (int, error) {
	return 0, s.err
}

func (s cancelingSource) Read(data []byte) (int, error) {
	s.cancel()
	return copy(data, "parcial"), nil
}

func (s *delayedSource) Read(data []byte) (int, error) {
	if !s.delayed {
		s.delayed = true
		time.Sleep(s.delay)
	}
	return s.reader.Read(data)
}
