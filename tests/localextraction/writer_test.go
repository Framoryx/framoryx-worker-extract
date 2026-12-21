package localextraction_test

func (w *failingWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, w.err
}
