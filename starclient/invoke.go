package starclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// LocalHandler defines an in-memory direct service execution handler.
type LocalHandler func(ctx context.Context, method string, payload []byte) ([]byte, error)

// ServiceInvoker executes unary service actions with local fast-path and remote mesh routing.
type ServiceInvoker interface {
	Invoke(ctx context.Context, appID, method string, data any) ([]byte, error)
}

type adaptiveInvoker struct {
	localHandlers map[string]LocalHandler
	transport     http.RoundTripper
}

func newAdaptiveInvoker(localHandlers map[string]LocalHandler, transport http.RoundTripper) *adaptiveInvoker {
	copied := make(map[string]LocalHandler, len(localHandlers))
	for k, v := range localHandlers {
		copied[k] = v
	}
	return &adaptiveInvoker{
		localHandlers: copied,
		transport:     transport,
	}
}

func (a *adaptiveInvoker) Invoke(ctx context.Context, appID, method string, data any) ([]byte, error) {
	var payload []byte
	if data != nil {
		switch v := data.(type) {
		case []byte:
			payload = v
		case string:
			payload = []byte(v)
		default:
			b, err := json.Marshal(data)
			if err != nil {
				return nil, fmt.Errorf("starclient: marshal invoke payload: %w", err)
			}
			payload = b
		}
	}

	// 1. Local Fast-Path: if appID is registered locally in-memory, invoke directly.
	if handler, exists := a.localHandlers[appID]; exists && handler != nil {
		return handler(ctx, method, payload)
	}

	// 2. Remote Mesh Path: Route via Dapr Service Invocation
	if a.transport == nil {
		return nil, fmt.Errorf("starclient: remote invocation for app %q failed: no transport configured", appID)
	}

	reqURL := fmt.Sprintf("http://dapr.internal/v1.0/invoke/%s/method/%s", appID, strings.TrimPrefix(method, "/"))
	var bodyReader io.Reader
	if len(payload) > 0 {
		bodyReader = bytes.NewReader(payload)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("starclient: create invoke request: %w", err)
	}
	if len(payload) > 0 {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.transport.RoundTrip(httpReq)
	if err != nil {
		return nil, fmt.Errorf("starclient: invoke remote app %q: %w", appID, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("starclient: read invoke response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("starclient: invoke remote app %q returned HTTP %d: %s", appID, resp.StatusCode, string(respBytes))
	}

	return respBytes, nil
}
