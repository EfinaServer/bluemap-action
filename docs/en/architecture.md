# Architecture

[繁體中文](../architecture.md) · [Configuration](configuration.md) · [Development and releases](development.md)

Each CLI invocation processes one server directory and produces `web/`. [GitHub Actions](../../.github/workflows/build-map.yml) downloads the binary, restores and saves the map cache, selects a runner and handles production deployment. `internal/netlify` only writes hosting configuration.

## Execution order

In [main.go](../../cmd/bluemap-action/main.go), `run` checks flags, panel environment variables and timezone, then loads TOML with `internal/config`. Before download, `internal/compat` checks the Minecraft ceiling for the selected BlueMap CLI. For a forced selection, `internal/mapcheck` first validates IDs against filenames.

| Step | Packages and responsibilities |
|---|---|
| 1. Download and extract | `pterodactyl` reads all backup pages advertised by the panel API and gets the signed URL for the newest successful backup by creation time. `extractor` clears marked worlds, streams or downloads in parallel and extracts only selected roots. |
| 2. Check saves | `worldversion` reads gzip NBT from each root’s `level.dat`. [checks.go](../../cmd/bluemap-action/checks.go) compares versions and checks layout. `analyzer` reports sizes by legacy dimension, separate world folder or `dimensions/*/*`. |
| 3. Resolve BlueMap | `compat` resolves the jar name and SHA-256. `bluemap` checks the local jar and downloads it again if needed. |
| 4. Prepare the frontend | `webapp` syncs the page and assets from the jar. `lang` writes embedded language files. |
| 5. Configure hosting | `netlify` writes `web/netlify.toml` with an SPA fallback to `/index.html` and `Content-Encoding: gzip` for `*.json.gz` and `*.prbm.gz`. |
| 6. Run custom scripts | `bluemap.RunScripts` runs `.py` and `.sh` files directly under `scripts/` in filename order with the server directory as working directory. Any script failure stops the build. |
| 7. Check maps and render | `mapcheck` revalidates selected IDs and checks map sources and file storage compression after scripts. `bluemap.Render` runs `java -jar <jar> -v <mc_version> -r` in the server directory, adding `-f` for forced renders and `-m <ids>` for a selection. |
| 8. Finalize the site | `lang` writes translations again because BlueMap can install its own on first render. `assets` checks output settings and rewrites compressed asset references. |
| 9. Analyze output | `analyzer` reports total `web/` size, file count and largest file size. Analysis errors produce a warning. |

## Data integrity

- **Download and disk.** The `auto` probe uses `GET` for URLs signed only for GET. It checks the `206` response’s `Content-Range` against the 64 MiB threshold. Streaming feeds the extractor directly but still writes world files. Parallel mode preallocates a temporary `.backup-*.tar.gz`, writes segments with `WriteAt`, checks ranges and lengths, closes and reopens the file for sequential extraction, then removes it. See [download limits](configuration.md#backup-downloads).
- **Extraction.** The tool checks each existing target for the `.bluemap-action` marker before deleting owned data. It marks new roots first and confines writes with `os.Root`. It reads through the gzip trailer after tar EOF to verify the checksum. Locations of nonempty region files across the entire archive are recorded for map checks.
- **Jar verification.** Unlisted versions use GitHub Releases, with `GH_TOKEN` when available. Compatibility and download share a lookup per tag. An unavailable SHA-256 produces a warning and skips digest verification. A mismatch on a cached jar triggers a fresh download. A mismatched download fails. A temporary jar is renamed only after applicable checks.
- **Map loading.** `mapcheck` only interprets unambiguous HOCON or JSON fields. `bluemap/monitor.go` forwards both output streams directly and checks the count in `Start updating N maps`. A shortfall stops Java, allowing 10 seconds for shutdown on platforms supporting interrupts. For unresolved sources, `No regions found` triggers a backup check using the world and dimension reported by BlueMap. `tiles.go` checks for tiles on selected maps before and after rendering. Before a partial redraw it also checks for reusable output on unselected maps. See [map checks](configuration.md#map-checks).
- **Compression.** `webapp/webfiles` provides shared frontend file operations. `assets` checks `web/settings.json` and locates the single entry script in `index.html`. It rewrites `.prbm` and `textures.json` to `.prbm.gz` and `textures.json.gz` without adding a second suffix. Missing either reference fails the build.

## Diagnostics and summary

`internal/notice` sends local warnings and errors to stderr. With `GITHUB_ACTIONS=true` it emits Actions annotations on stdout. The CLI prints totals at the end.

If Java exits with an error, the failure message includes up to the last 64 KiB of JVM startup errors or BlueMap warnings and errors. An unrecognized map count only produces a warning after a successful run.

On CLI success or failure, [summary.go](../../cmd/bluemap-action/summary.go) appends Markdown to a writable `GITHUB_STEP_SUMMARY`. Errors and warnings precede available server settings, backup details, download duration, force options, render time, world sizes and web statistics. `CI=true` without a summary path produces a warning. Render timestamps use `Asia/Taipei`.

## Runtime

Building requires Go 1.27.5 or later. Running requires compatible Java, Taipei timezone data and network access to the panel, backup host, GitHub and Minecraft resources. Scripts use `python3` for `.py` and `sh` for `.sh`. Include only trusted scripts because they can change worlds and configuration. See [environment changes](configuration.md#behavior-changes-on-upgrade).

The binary version comes from `-X main.version` at build time, then the first seven characters of the Git revision in `debug.ReadBuildInfo()`, then `dev`.
