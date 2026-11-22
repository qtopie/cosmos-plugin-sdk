package pluginsdk

import (
	"context"
	"encoding/json"

	"github.com/qtopie/cosmos-plugin-sdk/starclient"
)

// Star returns the global default Client instance for mesh storage, events, and invocation.
func Star() starclient.Client {
	return starclient.Default()
}

// BasePlugin provides a zero-boilerplate base struct for plugins.
// By embedding BasePlugin, a plugin automatically satisfies:
//   - Provisioner (Provision(ctx Context) error)
//   - Starter / Stopper (Start / Stop)
//   - Destroyer (Destroy)
//   - Invoker (Invoke)
//   - Streamer (Stream)
//   - ToolProvider (Tools)
//   - Plugin (Capabilities, ModuleIDs, Name, Version)
type BasePlugin struct {
	id         string
	name       string
	version    string
	extType    ExtType
	dispatcher *Dispatcher
}

// NewBase initializes a new BasePlugin with identity and a dedicated Dispatcher.
func NewBase(id, name, version string, extType ExtType) BasePlugin {
	return BasePlugin{
		id:         id,
		name:       name,
		version:    version,
		extType:    extType,
		dispatcher: NewDispatcher(),
	}
}

// ID returns the plugin unique identifier.
func (b *BasePlugin) ID() string {
	return b.id
}

// SetID overrides the plugin ID if needed.
func (b *BasePlugin) SetID(id string) {
	b.id = id
}

// Type returns the extension runtime type (builtin, sidecar, or wasm).
func (b *BasePlugin) Type() ExtType {
	return b.extType
}

// Name returns human-readable name.
func (b *BasePlugin) Name() string {
	return b.name
}

// Version returns semantic version.
func (b *BasePlugin) Version() string {
	return b.version
}

// Dispatcher returns the underlying action dispatcher.
func (b *BasePlugin) Dispatcher() *Dispatcher {
	if b.dispatcher == nil {
		b.dispatcher = NewDispatcher()
	}
	return b.dispatcher
}

// ProvisionContext returns a Context linked to this BasePlugin's dispatcher,
// allowing manual provisioning outside Serve/MountWASM.
func (b *BasePlugin) ProvisionContext(config json.RawMessage) Context {
	return NewPluginContext(config, b.Dispatcher())
}

// Provision implements Provisioner with a default no-op implementation.
func (b *BasePlugin) Provision(_ Context) error {
	return nil
}

// Start implements Starter.
func (b *BasePlugin) Start() error {
	return nil
}

// Stop implements Stopper.
func (b *BasePlugin) Stop() error {
	return nil
}

// Destroy implements Destroyer.
func (b *BasePlugin) Destroy(_ context.Context) error {
	return nil
}

// Invoke implements Invoker by routing the action to the internal dispatcher.
func (b *BasePlugin) Invoke(ctx context.Context, action string, payload json.RawMessage) (json.RawMessage, error) {
	return b.Dispatcher().DispatchInvoke(ctx, action, payload)
}

// Stream implements Streamer by routing the streaming action to the internal dispatcher.
func (b *BasePlugin) Stream(ctx context.Context, action string, payload json.RawMessage, out ResponseStream) error {
	return b.Dispatcher().DispatchStream(ctx, action, payload, out)
}

// Tools implements ToolProvider by listing all descriptors from the internal dispatcher.
func (b *BasePlugin) Tools() []ToolDescriptor {
	return b.Dispatcher().Tools()
}

// Capabilities returns standard capabilities for this plugin.
func (b *BasePlugin) Capabilities() []string {
	return []string{CapabilityLifecycle, CapabilityUI, CapabilityAgent}
}

// ModuleIDs returns the module ID as a single-element slice.
func (b *BasePlugin) ModuleIDs() []string {
	return []string{b.id}
}
