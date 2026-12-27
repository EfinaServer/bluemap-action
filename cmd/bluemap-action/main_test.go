package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/bluemap"
	"github.com/EfinaServer/bluemap-action/internal/notice"
)

func TestCLIArgs(t *testing.T) {
	if len(os.Args) > 2 && os.Args[2] == "--" {
		os.Args = append(os.Args[:1], os.Args[3:]...)
		main()
		return
	}
	for _, tc := range []struct {
		args []string
		exit int
		want []string
	}{
		{[]string{"-force-render", "false", "-force-maps", "nether"}, 2, []string{"unexpected", "false", "-force-maps", "nether"}},
		{[]string{"-dir", "demo", "extra"}, 2, []string{"unexpected", "extra"}},
		{[]string{"-h"}, 0, []string{"  -force-maps ", "  -force-render\n"}},
	} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{"-test.run=^TestCLIArgs$", "--"}, tc.args...)...)
		cmd.Env = []string{}
		b, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit {
			t.Errorf("%q: %v, %s", tc.args, err, b)
		}
		for _, want := range tc.want {
			if !strings.Contains(string(b), want) {
				t.Errorf("%q: missing %q in %s", tc.args, want, b)
			}
		}
	}
}

func TestRun(t *testing.T) {
	for _, tc := range []string{"success", "download error", "no primary", "render error", "missing credentials", "invalid maps", "checks off", "bad compression"} {
		t.Run(tc, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg := `server_id = "demo"
server_type = "plugin"
world_name = "world"
mc_version = "1.21.11"
bluemap_version = "5.31"
download_mode = "single"
unknown = "warn"
`
			if tc == "checks off" {
				cfg = strings.Replace(cfg, "1.21.11", "26.5", 1) + "version_check = \"off\"\n"
			}
			write("config.toml", cfg)
			if err := os.MkdirAll(filepath.Join(dir, "config/maps"), 0755); err != nil {
				t.Fatal(err)
			}
			write("config/maps/demo.conf", "name: \"Static\"")
			if tc == "bad compression" {
				write("config/maps/demo.conf", "world: world")
				putFile(t, dir, "config/storages/file.conf")
				write("config/storages/file.conf", "compression: zstd")
			}
			if tc == "invalid maps" {
				write("config/maps/first.conf", "world: \"\"")
				write("config/maps/second.conf", "world: \"\"")
			}
			web := zipFiles(t, map[string]string{
				"index.html":           `<script src="./assets/index-test.js"></script>`,
				"assets/index-test.js": `".prbm" "/textures.json"`,
			})
			write(bluemap.CLIJarName("5.31"), zipFiles(t, map[string]string{"de/bluecolored/bluemap/webapp.zip": web}))
			var data bytes.Buffer
			gz := gzip.NewWriter(&data)
			tw := tar.NewWriter(gz)
			name := "world/level.dat"
			if tc == "no primary" {
				name = "world_nether/level.dat"
			}
			level := levelData(t, "1.21.11")
			if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(level))}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(level); err != nil {
				t.Fatal(err)
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/client/servers/demo/backups":
					io.WriteString(w, `{"data":[{"attributes":{"uuid":"latest","name":"test backup","is_successful":true,"bytes":100,"created_at":"2026-01-01T00:00:00Z"}}]}`)
				case "/api/client/servers/demo/backups/latest/download":
					fmt.Fprintf(w, `{"attributes":{"url":"http://%s/archive?token=secret"}}`, r.Host)
				case "/archive":
					if r.Header.Get("Authorization") != "" {
						t.Error("panel key sent with download")
					}
					if tc == "download error" {
						http.Error(w, r.URL.String(), http.StatusForbidden)
						return
					}
					w.Write(data.Bytes())
				default:
					t.Errorf("unexpected request %v", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer panel.Close()
			var log bytes.Buffer
			opts := runOptions{
				ensureCLI: func(_ context.Context, server string, a bluemap.Artifact) (string, error) {
					if a.Version != "5.31" || a.AssetName != "bluemap-5.31-cli.jar" || len(a.SHA256) != 64 {
						t.Fatalf("artifact: %+v", a)
					}
					return filepath.Join(server, bluemap.CLIJarName(a.Version)), nil
				},
				serverDir:   dir,
				panelURL:    panel.URL,
				apiKey:      "test",
				summaryPath: filepath.Join(dir, "summary"),
				notices:     notice.New(&log, io.Discard, true),
			}
			if tc == "missing credentials" {
				opts.apiKey = ""
			}
			if tc == "success" {
				t.Setenv("GITHUB_EVENT_NAME", "workflow_dispatch")
				opts.force, opts.forceMaps = true, []string{"demo"}
				write("config/maps/other.conf", "world: \"\"")
			}
			rendered := false
			opts.render = func(ctx context.Context, jar string, options bluemap.RenderOptions) (time.Duration, []string, error) {
				server, mc := options.Input.ServerDir, options.MinecraftVersion
				if len(options.Maps) != 1 || options.Maps[0].ID != "demo" || options.Force != opts.force || len(options.Input.OnlyMaps) != len(opts.forceMaps) {
					t.Fatalf("wrong selection: %+v", options.Maps)
				}
				rendered = true
				if server != dir || !strings.Contains(cfg, "mc_version = \""+mc+"\"") || jar != filepath.Join(dir, bluemap.CLIJarName("5.31")) {
					t.Errorf("bad render args %q %q %q", jar, server, mc)
				}
				for _, file := range []string{"world/level.dat", "web/lang/en.conf", "web/netlify.toml", "web/index.html"} {
					if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
						t.Error(err)
					}
				}
				if tc == "render error" {
					return 0, nil, errors.New("render stopped")
				}
				write("web/settings.json", "{}")
				write("web/lang/en.conf", "replaced by BlueMap")
				return time.Second, []string{"monitor warning"}, nil
			}
			err := run(t.Context(), opts)
			success := tc == "success" || tc == "checks off"
			if (err == nil) != success || rendered != (success || tc == "render error") {
				t.Fatalf("render called: %v, error: %v", rendered, err)
			}
			b, readErr := os.ReadFile(opts.summaryPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			summary := string(b)
			if tc == "checks off" {
				for _, msg := range []string{"Version checks are disabled", "unsupported Minecraft version", "older than"} {
					if !strings.Contains(summary, msg) {
						t.Errorf("missing warning %q: %s", msg, summary)
					}
				}
				if strings.Contains(summary, "skipping jar verification") {
					t.Error("digest verification was disabled")
				}
			}
			if tc == "invalid maps" && (!strings.Contains(summary, "first.conf") || !strings.Contains(summary, "second.conf")) {
				t.Errorf("missing map errors: %s", summary)
			}
			if !strings.Contains(log.String(), "Notices:") || strings.Contains(summary+log.String(), "token=secret") {
				t.Errorf("log %s summary %s", log.String(), summary)
			}
			if tc == "download error" && (err == nil || !strings.Contains(err.Error(), "403")) {
				t.Fatalf("missing HTTP status: %v", err)
			}
			if err != nil {
				if !strings.Contains(log.String(), "::error") || !strings.Contains(summary, cell(err.Error())) || !strings.Contains(summary, "Rendered At** | N/A") || !strings.Contains(summary, "File Count** | N/A") {
					t.Errorf("failure log %s summary %s", log.String(), summary)
				}
			}
			if rendered {
				for _, want := range []string{"unknown config key unknown", "world_nether", "world_the_end"} {
					if !strings.Contains(summary, want) || strings.Index(summary, want) > strings.Index(summary, "Server Configuration") {
						t.Errorf("missing notice %q in %s", want, summary)
					}
				}
			}
			if tc == "success" {
				if !strings.Contains(summary, "monitor warning") || !strings.Contains(summary, "Force Render** | true") || !strings.Contains(summary, "Force Maps** | demo") {
					t.Error("missing render warning")
				}
				content, err := os.ReadFile(filepath.Join(dir, "web/assets/index-test.js"))
				lang, langErr := os.ReadFile(filepath.Join(dir, "web/lang/en.conf"))
				if langErr != nil || !bytes.Contains(lang, []byte("bluemap-action")) {
					t.Errorf("language was not restored: %v", langErr)
				}
				if err != nil || string(content) != `".prbm.gz" "/textures.json.gz"` || strings.Contains(summary, "File Count** | N/A") || !strings.Contains(summary, "BlueMap CLI Duration** | 1s") {
					t.Errorf("web output %s, %v summary %s", content, err, summary)
				}
			}
		})
	}
}

