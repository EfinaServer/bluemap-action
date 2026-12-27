package webapp

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const page = `<meta name="version" content="5.31">
<meta name="description"
 content="original">
<meta name="og:description" content="share">
<meta name="og:site_name" content="site">
<meta name="og:title" content="preview">
<title>title</title>
<script type="module" src="./assets/index-New_1234.js"></script>
<link rel="stylesheet" href="./assets/index-Css12345.css">`

type entry struct {
	name, data string
	mode       os.FileMode
}

func archive(t *testing.T, files ...entry) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		h := zip.FileHeader{Name: f.name}
		h.SetMode(f.mode)
		w, err := z.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func write(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func check(t *testing.T, dir, name, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "web", name))
	if err != nil || string(data) != want {
		t.Errorf("%s = %q, %v; want %q", name, data, err, want)
	}
}

func missing(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, "web", name)); !os.IsNotExist(err) {
		t.Errorf("%s should be absent, got %v", name, err)
	}
}

func setup(t *testing.T, extras ...entry) Options {
	t.Helper()
	dir := t.TempDir()
	files := []entry{
		{"index.html", page, 0644},
		{"assets/", "", os.ModeDir | 0755},
		{"assets/index-New_1234.js", "bundle", 0644},
		{"assets/index-Css12345.css", "styles", 0644},
		{"assets/poi.svg", "stock", 0644},
	}
	data := archive(t, append(files, extras...)...)
	jar := archive(t, entry{"de/bluecolored/bluemap/webapp.zip", data, 0644})
	return Options{JarPath: write(t, dir, "cli.jar", jar), ServerDir: dir}
}

func syncOK(t *testing.T, o Options) {
	t.Helper()
	r, err := Sync(o)
	if err != nil || !r.Synced || len(r.Warnings) > 0 || r.Reason != "" {
		t.Fatalf("Sync = %+v, %v", r, err)
	}
}

func TestSyncUpgrade(t *testing.T) {
	protected := []string{"maps/world/tile", "lang/en.conf", "settings.json", "netlify.toml"}
	var extras []entry
	for _, name := range append(protected, "sql.php") {
		extras = append(extras, entry{name, "do not copy", 0644})
	}
	o := setup(t, extras...)
	dir := o.ServerDir
	branded := strings.NewReplacer(`"original"`, `"A &amp; B"`, `"share"`, `"&#34;C&#34;"`, `"site"`, `"D"`, `"preview"`, `"E"`, ">title<", ">F&lt;G<").Replace(page)
	old := strings.NewReplacer("5.31", "5.16", "New_1234", "Old12345", "\n", "\r\n").Replace(branded)
	write(t, dir, "web/index.html", old)
	keep := append(protected, "assets/poi.svg", "assets/index-Unknown1.js", "assets/custom.js")
	for _, name := range keep {
		write(t, dir, "web/"+name, "keep")
	}
	for _, name := range []string{"assets/index-Old12345.js", "assets/index-Old12345.js.map"} {
		write(t, dir, "web/"+name, "old")
	}
	for range 2 {
		write(t, dir, "web/assets/index-New_1234.js", "rewritten")
		syncOK(t, o)
		check(t, dir, "index.html", branded)
		check(t, dir, "assets/index-New_1234.js", "bundle")
		check(t, dir, "assets/index-Css12345.css", "styles")
		for _, name := range keep {
			check(t, dir, name, "keep")
		}
		for _, name := range []string{"assets/index-Old12345.js", "assets/index-Old12345.js.map", "sql.php"} {
			missing(t, dir, name)
		}
	}
}

