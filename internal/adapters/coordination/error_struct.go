package coordination

// Error describes a failed coordination call without remote detail text.
type Error struct {
	Operation  string
	StatusCode int
	Code       ProblemCode
	Uncertain  bool
	cause      error
}
