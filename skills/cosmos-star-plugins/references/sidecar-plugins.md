# Sidecar (gRPC Subprocess) Plugin Reference

Sidecar plugins are standalone executable binaries launched by `cosmos-star` as child processes via `hashicorp/go-plugin` over gRPC (`cosmos.v1.CosmosPluginService`).

## 1. Directory Layout & `manifest.json`

Install under `~/.cosmos-star/extensions/sidecar/<plugin-name>/` (or `{dataDir}/extensions/sidecar/<plugin-name>/`):

```text
my-sidecar/
├── manifest.json       # Required discovery manifest
├── my-sidecar          # Executable binary referenced by "src"
└── skills/             # Optional: *.md Domour skill files auto-registered on load
    └── my-skill.md
```

```json
{
  "name": "weather-plugin",
  "version": "1.0.0",
  "src": "weather-plugin",
  "provides": [
    {
      "id": "rw.qtopie.cosmos.weather",
      "capabilities": ["tool.weather"]
    }
  ]
}
```

Optional pre-parsed hint fields in `manifest.json` (the plugin's `GetUIManifest` RPC is authoritative at runtime): `entrypoint`, `methods`, `shortcuts`, `widget`, `settings_schema_json`, `agent_tools`.

## 2. Go SDK (`github.com/qtopie/cosmos-plugin-sdk/pluginsdk`)

### Pattern A: `BasePlugin` + Caddy-Style `Context` (Recommended)

Embed `pluginsdk.BasePlugin` (which satisfies `pluginsdk.Provisioner`, `pluginsdk.Starter`, `pluginsdk.Stopper`, `pluginsdk.Destroyer`, `pluginsdk.Invoker`, `pluginsdk.Streamer`, `pluginsdk.ToolProvider`, `Plugin.Capabilities`, and `Plugin.ModuleIDs`). `grpcServer.Dispatch` automatically bridges `provision`/`start`/`stop`, action invocations, and a built-in `ping` fallback (including `sdk_version` & `abi_version`) to `BasePlugin` — no extra `LifecyclePlugin` or `CustomDispatcher` boilerplate is required.

`ctx.HandleInvoke(action, description, handler)` accepts:
1. `pluginsdk.InvokeHandler`: `func(context.Context, json.RawMessage) (json.RawMessage, error)`
2. Typed struct handler: `func(context.Context, Req) (Resp, error)` — derives JSON Schema automatically
3. Parameterless handler: `func(context.Context) (Resp, error)`

Struct tag rules for automatic JSON Schema generation (`pluginsdk/infer.go`):
- `json:"field,omitempty"` — field name (`json:"-"` skips); without `omitempty` or `default` on a non-pointer field, the field is added to `required`.
- Description tag precedence: `desc` > `description` > `jsonschema:"description=..."` > `agent:"desc=..."`.
- Default value tag precedence: `default` > `agent:"default=..."`.

Reference implementation: `examples/weather-go/main.go`.

### Pattern B: Custom Micro-Frontend (`UIPlugin` + `AgentPlugin`)

When serving custom HTML/JS/CSS assets (for example via `//go:embed dist/*`), implement `pluginsdk.UIPlugin`. This is **required** if `manifest.json` declares `"capabilities": ["ui", ...]` to avoid 404 errors when opened in Cosmos-Assistant:
- `GetUIManifest(ctx, moduleID) (*pluginsdk.UIManifest, error)` — return a manifest with `Entrypoint: "index.html"`, and call `pluginsdk.EnhanceUIManifest(p, manifest)` to merge `AgentTools()` automatically.
- `GetAsset(ctx, moduleID, path) (content []byte, contentType string, err error)` — return bytes for `/index.html`, `/assets/...` from the embedded filesystem (return `""` for `contentType` to let the host infer by file extension).
- `Invoke(ctx, moduleID, method, argsJSON) (string, error)` — delegate to `p.Dispatcher().DispatchInvoke(ctx, method, json.RawMessage(argsJSON))` or `pluginsdk.DispatchAgentMethod(p, ctx, method, argsJSON)`.

> ⚠️ **Important**: If your plugin only provides backend AI tools and `CardUIHint` chat cards without a standalone web UI, do **NOT** declare `"ui"` in `manifest.json`. Only declare `"agent"`. Declaring `"ui"` informs the host to render an entry in the navigation bar and load `index.html`.

If using `pluginsdk.AgentPlugin`, declare tools with generics:
- `pluginsdk.InferTool[Req, Resp](name, description, fn)`
- `pluginsdk.InferToolNoInput[Resp](name, description, fn)`

### Standalone TCP Debug Mode

`pluginsdk.Serve(impl)` runs under `hashicorp/go-plugin` when launched by the host (`COSMOS_PLUGIN=cosmos-star-v2`). To debug directly over TCP without `go-plugin`, unset `COSMOS_PLUGIN` and set `PORT=50051`.

## 3. Mesh State, Events & RPC (`starclient`)

Use `github.com/qtopie/cosmos-plugin-sdk/starclient` (`pluginsdk.Star()` or `ctx.Star()` in `Provision`). It reads `DAPR_HTTP_ENDPOINT` / `DAPR_HTTP_PORT` (default `http://127.0.0.1:3500`) without requiring Dapr Go SDK imports:

```go
client := pluginsdk.Star()

// Strongly-typed KV state with optimistic-lock CAS retries
state := starclient.NewTypedState[MyState](client, starclient.DefaultStateStore, "myplugin:state")
val, etag, err := state.Get(ctx)
err = state.Update(ctx, func(s *MyState) error {
	s.Counter++
	return nil
})

// Pub/Sub events (exact topic or "*")
err = client.Events().Publish(ctx, "myplugin.updated", map[string]any{"count": 1})
sub, err := client.Events().Subscribe(ctx, "tasks.*", func(ctx context.Context, topic string, payload []byte) error {
	return nil
})
defer sub.Unsubscribe()

// Adaptive local fast-path or remote Dapr P2P invocation
respBytes, err := client.Invoke(ctx, "target-app-id", "method_name", reqPayload)
```

For unit tests without a running node or Dapr, pass `starclient.NewMockClient()`.

## 4. UI Integration & Bundled Skills

### Universal 4-Level Slot Topology (`SlotKind`)

| Slot | Legacy `target_slots` Mapping | Target Surface |
| :--- | :--- | :--- |
| `tile` | `chat_dock`, `dashboard` | Compact capsule / status metric (dock, popup header) |
| `inline` | `chat_inline` | Embedded inside AI chat stream / document flow |
| `panel` | `dashboard` | Sidebar drawer (desktop drawer, Chrome SidePanel, VSCode ActivityBar) |
| `full` | `portal` | Full window / browser tab / main canvas |

Use `pluginsdk.NormalizeSlots(targetSlots, slots)` to keep `Slots` and legacy `TargetSlots` synchronized.

### Zero-JS Native Cards (`CardUIHint`)

Embed `*pluginsdk.CardUIHint` (`Template`, `Title`, `Icon`, `Metrics`, `Actions`) directly inside action JSON responses (see `examples/weather-go/main.go`). Hosts render native components with zero iframe overhead.

### Micro-Frontend HTTP Gateway & Asset Sandbox

`pkg/ext/registry/assets.go` and `pkg/ext/runtime/gateway.go` expose host-agnostic endpoints with `Access-Control-Allow-Origin: *`, `Content-Security-Policy: frame-ancestors * 'self' chrome-extension: vscode-webview: http: https:;`, and `..` path-traversal rejection:

- **Assets**: `GET /plugins/{pluginID}/assets/{path...}` (defaults to `index.html`)
- **Unary RPC**: `POST /plugins/{pluginID}/api/invoke`
  ```ts
  const res = await fetch(`/plugins/${pluginID}/api/invoke`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ method: 'get_weather', params: { city: 'Hangzhou' } }),
  }).then(r => r.json()); // { success: true, data: ... }
  ```
- **Streaming (SSE)**: `GET /plugins/{pluginID}/api/stream?action=<action>`

### Bundled AI Skills (`skills/*.md`)

Markdown files in `<plugin-dir>/skills/` are parsed on `LoadAll`. Declare `name`, `description`, `intent_tags`, and `tools` in YAML frontmatter. When a tool name contains `.` (e.g., `weather.get_weather`), the host invokes the suffix after the last dot (`get_weather`).

### WebMCP UI Tools (`navigator.modelContext`)

Backend domain logic (`HandleInvoke` / WASM `_tools`, registered under `<pluginID>.<tool>`) and live UI view controls (`<pluginID>.ui.<tool>`) are cleanly separated:

1. **Standard W3C API**: Plugin UI pages register live view controls directly via `navigator.modelContext.registerTool(def, { signal })` (pass an `AbortController.signal` tied to unmount / `pagehide` so tools unregister automatically when hidden).
2. **Automatic Host Shim (`/plugins/_sdk/webmcp-shim.js`)**: `pkg/ext/registry.AssetHandler` automatically serves `/plugins/_sdk/webmcp-shim.js` and idempotently injects `<script src="/plugins/_sdk/webmcp-shim.js"></script>` into plugin HTML entrypoints. Native `navigator.modelContext` (if present in the browser) is preserved and mirrored, while embedded hosts receive tools via `postMessage` + `/plugins/_webmcp/*` into `domourtool` as `<pluginID>.ui.<tool>` (with no short-name collision and automatic cleanup when the frame or host disconnects).
3. **Minimal Example (Plain JS or React `useWebMCPTool`)**:
   ```javascript
   const ac = new AbortController();
   window.addEventListener('pagehide', () => ac.abort(), { once: true });

   navigator.modelContext?.registerTool({
     name: 'open_note',
     description: 'Open a specific note in the currently visible DomourNote UI',
     inputSchema: { type: 'object', properties: { note_id: { type: 'string' } }, required: ['note_id'] },
     execute: async ({ note_id }) => {
       await openNote(note_id);
       return { content: [{ type: 'text', text: `Opened ${note_id}` }] };
     },
   }, { signal: ac.signal });
   ```

### 4.1 Host UI Contract (`cosmos_host_header`, Theme, Debug Isolation)

When Cosmos-Assistant mounts a UI plugin iframe, it injects URL query params `?theme=light|dark&cosmos_frame_id=...&cosmos_debug=0|1&cosmos_host_header=1` and pushes live updates via `postMessage`:
- `{ type: 'cosmos:theme:updated', theme: 'light' | 'dark' }`
- `{ type: 'cosmos:debug:updated', debug: boolean }` (always `false` / `cosmos_debug=0` in normal production mode; only `true` in dev debug mode or dedicated Debug WebServer)

Validate compliance before packaging with `cosmos-cli plugin ui-check <plugin-dir> --strict`.

## 5. Cross-Language Sidecar Contract (Rust / Python / Node.js)

Any language implementing gRPC + `hashicorp/go-plugin` protocol v2 can serve as a Sidecar:

1. Verify `COSMOS_PLUGIN=cosmos-star-v2` in the environment.
2. Start a gRPC server implementing `cosmos.v1.CosmosPluginService` (`proto/cosmos/v1/plugin.proto`) and standard `grpc.health.v1.Health` (`SERVING`).
3. Print exactly one handshake line to **stdout** and flush immediately (route all logs to **stderr**):
   ```text
   1|2|tcp|127.0.0.1:<port>|grpc
   ```
4. Implement RPCs:
   - `GetCapabilities(Empty) -> CapabilitiesResponse` (`capabilities`: e.g., `["lifecycle"]` or `["lifecycle","ui"]`, `module_ids`, `name`, `version`)
   - `Dispatch(PluginDispatchRequest{module_id, operation, config}) -> PluginDispatchResponse{error, result}` (`operation`: `"provision"`, `"start"`, `"stop"`, `"ping"`, and custom actions)
   - If `"ui"` is declared: `GetUIManifest`, `GetAsset`, `Invoke`.
