package pluginsdk

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/qtopie/cosmos-plugin-sdk/starclient"
)

// InvokeHandler defines a unary request/response handler function.
type InvokeHandler func(ctx context.Context, payload json.RawMessage) (json.RawMessage, error)

// StreamHandler defines a server-streaming handler function.
type StreamHandler func(ctx context.Context, payload json.RawMessage, out ResponseStream) error

// Context provides configuration access, mesh access, and capability registration during Provision.
type Context interface {
	// Config returns the raw JSON configuration for this module.
	Config() json.RawMessage

	// LoadConfig unmarshals the configuration into the target struct.
	LoadConfig(target any) error

	// Star returns the Client handle for the module to access mesh storage, events, and invocation.
	Star() starclient.Client

	// HandleInvoke registers a unary action handler.
	// handler can be an InvokeHandler or a typed function func(context.Context, Req) (Resp, error).
	HandleInvoke(action, description string, handler any)

	// HandleStream registers a server-side streaming action handler.
	HandleStream(action, description string, handler StreamHandler)
}

// pluginContext is the standard concrete implementation of Context.
type pluginContext struct {
	config     json.RawMessage
	dispatcher *Dispatcher
	starClient starclient.Client
}

// NewPluginContext creates a new provisioning Context.
func NewPluginContext(config json.RawMessage, dispatcher *Dispatcher) Context {
	return &pluginContext{
		config:     config,
		dispatcher: dispatcher,
		starClient: starclient.Default(),
	}
}

// NewPluginContextWithStar creates a provisioning Context with an explicit Client.
func NewPluginContextWithStar(config json.RawMessage, dispatcher *Dispatcher, client starclient.Client) Context {
	if client == nil {
		client = starclient.Default()
	}
	return &pluginContext{
		config:     config,
		dispatcher: dispatcher,
		starClient: client,
	}
}

func (c *pluginContext) Star() starclient.Client {
	if c.starClient == nil {
		return starclient.Default()
	}
	return c.starClient
}

func (c *pluginContext) Config() json.RawMessage {
	return c.config
}

func (c *pluginContext) LoadConfig(target any) error {
	if len(c.config) == 0 || string(c.config) == "{}" || string(c.config) == "null" {
		return nil
	}
	if err := json.Unmarshal(c.config, target); err != nil {
		return fmt.Errorf("failed to unmarshal plugin config: %w", err)
	}
	return nil
}

func (c *pluginContext) HandleInvoke(action, description string, handler any) {
	if c.dispatcher != nil {
		c.dispatcher.RegisterInvoke(action, description, handler)
	}
}

func (c *pluginContext) HandleStream(action, description string, handler StreamHandler) {
	if c.dispatcher != nil {
		c.dispatcher.RegisterStream(action, description, handler)
	}
}
