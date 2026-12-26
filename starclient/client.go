package starclient

import (
	"context"
	"fmt"
	"net/http"
	"sync"
)

// Client is the universal gateway interface for Cosmos-Star plugins.
type Client interface {
	// Store returns a StateStore handle for the specified store name.
	Store(storeName ...string) StateStore

	// Secrets returns a SecretStore handle for encrypted Load/Store operations.
	Secrets(storeName ...string) SecretStore

	// Events returns an EventBus handle for the specified pubsub component.
	Events(pubsubName ...string) EventBus

	// Locks returns a LockStore handle for distributed mutual exclusion.
	Locks(storeName ...string) LockStore

	// Invoke adaptively calls a service method, automatically selecting Local Fast-Path
	// if the service is registered locally, or Dapr P2P Mesh routing if remote.
	Invoke(ctx context.Context, appID, method string, data any) ([]byte, error)

	// RoundTrip implements http.RoundTripper, allowing raw HTTP requests to the Dapr mesh.
	RoundTrip(req *http.Request) (*http.Response, error)
}

type ClientOption func(*clientConfig)

type clientConfig struct {
	transport     http.RoundTripper
	localHandlers map[string]LocalHandler
}

// WithTransport configures a custom http.RoundTripper.
func WithTransport(rt http.RoundTripper) ClientOption {
	return func(c *clientConfig) { c.transport = rt }
}

// WithLocalHandler registers a local fast-path in-memory service handler.
func WithLocalHandler(appID string, handler LocalHandler) ClientOption {
	return func(c *clientConfig) {
		if c.localHandlers == nil {
			c.localHandlers = make(map[string]LocalHandler)
		}
		c.localHandlers[appID] = handler
	}
}

type clientImpl struct {
	transport http.RoundTripper
	invoker   ServiceInvoker
}

// NewClient creates an initialized Client instance.
// If no transport is specified, it automatically detects the environment:
// 1. DAPR_HTTP_ENDPOINT / DAPR_HTTP_PORT environment variables
// 2. Defaulting to local loopback (http://127.0.0.1:3500) with dynamic failover.
func NewClient(opts ...ClientOption) Client {
	cfg := &clientConfig{
		localHandlers: make(map[string]LocalHandler),
	}
	for _, o := range opts {
		o(cfg)
	}

	if cfg.transport == nil {
		cfg.transport = NewDefaultTransport()
	}

	return &clientImpl{
		transport: cfg.transport,
		invoker:   newAdaptiveInvoker(cfg.localHandlers, cfg.transport),
	}
}

func (c *clientImpl) Store(storeName ...string) StateStore {
	name := DefaultStateStore
	if len(storeName) > 0 && storeName[0] != "" {
		name = storeName[0]
	}
	return &daprWireStore{
		storeName: name,
		transport: c.transport,
	}
}

func (c *clientImpl) Secrets(storeName ...string) SecretStore {
	name := DefaultSecretStore
	if len(storeName) > 0 && storeName[0] != "" {
		name = storeName[0]
	}
	return &daprWireSecretStore{
		storeName: name,
		transport: c.transport,
	}
}

func (c *clientImpl) Events(pubsubName ...string) EventBus {
	name := DefaultPubSub
	if len(pubsubName) > 0 && pubsubName[0] != "" {
		name = pubsubName[0]
	}
	return &daprWireEvents{
		pubsubName: name,
		transport:  c.transport,
	}
}

func (c *clientImpl) Locks(storeName ...string) LockStore {
	name := DefaultLockStore
	if len(storeName) > 0 && storeName[0] != "" {
		name = storeName[0]
	}
	return &daprWireLockStore{
		storeName: name,
		transport: c.transport,
	}
}

func (c *clientImpl) Invoke(ctx context.Context, appID, method string, data any) ([]byte, error) {
	if c.invoker == nil {
		return nil, fmt.Errorf("starclient: invoker not initialized")
	}
	return c.invoker.Invoke(ctx, appID, method, data)
}

func (c *clientImpl) RoundTrip(req *http.Request) (*http.Response, error) {
	if c.transport == nil {
		return nil, fmt.Errorf("starclient: transport not initialized")
	}
	return c.transport.RoundTrip(req)
}

// Default Singleton Management
var (
	defaultMu     sync.RWMutex
	defaultClient Client
)

// Default returns the default global Client instance.
func Default() Client {
	defaultMu.RLock()
	c := defaultClient
	defaultMu.RUnlock()
	if c != nil {
		return c
	}

	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultClient == nil {
		defaultClient = NewClient()
	}
	return defaultClient
}

// SetDefault configures the default global Client instance.
func SetDefault(c Client) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultClient = c
}