func TestSyncBranding(t *testing.T) {
	o := setup(t)
	syncOK(t, o)
	check(t, o.ServerDir, "index.html", page)
	check(t, o.ServerDir, "assets/poi.svg", "stock")
	custom := `<title>My &amp; Title</title><meta name="description" content="Mine"><aside>Custom</aside>`
	write(t, o.ServerDir, "web/index.html", custom)
	write(t, o.ServerDir, "web/assets/index-New_1234.js", "custom")
	r, err := Sync(o)
	if err != nil || r.Synced || r.Reason == "" || !strings.Contains(strings.Join(r.Warnings, " "), "[web]") {
		t.Fatalf("Sync = %+v, %v", r, err)
	}
	for _, text := range []string{"customizations will be replaced", "webapp.conf", "scripts", "styles"} {
		if !strings.Contains(strings.Join(r.Warnings, " "), text) {
			t.Errorf("warning lacks %q: %v", text, r.Warnings)
		}
	}
	check(t, o.ServerDir, "index.html", custom)
	check(t, o.ServerDir, "assets/index-New_1234.js", "custom")

	title := `{projectName} "{minecraftVersion}"`
	o.Title, o.ProjectName, o.MinecraftVersion = &title, "<A&B>", "26.4"
	want := strings.NewReplacer(`"original"`, `"Mine"`, `"site"`, `"TITLE"`, `"preview"`, `"TITLE"`, ">title<", ">TITLE<").Replace(page)
	want = strings.ReplaceAll(want, "TITLE", "&lt;A&amp;B&gt; &#34;26.4&#34;")
	for range 2 {
		syncOK(t, o)
		check(t, o.ServerDir, "index.html", want)
	}
	description := ""
	o.Title, o.Description = nil, &description
	syncOK(t, o)
	check(t, o.ServerDir, "index.html", strings.NewReplacer(`"Mine"`, `""`, `"share"`, `""`).Replace(want))
}

func TestSyncPreservesAssetsFromCustomHomePage(t *testing.T) {
	o := setup(t)
	title := "New title"
	o.Title = &title
	old := strings.ReplaceAll(page, "New_1234", "Old12345") +
		`<link rel="stylesheet" href="./assets/custom-override.css">
<script src="./assets/site-settings.js"></script>
<link rel="icon" href="./assets/logo-original.png">
<script src="./assets/index-Custom01.js"></script>`
	write(t, o.ServerDir, "web/index.html", old)
	assets := []string{"assets/custom-override.css", "assets/site-settings.js", "assets/logo-original.png",
		"assets/index-Custom01.js", "assets/index-Custom01.js.map", "assets/index-Old12345.js"}
	for _, name := range assets {
		write(t, o.ServerDir, "web/"+name, "keep")
	}
	syncOK(t, o)
	for _, name := range assets {
		check(t, o.ServerDir, name, "keep")
	}
}

func TestSyncRemovesOnlyStockAssetPrefixes(t *testing.T) {
	const oldName, newName = "assets/custom-Old12345.js", "assets/custom-New_1234.js"
	template := strings.ReplaceAll(page, "assets/index-New_1234.js", newName)
	o := setup(t)
	data := archive(t, entry{"index.html", template, 0644}, entry{newName, "bundle", 0644},
		entry{"assets/index-Css12345.css", "styles", 0644})
	write(t, o.ServerDir, "cli.jar", archive(t, entry{webArchive, data, 0644}))
	write(t, o.ServerDir, "web/index.html", strings.ReplaceAll(template, newName, oldName))
	write(t, o.ServerDir, "web/"+oldName, "keep")
	syncOK(t, o)
	check(t, o.ServerDir, oldName, "keep")
}

// Each fixture is the unmodified index.html from one official CLI
// webapp.zip, covering the three layouts recognized by Sync.
func TestSyncOfficialStockPages(t *testing.T) {
	for _, version := range []string{"5.0", "5.8", "5.16"} {
		t.Run(version, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "v"+version, "index.html"))
			if err != nil {
				t.Fatal(err)
			}
			o := setup(t)
			write(t, o.ServerDir, "web/index.html", string(data))
			var stale []string
			for _, name := range references(string(data)) {
				stale = append(stale, name)
				write(t, o.ServerDir, "web/"+name, "old")
				if strings.HasSuffix(name, ".js") {
					stale = append(stale, name+".map")
					write(t, o.ServerDir, "web/"+name+".map", "old source map")
				}
			}
			syncOK(t, o)
			check(t, o.ServerDir, "assets/index-New_1234.js", "bundle")
			for _, name := range stale {
				missing(t, o.ServerDir, name)
			}
		})
	}
}

