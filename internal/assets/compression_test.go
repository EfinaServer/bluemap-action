package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	index = `<!-- <script src="./assets/index-old.js"></script> -->
<script src="./custom.js"></script>
<script type="module" crossorigin src="./assets/index-Current1.js"></script>`
	bundle     = `a+".prbm";b+(x?"/textures.json.gz":"/textures.json")`
	compressed = `a+".prbm.gz";b+(x?"/textures.json.gz":"/textures.json.gz")`
	entryPath  = "web/assets/index-Current1.js"
)

func site(t *testing.T, settings, page, js string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web/assets"), 0755); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string]string{"web/settings.json": settings, "web/index.html": page, entryPath: js, "web/assets/index-old.js": bundle} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func assertFile(t *testing.T, dir, path, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q (%v), want %q", path, data, err, want)
	}
}

func TestFinalizeCompression(t *testing.T) {
	for _, tc := range []struct{ settings, js, want string }{
		{"{}", `a+'.prbm';b+'/textures.json'`, `a+'.prbm.gz';b+'/textures.json.gz'`},
		{`{"clientDecompression":false}`, bundle, compressed},
		{"{}", strings.ReplaceAll(bundle, ".prbm", ".prbm.gz"), compressed},
		{"{}", compressed, compressed},
	} {
		dir := site(t, tc.settings, index, tc.js)
		for range 2 {
			if err := FinalizeCompression(dir); err != nil {
				t.Fatal(err)
			}
			assertFile(t, dir, entryPath, tc.want)
			assertFile(t, dir, "web/assets/index-old.js", bundle)
		}
	}
}

func TestInvalidCompression(t *testing.T) {
	for _, tc := range []struct{ name, settings, page, js, problem string }{
		{"unsupported", `{"clientDecompression":true}`, index, bundle, "webapp.conf"},
		{"bad settings", "{", index, bundle, "settings.json"},
		{"missing entry", "{}", "<script src='other.js'></script>", bundle, "index.html"},
		{"missing JS", "{}", `<script src="assets/index-absent.js"></script>`, bundle, "index-absent.js"},
		{"traversal", "{}", `<script src="../assets/index-Current1.js"></script>`, bundle, "index.html"},
		{"missing tiles", "{}", index, `"/textures.json.gz"`, ".prbm"},
		{"missing textures", "{}", index, `".prbm"`, "textures.json"},
		{"unknown format", "{}", index, `".prbm.bak";"/textures.json.backup"`, ".prbm"},
		{"double gzip", "{}", index, `".prbm.gz.gz";"/textures.json.gz"`, ".prbm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := site(t, tc.settings, tc.page, tc.js)
			if err := FinalizeCompression(dir); err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Errorf("got %v, want error mentioning %q", err, tc.problem)
			}
			assertFile(t, dir, entryPath, tc.js)
		})
	}
}

func TestRejectEntrySymlink(t *testing.T) {
	dir := site(t, "{}", index, bundle)
	file := filepath.Join(dir, entryPath)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index-old.js", file); err != nil {
		t.Fatal(err)
	}
	if err := FinalizeCompression(dir); err == nil {
		t.Fatal("accepted symlink")
	}
	assertFile(t, dir, "web/assets/index-old.js", bundle)
}
