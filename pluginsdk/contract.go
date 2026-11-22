package pluginsdk

import (
	"context"
	"encoding/json"
)

// ExtType identifies the runtime hosting model of a plugin or extension.
type ExtType uint8

const (
	TypeBuiltin ExtType = iota // Compiled-in Go module
	TypeSidecar                // Subprocess gRPC sidecar
	TypeWASM                   // WebAssembly sandbox
)

// Deprecated: TypePlugin is an alias for TypeSidecar preserved for backward compatibility.
const TypePlugin = TypeSidecar

// ResponseStream defines the callback interface for progressive server-streaming chunks.
type ResponseStream interface {
	Send(chunk json.RawMessage) error
}

// ToolDescriptor describes an action or capability exposed for AI Agent / MCP inspection.
type ToolDescriptor struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema string `json:"input_schema"`
	Kind        string `json:"kind"` // "invoke" | "stream"
}

// ToolProvider allows a plugin to declare the tools/actions it exposes.
type ToolProvider interface {
	Tools() []ToolDescriptor
}

// Invoker handles synchronous action-based request/response invocations.
type Invoker interface {
	Invoke(ctx context.Context, action string, payload json.RawMessage) (json.RawMessage, error)
}

// Streamer handles server-side streaming actions.
type Streamer interface {
	Stream(ctx context.Context, action string, payload json.RawMessage, out ResponseStream) error
}

// Destroyer releases underlying resources when a plugin is torn down.
type Destroyer interface {
	Destroy(ctx context.Context) error
}

// Starter starts a plugin module after provisioning.
type Starter interface {
	Start() error
}

// Stopper gracefully stops a running plugin module.
type Stopper interface {
	Stop() error
}

// Provisioner initializes a plugin using a pure SDK Context (decoupled from any host engine internals).
type Provisioner interface {
	Provision(ctx Context) error
}

type contextFactory interface {
	ProvisionContext(config json.RawMessage) Context
}

// ProvisionWithConfig invokes impl's Provision(Context) using rawCfg without requiring callers
// to assemble a Context manually.
func ProvisionWithConfig(impl any, rawCfg json.RawMessage) error {
	if impl == nil {
		return nil
	}
	var pCtx Context
	if cf, ok := impl.(contextFactory); ok {
		pCtx = cf.ProvisionContext(rawCfg)
	} else {
		pCtx = NewPluginContext(rawCfg, nil)
	}
	if prov, ok := impl.(Provisioner); ok {
		return prov.Provision(pCtx)
	}
	return nil
}
