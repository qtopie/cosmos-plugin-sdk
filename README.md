# Cosmos Plugin SDK (`github.com/qtopie/cosmos-plugin-sdk`)

Lightweight, open-source SDK and wire contract for building external **Sidecar (gRPC)** and **WebAssembly (WASI Reactor / Extism polyglot)** plugins for Cosmos-Star and Cosmos-Assistant.

- **Go Version**: `1.26.0`
- **License**: Apache-2.0
- **Zero Host Bloat**: `wasmsdk` and `starclient` depend **only on the Go standard library**; `pluginsdk` under `GOOS=wasip1 GOARCH=wasm` excludes `hashicorp/go-plugin`, `google.golang.org/grpc`, and `protobuf`.

## Packages & Assets

- `pluginsdk` — Single-source dual-target `BasePlugin`, Caddy-style `Context` (`HandleInvoke` / `HandleStream`), generics JSON Schema inference (`InferTool`), cross-host `UIManifest` (`SlotKind`, `CardUIHint`), and SemVer/ABI compatibility helpers (`ParseSemVer`, `CheckVersionCompat`).
- `starclient` — 100% stdlib Dapr/Mesh client facade (`TypedState[T]`, `Events()`, `Invoke()`, `MockClient`).
- `wasmsdk` — 100% stdlib WASI Preview 1 Reactor guest ABI helpers (`Malloc`, `Free`, `HTTPRequest`, `WSConnect`/`WSSend`/`WSStatus`/`WSClose`, `SecretGet`/`SecretSet`, `Log`, `EmitEvent`).
- `proto/cosmos/v1/plugin.proto` & `gen/go/cosmos/v1` — Canonical `CosmosPluginService` gRPC contract.
- `js/` — Declarative Extism JS router (`extism-router.js` / `.d.ts`) and W3C WebMCP `navigator.modelContext` TypeScript declarations (`webmcp.d.ts`).
- `schemas/manifest.schema.json` — JSON Schema for `manifest.json`.
- `skills/cosmos-star-plugins/` — Agent Skill for AI coding assistants building & validating Cosmos-Star plugins.
- `examples/` — Single-source Go (`weather-go`), Extism JS (`wordcount-extism-js`), and W3C WebMCP HTML (`ui-webmcp-minimal`).

## Quickstart (Single-Source Go Sidecar + WASM)

```go
package main

import (
	"context"
	"github.com/qtopie/cosmos-plugin-sdk/pluginsdk"
)

type GreetReq struct {
	Name string `json:"name" desc:"Target name" default:"World"`
}

type GreetPlugin struct{ pluginsdk.BasePlugin }

func (p *GreetPlugin) Provision(ctx pluginsdk.Context) error {
	ctx.HandleInvoke("greet", "Greet someone", func(_ context.Context, req GreetReq) (map[string]string, error) {
		return map[string]string{"message": "Hello, " + req.Name}, nil
	})
	return nil
}

func main() {
	p := &GreetPlugin{
		BasePlugin: pluginsdk.NewBase("ext.demo.greeter", "Greeter", "0.1.0", pluginsdk.TypeSidecar),
	}
	_ = p.Provision(p.ProvisionContext(nil))
	pluginsdk.MountWASM(p)
	pluginsdk.Serve(p)
}
```

Build as either target from the exact same source:

```bash
# 1. Native gRPC Sidecar
go build -o greeter .

# 2. Pure-Go Wazero WASI Reactor (.wasm)
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o greeter.wasm .
```
