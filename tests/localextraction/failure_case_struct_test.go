package localextraction_test

type failureCase struct {
	args func(environment) []string
	want error
}
