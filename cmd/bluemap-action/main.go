package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/analyzer"
	"github.com/EfinaServer/bluemap-action/internal/assets"
	"github.com/EfinaServer/bluemap-action/internal/bluemap"
	"github.com/EfinaServer/bluemap-action/internal/compat"
	"github.com/EfinaServer/bluemap-action/internal/config"
	"github.com/EfinaServer/bluemap-action/internal/extractor"
	"github.com/EfinaServer/bluemap-action/internal/lang"
	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
	"github.com/EfinaServer/bluemap-action/internal/netlify"
	"github.com/EfinaServer/bluemap-action/internal/notice"
	"github.com/EfinaServer/bluemap-action/internal/pterodactyl"
	"github.com/EfinaServer/bluemap-action/internal/webapp"
)

// version is set at build time via -ldflags "-X main.version=..."
var version = "dev"

func getVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				if len(s.Value) > 7 {
					return s.Value[:7]
				}
				return s.Value
			}
		}
	}
	return version
}

type runOptions struct {
	force       bool
	forceMaps   []string
	serverDir   string
	panelURL    string
	apiKey      string
	summaryPath string
	ci          bool
	notices     *notice.Collector
	ensureCLI   func(context.Context, string, bluemap.Artifact) (string, error)
	render      func(context.Context, string, bluemap.RenderOptions) (time.Duration, []string, error)
}

