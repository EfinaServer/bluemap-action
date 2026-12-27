# Server configuration

[繁體中文](../configuration.md) · [Quick start](../../README.en.md) · [Behavior changes on upgrade](#behavior-changes-on-upgrade)

## config.toml

Use a separate directory for each server. Put `config.toml` alongside BlueMap’s `config/` directory. The first five fields are required. All others are optional. Put all top-level fields before `[web]`.

```toml
server_id = "8e22b0c9"
server_type = "unified"
world_name = "world"
mc_version = "26.4.1"
bluemap_version = "5.31"

name = "My Server"
download_mode = "auto"
download_connections = 0
version_check = "strict"
web_sync = "auto"

[web]
title = "{projectName} | Minecraft {minecraftVersion}"
description = "Explore {projectName} in 3D."
```

| Field | Value and default |
|---|---|
| `server_id` | Server identifier from the Pterodactyl panel URL. Use a single path segment. |
| `server_type` | Choose `unified`, `vanilla` or `plugin` from the [world layout](#world-layout). |
| `world_name` | Primary world path relative to the archive root. Use `/` separators. Trailing slashes are removed. Segments named `.` or `..`, backslashes and control characters are invalid. |
| `mc_version` | Server’s Minecraft version, passed to BlueMap with `-v`. |
| `bluemap_version` | BlueMap CLI version with an optional leading `v`. |
| `name` | Project name. Defaults to the server directory name. |
| `download_mode` | Defaults to `auto`. Also accepts `single` or `parallel`. |
| `download_connections` | Parallel connections. Default `0` scales automatically. Set 1 to 32 for a fixed count. |
| `version_check` | Defaults to `strict`. `off` downgrades errors from both version checks to warnings. |
| `web_sync` | Defaults to `auto`. `off` skips [frontend sync](#frontend-sync). |
| `title` and `description` in `[web]` | Set either or both. Omitted fields use recognizable existing values, then template defaults. |

## Environment variables

The CLI requires `PTERODACTYL_PANEL_URL` (panel URL) and `PTERODACTYL_API_KEY` (Client API key for listing and downloading backups). An optional `GH_TOKEN` authenticates GitHub Release lookups. Set credentials in the environment and keep them out of `config.toml`. In Actions, configure the [caller secrets](../../README.en.md#2-configure-github-secrets). The workflow supplies `GH_TOKEN` to the build only when the binary lists `-force-render` in its `-h` output. Normal builds with `v1.4.0` or unrecognized versions can run without the token.

## Version checks

**Update `mc_version` every time you upgrade the server and confirm that `bluemap_version` supports it.** Minecraft 26.4 needs at least BlueMap 5.30 and 26.4.1 needs at least 5.31. An older BlueMap can delete tiles while reading a newer world and still report success. Incremental renders skip unchanged chunks and leave those holes in place. Correct both versions before [forcing a redraw](../../README.en.md#forced-rendering).

1. **Before downloading the backup**, the tool checks the Minecraft ceiling for BlueMap CLI. It stops if the configured version exceeds that ceiling or compatibility cannot be established. The table covers 5.0 through 5.31. Versions before 5.0 use a ceiling of 1.20.6.
2. **After extraction**, the tool reads `level.dat` in each extracted world root. Any newer save stops the build. Older saves produce warnings. The build also stops if the primary world’s `level.dat` is missing or damaged, or its version cannot be compared. An unverifiable secondary save only produces a warning. Individual chunk versions are not checked.

If BlueMap is newer than the table and `mc_version` is within the latest known ceiling (26.4.1), the first check passes locally. Above that ceiling the tool looks up the CLI range in the GitHub Release for that tag. Unsupported versions, unreadable release notes, network failures and rate limits all stop a `strict` check. Unlisted versions also use the GitHub API to resolve the jar name and SHA-256.

If verification fails, update bluemap-action or retry later. Use `version_check = "off"` temporarily only after checking compatibility yourself. Every run warns, but the build can still delete tiles and publish or cache that result. Configuration validation, file integrity checks and map checks remain active.

## World layout

Find `level.dat` and populated `region/r.*.mca` files in the backup before choosing `server_type`. These are typical defaults. Mods, forks, custom paths and partial migrations can change them. **Spigot still uses `plugin` from 26.1 through 26.4.1.**

| Server | Before 26.1 (e.g. 1.21.11) | From the 26.1 series |
|---|---|---|
| Vanilla | `vanilla` | `unified` (since 26.1 Snapshot 6) |
| Fabric, Forge, NeoForge | `vanilla` | `unified` |
| CraftBukkit, Spigot | `plugin` | **`plugin`** |
| Paper | `plugin` | `unified` (public builds from 26.1.1) |
| Purpur, Folia | `plugin` | `unified` (public builds from 26.1.2) |

The examples assume `world_name = "world"`. Set `world` and `dimension` in each corresponding `config/maps/*.conf`. Use the world root containing `level.dat` relative to the server directory, and specify the dimension separately.

### Shared root for unified and vanilla

Both extract only `world/`. For `unified`, the three `region/` directories sit under `overworld/`, `the_nether/` and `the_end/` in `world/dimensions/minecraft/`. For legacy `vanilla`, they sit under `world/`, `world/DIM-1/` and `world/DIM1/` respectively. Both use these three configurations.

```conf
# overworld.conf
world: "world"
dimension: "minecraft:overworld"
render-mask: [
  { min-x: -4000, max-x: 4000, min-z: -4000, max-z: 4000 }
]
```

```conf
# nether.conf
world: "world"
dimension: "minecraft:the_nether"
```

```conf
# end.conf
world: "world"
dimension: "minecraft:the_end"
```

Remove the entire `render-mask` to omit the optional bounds. BlueMap 5.31 rejects top-level `min-x`, `max-x`, `min-z` and `max-z`.

### Separate roots for plugin

`plugin` extracts `world/`, `world_nether/` and `world_the_end/`. Keep the same `overworld.conf` and change the other two maps as follows.

```conf
# nether.conf
world: "world_nether"
dimension: "minecraft:the_nether"
```

```conf
# end.conf
world: "world_the_end"
dimension: "minecraft:the_end"
```

| Dimension | Legacy region path | Spigot 26.1+ region path |
|---|---|---|
| Overworld | `world/region/` | `world/dimensions/minecraft/overworld/region/` |
| Nether | `world_nether/DIM-1/region/` | `world_nether/dimensions/minecraft/the_nether/region/` |
| End | `world_the_end/DIM1/region/` | `world_the_end/dimensions/minecraft/the_end/region/` |

A custom dimension such as `demo:caves/deep` maps to `dimensions/demo/caves/deep/` under its world root. Older saves can also have a `dimensions/` directory. The tool does not automatically extract additional worlds outside the selected roots.

## Map checks

**To keep a map on display without updating it, remove its `world` field**. The tool warns when `web/maps/<id>/` contains no local files. Keep a persistent backup of display data because BlueMap cannot recreate it after cache eviction. An empty `world: ""` resolves to the working directory and fails the build.

After custom scripts run, the tool checks `.conf` and `.json` files directly under `config/maps/`. For a partial redraw, the tool also checks existing tiles on unselected maps. An unselected map with renderable data and no tiles stops the build. Run a normal build first or add the map to the selection. Missing tiles with an unresolved source produce a warning. Source configuration errors on unselected maps do not block preflight. The CLI rejects extra arguments such as the separate value in `-force-render false`. Omit the flag or use `-force-render=false` for incremental rendering. BlueMap prefers `dimensions/<namespace>/<key>/` even when empty. Only if it is absent will BlueMap look for `region/` in the legacy location.

| Result | Condition and action |
|---|---|
| Failure | Missing `config/maps/`, unreadable selected map file, colliding map IDs, or an empty, repeated or unknown requested ID. Check filenames and selections. |
| Failure | The target lacks nonempty region files but the same dimension exists elsewhere in the world group, or a named world has data but was skipped during extraction. Check `server_type`, `world` and `dimension` against the paths in the message. An empty modern directory can hide legacy data. |
| Failure | With BlueMap before 5.23, the world root exists and the map has 3D tiles but the dimension has no region files. The tool stops before launching Java to prevent deletion of all 3D tiles. A PNG-only map receives a warning during preflight. Upgrade to 5.23 or later, or remove `world` to keep the existing tiles. |
| Warning | No matching dimension data in the group. The dimension may be unvisited or disabled. BlueMap skips a missing world root specified by a relative path. The `world` group includes `world_nether` and `world_the_end` and, for custom dimensions, the old Bukkit root `world_<namespace>_<key>`. Unrelated worlds such as `creative_nether` and `world_old` do not cause failure on their own. |
| Warning | A layout mismatch or two copies of a dimension in the same group. The tool may suggest multiple layouts when only the overworld has data or when legacy and modern paths coexist. Check which save is active. |
| Warning | The directory has no map files, or the checker cannot interpret includes, substitutions or repeated keys. Inspect BlueMap’s output. |

At render time the tool stops if too few maps load after allowing for display-only maps and confirmed absent relative roots without matching data. Missing absolute paths still count toward the expected total. When BlueMap reports no regions for a source the tool could not interpret, it checks the reported world and dimension against the backup. Matching data elsewhere in the group stops the build. Otherwise, a warning identifies the map that was not updated. If region files exist, check `render-mask`.

**BlueMap before 5.23 can still delete an entire map when the tool cannot interpret its source.** The tool warns and allows rendering to proceed. For every version it checks `web/maps/<id>/tiles/` after rendering. The build fails if all existing 3D tiles disappear or a PNG-only map loses all its tiles. This prevents deployment and cache updates. Back up local files first because the tool cannot restore them. If you intentionally cleared the map, delete `web/maps/<id>` or the map cache in Actions and rerun.

## Backup downloads

Leave `download_mode = "auto"` to probe with `GET` and `Range: bytes=0-0`. Parallel download requires `206 Partial Content`, exactly one byte and a valid `Content-Range: bytes 0-0/N` with a total `N` of at least 64 MiB. Most probe failures, missing Range support or a smaller file select streaming. HTTP 401, 403, 404, cancellation and timeouts still stop the build. The total comes from `Content-Range`. A fragment’s `Content-Length` describes only that response.

- `parallel` bypasses the 64 MiB threshold but requires a successful range probe and a positive total. Once a parallel download starts, a mismatched range or length in any segment fails the build. The default starts at 2 connections and increases to 4, 8 and 12 at 256 MiB, 1 GiB and 4 GiB.
- `single` skips the probe and archive temporary file. Extracted worlds still go to disk. Streaming accepts up to 10 GiB of compressed input. Both methods limit each extracted file to 10 GiB.

## Frontend sync

When using the [sample configuration](../../test/test-onlinemap/config), review the download terms in `core.conf` before running it. The sample already enables `accept-download`. Keep `enabled: true`, `webroot: "web"` and `update-settings-file: true` in `webapp.conf`. Use `storage: "file"` for maps, with `root: "web/maps"` and `compression: gzip` in `storages/file.conf`. The Netlify frontend only supports gzip. The tool also accepts `compression: "bluemap:gzip"`. If a map being updated uses file storage and explicitly selects another compression format, the tool stops before starting Java. It skips this check for ambiguous configurations, a disabled frontend or a different `webroot`.

**Client decompression is unsupported.** Set `client-decompression: false` in `config/webapp.conf`. A rendered `web/settings.json` with `clientDecompression` set to `true` fails the build. Netlify already serves compressed files with gzip headers. Appending the suffix again would request `.gz.gz`.

The default `web_sync = "auto"` updates `web/` from `webapp.zip` in the selected BlueMap CLI jar before scripts and rendering.

| Item | Sync behavior |
|---|---|
| `index.html` | Start with the new template. A recognized stock page keeps `title`, `og:title`, `og:site_name`, `description` and `og:description`. Without overrides, unrecognized custom changes trigger a warning and skip the entire sync. |
| `[web]` | Setting either `title` or `description` always uses the new template, replacing other custom HTML. The title sets the first three fields and the description sets the last two. Both expand `{projectName}` and `{minecraftVersion}` and are HTML-escaped. |
| `assets/` | Replace hashed assets from the jar. Remove only obsolete stock hashed files referenced by a recognized stock page and their associated `.map` files. Add unhashed files only when missing, preserving existing icons. |
| Other files | Sync leaves `maps/`, `settings.json` and `lang/` alone and skips `sql.php`. BlueMap and later steps can still update output. |

The `[web]` title only affects initial HTML and link previews. Once the app loads, the current language file’s `pageTitle` controls the browser tab title.

Set `web_sync = "off"` to maintain your own frontend. Language installation, `netlify.toml` and compression still run. If `webapp.conf` explicitly disables the app or points `webroot` elsewhere, sync and compression are skipped. The workflow still caches and deploys from paths under `web/`.

### Migrating a tracked web directory

1. Back up `web/` and make sure display-only tiles are recoverable. Move the title and description into `[web]` in `config.toml` and save any other HTML edits separately. Load custom JavaScript and CSS through `scripts` and `styles` in `webapp.conf`.
2. Put the custom icon in `branding/poi.svg` under the server directory. Commit it with this `scripts/01-icon.sh` to copy the icon after sync on each build.

```sh
set -eu
mkdir -p web/assets
cp branding/poi.svg web/assets/poi.svg
```

3. Add `/web/` to the server directory’s `.gitignore`. From that directory run `git rm -r --cached -- web/` to untrack the files while keeping local copies. Review and commit the changes together. Actions only caches `web/maps`, so keep sources for any other custom files too.
4. Build from a clean checkout with `deploy-to-netlify: false`. Review sync logs and warnings. Check icons, previews, language choices, tiles and textures locally or on a test site.

### Language files

Before and after rendering, the tool overwrites `en.conf`, `zh-CN.conf`, `zh-TW.conf`, `zh-HK.conf` and `settings.conf` under `web/lang/`. The menu lists these four locales with English as default and browser detection enabled. Other files remain on disk. Language files accept both web placeholders plus `{toolVersion}` (binary version) and `{renderTime}` (final render completion time in Taipei).

## Behavior changes on upgrade

- **Check local world directories first.** If you see `refusing to delete …: missing or invalid .bluemap-action ownership marker`, back up and move the old directory aside before retrying. The tool creates an empty regular `.bluemap-action` file in each newly extracted root. It deletes marked target directories before the next download, even if a world is missing from that backup. Switching to a single root also cleans up marked `_nether` and `_the_end` directories. Never add the marker to a world you want to keep.
- **More conditions stop the build.** These include failed version checks, no extracted primary world files, inconsistent backup pagination, bad ranges or gzip integrity, and a jar that still fails a known checksum after download. Invalid map sources, load failures, bad redraw selections, damaged frontend bundles and unverifiable web settings, entry scripts or compression paths also block the build. A failed build skips deployment and saving that run’s map cache.
- **Review settings and scripts.** Unknown TOML keys produce warnings. Invalid paths or options fail validation. The new binary filters the child environment so custom scripts and Java no longer inherit `PTERODACTYL_*`, `GH_TOKEN`, `GITHUB_TOKEN` or `NETLIFY_AUTH_TOKEN`. `v1.4.0` lacks this protection. Run only trusted scripts.
- **Check the build environment.** Compiling from source requires Go 1.27.5 or later. Released binaries do not require Go. Frontend sync is enabled by default and cache hits now use the [smaller runner](../../README.en.md#cache-and-runners) by default.