func TestForceGuards(t *testing.T) {
	dir := t.TempDir()
	opts := runOptions{serverDir: dir, notices: notice.New(io.Discard, io.Discard, false), force: true, forceMaps: []string{"missing"}}
	t.Setenv("GITHUB_EVENT_NAME", "schedule")
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "schedule") {
		t.Fatalf("schedule: %v", err)
	}
	t.Setenv("GITHUB_EVENT_NAME", "workflow_dispatch")
	if err := os.MkdirAll(filepath.Join(dir, "config/maps"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("server_id='demo'\nserver_type='plugin'\nworld_name='world'\nmc_version='26.3'\nbluemap_version='5.29'"), 0600); err != nil {
		t.Fatal(err)
	}
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected panel access") }))
	defer panel.Close()
	opts.panelURL, opts.apiKey = panel.URL, "test"
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "unknown map ID") {
		t.Fatalf("map: %v", err)
	}
	opts.force = false
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("server_id='demo'\nserver_type='plugin'\nworld_name='world'\nmc_version='26.4'\nbluemap_version='5.29'"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "minimum BlueMap: 5.30") {
		t.Fatalf("compat: %v", err)
	}
	opts.apiKey = ""
	opts.notices = notice.New(io.Discard, io.Discard, false)
	_ = run(t.Context(), opts)
	if entries := opts.notices.Entries(); len(entries) < 1 || !strings.Contains(entries[0].Message, "-force-maps") {
		t.Fatalf("missing warning: %v", entries)
	}
}

func zipFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestMissingWebSettings(t *testing.T) {
	for _, conf := range []string{"enabled: true", "enabled: false", "webroot: other"} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "config"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config/webapp.conf"), []byte(conf), 0644); err != nil {
			t.Fatal(err)
		}
		notices := notice.New(io.Discard, io.Discard, false)
		err := finalizeWeb(dir, notices)
		if (err != nil) != (conf == "enabled: true") || err == nil && len(notices.Entries()) != 1 {
			t.Errorf("%s: %v, %v", conf, err, notices.Entries())
		}
	}
}
