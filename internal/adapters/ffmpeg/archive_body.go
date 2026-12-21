package ffmpeg

import "errors"

func (b *archiveBody) Read(data []byte) (int, error) {
	return b.file.Read(data)
}

func (b *archiveBody) Close() error {
	b.once.Do(func() {
		b.closeErr = errors.Join(b.file.Close(), removeWorkspace(b.workspace))
	})
	return b.closeErr
}
