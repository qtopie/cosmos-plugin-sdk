---
name: cosmos-star-plugins
description: >-
  Guide for developing, debugging, packaging, and operating Cosmos-Star external
  plugins (Sidecar gRPC subprocesses and WebAssembly WASI Reactor / Extism
  polyglot modules). Use this skill when the user asks to create, modify,
  build, test, troubleshoot, or deploy a Cosmos-Star Sidecar or WASM plugin,
  wire plugin AI Agent tools or UI cards/widgets, or run `cosmos-cli plugin`
  devtool and supervisor commands.
---

# Cosmos-Star Plugin Development (Sidecar & WASM)

Cosmos-Star loads external plugins from `{dataDir}/extensions/` (default `~/.cosmos-star/extensions/`):

- **Sidecar (`extensions/sidecar/<name>/`)**: Independent executable subprocesses communicating over gRPC (`hashicorp/go-plugin`, `cosmos.v1.CosmosPluginService`).
- **WASM (`extensions/wasm/<name>/`)**: Sandboxed WASI Preview 1 WebAssembly modules executed in pure Go (zero CGO; AOT JIT on `amd64`/`arm64`, automatic Interpreter fallback on `riscv64`) via two unified runtimes:
  - **`"runtime": "wazero"`**: Native Go single-source `pluginsdk.BasePlugin` (Simplified Mode) or low-level `cosmos.host` Reactor ABI (including Managed WebSockets).
  - **`"runtime": "extism"`**: Polyglot WASM via `github.com/extism/go-sdk` (over `wazero`) for JavaScript/TypeScript, Rust, Python, Go, C, and Zig.

## 1. Choosing Sidecar vs. WASM (Unified Contract)

| Criterion | Sidecar (gRPC Subprocess) | WASM — Polyglot (`"runtime": "extism"`) | WASM — Native (`"runtime": "wazero"`) |
| :--- | :--- | :--- | :--- |
| **Languages / Style** | Go (`pluginsdk.BasePlugin` + `Serve`) or any gRPC language | JS/TS (`extism-js`), Rust (`extism-pdk`), Python (`extism-py`), Go, C/Zig | **Simplified (~80%)**: same Go `pluginsdk.BasePlugin` + `MountWASM`/`Serve`<br>**Full ABI (~20%)**: `wasmsdk` `malloc`/`free` + `cosmos.host` |
| **Default Entrypoint** | gRPC `CosmosPluginService` | `cosmos_handle` (omitted `"export"` defaults here; `devtool` also probes `"handle"`) | `cosmos_handle` (auto-exported by `BasePlugin`; or custom `//go:wasmexport`) |
| **Isolation** | OS process boundary | Linear-memory & capability sandbox (`extism/go-sdk` + `wazero`) | Linear-memory & capability sandbox (`wazero`) |
| **Startup / Footprint** | ~100–300 ms / ~10–30 MB RSS | < 5 ms / ~2–4 MB (default cap: 1024 pages = 64 MB, 5s call timeout) | < 5 ms / ~2–4 MB (default cap: 1024 pages = 64 MB, 5s call timeout) |
| **Network & Capabilities** | Full OS/FS/sockets + Dapr mesh (`starclient`), custom micro-frontends (`UIPlugin`), `skills/*.md` | No raw FS/sockets; HTTP via Extism `AllowedHosts` synced to `HostSecurityPolicy`, `extism:host/user` events & secrets, JSON `ui_hint` | No raw FS/sockets; HTTP & Managed WS (`cosmos_ws_*`) via `cosmos.host` `HostSecurityPolicy`, `ui_hint`, multi-export `.wasm` |

> **Unified WASM UX**: Both `"wazero"` and `"extism"` plugins share `manifest.json`, default export `"cosmos_handle"`, JSON `{"action": ...}` routing (with `"ping"`, `"_tools"`, and `"ui_hint"` conventions), `Provision` config delivery, shared `HostSecurityPolicy` SSRF allowlist, `cosmos-cli plugin` tooling, and `ext.Supervisor` management.

## 2. Quickstart: Single-Source Go `BasePlugin` & Polyglot WASM

For Go plugins (~80% use case), write domain logic once with `pluginsdk.BasePlugin` and Caddy-style `ProvisionContext` (zero `switch action`, zero manual JSON Schema, zero `malloc`/`free` pointers):

