package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EfinaServer/bluemap-action/internal/config"
	"github.com/EfinaServer/bluemap-action/internal/extractor"
	"github.com/EfinaServer/bluemap-action/internal/notice"
)

func levelData(t *testing.T, v string) []byte {
	t.Helper()
	var data bytes.Buffer
	w := gzip.NewWriter(&data)
	text := func(s string) string { return string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s }
	snapshot := "\x00"
	if strings.ContainsAny(v, " -w") {
		snapshot = "\x01"
	}
	const id = "\x00\x00\x13\x00"
	_, err := io.WriteString(w, "\x0a\x00\x00\x0a"+text("Data")+"\x03"+text("DataVersion")+id+
		"\x0a"+text("Version")+"\x08"+text("Name")+text(v)+"\x03"+text("Id")+id+
		"\x01"+text("Snapshot")+snapshot+"\x00\x00\x00")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestWorldVersions(t *testing.T) {
	for _, tc := range []struct {
		main, secondary, mc string
		off                 bool
		failure, warning    string
	}{
		{"26.3", "26.3", "26.3", false, "", ""},
		{"26.4", "26.3", "26.3", false, "minimum BlueMap: 5.30", ""},
		{"26.3", "26.4", "26.3", false, "world_nether", ""},
		{"26.4 Snapshot 2", "26.3", "26.3", false, "mc_version = \"26.4-snapshot-2\"", ""},
		{"26.4 Pre-Release 1", "26.3", "26.3", false, "mc_version = \"26.4-pre-1\"", ""},
		{"1.21.11 Release Candidate 1", "1.21.10", "1.21.10", false, "mc_version = \"1.21.11-rc1\"", ""},
		{"26.2", "26.3", "26.3", false, "", "older"},
		{"26.4", "", "26.3", true, "", "newer"},
		{"", "26.3", "26.3", false, "cannot verify", ""},
		{"25w46a", "26.3", "26.3", false, "cannot verify", ""},
		{"26.3", "", "26.3", false, "", "cannot verify"},
	} {
		cfg := config.ServerConfig{MinecraftVersion: tc.mc}
		if tc.off {
			cfg.VersionCheck = config.VersionCheckOff
		}
		var worlds []extractor.WorldResult
		dir := t.TempDir()
		for i, v := range []string{tc.main, tc.secondary} {
			name := []string{"world", "world_nether"}[i]
			root := filepath.Join(dir, name)
			if err := os.Mkdir(root, 0755); err != nil {
				t.Fatal(err)
			}
			if v != "" {
				if err := os.WriteFile(filepath.Join(root, "level.dat"), levelData(t, v), 0644); err != nil {
					t.Fatal(err)
				}
			}
			worlds = append(worlds, extractor.WorldResult{Name: name, Dir: root, Files: 1})
		}
		var log bytes.Buffer
		err := checkWorldVersions(cfg, worlds, notice.New(io.Discard, &log, false))
		if (err == nil) != (tc.failure == "") || err != nil && (!strings.Contains(err.Error(), tc.failure) || !strings.Contains(err.Error(), "level.dat")) || !strings.Contains(log.String(), tc.warning) || tc.warning == "" && log.Len() > 0 {
			t.Errorf("%+v: %v, %s", tc, err, log.String())
		}
	}
}

func TestLayoutEvidence(t *testing.T) {
	for _, tc := range []struct{ configured, dirs, want string }{
		{"unified", "saves/w/dimensions/minecraft/overworld saves/w_nether/dimensions/minecraft/the_nether", "plugin"},
		{"unified", "saves/w_nether/DIM-1", "plugin"},
		{"plugin", "saves/w/dimensions/minecraft/the_end", "unified"},
		{"plugin", "saves/w/DIM1", "vanilla"},
		{"vanilla", "saves/w/dimensions/minecraft/overworld", "unified plugin"},
		{"unified", "saves/w", "vanilla plugin"},
		{"unified", "saves/w/dimensions/minecraft/overworld saves/w_nether/DIM-1", "unified plugin"},
		{"plugin", "saves/w saves/w_nether/dimensions/minecraft/the_nether", "vanilla plugin"},
		{"plugin", "saves/w/DIM1 saves/w/dimensions/minecraft/the_nether", "vanilla unified"},
		{"unified", "saves/w saves/w/dimensions/minecraft/overworld", "vanilla unified plugin"},
		{"unified", "saves/w/dimensions/minecraft/overworld", ""},
		{"vanilla", "saves/w", ""},
		{"plugin", "saves/w/dimensions/minecraft/overworld", ""},
		{"plugin", "saves/w", ""},
		{"plugin", "saves/w/DIM1 saves/w_the_end/DIM1", "vanilla plugin"},
		{"vanilla", "saves/w/dimensions/mod/sky unrelated/DIM-1", ""},
		{"unified", "", ""},
	} {
		var dirs []extractor.RegionDir
		for _, dir := range strings.Fields(tc.dirs) {
			dirs = append(dirs, extractor.RegionDir{Path: dir})
		}
		if got := suggestLayout(config.ServerConfig{WorldName: "saves/w", ServerType: tc.configured}, dirs); strings.Join(got, " ") != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}
