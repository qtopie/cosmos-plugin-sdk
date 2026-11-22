# WASM Plugin Reference (`wazero` & Polyglot `extism`)

Cosmos-Star executes WebAssembly plugins inside pure-Go sandboxes with zero CGO dependencies:

- **`"runtime": "wazero"`** (`pkg/ext/wasm/runtime/wazero.go`): Direct WASI Preview 1 Reactor engine (`malloc`/`free` + `cosmos.host`), powering single-source Go `pluginsdk.BasePlugin` modules and low-level Reactor / Managed WebSocket plugins.
- **`"runtime": "extism"`** (`pkg/ext/wasm/runtime/extism.go`): Polyglot engine via `github.com/extism/go-sdk` (over `wazero`) for JavaScript/TypeScript, Rust, Python, Go, C, and Zig modules compiled with Extism PDKs.
- **Unified architecture & residency**: Both engines run AOT JIT compilation on `amd64`/`arm64` with automatic Interpreter fallback on `riscv64` (e.g., Milk-V Duo S), cache compiled modules per `<runtime>:<wasmPath>`, keep module instances **resident** across calls, and default to `1024` linear memory pages (`64 MB`) and `5s` execution timeout.

---

## 1. Unified WASM Contract (Shared by `"extism"` and `"wazero"`)

### Directory Layout & `manifest.json`

Install under `~/.cosmos-star/extensions/wasm/<plugin-name>/` (or `{dataDir}/extensions/wasm/<plugin-name>/`):

```text
my-wasm/
├── manifest.json       # Required discovery manifest
├── my_plugin.wasm      # WASI binary (Reactor for wazero; Extism PDK module for extism)
└── config.json         # Optional runtime config (auto_start / action / cookie)
```

```json
{
  "name": "my-wasm",
  "version": "1.0.0",
  "src": "my_plugin.wasm",
  "runtime": "extism",
  "memory_limit_pages": 1024,
  "provides": [
    {
      "id": "ext.wasm.myplugin",
      "capabilities": ["wasm.demo"],
      "description": "Optional LLM tool description (auto-discovered via _tools)",
      "parameters": {
        "type": "object",
        "properties": {
          "action": { "type": "string", "enum": ["ping", "run"] }
        },
        "required": ["action"]
      }
    }
  ]
}
```

- **`"runtime"`**: `"wazero"` (default when omitted) or `"extism"`.
- **`"export"`**: Optional in `provides[]`. `wasm.Loader` defaults omitted `"export"` to `"cosmos_handle"` (`wasm.DefaultExportName`). For maximum consistency across production `Supervisor` and offline `devtool`, export `"cosmos_handle"` in both `wazero` and `extism` plugins (or explicitly declare `"export": "handle"` / `"<custom>"` in `manifest.json`).
- **Optional `config.json`**: On `wasmModule.Start()`, if `auto_start: true`, `action` is set, or `cookie` is present (defaulting `action` to `"start_bot"`), the loader invokes that JSON asynchronously; subsequent `Call` payloads automatically inherit `"cookie"` from `config.json` when omitted.

### Standard JSON Action Protocol (`ping`, `_tools`, `ui_hint`)

Both runtimes pass raw JSON bytes in and expect UTF-8 JSON bytes out.

**Request Envelope Normalization**:
- Action name is read from `"action"` (or fallback `"method"`).
- Arguments may be passed either flat on the top-level JSON object or nested under `"params"`, `"payload"`, or `"args"`.
- **Two Dispatch Styles**:
  1. **Single-Export Router (Default)**: Export `"cosmos_handle"` and register tools in a table/router (handled automatically by `pluginsdk.BasePlugin` in Go, or the lightweight `Router` helpers below in Extism languages) so business handlers never write `if/else` boilerplate for `ping` or `_tools`.
  2. **Direct Multi-Export (`provides[].export`)**: For `.wasm` modules that expose distinct functions per capability (e.g. `"export": "greet"`), declare multiple entries in `manifest.json` `provides[]` so the host calls each exported function directly with zero guest-side action routing.

| Action | Expected Request | Expected Response | Purpose |
| :--- | :--- | :--- | :--- |
| **`ping`** | `{"action":"ping"}` | `{"status":"ok", ...}` | Health probe used by `cosmos-cli plugin doctor` and `Supervisor.Diagnose`. |
| **`_tools`** | `{"action":"_tools"}` | `[{"name":"...","description":"...","input_schema":"{...}","kind":"invoke"}]` | Zero-config `core.ToolDescriptor` array probed by `cosmos-cli plugin inspect`. |
| **`<tool>`** | `{"action":"<tool>", ...}` | JSON object (optionally including `"ui_hint"`) | Tool invocation payload; return `{"status":"error","error":"..."}` rather than panicking/trapping on bad input. |

