# bluemap-action

[繁體中文](README.md) · [Configuration](docs/en/configuration.md) · [Behavior changes on upgrade](docs/en/configuration.md#behavior-changes-on-upgrade)

Render the latest successful [Pterodactyl](https://pterodactyl.io/) backup as a 3D Minecraft map with [BlueMap](https://bluemap.bluecolored.de/) CLI. Build a static site locally or schedule updates and deploy to [Netlify](https://www.netlify.com/) with GitHub Actions.

## Quick start

### 1. Prepare a server directory

Create `onlinemap-01/` in the calling repository. Copy the [sample config directory](test/test-onlinemap/config), review the download terms in `core.conf`, then adjust `world` and `dimension` for each map to match the backup. Commit configuration and custom files and add `web/` to `.gitignore`. For a tracked copy, follow the [migration steps](docs/en/configuration.md#migrating-a-tracked-web-directory).

```text
onlinemap-01/
├── config.toml
└── config/
    ├── core.conf
    ├── webapp.conf
    ├── maps/
    │   ├── overworld.conf
    │   ├── nether.conf
    │   └── end.conf
    └── storages/
        └── file.conf
```

Put these five required fields in `onlinemap-01/config.toml`. Substitute your server ID, [world layout](docs/en/configuration.md#world-layout) and versions. **Update `mc_version` and verify `bluemap_version` support on every server upgrade.** Older BlueMap builds can delete tiles and still report success.

```toml
server_id = "8e22b0c9"
server_type = "unified"
world_name = "world"
mc_version = "26.4.1"
bluemap_version = "5.31"
```

### 2. Configure GitHub secrets

Add the following in **Settings → Secrets and variables → Actions** in the calling repository.

| Name | Purpose |
|---|---|
| `PTERODACTYL_PANEL_URL` | Required. Panel URL such as `https://panel.example.com`. |
| `PTERODACTYL_API_KEY` | Required. Client API key with permission to list and download backups. |
| `NETLIFY_AUTH_TOKEN` | Required for deployment along with `netlify-site-id` in the workflow. |

### 3. Create the caller workflow

Save this as `.github/workflows/build-map.yml`. It runs daily at 00:00 UTC and accepts manual runs. **Keep `deploy-to-netlify: false` for the first test.** Review the summary, replace the site ID and switch to `true` to publish successful builds to production.

```yaml
name: Build Map

on:
  schedule:
    - cron: "0 0 * * *"
  workflow_dispatch:
    inputs:
      force-render:
        description: Force a redraw
        type: boolean
        default: false
      force-maps:
        description: Comma-separated map IDs (blank for all)
        type: string
        default: ""

permissions:
  contents: read

jobs:
  build:
    uses: EfinaServer/bluemap-action/.github/workflows/build-map.yml@main
    with:
      server-directory: onlinemap-01
      bluemap-action-version: latest
      java-version: "25"
      runs-on-cache-hit: blacksmith-2vcpu-ubuntu-2404
      runs-on-cache-miss: blacksmith-8vcpu-ubuntu-2404
      force-render: ${{ github.event_name == 'workflow_dispatch' && inputs.force-render == true }}
      force-maps: ${{ github.event_name == 'workflow_dispatch' && inputs.force-maps || '' }}
      deploy-to-netlify: false
      netlify-site-id: your-netlify-site-id
    secrets:
      PTERODACTYL_PANEL_URL: ${{ secrets.PTERODACTYL_PANEL_URL }}
      PTERODACTYL_API_KEY: ${{ secrets.PTERODACTYL_API_KEY }}
      NETLIFY_AUTH_TOKEN: ${{ secrets.NETLIFY_AUTH_TOKEN }}
```

Omit `server-directory` for configuration at the repository root. For multiple servers, duplicate the `build` job with a distinct job name, directory and site ID for each. Without Blacksmith runners, change both `runs-on-*` values to available Linux x64 labels such as `ubuntu-latest`.

## Forced rendering

Select `force-render` under **Actions → Build Map → Run workflow**. Leave `force-maps` blank for all updatable maps or enter `overworld,nether` for just those two. Check versions and map paths first. Incremental updates cannot restore missing tiles in unchanged chunks.

- Use a binary supporting `-force-render` and, for a selection, `-force-maps`. `v1.4.0` lacks these flags. The workflow checks `-h` before downloading the backup. Pin a compatible release tag with `bluemap-action-version` if needed.
- IDs come from `.conf` or `.json` filenames in `config/maps/`. Strip the extension and replace each character outside ASCII letters, digits and underscores with an underscore. Selected IDs must exist before download and after scripts. A selection without `force-render` is ignored with a warning.
- Only `workflow_dispatch` enables a forced run. Schedules cannot enable it and the CLI rejects forced runs with `GITHUB_EVENT_NAME=schedule`. Forced runs always use the large runner and still restore available cache.
- BlueMap skips chunks with missing lighting data by default. A forced render cannot generate that data.
- Unselected maps reuse existing tiles. If a map has renderable data but no local tiles, the build stops before Java starts. Run a normal build first or add the missing maps to the selection.
- Builds and cache refreshes in a repository share the `bluemap-maps-{server-directory}` concurrency group. The running job continues, but only one run can wait per site. A later schedule or refresh can replace a queued manual redraw. Check that your run started.

## Build inputs

All inputs to [build-map.yml](.github/workflows/build-map.yml) are optional except the site ID when deployment is enabled. `@main` selects the workflow. The binary comes from GitHub Releases and may update at a different time.

| Input | Default | Purpose |
|---|---|---|
| `server-directory` | `.` | Server path relative to the repository. |
| `bluemap-action-version` | `latest` | Latest stable release or an explicit release tag. |
| `java-version` | `"25"` | Temurin JDK for BlueMap. |
| `runs-on-cache-hit` | `blacksmith-2vcpu-ubuntu-2404` | Cache lookup and normal builds with a cache. |
| `runs-on-cache-miss` | `blacksmith-8vcpu-ubuntu-2404` | Cache misses and forced renders. |
| `force-render` | `false` | Force a redraw on manual runs. |
| `force-maps` | `""` | Comma-separated map IDs for forced renders. |
| `deploy-to-netlify` | **`true`** | Check that `web/index.html` and `web/settings.json` exist and are nonempty, then publish to production with Netlify CLI 27. |
| `netlify-site-id` | None | Required for deployment. |

## Cache and runners

`check-cache` looks up `web/maps` without downloading it. Any exact or prefix match selects `runs-on-cache-hit` for normal builds. A hit that cannot be restored stops the build. A miss selects `runs-on-cache-miss`. A successful job without an exact hit attempts to save a new cache, even with deployment disabled.

For large maps, review `df -h` and `free -h` in the logs before and after the build. Budget for the restored `web/`, the compressed backup during parallel download and the extracted worlds. Leave extra room for the compressed cache during packing. If disk or memory runs low, increase `runs-on-cache-hit`, for example to `blacksmith-8vcpu-ubuntu-2404`.

### Refreshing the cache

If builds are about a week apart or less frequent, add this workflow to reduce the risk of expiry. Use **identical spelling** for `server-directory` in both workflows, including any leading `./` or trailing slash, to share a concurrency group and cache path.

```yaml
name: Refresh Maps Cache

on:
  schedule:
    - cron: "0 0 */5 * *"
  workflow_dispatch:

permissions: {}

jobs:
  refresh:
    uses: EfinaServer/bluemap-action/.github/workflows/refresh-cache.yml@main
    with:
      server-directory: onlinemap-01
      runs-on: blacksmith-2vcpu-ubuntu-2404
```

[refresh-cache.yml](.github/workflows/refresh-cache.yml) needs no secrets or Java. `server-directory` defaults to `.` and `runs-on` defaults to the label shown. It saves only when the restored cache contains map files and the key differs from this run’s key. The schedule steps by five days from the first of each month, so month boundaries can shorten intervals. Delays and storage eviction can still cause a miss. See [cache keys and restore rules](docs/en/development.md#cache-keys-and-restore-rules).

## Standalone use

Install a Java runtime compatible with the chosen BlueMap. Scripts ending in `.py` or `.sh` also require `python3` or `sh`. This Linux x64 example uses an authenticated GitHub CLI and `sha256sum`. Export the two Pterodactyl variables listed above first.

```bash
set -eu
repo=EfinaServer/bluemap-action
bin=bluemap-action-linux-amd64
tag=$(gh release view --repo "$repo" --json tagName --jq .tagName)
gh release download "$tag" --repo "$repo" -p "$bin" -p checksums.txt
awk -v bin="$bin" '$2 == bin' checksums.txt | sha256sum -c -
chmod +x "$bin"
./"$bin" -dir onlinemap-01
```

The CLI produces `onlinemap-01/web/` locally without deploying it. Releases cover `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64` and `windows/amd64`.

[Architecture and summaries](docs/en/architecture.md) · [Development, testing, releases and rollback](docs/en/development.md) · [MIT license](LICENSE)