```go
package main

import (
	"context"

	"github.com/qtopie/cosmos-plugin-sdk/pluginsdk"
)

type GreetArgs struct {
	Name string `json:"name" desc:"Target user name" default:"Explorer"`
}

type GreetResp struct {
	Message string                `json:"message"`
	UIHint  *pluginsdk.CardUIHint `json:"ui_hint,omitempty"`
}

type GreeterPlugin struct {
	pluginsdk.BasePlugin
	prefix string
}

func NewGreeter() *GreeterPlugin {
	p := &GreeterPlugin{
		BasePlugin: pluginsdk.NewBase("ext.demo.greeter", "Greeter", "1.0.0", pluginsdk.TypeSidecar),
		prefix:     "Hello",
	}
	_ = p.Provision(p.ProvisionContext(nil))
	return p
}

func (p *GreeterPlugin) Provision(ctx pluginsdk.Context) error {
	var cfg struct {
		Prefix string `json:"prefix"`
	}
	if err := ctx.LoadConfig(&cfg); err != nil {
		return err
	}
	if cfg.Prefix != "" {
		p.prefix = cfg.Prefix
	}
	ctx.HandleInvoke("greet", "Greet a user by name", p.Greet)
	return nil
}

func (p *GreeterPlugin) Greet(_ context.Context, args GreetArgs) (GreetResp, error) {
	return GreetResp{
		Message: p.prefix + ", " + args.Name + "!",
		UIHint: &pluginsdk.CardUIHint{
			Template: "metric",
			Title:    "Greeter",
			Metrics:  []pluginsdk.CardMetric{{Key: "greeting", Label: "Last Greeting", Value: args.Name}},
			Actions:  []pluginsdk.CardAction{{Label: "Greet Again", Method: "greet", Variant: "primary"}},
		},
	}, nil
}

var instance = NewGreeter()

func init() { pluginsdk.MountWASM(instance) } // no-op on non-WASM; registers Reactor on wasip1/wasm
func main() { pluginsdk.Serve(instance) }    // starts gRPC Sidecar on host; mounts WASM on wasip1/wasm
```

### Build & Manifest (`manifest.json`)

Compile Go to either runtime (WASM builds isolate `hashicorp/go-plugin` and `google.golang.org/grpc` via build tags), or compile any Extism PDK language (JS/TS, Rust, Python, C/Zig) exporting `cosmos_handle`:

```bash
# Sidecar binary
go build -o greeter .

# Native Wazero WASI Reactor (Go 1.26.0; requires Go 1.24+)
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o greeter.wasm .
```

Place `manifest.json` (never `plugin.json`) alongside the artifact:

- **Sidecar** (`~/.cosmos-star/extensions/sidecar/greeter/manifest.json`):
  ```json
  {
    "schema_version": "v1",
    "sdk_version": ">=0.1.0 <0.2.0",
    "name": "greeter",
    "version": "1.0.0",
    "src": "greeter",
    "provides": [{ "id": "ext.demo.greeter", "capabilities": ["tool.greeter", "agent"] }]
  }
  ```
- **WASM** (`~/.cosmos-star/extensions/wasm/greeter/manifest.json` — set `"runtime": "wazero"` for Go `BasePlugin`/Reactor, or `"runtime": "extism"` for polyglot PDKs; omitted `"export"` defaults to `"cosmos_handle"`):
  ```json
  {
    "schema_version": "v1",
    "sdk_version": ">=0.1.0 <0.2.0",
    "name": "greeter",
    "version": "1.0.0",
    "src": "greeter.wasm",
    "runtime": "extism",
    "provides": [{ "id": "ext.demo.greeter", "capabilities": ["tool.greeter", "agent"] }]
  }
  ```

For Rust (`extism-pdk`), JavaScript/TypeScript (`extism-js`), and Python (`extism-py`) templates + `extism:host/user` signatures, see [wasm-plugins.md](./references/wasm-plugins.md).

### 2.1 Micro-Frontend Fullpage & Widget Plugin (`capabilities: ["ui", "agent"]`)

When a plugin should appear as a **standalone page/application in the Cosmos-Assistant left navigation bar** (or render embeddable widgets), you **MUST** declare `"ui"` in `provides[].capabilities` and implement `pluginsdk.UIPlugin`:

