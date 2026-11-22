# Changelog

All notable changes to `cosmos-plugin-sdk` will be documented in this file.

## Versioning Policy (Pre-1.0 SemVer)

- **Pre-1.0 (`0.x.y`)**:
  - `0.MINOR` releases (e.g. `0.1.x` -> `0.2.0`) **may introduce breaking Go API, gRPC Proto, or WASM ABI changes**. Every breaking change is documented here with a clear migration guide.
  - `0.x.PATCH` releases (e.g. `0.1.0` -> `0.1.1`) remain **strictly backwards compatible** (bug fixes and additive-only fields).
- **Post-1.0 (`>=1.0.0`)**:
  - `v1` public contracts are frozen; breaking upgrades use Go Module major path versioning (`github.com/qtopie/cosmos-plugin-sdk/v2`) and parallel `proto/cosmos/v2` definitions.
- **Runtime / Manifest Handshake**:
  - Sidecar `CapabilitiesResponse` reports `sdk_version` + `abi_version` (alongside `hashicorp/go-plugin` `ProtocolVersion`).
  - WASM Reactors auto-export `cosmos_abi_version() -> uint32`, and default `ping` responses include `sdk_version` and `abi_version`.
  - `manifest.json` supports optional `schema_version`, `sdk_version` (SemVer range e.g. `>=0.1.0 <0.2.0`), and `abi_version`.

## [0.1.0] - 2026-11-22

### Added
- Extracted `pluginsdk`, `starclient`, `wasmsdk`, and `proto/cosmos/v1/plugin.proto` into standalone zero-bloat Go module (`go 1.26.0`, Apache-2.0).
- Introduced pure SDK contracts in `pluginsdk/contract.go` with `Provision(ctx pluginsdk.Context) error` (decoupled from internal `cosmos-star/pkg/core`).
- Added multi-layer SDK/ABI versioning (`SDKVersion`, `ProtocolVersion`, `WASMABIVersion`, `ParseSemVer`, `CheckVersionCompat`, `cosmos_abi_version`, and `CapabilitiesResponse.{sdk_version,abi_version}`).
- Added polyglot `js/extism-router.{js,d.ts}`, W3C WebMCP `js/webmcp.d.ts`, `schemas/manifest.schema.json` (using multi-capability `provides[].capabilities` `[]string`), `skills/cosmos-star-plugins/`, and runnable `examples/`.
