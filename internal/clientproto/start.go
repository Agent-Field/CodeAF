package clientproto

// Start is the sealed phone.start request. Quote is omitted when asking the
// executor to price the same request over the live channel.
type Start struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	ContextID string `json:"context_id"`
	Prompt    string `json:"prompt"`
	Model     string `json:"model"`
	Effort    string `json:"effort,omitempty"`
	Quote     string `json:"quote,omitempty"`
	Title     string `json:"title,omitempty"`
}
