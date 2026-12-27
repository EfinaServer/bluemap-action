# bluemap-action maintainer guide

This Go CLI renders one Pterodactyl backup into a static BlueMap site. The reusable workflow owns map caching and Netlify deployment. Keep [README](README.md), [README.en.md](README.en.md), [docs](docs/) and [docs/en](docs/en/) in sync. See [configuration](docs/en/configuration.md) and [release procedures](docs/en/development.md).

## Build and test

Use Go 1.27.5+ and keep `github.com/BurntSushi/toml` as the sole external Go dependency. Write offline `*_test.go` cases beside the code, with `t.TempDir`, local HTTP servers and fixtures. CI runs build, vet and tests.

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
go build -o bluemap-action ./cmd/bluemap-action/
./bluemap-action -h
```

Run `actionlint` at the repository root for workflow edits. `.github/actionlint.yaml` lists Blacksmith labels. `.github/workflows/test-reusable-workflow.yml` uses real backups from the panel for `test/test-onlinemap`, defaults to no deployment and can publish to production if `deploy` is selected. Release is manual. Workflow refs and released binary tags change independently.

A real render needs `PTERODACTYL_PANEL_URL`, `PTERODACTYL_API_KEY`, compatible Java (Actions uses Temurin 25), `Asia/Taipei` zone data and network access. Use a disposable server directory. Never run untrusted scripts. The binary reports the value injected with `-X main.version`, the seven-character VCS revision or `dev`, in that order.

## Code map and execution order

`cmd/bluemap-action/main.go` handles flags, cancellation and `run`. `checks.go` handles save and layout checks. Packages below live under `internal/`. Return errors with context and `%w` and pass diagnostics to `notice`. `finish` prints totals and uses `summary.go` to append available results to `GITHUB_STEP_SUMMARY` even on failure.

Before download, `config` validates TOML and resolves roots. `compat` checks the BlueMap CLI ceiling. `mapcheck` verifies any forced IDs. Scheduled runs reject `-force-render`. `-force-maps` alone warns and is ignored.

1. `pterodactyl` follows advertised pages for the newest successful backup. `extractor` clears owned roots, streams or downloads ranges, verifies gzip and records nonempty region locations throughout the backup. Only discard world roots containing a valid empty `.bluemap-action` marker file. `auto` needs a valid 206 `Content-Range` and at least 64 MiB for parallel download.
2. `worldversion` reads bounded gzip NBT from each extracted `level.dat`. A newer save or unverifiable primary fails. `version_check = "off"` downgrades both version checks to warnings. `analyzer` reports sizes. Use `plugin` for split roots (including Spigot 26.1+), `vanilla` for legacy shared roots and `unified` for modern shared roots.
3. `compat` resolves assets and `bluemap/download.go` verifies cached and downloaded jars when a SHA-256 is available.
4. `webapp` syncs `webapp.zip` before rendering. `lang` deploys embedded files.
5. `netlify` writes `web/netlify.toml` with the SPA fallback and gzip headers.
6. `bluemap/scripts.go` runs `scripts/` files in filename order via `python3` or `sh` from the server directory. Keep `PTERODACTYL_*`, `GH_TOKEN`, `GITHUB_TOKEN` and `NETLIFY_AUTH_TOKEN` out of script and Java environments.
7. `mapcheck` rechecks selection and final map sources. Preserve display-only maps without `world`. `bluemap/render.go` runs Java, adding `-f` and optional `-m` for forced runs. `bluemap/monitor.go` checks actual update counts because BlueMap can exit successfully after a load failure.
8. Reinstall languages after BlueMap writes defaults. `assets` validates settings and rewrites only the current entry script for gzip. `webapp/webfiles` handles shared file access. Client decompression is unsupported.
9. `analyzer` reports total web size, file count and largest file size.

## Updating upstream data

- **Compatibility.** Follow [table.go](internal/compat/table.go). From the official BlueMap GitHub Releases API, take the Minecraft ceiling from the CLI row, the exact case-sensitive filename from `assets[].name` and the SHA-256 hex from `assets[].digest`. For missing digests (5.0 through 5.7), run `shasum -a 256` on the official jar from `browser_download_url` and record `computed_sha256`. Append a row to `internal/compat/table.go` and its trimmed API record to `internal/compat/testdata/releases.json` in matching order. Update `TestReleaseTable`’s count and version assumptions, ceiling tests and unlisted-tag fixtures. Run `go test ./internal/compat ./cmd/bluemap-action`.
- **Languages.** Extract `de/bluecolored/bluemap/webapp.zip` from the official jar. Use its `lang/{en,zh-CN,zh-TW,zh-HK}.conf` and the `translationKeys` rules in [lang_test.go](internal/lang/lang_test.go). Rebuild the sorted `internal/lang/testdata/v5.31.keys` format with one dotted leaf per line followed by only the locales shipping it, in that order. Rename the baseline and update `TestDeploy` for the new version. Reconcile `internal/lang/files/` while retaining local footer placeholders, BlueMap placeholders, the corrected zh-TW closing tag, zh-CN chunk borders and the four-locale menu. Run `go test ./internal/lang`.
- **Frontend.** Compare the new stock `index.html` against `fingerprint` in `internal/webapp/page.go`. Preserve historical fingerprints and test any new stock template, hashed references and gzip URL forms with `go test ./internal/webapp ./internal/assets`.
