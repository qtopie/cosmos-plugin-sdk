package starclient

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// DynamicHTTPTransport intercepts requests to dapr.internal and rewrites them
// to the actual local or remote Dapr endpoint discovered from environment.
type DynamicHTTPTransport struct {
	baseEndpoint string
	underlying   http.RoundTripper
}

// NewDefaultTransport creates a transport targeting Dapr via environment variables.
func NewDefaultTransport() http.RoundTripper {
	endpoint := os.Getenv("DAPR_HTTP_ENDPOINT")
	if endpoint == "" {
		port := os.Getenv("DAPR_HTTP_PORT")
		if port == "" {
			port = "3500"
		}
		endpoint = fmt.Sprintf("http://127.0.0.1:%s", port)
	}
	endpoint = strings.TrimSuffix(endpoint, "/")

	return &DynamicHTTPTransport{
		baseEndpoint: endpoint,
		underlying: &http.Transport{
			MaxIdleConns:        100,
			IdleConnTimeout:     90 * time.Second,
			DisableCompression:  true,
		},
	}
}

func (t *DynamicHTTPTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// If targeting the virtual host dapr.internal, rewrite to real target
	if req.URL.Host == DaprVirtualHost || req.URL.Host == "" {
		targetURL, err := url.Parse(t.baseEndpoint + req.URL.Path)
		if err != nil {
			return nil, fmt.Errorf("starclient: parse rewritten URL: %w", err)
		}
		targetURL.RawQuery = req.URL.RawQuery

		newReq := req.Clone(req.Context())
		newReq.URL = targetURL
		newReq.Host = targetURL.Host
		return t.underlying.RoundTrip(newReq)
	}

	return t.underlying.RoundTrip(req)
}