### Outbound Security Allowlist (`HostSecurityPolicy`)

Outbound network calls in **both** `wazero` (`cosmos_http_request`, `cosmos_ws_connect`) and `extism` (`AllowedHosts`, synced dynamically from `GetHostSecurityPolicy()` on every `Call`) enforce the exact same domain suffix allowlist:

- Loopback hosts (`127.0.0.1`, `localhost`) and unlisted domains are **rejected** by default (`ErrHostForbiddenDomain` / Extism host denial).
- Default allowlisted domain suffixes (`pkg/ext/wasm/runtime/host_funcs.go`): `microsoft.com`, `microsoftonline.com`, `graph.microsoft.com`, `googleapis.com`, `google.com`, `qq.com`, `163.com`, `126.com`, `icloud.com`, `goofish.com`, `taobao.com`, `dingtalk.com`, `alicdn.com`.
- During local CLI development, temporarily permit loopback endpoints via `--allow-domain 127.0.0.1,localhost`.

---

## 2. Polyglot Extism Plugins (`"runtime": "extism"`)

Use `"runtime": "extism"` to write Cosmos-Star plugins in JavaScript/TypeScript, Rust, Python, Go, C, or Zig using official Extism PDKs. All standard Extism host features run out of the box inside Cosmos-Star (`MaxVarBytes`: 1 MiB, `MaxHttpResponseBytes`: 50 MiB, persistent in-instance `Var` state across calls).

### Cosmos-Star Bridges Available to Every Extism Language

1. **Provision Configuration**: When `Provision(rawJSON)` runs, `ExtismRuntime` populates `plugin.Config["_raw_config"] = string(rawJSON)` **and** flattens top-level JSON keys into `plugin.Config[key]` (strings unquoted, other JSON values stored verbatim) so standard PDK `Config::get(...)` works cleanly.
2. **Logging**: Standard Extism PDK logs (`Log::debug/info/warn/error` or `console.log`/`console.error` in JS) automatically bridge into Cosmos-Star `LogHandler` (`slog` / `devtool` `Logs`).
3. **Custom Host Bridges (`extism:host/user`)**: In addition to built-in Extism `Config`, `Var`, `Http`, and `Log`, Cosmos-Star exposes three shared host functions in namespace `"extism:host/user"` (using Extism 64-bit memory offset `i64` handles):

| Namespace | Function | Wasm Signature | Semantics |
| :--- | :--- | :--- | :--- |
| `extism:host/user` | `cosmos_emit_event` | `(payloadPtr: i64) -> ()` | Emits JSON event bytes (include `"topic"` for EventBus routing) to host `EventHandler`. |
| `extism:host/user` | `cosmos_secret_get` | `(keyPtr: i64) -> valPtr: i64` | Reads a secret via `HostSecurityPolicy.SecretGetter`; returns Extism handle `0` if missing/denied. |
| `extism:host/user` | `cosmos_secret_set` | `(keyPtr: i64, valPtr: i64) -> code: i32` | Writes a secret via `HostSecurityPolicy.SecretSetter`; returns `0` on success, `1` on error/denied. |

> Note on Extism `host_fn` memory: Do not use `extismFree` on `cosmos_*` arguments inside guest host wrappers if your PDK automatically manages host-call buffers; check your PDK's host-function docs (`extism/go-pdk`, Rust `#[host_fn]`, etc.).

### Language Examples (Declarative Router — Zero `if/else` Boilerplate)