```go
package main

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"path"
	"strings"

	"github.com/qtopie/cosmos-plugin-sdk/pluginsdk"
)

//go:embed dist/*
var distFS embed.FS

type DashboardPlugin struct {
	pluginsdk.BasePlugin
}

func NewDashboard() *DashboardPlugin {
	p := &DashboardPlugin{
		BasePlugin: pluginsdk.NewBase("ext.demo.dashboard", "Dashboard", "1.0.0", pluginsdk.TypeSidecar),
	}
	_ = p.Provision(p.ProvisionContext(nil))
	return p
}

// 1. Return UI manifest with Entrypoint "index.html" and shortcuts
func (p *DashboardPlugin) GetUIManifest(_ context.Context, _ string) (*pluginsdk.UIManifest, error) {
	manifest := &pluginsdk.UIManifest{
		ID:         "ext.demo.dashboard",
		Name:       "Dashboard",
		Version:    "1.0.0",
		Entrypoint: "index.html",
	}
	return pluginsdk.EnhanceUIManifest(p, manifest), nil
}

// 2. Serve embedded HTML/JS/CSS assets via GetAsset (prevents 404 in iframe)
func (p *DashboardPlugin) GetAsset(_ context.Context, _ string, assetPath string) ([]byte, string, error) {
	cleaned := strings.TrimPrefix(path.Clean("/"+assetPath), "/")
	if cleaned == "" || strings.HasPrefix(cleaned, "../") {
		cleaned = "index.html"
	}
	content, err := distFS.ReadFile(path.Join("dist", cleaned))
	if err != nil {
		return nil, "", fs.ErrNotExist
	}
	return content, "", nil
}

// 3. Dispatch iframe frontend window.PluginManager.invoke(...) calls
func (p *DashboardPlugin) Invoke(ctx context.Context, _ string, method string, argsJSON string) (string, error) {
	var payload json.RawMessage
	if argsJSON != "" {
		payload = json.RawMessage(argsJSON)
	} else {
		payload = json.RawMessage("{}")
	}
	res, err := p.Dispatcher().DispatchInvoke(ctx, method, payload)
	if err != nil {
		return "", err
	}
	return string(res), nil
}

func main() {
	pluginsdk.Serve(NewDashboard())
}
```

Corresponding `manifest.json` with `"ui"`:
```json
{
  "schema_version": "v1",
  "name": "dashboard",
  "version": "1.0.0",
  "src": "dashboard",
  "provides": [{ "id": "ext.demo.dashboard", "capabilities": ["ui", "agent"] }]
}
```

## 3. Validate & Operate (`cosmos-cli plugin`)

Test offline without starting `cosmos-star`, Dapr, or NATS (works identically for Sidecar, `wazero` `.wasm`, and bare `extism` `.wasm`):

```bash
cosmos-cli plugin inspect ./greeter.wasm
cosmos-cli plugin call ./greeter.wasm -a ping -d '{}'
cosmos-cli plugin call ./greeter.wasm -a greet -d '{"name":"Alice"}'
cosmos-cli plugin doctor ./greeter.wasm
```

Deploy into `~/.cosmos-star/extensions/{sidecar,wasm}/<name>/` and manage on a live node:

```bash
cosmos-cli plugin list
cosmos-cli plugin start ext.demo.greeter
cosmos-cli plugin diagnose ext.demo.greeter
cosmos-cli plugin enable ext.demo.greeter   # persists autostart + starts now
```

## 4. Critical Rules & Pitfalls

- **Always use `manifest.json`** (never `plugin.json`). Optional `"schema_version"` (`"v1"`), `"sdk_version"` (SemVer range e.g. `">=0.1.0 <0.2.0"`), and `"abi_version"` are pre-checked by hosts on load.
- **Keep `"extism"` and `"wazero"` contracts consistent**: export `cosmos_handle` so omitted `"export"` works across both `Loader`/`Supervisor` and `devtool` (or explicitly set `"export"` in `manifest.json` if using `"handle"` or a custom symbol).
- **Always build Go WASM as a WASI Reactor** (`-buildmode=c-shared`): both `wazero` and `extism` expect Reactor `_initialize`, not `_start` CLI binaries (`Go 1.26.0` is used across `cosmos-plugin-sdk`).
- **Health probe & error tolerance**: `BasePlugin` auto-provides `ping` (with `sdk_version` / `abi_version`) and `_tools` in both Sidecar `Dispatch` and WASM `cosmos_handle`, and exports `cosmos_abi_version`. In custom `wazero` Reactor or Extism polyglot plugins, implement `action: "ping"` (`{"status":"ok",...}`), `action: "_tools"`, and return JSON errors without panicking/trapping so `inspect`, `doctor`, and `Diagnose` pass.
- **WASM outbound allowlist**: `127.0.0.1` and `localhost` are blocked by default across both `wazero` (`ErrHostForbiddenDomain`) and `extism` (`AllowedHosts`). Pass `--allow-domain 127.0.0.1,localhost` during local `call`/`repl` testing.
- **WASM memory ownership (low-level `wazero` ABI only)**: Keep `malloc` buffers pinned until `free`, and always `free(outPtr)` after reading packed `(ptr<<32 | len)` values from `cosmos.host` (`github.com/qtopie/cosmos-plugin-sdk/wasmsdk` handles this automatically; Extism PDKs manage linear memory automatically).
- **UI vs. Agent Capability Boundary & 404 Prevention**:
  - **`"agent"` capability**: Use when the plugin exposes AI tools and/or conversational `CardUIHint` cards in chat. **Do NOT declare `"ui"`** if there is no web frontend.
  - **`"ui"` capability**: Declares that the plugin provides a web micro-frontend to be rendered in an Iframe/WebView when clicked in the Cosmos-Assistant left navigation bar. **STRICT REQUIREMENT**: Any plugin declaring `"ui"` **MUST** implement `pluginsdk.UIPlugin` (`GetUIManifest`, `GetAsset`, `Invoke`) and embed its web build directory containing `index.html`. If `"ui"` is declared without implementing `GetAsset`, clicking the plugin in the desktop navigation bar will fail with `404 page not found`.
