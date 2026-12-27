package extractor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func serveBackup(t *testing.T, data []byte) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(s.Close)
	return s.URL
}

func TestCleanAllWorlds(t *testing.T) {
	dir := t.TempDir()
	worlds := []string{"world", "world_nether", "world_the_end"}
	for _, data := range [][]byte{
		archive(t, "world/level.dat", "world_nether/region/r.0.0.mca"),
		archive(t, "world/region/r.1.0.mca"),
	} {
		_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, data), dir, worlds, DownloadOptions{Mode: "single"})
		check(t, err)
	}
	for _, name := range []string{"world/level.dat", "world_nether/region/r.0.0.mca"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stale file %q: %v", name, err)
		}
	}
}

func TestCleanPreviouslyExtractedSplitWorlds(t *testing.T) {
	for _, unmanaged := range []string{"", "directory", "nonempty marker", "symlink"} {
		t.Run("unmanaged="+unmanaged, func(t *testing.T) {
			dir := t.TempDir()
			const world = "saves/world"
			const nether = world + "_nether"
			const end = world + "_the_end"
			first := archive(t, world+"/level.dat", nether+"/DIM-1/region/r.0.0.mca", end+"/DIM1/region/r.0.0.mca")
			_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, first), dir, []string{world, nether, end}, DownloadOptions{Mode: "single"})
			check(t, err)
			endDir := filepath.Join(dir, end)
			endMarker := filepath.Join(endDir, marker)
			kept := filepath.Join(endDir, "DIM1/region/r.0.0.mca")
			switch unmanaged {
			case "directory":
				check(t, os.Remove(endMarker))
			case "nonempty marker":
				check(t, os.WriteFile(endMarker, []byte("not owned"), 0600))
			case "symlink":
				target := filepath.Join(t.TempDir(), "world")
				check(t, os.Rename(endDir, target))
				check(t, os.Symlink(target, endDir))
			}
			second := archive(t, world+"/dimensions/minecraft/overworld/region/r.0.0.mca")
			_, err = DownloadAndExtractWorlds(t.Context(), serveBackup(t, second), dir, []string{world}, DownloadOptions{Mode: "single"})
			check(t, err)
			if _, err := os.Lstat(filepath.Join(dir, nether)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("stale Nether: %v", err)
			}
			if unmanaged == "" {
				if _, err := os.Lstat(endDir); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("stale End: %v", err)
				}
			} else {
				data, err := os.ReadFile(kept)
				if err != nil || string(data) != "data" {
					t.Errorf("unmanaged End: %q, %v", data, err)
				}
			}
		})
	}
}

func TestRejectUnmanagedRootsBeforeDownload(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
	defer s.Close()
	for _, kind := range []string{"directory", "symlink", "file", "linked marker", "nonempty marker", "linked parent"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			other := t.TempDir()
			target := filepath.Join(dir, "world")
			name := "world"
			switch kind {
			case "directory":
				check(t, os.Mkdir(target, 0755))
			case "symlink":
				check(t, os.Symlink(other, target))
			case "file":
				check(t, os.WriteFile(target, nil, 0600))
			case "linked marker":
				check(t, os.Mkdir(target, 0755))
				check(t, os.Symlink(filepath.Join(other, "data"), filepath.Join(target, ".bluemap-action")))
			case "nonempty marker":
				check(t, os.Mkdir(target, 0755))
				check(t, os.WriteFile(filepath.Join(target, marker), []byte("keep"), 0600))
			case "linked parent":
				check(t, os.Symlink(other, target))
				name = "world/nested"
			}
			check(t, os.WriteFile(filepath.Join(other, "data"), []byte("keep"), 0600))
			_, err := DownloadAndExtractWorlds(t.Context(), s.URL, dir, []string{name}, DownloadOptions{})
			if err == nil || !strings.Contains(err.Error(), target) {
				t.Errorf("missing path in error: %v", err)
			}
			if _, err := os.Lstat(target); err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(filepath.Join(other, "data")); err != nil {
				t.Error(err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("started %d requests", calls.Load())
	}
}

func TestRejectOverlappingWorlds(t *testing.T) {
	for _, names := range [][]string{{"world", "world/child"}, {"world/child", "world"}, {"world", "./world"}} {
		if _, err := prepareWorlds(t.TempDir(), names); err == nil || !strings.Contains(err.Error(), "overlapping") {
			t.Errorf("worlds %v: %v", names, err)
		}
	}
}

func TestExtractNonUTF8Filename(t *testing.T) {
	name := "world/datapacks/\xb5\xd8\xcd\xbc.zip"
	dir := t.TempDir()
	fixture := archive(t, "world/level.dat", name)
	_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, fixture), dir, []string{"world"}, DownloadOptions{Mode: "single"})
	if err != nil {
		probe := filepath.Join(t.TempDir(), filepath.Base(name))
		probeErr := os.WriteFile(probe, []byte("probe"), 0600)
		var pathErr *os.PathError
		if probeErr != nil && errors.As(err, &pathErr) && errors.Is(probeErr, pathErr.Err) {
			t.Skipf("filesystem rejects this byte sequence: %v", probeErr)
		}
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(data) != "data" {
		t.Fatalf("non-UTF-8 file: %q, %v", data, err)
	}
}

func TestRejectWindowsReservedPaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows path semantics")
	}
	for _, name := range []string{"world/aux.dat", "world/NUL/ignored", "world/nested/C:drive"} {
		data := archive(t, "world/level.dat", name)
		_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, data), t.TempDir(), []string{"world"}, DownloadOptions{Mode: "single"})
		if err == nil || !strings.Contains(err.Error(), "invalid path") {
			t.Errorf("reserved name %q: %v", name, err)
		}
	}
}

