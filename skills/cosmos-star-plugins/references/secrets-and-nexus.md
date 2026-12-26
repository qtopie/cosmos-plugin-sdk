# Cluster Secrets (`cosmos-secrets`) & `cosmos-cli nexus` Reference

## 1. SecretStore Discovery & Access (`cosmos-secrets`)

Cosmos-Star stores encrypted cluster and plugin operational credentials in the embedded Dapr SecretStore component **`cosmos-secrets`** (`S3` sensitivity tier).

- **Discover keys without leaking values**:
  ```bash
  cosmos-cli secret list
  ```
- **Known operational keys** (always verify live with `cosmos-cli secret list`):
  - `nexus_admin_token`: `cosmos-nexus` platform admin Bearer token (for `cosmos-cli nexus`)
  - `gogs_token`: Internal Gogs API token
  - `cloudflare_dns_api_token`: Cloudflare DNS API token
  - `gemini_api_key` / `GEMINI_API_KEY`: Gemini API key
- **Fetch path & Edge decryption fallback**:
  1. Try the local node Dapr HTTP API:
     `GET http://localhost:3500/v1.0/secrets/cosmos-secrets/<key>`
  2. If a local Edge node returns `HTTP 500` with `crypto: authentication failed, ciphertext may be corrupted or tampered`, fall back to the Core node Dapr endpoint (override via `COSMOS_DAPR_ADDR`, e.g. `http://192.168.50.189:3500`).
- **Security rules**:
  - Keep fetched secrets strictly in memory (shell variables / process env).
  - Never print, log, or echo secret values (not even partial prefixes/suffixes).
  - Never write plaintext secrets into `~/.config/cosmos-nexus/config.json` or repository files.

## 2. Running `cosmos-cli nexus` Safely

Use the bundled helper script [scripts/nexus_exec.sh](../scripts/nexus_exec.sh) instead of manually assembling `curl` commands or saving tokens to disk:

```bash
bash scripts/nexus_exec.sh devices list
bash scripts/nexus_exec.sh rollout active
bash scripts/nexus_exec.sh rollout list
bash scripts/nexus_exec.sh candidates
```

Supported environment overrides:
- `COSMOS_DAPR_ADDR`: Explicit Dapr HTTP base URL (default: tries `http://localhost:3500`, then `COSMOS_CORE_DAPR_ADDR` / `http://192.168.50.189:3500`)
- `COSMOS_CORE_DAPR_ADDR`: Core node fallback Dapr HTTP base URL (default: `http://192.168.50.189:3500`)
- `NEXUS_URL` / `NEXUS_SERVER`: Nexus base URL (default: `https://domour.space/nexus`)
- `NEXUS_SECRET_KEY`: Secret key name in `cosmos-secrets` (default: `nexus_admin_token`)
- `COSMOS_CLI_TIMEOUT`: CLI timeout (default: `30s`)

## 3. Troubleshooting

- **`admin permission required` from `cosmos-cli nexus`**:
  Local `~/.config/cosmos-nexus/config.json` is missing or has `role: user`. `scripts/nexus_exec.sh` generates a temporary `HOME` config with `role: admin` and cleans it up on exit.
- **Mixed results (`rollout active|list` succeeds, `devices list` / `candidates` / `settings` return `HTTP 401`)**:
  Verify that the remote `cosmos-nexus` server has deployed `NEXUS_ADMIN_TOKEN` Bearer auth support (`internal/auth/auth.go`) and that its `NEXUS_ADMIN_TOKEN` env var matches `cosmos-secrets/nexus_admin_token`.
  If remote auth is unavailable, you can still inspect LAN node versions with:
  ```bash
  cosmos-cli cluster-info
  cosmos-cli tool call rw.qtopie.cosmos.station.check_updates -d '{"channel":"stable"}'
  ```
- **Local Edge `500 crypto: authentication failed`**:
  Indicates local secret store decryption mismatch on the Edge node; fetch from the Core node via `COSMOS_DAPR_ADDR=http://<core-ip>:3500` (handled automatically by `scripts/nexus_exec.sh`).
