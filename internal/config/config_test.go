package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// This fixture mirrors the Wupa-Map config.toml.
const wupaConfig = `server_id = "b199d5ae"
server_type = "unified"
world_name = "world"
mc_version = "26.4.1"
bluemap_version = "5.31"
`

func loadConfig(t *testing.T, data string) (LoadedServer, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(dir)
}

func TestLoadWupaConfig(t *testing.T) {
	loaded, err := loadConfig(t, wupaConfig)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", loaded.Warnings)
	}
	cfg := loaded.Config
	if cfg.ResolveVersionCheck() != "strict" || cfg.ResolveWebSync() != "auto" {
		t.Errorf("unexpected mode defaults: version_check=%q, web_sync=%q",
			cfg.ResolveVersionCheck(), cfg.ResolveWebSync())
	}
	if cfg.Web.Title != nil || cfg.Web.Description != nil {
		t.Errorf("unexpected web overrides: %+v", cfg.Web)
	}
	if cfg.ResolveDownloadMode() != "auto" || cfg.ResolveDownloadConnections() != 0 {
		t.Errorf("unexpected download defaults: mode=%q, connections=%d",
			cfg.ResolveDownloadMode(), cfg.ResolveDownloadConnections())
	}
	if worlds := cfg.ResolveWorlds(); !slices.Equal(worlds, []string{"world"}) {
		t.Errorf("unexpected worlds: %v", worlds)
	}
}

func TestLoadWebAndVersionOptions(t *testing.T) {
	loaded, err := loadConfig(t, wupaConfig+`version_check = "off"
web_sync = "off"
download_mode = "single"
download_connections = 32
[web]
title = "{projectName} ({minecraftVersion})"
description = ""
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", loaded.Warnings)
	}
	cfg := loaded.Config
	if cfg.ResolveVersionCheck() != "off" || cfg.ResolveWebSync() != "off" {
		t.Errorf("unexpected modes: version_check=%q, web_sync=%q",
			cfg.ResolveVersionCheck(), cfg.ResolveWebSync())
	}
	if cfg.Web.Title == nil || *cfg.Web.Title != "{projectName} ({minecraftVersion})" {
		t.Errorf("unexpected web title: %v", cfg.Web.Title)
	}
	if cfg.Web.Description == nil || *cfg.Web.Description != "" {
		t.Errorf("unexpected web description: %v", cfg.Web.Description)
	}
	if cfg.ResolveDownloadMode() != "single" || cfg.ResolveDownloadConnections() != 32 {
		t.Errorf("unexpected download settings: mode=%q, connections=%d",
			cfg.ResolveDownloadMode(), cfg.ResolveDownloadConnections())
	}
}

func TestLoadUnknownKeys(t *testing.T) {
	loaded, err := loadConfig(t, wupaConfig+`download_mod = "parallel"
[web]
unknown = "value"
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Warnings) != 2 ||
		!strings.Contains(loaded.Warnings[0], "download_mod") ||
		!strings.Contains(loaded.Warnings[1], "web.unknown") {
		t.Errorf("unexpected warnings: %v", loaded.Warnings)
	}
}

func TestLoadInvalidValues(t *testing.T) {
	tests := []struct {
		key   string
		value string
		want  []string
	}{
		{"version_check", `"warn"`, []string{"strict", "off"}},
		{"version_check", `""`, []string{"strict", "off"}},
		{"web_sync", `"manual"`, []string{"auto", "off"}},
		{"web_sync", `""`, []string{"auto", "off"}},
		{"bluemap_version", `"vv5.31"`, nil},
		{"bluemap_version", `" 5.31"`, nil},
		{"bluemap_version", `"5.31 beta"`, nil},
		{"bluemap_version", `"5/31"`, nil},
		{"bluemap_version", `'5\31'`, nil},
		{"bluemap_version", `"5..31"`, nil},
		{"bluemap_version", `"5.31-"`, nil},
		{"mc_version", `" \t "`, nil},
		{"server_id", `" \t "`, nil},
		{"server_id", `"one/two"`, nil},
		{"server_id", `'one\two'`, nil},
		{"server_id", `".."`, nil},
		{"server_id", `"one%2Ftwo"`, nil},
		{"server_id", `"one?two"`, nil},
		{"world_name", `"/world"`, nil},
		{"world_name", `"C:/world"`, nil},
		{"world_name", `"."`, nil},
		{"world_name", `"backup/./world"`, nil},
		{"world_name", `"backup/../world"`, nil},
		{"world_name", `'backup\world'`, nil},
		{"world_name", `"world\u0085"`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.key+"/"+tt.value, func(t *testing.T) {
			lines := strings.Split(wupaConfig, "\n")
			for i, line := range lines {
				if strings.HasPrefix(line, tt.key+" = ") {
					lines[i] = ""
					break
				}
			}
			_, err := loadConfig(t, strings.Join(lines, "\n")+tt.key+" = "+tt.value+"\n")
			if err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Fatalf("expected validation error for %s, got %v", tt.key, err)
			}
			for _, option := range tt.want {
				if !strings.Contains(err.Error(), option) {
					t.Errorf("error %q should list %q", err, option)
				}
			}
		})
	}
}

func TestLoadVersionAndWorldNames(t *testing.T) {
	for _, mcVersion := range []string{"25w46a", "26.4-pre-1"} {
		t.Run(mcVersion, func(t *testing.T) {
			data := `server_id = "test-server"
server_type = "plugin"
world_name = "backup/My 世界///"
bluemap_version = "v5.32-beta.1"
mc_version = "` + mcVersion + `"
`
			loaded, err := loadConfig(t, data)
			if err != nil {
				t.Fatal(err)
			}
			cfg := loaded.Config
			if cfg.MinecraftVersion != mcVersion || cfg.BlueMapVersion != "5.32-beta.1" {
				t.Errorf("unexpected versions: Minecraft=%q, BlueMap=%q", cfg.MinecraftVersion, cfg.BlueMapVersion)
			}
			want := []string{"backup/My 世界", "backup/My 世界_nether", "backup/My 世界_the_end"}
			if cfg.WorldName != want[0] {
				t.Errorf("world_name = %q, want %q", cfg.WorldName, want[0])
			}
			if worlds := cfg.ResolveWorlds(); !slices.Equal(worlds, want) {
				t.Errorf("worlds = %v, want %v", worlds, want)
			}
		})
	}
}
