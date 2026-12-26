# CLI DevTool & Runtime Supervisor Reference

`cosmos-cli plugin` combines **offline development/debugging tools** (`pkg/ext/devtool`) and **live cluster runtime supervision** (`pkg/ext/supervisor`).

---

## 1. Offline DevTool (`inspect`, `call`, `repl`, `doctor`, `ui-check`)

Auto-detects Sidecar executables, `.wasm` files (including bare `.wasm` binaries without `manifest.json` — automatically detecting Extism modules via `"extism:host/env"` / `"extism:host/user"` imports vs. native `wazero` Reactor modules), or plugin directories containing `manifest.json` (`"runtime": "wazero" | "extism"`) — no `cosmos-star` daemon, Dapr, or NATS required.

### `inspect` — Metadata, Exports & Tool Schema Probe

```bash
cosmos-cli plugin inspect ./my-plugin
cosmos-cli plugin inspect ./weather.wasm
```

Outputs JSON with `kind` (`"wasm"` | `"grpc"`), `name`, `version`, `module_ids`, `capabilities`, `exports`, `tools`, `ui_manifest`, and `memory_limit_pages`.
- For WASM modules exporting `cosmos_handle` (or fallback `handle` in `devtool`), `inspect` automatically calls `{"action":"_tools"}` across both `wazero` and `extism` plugins to populate `tools` with inferred JSON Schemas even without a `manifest.json`.
- For Sidecar directories without a built binary, `devtool` compiles `main.go` on the fly for inspection.

### `call` — Single Action Execution with Sandboxed Overrides

```bash
cosmos-cli plugin call <plugin-path> \
  -a get_weather \
  -d '{"city":"Hangzhou","days":2}' \
  --allow-domain 127.0.0.1,localhost \
  --secret API_KEY=dev-secret \
  --env-file ./.env \
  -t 15s \
  --memory-pages 1024
```

| Flag | Default | Purpose |
| :--- | :--- | :--- |
| `-a, --action` | `"ping"` | Action or method name to invoke |
| `-d, --data` | `"{}"` | JSON input payload |
| `--allow-domain` | `""` | Comma-separated domain suffixes added to WASM `HostSecurityPolicy` |
| `--secret` | `[]` | Mock `KEY=VALUE` entries returned by `cosmos_secret_get` |
| `--env-file` | `""` | `.env` file loaded as mock secrets |
| `-t, --timeout` | `15s` | Invocation timeout |
| `--memory-pages` | `1024` | WASM linear memory cap (64 KB/page; overridden if `manifest.json` sets `memory_limit_pages`) |

Logs (`cosmos_log`) and emitted events (`cosmos_emit_event`) stream to `stderr` while the formatted response JSON prints to `stdout`.

### `repl` — Persistent Stateful & WebSocket Console

```bash
cosmos-cli plugin repl ./my-plugin --allow-domain 127.0.0.1 --secret TOKEN=abc
```

Keeps a single sandbox instance or Sidecar process alive across commands and prints asynchronous `[log <level>]` and `[event: <topic>]` lines as they arrive.

- Meta-commands: `:help`, `:tools`, `:actions`, `:inspect`, `:doctor`, `:exit`, `:quit`
- Invoke syntax: `<action> [json_payload]` (e.g., `get_weather {"city":"Beijing"}`) or raw JSON `{...}`

### `doctor` — Automated Conformance & Leak Check

```bash
cosmos-cli plugin doctor ./my-plugin
```

- **WASM checks (`wazero` & `extism`)**: `manifest_file` syntax, `wasm_compile` (by the active `wazero` or `extism` runtime), `wasm_exports` (export instantiation + ABI/runtime init check for resolved export e.g. `cosmos_handle`), `ping_execution`, and `memory_stability` (5 consecutive `ping` calls).
- **Sidecar checks**: `binary_executable`, `grpc_handshake` & capabilities, `ui_manifest` (`GetUIManifest` if UI capability declared), and `unknown_action_tolerance`.

### `ui-check` — UI Plugin Conformance, Theme, Debug Isolation & Lightweight Gate

