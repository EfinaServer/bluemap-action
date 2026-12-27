package assets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"

	"github.com/EfinaServer/bluemap-action/internal/webapp/webfiles"
)

var (
	comments    = regexp.MustCompile(`(?s)<!--.*?-->`)
	entryScript = regexp.MustCompile(`(?i)<script\s+(?:[^>]*\s)?src\s*=\s*["'](?:\.?/)?(assets/index-[\w-]+\.js)(?:[?#][^"']*)?["']`)
	tileURL     = regexp.MustCompile(`(\.prbm)(?:\.gz)?(["'\x60]|$)`)
	textureURL  = regexp.MustCompile(`((?:/|["'\x60])textures\.json)(?:\.gz)?(["'\x60]|$)`)
)

// FinalizeCompression checks BlueMap's rendered settings before updating
// the current entry script for Netlify's gzip headers.
func FinalizeCompression(serverDir string) error {
	root, err := os.OpenRoot(serverDir)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := webfiles.Read(root, "settings.json")
	if err != nil {
		return err
	}
	var settings struct {
		ClientDecompression bool `json:"clientDecompression"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("reading web/settings.json: %w", err)
	}
	if settings.ClientDecompression {
		return fmt.Errorf("clientDecompression is not supported with Netlify gzip headers; set client-decompression to false in config/webapp.conf")
	}

	page, err := webfiles.Read(root, "index.html")
	if err != nil {
		return err
	}
	entries := entryScript.FindAllSubmatch(comments.ReplaceAll(page, nil), -1)
	if len(entries) != 1 {
		return fmt.Errorf("expected one BlueMap entry script in web/index.html, found %d", len(entries))
	}
	name := string(entries[0][1])
	js, err := webfiles.Read(root, name)
	if err != nil {
		return err
	}

	// Match complete URL suffixes. Newer bundles already contain a gzip
	// texture URL alongside the uncompressed one.
	if !tileURL.Match(js) {
		return fmt.Errorf("no .prbm or .prbm.gz reference in %s", name)
	}
	if !textureURL.Match(js) {
		return fmt.Errorf("no textures.json or textures.json.gz reference in %s", name)
	}
	updated := tileURL.ReplaceAll(js, []byte("$1.gz$2"))
	updated = textureURL.ReplaceAll(updated, []byte("$1.gz$2"))
	if bytes.Equal(updated, js) {
		return nil
	}
	return webfiles.Replace(root, name, updated)
}