func main() {
	flags := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	serverDir := flags.String("dir", ".", "server directory containing config.toml (e.g. onlinemap-01)")
	force := flags.Bool("force-render", false, "force BlueMap to redraw all selected maps")
	var forceMaps []string
	flags.Func("force-maps", "comma-separated map IDs to redraw with -force-render", func(value string) error {
		forceMaps = strings.Split(value, ",")
		for i := range forceMaps {
			forceMaps[i] = strings.TrimSpace(forceMaps[i])
		}
		return nil
	})
	err := flags.Parse(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err == nil && flags.NArg() > 0 {
		err = fmt.Errorf("unexpected arguments: %q", flags.Args())
	}

	opts := runOptions{
		force:       *force,
		forceMaps:   forceMaps,
		serverDir:   *serverDir,
		panelURL:    os.Getenv("PTERODACTYL_PANEL_URL"),
		apiKey:      os.Getenv("PTERODACTYL_API_KEY"),
		summaryPath: os.Getenv("GITHUB_STEP_SUMMARY"),
		ci:          os.Getenv("CI") == "true",
		notices:     notice.New(os.Stdout, os.Stderr, os.Getenv("GITHUB_ACTIONS") == "true"),
		render:      bluemap.Render,
		ensureCLI:   bluemap.EnsureCLI,
	}
	if err != nil {
		finish(opts, &buildSummary{toolVersion: getVersion()}, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, opts)
	stop()
	if err != nil {
		os.Exit(1)
	}
}

func finish(opts runOptions, sum *buildSummary, err error) {
	if err != nil {
		opts.notices.Error("Build failed", err.Error())
	}
	if opts.summaryPath != "" {
		if writeErr := writeGitHubSummary(opts.summaryPath, sum, opts.notices.Entries()); writeErr != nil {
			opts.notices.Warning("Summary", fmt.Sprintf("could not write GITHUB_STEP_SUMMARY: %v", writeErr))
		}
	} else if opts.ci {
		opts.notices.Warning("Summary", "CI=true but GITHUB_STEP_SUMMARY is not set; skipping summary")
	}
	opts.notices.PrintTotal()
	if err == nil {
		fmt.Printf("\n✅  Done!\n")
	}
}

func run(ctx context.Context, opts runOptions) (err error) {
	sum := &buildSummary{toolVersion: getVersion(), force: opts.force}
	defer func() { finish(opts, sum, err) }()
	notices := opts.notices
	if opts.force {
		sum.forceMaps = opts.forceMaps
		if os.Getenv("GITHUB_EVENT_NAME") == "schedule" {
			return errors.New("-force-render is not allowed on scheduled runs")
		}
	} else if len(opts.forceMaps) != 0 {
		notices.Warning("Render", "Ignoring -force-maps without -force-render")
		opts.forceMaps = nil
	}
	if opts.panelURL == "" {
		return errors.New("PTERODACTYL_PANEL_URL environment variable is required")
	}
	if opts.apiKey == "" {
		return errors.New("PTERODACTYL_API_KEY environment variable is required")
	}
	loc, err := time.LoadLocation("Asia/Taipei")
	if err != nil {
		return fmt.Errorf("loading timezone: %w", err)
	}

	const timestamp = "2006-01-02 15:04 MST"

	fmt.Printf("🗺  bluemap-action %s\n\n", sum.toolVersion)

	// Load config from the server directory.
	srv, err := config.Load(opts.serverDir)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	for _, warning := range srv.Warnings {
		notices.Warning("Configuration", warning)
	}

	worlds := srv.Config.ResolveWorlds()

	projectName := filepath.Base(srv.Dir)
	if srv.Config.Name != "" {
		projectName = srv.Config.Name
	}

	sum.config = srv.Config
	sum.projectName = projectName
	checksOff := srv.Config.ResolveVersionCheck() == config.VersionCheckOff
	if checksOff {
		notices.Warning("Version check", "Version checks are disabled (version_check = \"off\"); incompatible versions can delete map tiles")
	}
	var checker compat.Checker
	if err := checker.Check(ctx, srv.Config.BlueMapVersion, srv.Config.MinecraftVersion); err != nil {
		if !checksOff {
			return err
		}
		notices.Warning("BlueMap compatibility", err.Error())
	}
	if len(opts.forceMaps) > 0 {
		ids, err := mapcheck.ListIDs(srv.Dir)
		if err != nil {
			return err
		}
		if err := mapcheck.ValidateIDs(ids, opts.forceMaps); err != nil {
			return err
		}
	}

	fmt.Printf("📋  %s  (server: %s)\n", projectName, srv.Config.ServerID)
	fmt.Printf("    server type:        %s\n", srv.Config.ServerType)
	fmt.Printf("    world name:         %s\n", srv.Config.WorldName)
	fmt.Printf("    worlds:             %v\n", worlds)
	fmt.Printf("    minecraft version:  %s\n", srv.Config.MinecraftVersion)
	fmt.Printf("    bluemap version:    %s\n", srv.Config.BlueMapVersion)
	fmt.Printf("    download mode:      %s\n", srv.Config.ResolveDownloadMode())
	if srv.Config.DownloadConnections > 0 {
		fmt.Printf("    download conns:     %d (manual)\n\n", srv.Config.DownloadConnections)
	} else {
		fmt.Printf("    download conns:     auto\n\n")
	}

	// Step 1: Download and extract world data from Pterodactyl backup.
	client := pterodactyl.NewClient(opts.panelURL, opts.apiKey)

	backup, err := client.GetLatestBackup(ctx, srv.Config.ServerID)
	if err != nil {
		return fmt.Errorf("💥  error getting latest backup: %w", err)
	}

	sum.backup = backup

	fmt.Printf("💾  Latest backup: %s (%s, %s)\n", backup.Name, backup.UUID, analyzer.FormatSize(backup.Bytes))

	downloadURL, err := client.GetBackupDownloadURL(ctx, srv.Config.ServerID, backup.UUID)
	if err != nil {
		return fmt.Errorf("💥  error getting download URL: %w", err)
	}

	fmt.Printf("⬇️   Downloading and extracting worlds: %v\n", worlds)

	downloadStart := time.Now()
	dlOpts := extractor.DownloadOptions{
		Mode:        srv.Config.ResolveDownloadMode(),
		Connections: srv.Config.ResolveDownloadConnections(),
	}
	extracted, err := extractor.DownloadAndExtractWorlds(ctx, downloadURL, srv.Dir, worlds, dlOpts)
	if err != nil {
		return fmt.Errorf("💥  error extracting worlds: %w", err)
	}
	for _, world := range extracted.Worlds[1:] {
		if world.Files == 0 {
			notices.Warning("Backup", fmt.Sprintf("world %q was not found in the backup", world.Name))
		}
	}
	downloadDur := time.Since(downloadStart)

	sum.downloadDur = &downloadDur
	fmt.Printf("⏱   Download + extraction took %s\n", fmtDuration(downloadDur))

	// Step 2: Analyze extracted world sizes.
	if err := checkWorldVersions(srv.Config, extracted.Worlds, notices); err != nil {
		return err
	}
	fmt.Println()
	worldTotal, worldRows := analyzer.PrintWorldAnalysis(srv.Config.ServerType, srv.Dir, worlds)
	sum.worldRows = worldRows
	sum.worldTotal = &worldTotal
	if suggested := suggestLayout(srv.Config, extracted.RegionDirs); len(suggested) == 1 {
		notices.Warning("World layout", fmt.Sprintf("Backup region directories do not match server_type = %q. Set server_type = %q in config.toml", srv.Config.ServerType, suggested[0]))
	} else if len(suggested) > 1 {
		notices.Warning("World layout", fmt.Sprintf("Backup region directories are inconclusive. Check which worlds are active before choosing server_type from %s (configured: %q).", strings.Join(suggested, ", "), srv.Config.ServerType))
	}

	// Step 3: Download BlueMap CLI.
	fmt.Println()
	fmt.Printf("📦  BlueMap CLI v%s\n", srv.Config.BlueMapVersion)
	// Resolve can still return verified metadata if only the release notes failed to parse.
	release, lookupErr := checker.Resolve(ctx, srv.Config.BlueMapVersion)
	artifact := bluemap.Artifact{Version: srv.Config.BlueMapVersion, AssetName: release.AssetName, SHA256: release.SHA256}
	if artifact.SHA256 == "" {
		message := "No SHA-256 digest available; skipping jar verification"
		if lookupErr != nil {
			message += ": " + lookupErr.Error()
		}
		notices.Warning("BlueMap CLI", message)
	}
	jarPath, err := opts.ensureCLI(ctx, srv.Dir, artifact)
	if err != nil {
		return fmt.Errorf("💥  error downloading BlueMap CLI: %w", err)
	}

	// Step 4: Sync the frontend and deploy language files before rendering.
	if srv.Config.ResolveWebSync() == config.WebSyncAuto {
		result, err := webapp.Sync(webapp.Options{
			JarPath: jarPath, ServerDir: srv.Dir, ProjectName: projectName, MinecraftVersion: srv.Config.MinecraftVersion,
			Title: srv.Config.Web.Title, Description: srv.Config.Web.Description,
		})
		for _, warning := range result.Warnings {
			notices.Warning("Web sync", warning)
		}
		if err != nil {
			return fmt.Errorf("syncing webapp: %w", err)
		}
		if !result.Synced {
			fmt.Printf("  Skipping web sync: %s\n", result.Reason)
		}
	} else {
		fmt.Println("  Skipping web sync: web_sync is off")
	}
	langDir := filepath.Join(srv.Dir, "web", "lang")
	langCfg := lang.DeployConfig{
		ToolVersion:      sum.toolVersion,
		MinecraftVersion: srv.Config.MinecraftVersion,
		ProjectName:      projectName,
		RenderTime:       time.Now().In(loc).Format(timestamp),
	}

	fmt.Printf("\n📝  Deploying language files → %s\n", langDir)
	if err := lang.Deploy(langDir, langCfg); err != nil {
		return fmt.Errorf("💥  error deploying lang files: %w", err)
	}

	// Step 5: Deploy netlify.toml for static site hosting.
	fmt.Printf("📝  Deploying netlify.toml → %s\n", filepath.Join(srv.Dir, "web"))
	if err := netlify.DeployConfig(srv.Dir); err != nil {
		return fmt.Errorf("💥  error deploying netlify.toml: %w", err)
	}

	// Step 6: Run custom scripts.
	fmt.Printf("\n🔧  Running custom scripts...\n")
	warnings, err := bluemap.RunScripts(ctx, srv.Dir)
	for _, warning := range warnings {
		notices.Warning("Custom scripts", warning)
	}
	if err != nil {
		return fmt.Errorf("💥  error running custom scripts: %w", err)
	}

	// Step 7: Check the final map configurations, including any generated by scripts.
	input := mapcheck.Input{ServerDir: srv.Dir, WorldName: srv.Config.WorldName, ServerType: srv.Config.ServerType, OnlyMaps: opts.forceMaps}
	for _, region := range extracted.RegionDirs {
		input.RegionDirs = append(input.RegionDirs, mapcheck.RegionDir(region))
	}
	report, err := mapcheck.Check(input)
	if err != nil {
		return fmt.Errorf("checking maps: %w", err)
	}
	if reason, err := webapp.SkipReason(srv.Dir); err == nil && reason == "" {
		report.CheckCompression(srv.Dir)
	}
	before := guardTiles(srv.Dir, srv.Config.BlueMapVersion, &report)
	for _, warning := range report.Warnings {
		notices.Warning("Map configuration", warning)
	}
	for _, m := range report.Maps {
		if m.Status == mapcheck.Static {
			fmt.Println("  " + m.Message)
		}
	}
	if len(report.Errors) > 0 {
		return fmt.Errorf("invalid map configuration:\n%s", strings.Join(report.Errors, "\n"))
	}

	fmt.Printf("\n🔨  Running BlueMap CLI render...\n")
	renderDur, warnings, err := opts.render(ctx, jarPath, bluemap.RenderOptions{
		MinecraftVersion: srv.Config.MinecraftVersion, Force: opts.force, Input: input, Maps: report.Maps,
	})
	for _, warning := range warnings {
		notices.Warning("BlueMap render", warning)
	}
	if err != nil {
		return fmt.Errorf("💥  error during rendering: %w", err)
	}
	if err := before.verify(srv.Dir); err != nil {
		return err
	}
	sum.renderDur = &renderDur
	sum.renderedAt = time.Now().In(loc).Format(timestamp)
	fmt.Printf("⏱   Render took %s\n", fmtDuration(renderDur))

	// Step 8: BlueMap can install its own languages on first render.
	langCfg.RenderTime = sum.renderedAt
	if err := lang.Deploy(langDir, langCfg); err != nil {
		return fmt.Errorf("💥  error deploying lang files: %w", err)
	}
	if err := finalizeWeb(srv.Dir, notices); err != nil {
		return fmt.Errorf("💥  error finalizing compression: %w", err)
	}

	// Step 9: Analyze web output size after rendering.
	fmt.Println()
	webReport, err := analyzer.AnalyzeWebOutput(srv.Dir)
	if err != nil {
		notices.Warning("Web output", fmt.Sprintf("could not analyze web output: %v", err))
	} else {
		sum.web = webReport
		fmt.Printf("📊  Web Output Analysis\n")
		fmt.Printf("    web/ total size:   %s\n", analyzer.FormatSize(webReport.TotalSize))
		fmt.Printf("    web/ file count:   %d\n", webReport.FileCount)
		fmt.Printf("    web/ largest file: %s\n", analyzer.FormatSize(webReport.MaxFileSize))
	}

	return nil
}

func finalizeWeb(dir string, notices *notice.Collector) error {
	// Scripts can change webapp.conf, even when web sync was turned off.
	// If the output location is ambiguous, require normal settings validation.
	if reason, err := webapp.SkipReason(dir); err == nil && reason != "" {
		notices.Warning("Web output", "Skipping compression: "+reason)
		return nil
	}
	fmt.Printf("\n✏️   Rewriting asset references to compressed variants...\n")
	return assets.FinalizeCompression(dir)
}
