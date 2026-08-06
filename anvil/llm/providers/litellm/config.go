package litellm

// Config holds the configuration for the LiteLLM proxy provider.
type Config struct {
	// ProxyURL is the base URL of the LiteLLM proxy (e.g. "http://localhost:4000").
	ProxyURL string

	// APIKey is the authentication key for the LiteLLM proxy.
	// Optional — only needed if the proxy requires auth.
	APIKey string
}
