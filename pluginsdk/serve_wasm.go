//go:build wasip1 || wasm

package pluginsdk

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/qtopie/cosmos-plugin-sdk/wasmsdk"
)

var (
	wasmMu        sync.RWMutex
	mountedPlugin Plugin
)

// MountWASM registers impl as the active WASI Reactor target for simplified WASM mode.
func MountWASM(impl Plugin) {
	wasmMu.Lock()
	mountedPlugin = impl
	wasmMu.Unlock()
}

// Serve mounts impl into the WASI Reactor runtime and returns immediately.
func Serve(impl Plugin) {
	MountWASM(impl)
}

func getMountedPlugin() Plugin {
	wasmMu.RLock()
	impl := mountedPlugin
	wasmMu.RUnlock()
	return impl
}

//go:wasmexport malloc
func wasmMalloc(size uint32) uint32 {
	return wasmsdk.Malloc(size)
}

//go:wasmexport free
func wasmFree(ptr uint32) {
	wasmsdk.Free(ptr)
}

//go:wasmexport cosmos_abi_version
func wasmABIVersion() uint32 {
	return WASMABIVersion
}

//go:wasmexport cosmos_provision
func wasmProvision(inPtr, inLen uint32) uint32 {
	impl := getMountedPlugin()
	if impl == nil {
		return 1
	}
	cfg := json.RawMessage(wasmsdk.ReadBytes(inPtr, inLen))
	if lp, ok := impl.(LifecyclePlugin); ok {
		if err := lp.Provision(context.Background(), pluginIdentifier(impl), cfg); err != nil {
			return 1
		}
		return 0
	}
	if err := ProvisionWithConfig(impl, cfg); err != nil {
		return 1
	}
	return 0
}

//go:wasmexport cosmos_handle
func wasmHandle(inPtr, inLen uint32) uint64 {
	impl := getMountedPlugin()
	if impl == nil {
		return packWASMError(errors.New("no plugin mounted via pluginsdk.MountWASM"))
	}

	raw := wasmsdk.ReadBytes(inPtr, inLen)
	action, payload := extractWASMInvocation(raw)

	if action == "_tools" {
		if tp, ok := impl.(ToolProvider); ok {
			out, err := json.Marshal(tp.Tools())
			if err != nil {
				return packWASMError(err)
			}
			return wasmsdk.PackBytes(out)
		}
		return wasmsdk.PackBytes([]byte("[]"))
	}

	inv, ok := impl.(Invoker)
	if !ok {
		return packWASMError(errors.New("mounted plugin does not implement pluginsdk.Invoker"))
	}

	res, err := inv.Invoke(context.Background(), action, payload)
	if err != nil {
		if action == "ping" && errors.Is(err, ErrActionNotFound) {
			return wasmsdk.PackBytes(builtInPingJSON(impl, WASMABIVersion))
		}
		return packWASMError(err)
	}
	if len(res) == 0 {
		res = json.RawMessage("{}")
	}
	return wasmsdk.PackBytes(res)
}

func extractWASMInvocation(raw []byte) (string, json.RawMessage) {
	if len(raw) == 0 {
		return "", json.RawMessage("{}")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return "", json.RawMessage(raw)
	}

	var action string
	if rawAct, ok := obj["action"]; ok {
		_ = json.Unmarshal(rawAct, &action)
	}
	if action == "" {
		if rawMethod, ok := obj["method"]; ok {
			_ = json.Unmarshal(rawMethod, &action)
		}
	}

	for _, key := range []string{"params", "payload", "args"} {
		if nested, ok := obj[key]; ok && len(nested) > 0 && string(nested) != "null" {
			return action, nested
		}
	}
	return action, json.RawMessage(raw)
}

func packWASMError(err error) uint64 {
	out, _ := json.Marshal(map[string]string{
		"status": "error",
		"error":  err.Error(),
	})
	return wasmsdk.PackBytes(out)
}
