// Package pluginsdk provides the SDK for authoring Cosmos-Star plugins.
//
// Plugins can target either Sidecar subprocesses (gRPC via hashicorp/go-plugin)
// or WebAssembly WASI Reactor modules (via pure-Go wazero) from the exact same
// BasePlugin + Context domain code.
package pluginsdk

import (
	"context"
	"encoding/json"
)

// CapabilityLifecycle indicates the plugin implements Provision/Start/Stop.
const CapabilityLifecycle = "lifecycle"

// CapabilityUI indicates the plugin implements GetUIManifest/GetAsset/Invoke.
const CapabilityUI = "ui"

// CapabilityAgent indicates the plugin exposes AI Agent tools via ToolProvider or AgentPlugin.
const CapabilityAgent = "agent"

// PluginName is the name used to register the plugin in the hashicorp plugin map.
const PluginName = "cosmos_plugin"

// DefaultWASMExport is the standard Reactor entry symbol exported by simplified BasePlugin WASM modules.
const DefaultWASMExport = "cosmos_handle"

// Plugin is the interface every cosmos-star plugin binary must implement.
// It describes the plugin's identity and capabilities.
type Plugin interface {
	Capabilities() []string
	ModuleIDs() []string
	Name() string
	Version() string
}

// LifecyclePlugin extends [Plugin] with explicit module-scoped lifecycle methods.
type LifecyclePlugin interface {
	Plugin

	Provision(ctx context.Context, moduleID string, configJSON json.RawMessage) error
	Start(ctx context.Context, moduleID string) error
	Stop(ctx context.Context, moduleID string) error
}

// CustomDispatcher is an optional interface that LifecyclePlugin implementations
// may also satisfy to handle domain-specific operations beyond lifecycle.
type CustomDispatcher interface {
	Dispatch(ctx context.Context, moduleID string, operation string, payloadJSON json.RawMessage) (json.RawMessage, error)
}

// UIPlugin extends [Plugin] with UI-serving methods.
type UIPlugin interface {
	Plugin

	GetUIManifest(ctx context.Context, moduleID string) (*UIManifest, error)
	GetAsset(ctx context.Context, moduleID string, path string) (content []byte, contentType string, err error)
	Invoke(ctx context.Context, moduleID string, method string, argsJSON string) (resultJSON string, err error)
}

// WidgetDescriptor describes a distinct embeddable micro-UI component provided by a plugin.
type WidgetDescriptor struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Size        string      `json:"size"`                   // "small" | "medium" | "large"
	TargetSlots []string    `json:"target_slots,omitempty"` // legacy: "dashboard" | "chat_dock" | "chat_inline"
	Slots       []SlotKind  `json:"slots,omitempty"`        // universal: "tile" | "inline" | "panel" | "full"
	Entrypoint  string      `json:"entrypoint,omitempty"`
	Card        *CardUIHint `json:"card,omitempty"`
}

// UIManifest describes the UI layer of a plugin.
type UIManifest struct {
	ID                 string                `json:"id"`
	Name               string                `json:"name"`
	Version            string                `json:"version"`
	Entrypoint         string                `json:"entrypoint"`
	Methods            []string              `json:"methods,omitempty"`
	Shortcuts          []Shortcut            `json:"shortcuts,omitempty"`
	Widget             *Widget               `json:"widget,omitempty"`
	Widgets            []WidgetDescriptor    `json:"widgets,omitempty"`
	SettingsSchemaJSON string                `json:"settings_schema_json,omitempty"`
	AgentTools         []AgentToolDescriptor `json:"agent_tools,omitempty"`
}

// Shortcut describes a quick-action button in the host UI.
type Shortcut struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Icon   string `json:"icon"`
	Method string `json:"method"`
}

// Widget describes an embeddable micro-UI component.
type Widget struct {
	ElementTag string `json:"element_tag"`
	ScriptURL  string `json:"script_url"`
	Size       string `json:"size"` // "small" | "medium" | "large"
}

func pluginIdentifier(impl Plugin) string {
	if impl == nil {
		return ""
	}
	if mod, ok := impl.(interface{ ID() string }); ok && mod.ID() != "" {
		return mod.ID()
	}
	if ids := impl.ModuleIDs(); len(ids) > 0 && ids[0] != "" {
		return ids[0]
	}
	return impl.Name()
}

func builtInPingJSON(impl Plugin, abiVersion uint32) json.RawMessage {
	ver := ""
	if impl != nil {
		ver = impl.Version()
	}
	payload := map[string]any{
		"status":      "ok",
		"plugin":      pluginIdentifier(impl),
		"version":     ver,
		"sdk_version": SDKVersion,
	}
	if abiVersion > 0 {
		payload["abi_version"] = abiVersion
	}
	b, _ := json.Marshal(payload)
	return b
}
