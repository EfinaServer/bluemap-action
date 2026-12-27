# Development and releases

[繁體中文](../development.md) · [Architecture](architecture.md) · [Caller example](../../README.en.md#quick-start)

## Local build and tests

Use Go 1.27.5 or later as specified in [go.mod](../../go.mod). The only external Go dependency is `github.com/BurntSushi/toml`. Once the toolchain and dependency are available, these checks run offline.

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
go build -ldflags "-X main.version=$(git describe --tags --always --dirty)" \
  -o bluemap-action ./cmd/bluemap-action/
./bluemap-action -h
```

[CI](../../.github/workflows/ci.yml) runs the first three commands on pushes and pull requests targeting `main`. Tests cover the CLI, configuration, downloads, extraction, version checks, map checks, render monitoring, frontend, compression and languages. Put `*_test.go` files beside the code and use temporary directories, fixtures and local HTTP servers to avoid live panel access. For workflow changes, also run `actionlint` from the repository root with the runner labels from `.github/actionlint.yaml`.

### Local rendering

Use a separate test directory, verify [versions and world paths](configuration.md#version-checks) and export `PTERODACTYL_PANEL_URL` and `PTERODACTYL_API_KEY`. A real render accesses the network, clears marked worlds and runs local scripts. Install compatible Java (the workflow defaults to Temurin 25) and, for `.py` or `.sh` scripts, `python3` or `sh`.

```bash
./bluemap-action -dir onlinemap-01
```

`-dir` defaults to `.`. Append `-force-render` for a full redraw or `-force-render -force-maps overworld,nether` for a selection. Both are CLI flags only. Review the [redraw limitations](../../README.en.md#forced-rendering) first.

## Build and deployment

[build-map.yml](../../.github/workflows/build-map.yml) starts with `check-cache` on `runs-on-cache-hit` (5-minute limit). Any nonempty `cache-matched-key` from the `lookup-only` probe counts as a hit. A normal hit uses `runs-on-cache-hit`. A forced manual run takes precedence and uses `runs-on-cache-miss`, as does a miss.

`build-map` has a 360-minute limit. When deployment is enabled it first checks the site ID and token. It checks out the caller repository, installs Java, resolves the binary tag and verifies the Linux amd64 binary against that release’s `checksums.txt`. Forced runs also check flag support. The CLI runs after cache restoration. With deployment enabled, the workflow checks for nonempty `web/index.html` and `web/settings.json` files before Netlify CLI 27 runs `deploy --prod --no-build` from `web/`.

### Cache keys and restore rules

Build and [refresh](../../.github/workflows/refresh-cache.yml) use `{server-directory}/web/maps`. For `.` the `label` is the repository name. Other paths lose trailing slashes and replace each `/` with `-`, so `servers/east/` becomes `servers-east`. Avoid label collisions across sites. Use identical `server-directory` inputs and compatible runners for both workflows. The cache version depends on the path and compression tool. Branch scope also affects restoration.

| Purpose | Key |
|---|---|
| Build | `bluemap-maps-{label}-{run_id}-{run_attempt}` |
| Refresh | `bluemap-maps-{label}-refresh-{run_id}-{run_attempt}` |
| Shared restore prefix | `bluemap-maps-{label}-` |

- An exact match is reused without saving again. Otherwise the prefix can restore the latest eligible entry, including older key formats. A rerun changes `run_attempt`, allowing a new key.
- A build can start from scratch after a probe miss. A probe hit followed by a restore miss fails the build. After a prefix hit or fresh build, `actions/cache` attempts to save only on job success. A deployment failure also prevents saving.
- Refresh has a 30-minute limit. Missing caches and restores with no map files produce warnings and skip saving. Allow enough disk to unpack and repack the cache. Scheduling and storage limits can affect [cache retention](../../README.en.md#refreshing-the-cache).

## Release, testing and rollback

**Only a manual [Release](../../.github/workflows/release.yml) run publishes binaries.** Do not push the tag first. The workflow rejects existing tags. Callers on `@main` receive workflow changes directly, while `bluemap-action-version: latest` changes binaries when a stable release becomes latest.

1. **Publish a prerelease.** Choose **Release → Run workflow** in GitHub Actions. Select the target ref and verify the commit. Enter an unused numeric `vMAJOR.MINOR.PATCH` as `version` and select `prerelease`. Use the intended stable version now for in-place promotion. A suffix such as `-rc.1` requires `prerelease`.
2. **Check the artifacts.** The workflow validates the version and tag, runs `go vet ./...` and `go test ./...`, injects `-X main.version`, builds for [five targets](../../README.en.md#standalone-use) and produces SHA-256 entries in `checksums.txt`. It creates the tag and GitHub Release at the run’s `GITHUB_SHA`, generates release notes and uploads the files. Verify that the prerelease did not become `latest`.
3. **Test the exact tag.** Manually run [Test Reusable Workflow](../../.github/workflows/test-reusable-workflow.yml). Replace `latest` in `bluemap-action-version` with the full tag and leave `deploy: false` (default). This uses `test/test-onlinemap`, a real panel backup, cache and runner time. Check versions, map loading, frontend sync and the summary. **Selecting `deploy` passes the Netlify token and deploys to the configured production site.**
4. **Promote to stable.** After testing a stable-form tag, edit that release in GitHub Releases, clear the prerelease flag and verify it is the latest stable release. If testing a suffixed tag, run Release at the same commit with a new unused stable version and `prerelease` unchecked, then verify the new artifacts.
5. **To roll back**, mark the affected release as a prerelease again and verify `latest`, or pin `bluemap-action-version` to a previous compatible tag. For `v1.4.0`, disable forced rendering and verify the old binary can handle your worlds and frontend. If the workflow is at fault, pin the `uses` reference to a compatible ref instead of `@main`. Reverting the binary does not restore a deployed site or cache.
