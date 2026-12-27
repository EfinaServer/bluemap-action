package mapcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CheckCompression rejects explicit conflicts with the gzip URLs generated
// for Netlify. Leave ambiguous configurations for BlueMap to resolve.
func (r *Report) CheckCompression(serverDir string) {
	dir := filepath.Join("config", "storages")
	entries, err := os.ReadDir(filepath.Join(serverDir, dir))
	if err != nil {
		return
	}
	files := make(map[string]string)
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || (ext != ".conf" && ext != ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ext)
		if _, duplicate := files[id]; duplicate {
			files[id] = ""
		} else {
			files[id] = filepath.Join(dir, entry.Name())
		}
	}
	for _, m := range r.Maps {
		file := files[m.storage]
		if file == "" || m.MissingRoot || m.Status == Static || m.Status == Broken {
			continue
		}
		data, err := os.ReadFile(filepath.Join(serverDir, file))
		if err != nil {
			continue
		}
		cfg, ok := parse(data, filepath.Ext(file) == ".json")
		if !ok || !storageKey(cfg.storageType, "file") || cfg.compression == "" || storageKey(cfg.compression, "gzip") {
			continue
		}
		r.Errors = append(r.Errors, fmt.Sprintf("%s: %s sets compression to %q. The Netlify frontend only supports gzip. Set compression: gzip.", m.File, file, cfg.compression))
	}
}

// StorageConfig.parseKey also accepts case-insensitive unqualified keys.
func storageKey(key, name string) bool {
	return key == "bluemap:"+name || strings.EqualFold(key, name)
}