func TestSyncConfig(t *testing.T) {
	for _, tc := range []struct {
		conf       string
		skip, warn bool
	}{
		{"# enabled: false\nenabled: true\nwebroot: \"./web/\"\nscripts: [\n # comment\n]\n", false, false},
		{"enabled = false // off", true, false},
		{`webroot: "another/site" # custom`, true, false},
		{"enabled: unknown", false, true},
		{"enabled: false\nenabled: true", false, true},
		{"include \"server.conf\"\nwebroot: \"custom\"", false, true},
		{"???", false, true},
	} {
		t.Run(tc.conf, func(t *testing.T) {
			o := setup(t)
			write(t, o.ServerDir, "config/webapp.conf", tc.conf)
			r, err := Sync(o)
			if err != nil || r.Synced == tc.skip || (r.Reason != "") != tc.skip || (len(r.Warnings) > 0) != tc.warn {
				t.Fatalf("Sync = %+v, %v", r, err)
			}
			if tc.skip {
				missing(t, o.ServerDir, ".")
			}
		})
	}
}

func TestMissingArchive(t *testing.T) {
	o := setup(t)
	write(t, o.ServerDir, "cli.jar", archive(t))
	r, err := Sync(o)
	if err != nil || r.Synced || r.Reason == "" || len(r.Warnings) == 0 {
		t.Fatalf("Sync = %+v, %v", r, err)
	}
	missing(t, o.ServerDir, ".")
}

func TestRejectUnsafeArchive(t *testing.T) {
	for _, f := range []entry{
		{"../escape", "", 0644}, {"/absolute", "", 0644}, {`assets\..\bad`, "", 0644},
		{"assets/link", "outside", os.ModeSymlink | 0777}, {"assets/poi.svg", "duplicate", 0644},
		{"index.html", "duplicate", 0644}, {"assets/../index.html", "", 0644},
	} {
		t.Run(f.name, func(t *testing.T) {
			o := setup(t, f)
			if _, err := Sync(o); err == nil {
				t.Fatal("accepted unsafe archive")
			}
			missing(t, o.ServerDir, ".")
		})
	}
}

func TestRejectSymlinks(t *testing.T) {
	for _, name := range []string{"web", "web/index.html", "web/assets", "web/assets/index-New_1234.js", "web/assets/poi.svg", "web/assets/index-Old12345.js.map"} {
		t.Run(name, func(t *testing.T) {
			o := setup(t)
			target := filepath.Join(o.ServerDir, name)
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), target); err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(name, "web/assets") {
				write(t, o.ServerDir, "web/index.html", strings.ReplaceAll(page, "New_1234", "Old12345"))
			}
			if _, err := Sync(o); err == nil {
				t.Fatal("accepted symlink")
			}
			missing(t, o.ServerDir, "assets/index-Css12345.css")
		})
	}
}

func TestInvalidBundle(t *testing.T) {
	var oversized bytes.Buffer
	z := zip.NewWriter(&oversized)
	if _, err := z.CreateRaw(&zip.FileHeader{Name: "index.html", UncompressedSize64: maxExpandedSize + 1}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, inner string }{
		{"invalid zip", "junk"},
		{"empty", archive(t)},
		{"missing assets", archive(t, entry{"index.html", page, 0644})},
		{"oversized", oversized.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := setup(t)
			write(t, o.ServerDir, "cli.jar", archive(t, entry{webArchive, tc.inner, 0644}))
			if _, err := Sync(o); err == nil {
				t.Fatal("accepted invalid bundle")
			}
			missing(t, o.ServerDir, ".")
		})
	}
}