- **AI-First Plugin Architecture (Tools for AI, Clean Display for UI)**:
  - **Expose rich operational capabilities as AI tools & `skills/*.md`**: Data synthesis, complex creation/scheduling, multi-step analysis, and archival mutations belong in backend plugin tools (`RegisterTool`) so the AI Agent can execute them conversationally or on a schedule.
  - **Keep the Web UI (`"ui"`) clean and display-focused**: Avoid cluttering micro-frontends with heavy multi-field configuration/creation forms. Focus the UI on high-value real-time visualization, concise status indicators, filtering, historical timelines/snapshots, and lightweight annotations—making it effortless to scan and use.
- **Bundled Micro-Frontends & WebMCP UI Tools**: Sidecars declaring `UIPlugin` serve embedded assets via `/plugins/{id}/assets/*` (CORS/CSP enabled; `/plugins/{id}/api/invoke` returns `{success, data, error}`). For live UI interactions (tab switching, item selection, visible context), register tools inside the iframe using standard W3C **`navigator.modelContext.registerTool(def, { signal })`** — `AssetHandler` automatically injects `/plugins/_sdk/webmcp-shim.js`, mirroring them safely into `domourtool` as `<pluginID>.ui.<tool>` for the active mount lifecycle (distinct from backend `<pluginID>.<tool>`).
- **Observability**: Use W3C `traceparent` (never legacy `x-trace-id`), `log/slog` in Sidecars, `wasmsdk.Log` (`cosmos_log`) in `wazero`, or standard PDK loggers in `extism`, and keep shutdown paths non-blocking.
- **Cluster Federation Skill Activation**: Federated plugin skills are registered as **`plugin:<plugin_id>`** (e.g., `plugin:rw.qtopie.cosmos.laicai`, `plugin:ext.chat.telegrambot`). In scheduled `autopilot:` / `goal:` tasks, explicitly call `activate_skill("plugin:<plugin_id>")` before invoking remote plugin tools (short names like `"laicai"` do not match). For deterministic calls that should bypass skill gating, prefer direct `tool:` steps.
- **Debugging Federated Visibility**: `ListTools` and `ListSkills` return only local `native` entries by default. Always pass `{"include_federated": true}` when inspecting cluster-wide plugin tools/skills and their `providers`.
- **Scheduler Payload Encoding (Dapr HTTP Jobs API)**: `POST /v1.0-alpha1/jobs/...` wraps JSON `data` as a Protobuf `google.protobuf.Struct`, which fails `json.Unmarshal` inside `HandleScheduledJobExecution`. Register scheduled jobs via `cosmos-star` TaskEngine / gRPC or persist raw UTF-8 JSON bytes in the job store; omit `due_time` only on cron expressions supported by `NextScheduleTime` (`@every`, `@daily`, 5-field cron).

## 5. Deep-Dive References

- **Sidecar Plugins (Go SDK, `starclient`, Micro-Frontends, Bundled Skills, Cross-Language gRPC)**: [sidecar-plugins.md](./references/sidecar-plugins.md)
- **WASM Plugins (Unified Contract, Polyglot Extism JS/Rust/Python/Go, Native Wazero `BasePlugin` & Reactor WebSockets)**: [wasm-plugins.md](./references/wasm-plugins.md)
- **CLI DevTool & Supervisor Operations (`inspect`, `call`, `repl`, `doctor`, `CrashLoopBackOff`)**: [cli-and-operations.md](./references/cli-and-operations.md)
