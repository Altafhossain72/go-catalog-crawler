package transport

import "context"

// Client abstracts upstream HTTP/browser JSON fetching so production transports,
// replay datasets, and chaos-injection mocks share identical resilience logic.
type Client interface {
	FetchJSON(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error)
	Close() error
}
