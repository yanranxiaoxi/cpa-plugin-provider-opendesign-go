[English](./README.md) | [简体中文](./README.zh-Hans.md)

# OpenDesign Go Provider

[GitHub Releases](https://github.com/yanranxiaoxi/cpa-plugin-provider-opendesign-go/releases) · [GitLab Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-opendesign-go/-/releases)

A native [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (CPA) v8 plugin that connects
[OpenDesign Go](https://open-design.ai/) subscriptions through device authorisation.
Models and quota follow what your active workspace is actually entitled to.

This is an unofficial plugin, not affiliated with OpenDesign.

## Features

| Feature | Details |
|---|---|
| **Device authorisation** | Confirm in the browser. No cookies or API keys to paste, and no local client login is read |
| **Live model catalogue** | Chat models are read from `/v1/models`; none are hard-coded |
| **Quota by workspace** | Plan, balance, 5-hour and weekly windows, with reset times when upstream provides them |
| **Protocol** | Chat Completions with JSON, SSE and tool calls; CPA converts other protocols |

## Quick start

You need CPA v8 with plugin support and its management panel, CPAMC.

### 1. Install

**Recommended: install from the official plugin store**

In CPAMC, search the [official plugin store](https://github.com/router-for-me/CLIProxyAPI-Plugins-Store) for **OpenDesign Go Provider**. Check that the author is **XiaoXi** and the plugin ID is `provider-opendesign-go`, then install and enable it. If you use the default store, skip the registry configuration below.

**Alternative: use a custom registry**

For GitLab downloads or Nightly builds, back up your configuration and credentials, merge the example below into your existing configuration, then restart CPA and install from the store. The example uses Stable. See the table below for other channels.

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>Install manually</summary>

Use either release link above to download the ZIP for the **OS and architecture of the CPA process**. Verify its SHA-256 against `checksums.txt` (GitHub) or `SHA256SUMS` (GitLab) for the same release. Extract only the top-level library, keeping its filename. Example:
`plugins/linux/amd64/provider-opendesign-go.so` (`.dylib` on macOS,
`.dll` on Windows). Merge this into your config and restart CPA:

```yaml
plugins:
  enabled: true
  configs:
    provider-opendesign-go:
      enabled: true
```

</details>

| Channel | Platforms | Registry |
|---|---|---|
| GitLab Stable | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| GitHub Releases | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/github/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

Use one channel at a time. Linux builds need glibc 2.17 or later, so Alpine and other musl systems are not supported.

### 2. Connect an account

In CPAMC, choose **OAuth Login → OpenDesign Go**. Check that the browser opens `open-design.ai` or one of its subdomains, then approve only your own device request before it expires. Keep CPAMC open while the plugin polls. If the request expires, is denied or the plugin restarts, start a new login.

CPA saves the runtime key for models and inference and, when provided, a separate control key for quota. The account type is `opendesign-go`; do not enable another plugin that registers it.

### 3. Check the result

In **Auth Files**, confirm the account was saved and inspect its model list. Refresh **Quota Management** for usage. To test inference, send a short message to a model listed for this account. Requests may consume credits.

If models work but quota is missing, check the active workspace and the control key before changing the runtime key.

## Models

- Input and output modalities come from `architecture`, falling back to `modality`. Models that explicitly output no text are not registered; older entries without an output declaration are treated as chat models.
- Context and output limits prefer `context_length` and `max_completion_tokens`, then `metadata.context_limit` and `metadata.output_budget`.
- `supported_parameters` is passed to CPA as is. Descriptions show capability, cost tier (not a price) and default reasoning effort.
- There is no standalone image generation endpoint and no token counting endpoint.

## Quota

Balances come from `billing/funding-check` for the active workspace. Missing windows and reset times are
not estimated. Several accounts may share one workspace balance, so do not add them up.

Quota uses a separate control key. Refresh checks model access only; it cannot rotate either key. If the control key is missing or rejected (401), repeat device authorisation. For 403, check workspace billing permissions. Quota errors do not disable the runtime key.

> [!NOTE]
> Requests may keep drawing on your wallet balance after the subscription quota runs out.
> Check the [billing rules](https://open-design.ai/help/billing/).

## Troubleshooting

| Symptom | What to check |
|---|---|
| 401 / 403 | Authorisation and plan permissions. Sign in again if access was revoked |
| 429 | Wait for the platform window to recover |
| Cannot connect | `amr-api.open-design.ai` (authorisation, billing) and `amr-link.open-design.ai` (models, inference) must be reachable |

## Security

- Credential files grant access to your account. Restrict who can read them and the management panel, and never commit, share or log them.
- Do not share sign-in links. Use HTTPS when CPA is reachable from a public network.
- Deleting the local record does not revoke the upstream authorisation.
- Quota access is read-only. The plugin never tops up or resets anything.
- Upstream APIs and terms may change. Make sure your use is permitted.

## Development

Requires Go 1.26.12, CGO and a C compiler. On Linux:

```sh
go test -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X main.version=0.1.0-dev' \
  -o dist/provider-opendesign-go.so .
```

| Trigger | Published |
|---|---|
| Push to `main` | Nightly for Linux amd64; only the latest is kept |
| `vX.Y.Z` tag | GitLab Release for 6 platforms; a separate job mirrors the same ZIPs to GitHub Releases |

Both refresh the [plugin registry](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry), which also documents how
long older packages are kept.

## Licence

[MIT](LICENSE). Redistributions must keep [NOTICE](NOTICE). The provider's name and icon are used for identification only.

The C ABI bridge is adapted from [berry-shake/cpa-opendesign-plugin](https://github.com/berry-shake/cpa-opendesign-plugin). The device authorisation and workspace protocol also draw on [yumusb/dsh-opendesign-plus](https://github.com/yumusb/dsh-opendesign-plus).
