package localstorage_test

type failingReader struct {
	read bool
	err  error
}
