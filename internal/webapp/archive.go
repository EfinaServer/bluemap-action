package webapp

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

const (
	webArchive      = "de/bluecolored/bluemap/webapp.zip"
	maxArchiveSize  = 16 << 20
	maxExpandedSize = 64 << 20
	maxFiles        = 2048
)

// readBundle returns nil if this CLI does not ship the embedded webapp.
func readBundle(jarPath string) (map[string][]byte, error) {
	jar, err := zip.OpenReader(jarPath)
	if err != nil {
		return nil, err
	}
	defer jar.Close()
	var app *zip.File
	for _, f := range jar.File {
		if f.Name != webArchive {
			continue
		}
		if app != nil || !f.Mode().IsRegular() {
			return nil, fmt.Errorf("duplicate or invalid %s", webArchive)
		}
		app = f
	}
	if app == nil {
		return nil, nil
	}
	data, err := readEntry(app, maxArchiveSize)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("opening webapp.zip: %w", err)
	}
	if len(z.File) > maxFiles {
		return nil, fmt.Errorf("too many entries in webapp.zip")
	}

	files := make(map[string][]byte)
	seen := make(map[string]bool)
	remaining := uint64(maxExpandedSize)
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		mode := f.Mode()
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, ":\\\x00") ||
			(mode.Type() != os.ModeDir && !mode.IsRegular()) {
			return nil, fmt.Errorf("unsafe webapp.zip entry %q", f.Name)
		}
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("duplicate webapp.zip entry %q", f.Name)
		}
		seen[key] = true
		if f.UncompressedSize64 > remaining {
			return nil, fmt.Errorf("webapp.zip exceeds expanded size limit")
		}
		remaining -= f.UncompressedSize64
		if mode.IsDir() {
			continue
		}
		// Only the page and its static assets belong to the frontend. BlueMap
		// and the deployment steps manage maps, settings, languages and hosting.
		if name != "index.html" && (!strings.HasPrefix(name, "assets/") || strings.EqualFold(path.Base(name), "sql.php")) {
			continue
		}
		files[name], err = readEntry(f, f.UncompressedSize64)
		if err != nil {
			return nil, err
		}
	}
	if len(files["index.html"]) == 0 {
		return nil, fmt.Errorf("missing or empty index.html in webapp.zip")
	}
	return files, nil
}

func readEntry(f *zip.File, limit uint64) ([]byte, error) {
	if f.UncompressedSize64 > limit {
		return nil, fmt.Errorf("%s exceeds size limit", f.Name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", f.Name, err)
	}
	if uint64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds size limit", f.Name)
	}
	return data, nil
}