Instead of manually branching on `"ping"`, `"_tools"`, `"action"`/`"method"`, and nested `"params"` in every plugin, use a tiny declarative router/table per language (mirroring Go's `pluginsdk.BasePlugin`).

#### Rust (`extism-pdk`)

```rust
use extism_pdk::*;
use serde_json::{json, Value};
use std::collections::BTreeMap;

#[host_fn("extism:host/user")]
extern "ExtismHost" {
    fn cosmos_emit_event(payload: &[u8]);
    fn cosmos_secret_get(key: &str) -> String;
    fn cosmos_secret_set(key: &str, val: &str) -> i32;
}

type ToolFn = fn(&Value) -> FnResult<Value>;

struct ToolSpec {
    desc: &'static str,
    schema: &'static str,
    handler: ToolFn,
}

fn dispatch(req: Value, tools: BTreeMap<&'static str, ToolSpec>) -> FnResult<Value> {
    let action = req["action"].as_str().or(req["method"].as_str()).unwrap_or("");
    if action == "_tools" {
        return Ok(Value::Array(tools.iter().map(|(name, t)| {
            json!({"name": name, "description": t.desc, "input_schema": t.schema, "kind": "invoke"})
        }).collect()));
    }
    if let Some(spec) = tools.get(action) {
        let params = ["params", "payload", "args"].iter().find_map(|k| req.get(*k)).unwrap_or(&req);
        return (spec.handler)(params);
    }
    if action == "ping" {
        return Ok(json!({"status": "ok", "runtime": "extism"}));
    }
    Ok(json!({"status": "error", "error": format!("unknown action: {action}")}))
}

fn greet(params: &Value) -> FnResult<Value> {
    let name = params["name"].as_str().unwrap_or("Explorer");
    info!("Rust Extism greet: {name}");
    let count: i64 = var::get("count")?.unwrap_or(0) + 1;
    var::set("count", count)?;
    unsafe { cosmos_emit_event(json!({"topic": "rust.greet", "name": name}).to_string().as_bytes())?; }
    Ok(json!({"message": format!("Hello, {name}!"), "count": count}))
}

#[plugin_fn]
pub fn cosmos_handle(input: Json<Value>) -> FnResult<Json<Value>> {
    let tools = BTreeMap::from([(
        "greet",
        ToolSpec {
            desc: "Greet a user from Rust Extism plugin",
            schema: r#"{"type":"object","properties":{"name":{"type":"string"}}}"#,
            handler: greet,
        },
    )]);
    dispatch(input.0, tools).map(Json)
}
```

Build with: `cargo build --target wasm32-wasip1 --release` (or `--target wasm32-unknown-unknown`).

#### JavaScript / TypeScript (`extism-js`)

```javascript
function createRouter() {
  const tools = new Map();
  return {
    tool(name, description, schema, fn) {
      tools.set(name, { description, schema, fn });
      return this;
    },
    handle() {
      try {
        const req = JSON.parse(Host.inputString() || "{}");
        const action = req.action || req.method || "";
        if (action === "_tools") {
          return Host.outputString(JSON.stringify(
            [...tools].map(([name, t]) => ({
              name, description: t.description, input_schema: JSON.stringify(t.schema), kind: "invoke"
            }))
          ));
        }
        const entry = tools.get(action);
        if (entry) {
          const params = req.params ?? req.payload ?? req.args ?? req;
          return Host.outputString(JSON.stringify(entry.fn(params)));
        }
        if (action === "ping") return Host.outputString(JSON.stringify({ status: "ok", runtime: "extism" }));
        Host.outputString(JSON.stringify({ status: "error", error: `unknown action: ${action}` }));
      } catch (err) {
        Host.outputString(JSON.stringify({ status: "error", error: String(err) }));
      }
      return 0;
    },
  };
}

const router = createRouter().tool(
  "echo",
  "Echo input from JS Extism plugin",
  { type: "object", properties: { msg: { type: "string" } } },
  (params) => {
    const count = (parseInt(Var.getString("count") || "0", 10) || 0) + 1;
    Var.set("count", String(count));
    console.log("JS Extism echo:", params.msg);
    return { msg: params.msg || "", count, prefix: Config.get("prefix") || "" };
  }
);

export function cosmos_handle() { return router.handle(); }
```

Compile with: `extism-js plugin.js -i plugin.d.ts -o my_plugin.wasm`.

#### Python (`extism-py`)

```python
import json
import extism

class Router:
    def __init__(self):
        self._tools = {}

    def tool(self, name, description, schema):
        def decorator(fn):
            self._tools[name] = (description, schema, fn)
            return fn
        return decorator

    def dispatch(self):
        try:
            req = json.loads(extism.input_str() or "{}")
            action = req.get("action") or req.get("method") or ""
            if action == "_tools":
                return extism.output_str(json.dumps([
                    {"name": k, "description": d, "input_schema": json.dumps(s), "kind": "invoke"}
                    for k, (d, s, _) in self._tools.items()
                ]))
            if action in self._tools:
                params = req.get("params") or req.get("payload") or req.get("args") or req
                return extism.output_str(json.dumps(self._tools[action][2](params)))
            if action == "ping":
                return extism.output_str(json.dumps({"status": "ok", "runtime": "extism"}))
            extism.output_str(json.dumps({"status": "error", "error": f"unknown action: {action}"}))
        except Exception as exc:
            extism.output_str(json.dumps({"status": "error", "error": str(exc)}))

router = Router()

@router.tool("analyze", "Analyze payload in Python Extism plugin", {"type": "object", "properties": {"text": {"type": "string"}}})
def analyze(params):
    text = params.get("text", "")
    extism.log(extism.LogLevel.Info, f"Python Extism analyze len={len(text)}")
    return {"length": len(text), "text": text}

@extism.plugin_fn
def cosmos_handle():
    router.dispatch()
```

Compile with: `extism-py plugin.py -o my_plugin.wasm`.

#### Go (`"runtime": "wazero"` vs `extism/go-pdk`)

For Go plugins, prefer **`"runtime": "wazero"` with `pluginsdk.BasePlugin`** (Section 3 Part A) — it builds a single codebase for both Sidecar and WASM, auto-derives JSON Schemas from Go structs, and provides `cosmos.host` Managed WebSockets. Use `github.com/extism/go-pdk` with `"runtime": "extism"` only when you specifically want Extism `Var`/`Http`/`Config` PDK semantics or TinyGo compatibility.

---

## 3. Native Wazero Plugins (`"runtime": "wazero"`)

### Part A: Simplified Mode (~80% Go Use Cases — `pluginsdk.BasePlugin`)

Use `pluginsdk.BasePlugin` + `ctx.HandleInvoke` (see `examples/weather-go/main.go`) so the exact same Go codebase builds as both a Sidecar and a `"wazero"` module without touching pointers, `malloc`/`free`, or `switch action`.

- **Zero heavy dependencies**: `serve_grpc.go` uses `//go:build !wasip1 && !wasm`; WASM builds never import `hashicorp/go-plugin`, `google.golang.org/grpc`, or `google.golang.org/protobuf`.
- **Single-source entry**:
  ```go
  var instance = NewMyPlugin()

  func init() {
      _ = instance.Provision(instance.ProvisionContext(nil))
      pluginsdk.MountWASM(instance) // registers Reactor target on wasip1/wasm; no-op elsewhere
  }

  func main() {
      pluginsdk.Serve(instance) // mounts WASM on wasip1/wasm; runs gRPC server on host OS
  }
  ```
- **Auto-exported Reactor symbols**: `serve_wasm.go` exports `malloc`, `free`, `cosmos_abi_version`, `cosmos_provision`, and `cosmos_handle` automatically.
- **Invocation routing inside `cosmos_handle`**:
  - Extracts `"action"` (or fallback `"method"`) from input JSON; uses nested `"params"`, `"payload"`, or `"args"` if present, otherwise passes the flat JSON object to `Invoker.Invoke`.
  - Built-in `"ping"` returns `{"status":"ok","plugin":"<id>","version":"<ver>","sdk_version":"0.1.0","abi_version":1}` when no custom `"ping"` handler is registered.
  - Built-in `"_tools"` returns `[]pluginsdk.ToolDescriptor` from `ToolProvider.Tools()` for zero-config `inspect` schema discovery.
  - Errors return `{"status":"error","error":"..."}` without triggering a WASM trap.
- **Configuration via `cosmos_provision`**: Non-empty config JSON passed to `wasmModule.Provision(ctx, config)` routes into `cosmos_provision`, calling `ProvisionWithConfig(impl, config)`.
- **Using `cosmos.host` helpers inside `BasePlugin`**: Guard `github.com/qtopie/cosmos-plugin-sdk/wasmsdk` calls (`wasmsdk.Log`, `wasmsdk.HTTPRequest`, `wasmsdk.EmitEvent`, `wasmsdk.WSConnect`) with a `//go:build wasip1 || wasm` helper file (`serve_wasm.go` shares `wasmsdk.Malloc`/`wasmsdk.Free`).

Build command (Go 1.24+ / target `1.26.0`):

```bash
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o my_plugin.wasm .
```

### Part B: Full Reactor ABI Mode (~20% Advanced & Managed WebSockets)

Use the low-level `"wazero"` Reactor ABI (`github.com/qtopie/cosmos-plugin-sdk/wasmsdk`) directly when you need **multiple exports per `.wasm`**, **custom WebSocket `callback_export`/`tick_export` handlers**, or manual linear-memory control.

#### 1. Required Guest Exports (JSON-over-Linear-Memory ABI)

| Export | Signature | Contract |
| :--- | :--- | :--- |
| `_initialize` | `() -> ()` | WASI Preview 1 Reactor init (emitted automatically by `-buildmode=c-shared`) |
| `malloc` | `(size: i32) -> (ptr: i32)` | Allocate `size` bytes in guest linear memory and pin against guest GC |
| `free` | `(ptr: i32) -> ()` | Unpin/release memory allocated by `malloc` |
| `cosmos_abi_version` *(optional)* | `() -> (ver: i32)` | Returns WASM Reactor ABI version (default `1` via `pluginsdk.WASMABIVersion`) |
| `<export>` | `(inPtr: i32, inLen: i32) -> (packed: i64)` | Read JSON `[inPtr : inPtr+inLen]`, write response JSON via `malloc`, return `(uint64(outPtr) << 32) \| uint64(outLen)` |
| `cosmos_provision` *(optional)* | `(cfgPtr: i32, cfgLen: i32) -> (code: i32)` | Optional config hook (`0` = ok, non-zero = error) |

Memory ownership rules:
- Host allocates input via `malloc`, frees `inPtr` after `<export>` returns, and calls `free(outPtr)` after copying returned response bytes.
- Guest **must** call `free(outPtr)` after reading any packed `(ptr << 32 | len)` returned by a `cosmos.host` function (`wasmsdk` handles this automatically).

#### 2. `cosmos.host` Host Functions

All sandboxed host imports belong to WASM module `"cosmos.host"`:

| Import Name | Signature | Go SDK Wrapper (`wasmsdk`) | Notes |
| :--- | :--- | :--- | :--- |
| `cosmos_log` | `(level: i32, ptr: i32, len: i32)` | `wasmsdk.Log(level, msg)` | `0`=Debug, `1`=Info, `2`=Warn, `3`=Error |
| `cosmos_emit_event` | `(ptr: i32, len: i32)` | `wasmsdk.EmitEvent(payload)` | Include `"topic"` in JSON for routing |
| `cosmos_http_request` | `(reqPtr: i32, reqLen: i32) -> i64` | `wasmsdk.HTTPRequest(HTTPRequestPayload)` | Enforces `HostSecurityPolicy`; response includes `SetCookies` |
| `cosmos_secret_get` | `(kPtr: i32, kLen: i32) -> i64` | `wasmsdk.SecretGet(key)` | Returns `(val, ok)` (or `0` when missing/denied) |
| `cosmos_secret_set` | `(kPtr, kLen, vPtr, vLen) -> i32` | `wasmsdk.SecretSet(key, val)` | Returns `nil` on success, error on failure/denied |
| `cosmos_ws_connect` | `(reqPtr: i32, reqLen: i32) -> i64` | `wasmsdk.WSConnect(WSConnectPayload)` | Enforces `HostSecurityPolicy`; opens managed WS |
| `cosmos_ws_send` | `(reqPtr: i32, reqLen: i32) -> i64` | `wasmsdk.WSSend(WSSendPayload)` | Text (`data`) or binary (`is_binary`, `data_b64`) |
| `cosmos_ws_status` | `(reqPtr: i32, reqLen: i32) -> i64` | `wasmsdk.WSStatus(connID)` | Returns `{ok, conn_id, connected, error}` |
| `cosmos_ws_close` | `(reqPtr: i32, reqLen: i32) -> i64` | `wasmsdk.WSClose(WSClosePayload)` | Safe to invoke inside WS callbacks |

#### 3. Managed WebSocket Reactor Callbacks (`wazero`)

Because WASI Preview 1 is single-threaded, `WazeroRuntime` owns WebSocket read/tick goroutines and serializes all callbacks and `Call()` entries with a per-module mutex:

1. Connect via `sdk.WSConnect(sdk.WSConnectPayload{URL, Headers, CallbackExport, TickExport, TickIntervalMs})` (`TickIntervalMs <= 0` with `TickExport != ""` defaults to `15000` ms).
2. Host invokes `CallbackExport` / `TickExport` with JSON `sdk.WSCallbackEvent`:
   ```json
   {
     "type": "message",
     "conn_id": "ws-1",
     "is_binary": false,
     "data": "...",
     "error": ""
   }
   ```
   (`type`: `"message"` | `"closed"` | `"tick"`; binary frames set `is_binary: true` and `"data_b64"`).
3. Inside callbacks, the guest may synchronously call `sdk.WSSend`, `sdk.EmitEvent`, and `sdk.WSClose`.
4. Closing the instance shuts down all managed WebSockets and waits for background loops before closing the WASM module.
