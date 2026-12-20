package localextraction_test

type failingWriter struct {
	err    error
	writes int
}
