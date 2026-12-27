package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
)

func putFile(t *testing.T, dir, name string) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestTileFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"settings.json", "textures.json.gz", "rstate/x0/z0.tiles.dat", "tiles/0/x0/z0.rstate", "tiles/0/x1/z2.prbm.bak", "tiles/0/texture.png", "tiles/0/bad.prbm.gz", "live/x0/z0.prbm.gz"} {
		putFile(t, dir, "web/maps/end/"+name)
	}
	if got, err := findTiles(dir, "end"); err != nil || got != noTiles {
		t.Fatalf("metadata: %v %v", got, err)
	}
	for _, ext := range []string{".prbm", ".prbm.gz", ".prbm.deflate", ".prbm.zst", ".prbm.lz4"} {
		dir := t.TempDir()
		putFile(t, dir, "web/maps/end/tiles/0/x-1/2/z3/4"+ext)
		if got, err := findTiles(dir, "end"); err != nil || got != hiresTiles {
			t.Errorf("%s: %v %v", ext, got, err)
		}
	}
	putFile(t, dir, "web/maps/end/tiles/1/x0/z-1.png")
	if got, err := findTiles(dir, "end"); err != nil || got != lowresTiles {
		t.Errorf("PNG: %v %v", got, err)
	}
}

func TestTileGuard(t *testing.T) {
	for _, tc := range []struct {
		version                    string
		status                     mapcheck.Status
		missing, tiles, fail, warn bool
	}{
		{"5.16", mapcheck.Empty, false, true, true, false},
		{"5.22", mapcheck.Empty, false, true, true, false},
		{"5.23-rc1", mapcheck.Empty, false, true, true, false},
		{"5.23", mapcheck.Empty, false, true, false, false},
		{"5.16", mapcheck.Empty, true, true, false, false},
		{"5.16", mapcheck.Empty, false, false, false, false},
		{"5.16", mapcheck.Static, false, true, false, false},
		{"5.16", mapcheck.Unknown, false, true, false, true},
		{"5.31", mapcheck.Unknown, false, true, false, false},
		{"5.31", mapcheck.Renderable, false, true, false, false},
	} {
		dir := t.TempDir()
		if tc.tiles {
			putFile(t, dir, "web/maps/end/tiles/0/x0/z0.prbm.gz")
			putFile(t, dir, "web/maps/end/tiles/1/x0/z0.png")
		}
		report := mapcheck.Report{Maps: []mapcheck.Map{{ID: "end", File: "end.conf", Status: tc.status, MissingRoot: tc.missing}}}
		before := guardTiles(dir, tc.version, &report)
		if (len(report.Errors) > 0) != tc.fail || (len(report.Warnings) > 0) != tc.warn {
			t.Fatalf("%+v: %+v", tc, report)
		}
		if tc.fail || tc.warn {
			for _, word := range []string{"5.23", "end.conf", "world", "delete"} {
				if !strings.Contains(strings.Join(append(report.Errors, report.Warnings...), " "), word) {
					t.Errorf("missing %q: %+v", word, report)
				}
			}
		}
		if tc.fail {
			continue
		}
		if err := before.verify(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(dir, "web/maps/end/tiles/0")); err != nil {
			t.Fatal(err)
		}
		err := before.verify(dir)
		wantLoss := tc.tiles && !tc.missing && tc.status != mapcheck.Static
		if (err != nil) != wantLoss || err != nil && !strings.Contains(err.Error(), "end") {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestGuardPartialRender(t *testing.T) {
	dir := t.TempDir()
	for id, config := range map[string]string{
		"selected": "world: world", "cold": "world: world", "other": "world: world",
		"warm": "world: world", "flat": "world: world", "bad": `world: ""`,
		"missing": "world: absent", "empty": "world: world, dimension: the_end",
		"display": "name: display", "unclear": `include "common.conf"`,
	} {
		file := filepath.Join("config/maps", id+".conf")
		putFile(t, dir, file)
		if err := os.WriteFile(filepath.Join(dir, file), []byte(config), 0644); err != nil {
			t.Fatal(err)
		}
	}
	putFile(t, dir, "world/region/r.0.0.mca")
	putFile(t, dir, "web/maps/cold/settings.json")
	putFile(t, dir, "web/maps/warm/tiles/0/x0/z0.prbm.gz")
	putFile(t, dir, "web/maps/flat/tiles/1/x0/z0.png")
	putFile(t, dir, "web/maps/display/live/markers.json")
	input := mapcheck.Input{ServerDir: dir, WorldName: "world", OnlyMaps: []string{"selected"}}
	report, err := mapcheck.Check(input)
	if err != nil || len(report.Maps) != 1 || len(report.Errors) != 0 {
		t.Fatalf("selection: %+v %v", report, err)
	}
	before := guardTiles(dir, "5.31", &report)
	problems := strings.Join(report.Errors, " ")
	for _, s := range []string{"cold", "other", "normal build", "-force-maps"} {
		if !strings.Contains(problems, s) {
			t.Errorf("missing %q in %q", s, problems)
		}
	}
	for _, s := range []string{"bad", "warm", "flat", "missing", "empty", "display", "unclear"} {
		if strings.Contains(problems, s) {
			t.Errorf("blocked on %q: %s", s, problems)
		}
	}
	if len(before) != 0 || len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], "unclear") {
		t.Fatalf("warnings %v, snapshot %v", report.Warnings, before)
	}
	input.OnlyMaps = append(input.OnlyMaps, "cold", "other", "unclear")
	report, err = mapcheck.Check(input)
	guardTiles(dir, "5.31", &report)
	if err != nil || len(report.Errors) != 0 {
		t.Errorf("selected previously cold maps: %v %v", report.Errors, err)
	}
}

func TestStaticMapData(t *testing.T) {
	for _, file := range []string{"", "live/markers.json", "settings.json", "tiles/1/x0/z0.png"} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "web/maps/gallery/empty"), 0755); err != nil {
			t.Fatal(err)
		}
		if file != "" {
			putFile(t, dir, "web/maps/gallery/"+file)
		}
		report := mapcheck.Report{Maps: []mapcheck.Map{{ID: "gallery", Status: mapcheck.Static}}}
		guardTiles(dir, "5.31", &report)
		if len(report.Errors) != 0 || (len(report.Warnings) > 0) != (file == "") {
			t.Fatalf("%q: %+v", file, report)
		}
	}
}

func TestLegacyPNGOnly(t *testing.T) {
	dir := t.TempDir()
	putFile(t, dir, "web/maps/end/tiles/1/x0/z0.png")
	report := mapcheck.Report{Maps: []mapcheck.Map{{ID: "end", File: "end.conf", Status: mapcheck.Empty}}}
	before := guardTiles(dir, "5.16", &report)
	if len(report.Errors) != 0 || len(report.Warnings) == 0 {
		t.Fatalf("PNG only: %+v", report)
	}
	if err := os.RemoveAll(filepath.Join(dir, "web/maps/end")); err != nil {
		t.Fatal(err)
	}
	err := before.verify(dir)
	if err == nil || !strings.Contains(err.Error(), "web/maps/end") || !strings.Contains(err.Error(), "cache") {
		t.Errorf("missing recovery advice: %v", err)
	}
}
