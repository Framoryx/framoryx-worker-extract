package coordination

// Supervisor adapts the HTTP client to lease-aware processing.
type Supervisor struct {
	client *Client
}