func TestInvalidPathsOnlyFailSelectedWorlds(t *testing.T) {
	t.Setenv("GODEBUG", "tarinsecurepath=0")
	for _, name := range []string{"saves/world/bad\\file", "./saves//world/../other", "saves\\world\\file", "/saves/world/file", "other/../saves/world/file"} {
		data := archive(t, "saves/world/level.dat", name)
		_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, data), t.TempDir(), []string{"saves/world"}, DownloadOptions{Mode: "single"})
		if err == nil || !strings.Contains(err.Error(), "invalid archive path") {
			t.Errorf("expected invalid path for %q, got %v", name, err)
		}
	}
	data := archive(t, "plugins/bad\\name", "saves/world_old\\x/region/r.0.0.mca", "other/../other/file", "/other/file", "saves/world/level.dat")
	got, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, data), t.TempDir(), []string{"saves/world"}, DownloadOptions{Mode: "single"})
	if err != nil || len(got.RegionDirs) != 0 || got.Worlds[0].Files != 1 {
		t.Fatalf("unrelated invalid paths: %+v, %v", got, err)
	}
}

func TestRejectInvalidArchives(t *testing.T) {
	for _, names := range [][]string{{"other/level.dat"}, {"world/"}, {"world"}, {"world/level.dat", "./world/level.dat"}, {"world/level.dat", "world/../config/invalid"}, {"world/.bluemap-action"}} {
		t.Run(names[0], func(t *testing.T) {
			dir := t.TempDir()
			_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, archive(t, names...)), dir, []string{"world"}, DownloadOptions{Mode: "single"})
			if err == nil {
				t.Errorf("accepted %v", names)
			}
			if _, err := os.Stat(filepath.Join(dir, "config")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("wrote outside world: %v", err)
			}
		})
	}
}

func TestResult(t *testing.T) {
	dir := t.TempDir()
	data := archive(t, "./saves/world/level.dat", "saves/world/region/r.0.0.mca", "saves/world/region/r.1.-2.mca",
		"saves/world/dimensions/minecraft/the_nether/region/r.-1.2.mca", "world_nether/DIM-1/region/r.0.0.mca",
		"invalid/region/r.x.1.mca", "empty/region/r.0.0.mca", "other/r.0.0.mca")
	result, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, data), dir, []string{"saves/world", "saves/world_nether"}, DownloadOptions{Mode: "single"})
	check(t, err)
	want := []WorldResult{{"saves/world", filepath.Join(dir, "saves/world"), 4, true}, {"saves/world_nether", filepath.Join(dir, "saves/world_nether"), 0, false}}
	regions := []RegionDir{{"saves/world", true}, {"saves/world/dimensions/minecraft/the_nether", true}, {"world_nether/DIM-1", false}}
	if !slices.Equal(result.Worlds, want) || !slices.Equal(result.RegionDirs, regions) {
		t.Fatalf("unexpected result: %+v", result)
	}
	for name, perm := range map[string]os.FileMode{"saves/world/level.dat": 0644, "saves/world/region": 0755} {
		info, err := os.Stat(filepath.Join(dir, name))
		check(t, err)
		if info.Mode().Perm() & ^perm != 0 {
			t.Errorf("unexpected permissions: %v", info.Mode())
		}
	}
}

func TestInterruptedExtractionCanBeReplaced(t *testing.T) {
	dir := t.TempDir()
	data := archive(t, "world/old")
	_, err := DownloadAndExtractWorlds(t.Context(), serveBackup(t, data[:len(data)-8]), dir, []string{"world"}, DownloadOptions{Mode: "single"})
	if err == nil {
		t.Fatal("expected failure")
	}
	if _, err := os.Stat(filepath.Join(dir, "world", marker)); err != nil {
		t.Fatal(err)
	}
	_, err = DownloadAndExtractWorlds(t.Context(), serveBackup(t, archive(t, "world/new")), dir, []string{"world"}, DownloadOptions{Mode: "single"})
	check(t, err)
	if _, err := os.Stat(filepath.Join(dir, "world", "old")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale file: %v", err)
	}
}