```bash
cosmos-cli plugin ui-check ./my-ui-plugin
cosmos-cli plugin ui-check ./my-ui-plugin --strict --max-gzip-kb 500
cosmos-cli plugin ui-check ./my-ui-plugin --json
```

Auto-discovers built assets (`pkg/plugin/dist`, `frontend/dist`, `web/dist`, `dist`, `assets`, or `<plugin-dir>`) and source (`frontend/src`, `web/src`, `src`) and runs **7 static checks**:

| Check ID | Severity | What It Verifies |
| :--- | :--- | :--- |
| `single-header` | `fail` | Handles `?cosmos_host_header=1` to avoid duplicate headers when embedded in Cosmos-Assistant |
| `theme-adaptation` | `fail` | Handles `?theme=light\|dark` / `data-theme` / `cosmos:theme:updated` postMessage |
| `no-software-blur` | `fail` | Zero `backdrop-filter: blur(...)` in CSS/HTML/TSX (avoids WebKitGTK software compositing spikes) |
| `debug-isolation` | `fail` | Any plugin debug UI (`.debug-panel`, debug drawers, etc.) must be gated by `cosmos_debug=1` / `cosmos:debug:updated` so normal mode never leaks debug info |
| `no-native-dialogs` | `warn` | Avoids blocking `window.alert()` / `window.confirm()` calls |
| `offline-assets` | `warn` | No external HTTP/HTTPS CDN `<script>` or `<link>` tags in HTML |
| `bundle-size` | `warn` | Total gzip-compressed static UI assets stay within `--max-gzip-kb` (default `500` KB) |

Passing `--strict` returns a non-zero exit code whenever any `fail` rule triggers, suitable for CI and release gates.

---

## 2. Live Cluster Supervision (`ext.Supervisor`)

In a running `cosmos-star` node, `ext.Supervisor` manages plugin runtime state (treating both `"wazero"` and `"extism"` plugins uniformly under `wasm` kind), persists autostart preferences to `supervisor_state.json`, and atomically binds/unbinds AI Agent tools in `domourtool` on state transitions.

### State Machine

`installed` -> `starting` -> `running` -> `stopping` -> `stopped` / `error` / `crash_loop_backoff`

- **Atomic tool lifecycle**: `Start` / `Enable` registers plugin tools into `domourtool`; `Stop` / `Disable` / start failures immediately unregister them to prevent LLM tool hallucinations.
- **CrashLoopBackOff**: 3 start failures within a 60-second window place the plugin into `crash_loop_backoff`, halting automatic restarts. Fix the underlying config/artifact and run `cosmos-cli plugin restart <id>` to reset the crash window and restart.
- **Boot recovery**: Plugins marked `enabled: true` via `enable` are persisted in `supervisor_state.json` and automatically started by `AutoStartEnabled` on node boot.

### CLI Commands & AI Agent Tools

| CLI Command | Agent Tool (`domourtool`) | API Action | Description |
| :--- | :--- | :--- | :--- |
| `cosmos-cli plugin list` | `cosmos.plugin_list` | `ListPlugins` | Show discovered plugins, states, uptime, and bound tools |
| `cosmos-cli plugin start <id>` | `cosmos.plugin_start` | `StartPlugin` | Start plugin and bind its Agent tools |
| `cosmos-cli plugin stop <id>` | `cosmos.plugin_stop` | `StopPlugin` | Unbind tools and gracefully stop subprocess / WASM resident |
| `cosmos-cli plugin restart <id>` | — | `RestartPlugin` | Stop, clear crash history, and start cleanly |
| `cosmos-cli plugin enable <id>` | `cosmos.plugin_enable` | `EnablePlugin` | Persist `enabled: true` and start immediately |
| `cosmos-cli plugin disable <id>` | `cosmos.plugin_disable` | `DisablePlugin` | Persist `enabled: false` and stop cleanly |
| `cosmos-cli plugin diagnose <id>` | `cosmos.plugin_diagnose` | `DiagnosePlugin` | Inspect `runtime_state`, `ping_latency` (warns > 500 ms), and `tool_registration` |
