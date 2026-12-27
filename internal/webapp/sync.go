// Package webapp synchronizes the static frontend from a BlueMap CLI jar.
package webapp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/EfinaServer/bluemap-action/internal/webapp/webfiles"
)

type Options struct {
	JarPath, ServerDir            string
	Title, Description            *string
	MinecraftVersion, ProjectName string
}

type Result struct {
	Synced   bool
	Reason   string
	Warnings []string
}

// Sync installs the CLI frontend before rendering. A skipped sync leaves
// the web directory untouched and returns the reason to the caller.
func Sync(o Options) (Result, error) {
	var result Result
	reason, err := SkipReason(o.ServerDir)
	if err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Cannot interpret webapp.conf (%v); assuming enabled with webroot web", err))
	} else if reason != "" {
		result.Reason = reason
		return result, nil
	}

	files, err := readBundle(o.JarPath)
	if err != nil {
		return result, fmt.Errorf("reading CLI webapp: %w", err)
	}
	if files == nil {
		result.Reason = "CLI jar does not contain " + webArchive
		result.Warnings = append(result.Warnings, result.Reason)
		return result, nil
	}
	root, err := os.OpenRoot(o.ServerDir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	data, err := webfiles.Read(root, "index.html")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	old, template := string(data), string(files["index.html"])
	var previousAssets []string
	if err == nil {
		id := fingerprint(old)
		if stockPages[id] || id == fingerprint(template) {
			previousAssets = references(old)
		} else if o.Title == nil && o.Description == nil {
			result.Reason = "web/index.html contains custom changes"
			result.Warnings = append(result.Warnings, result.Reason+". Move your title and description to [web] in config.toml to enable sync. "+
				"Other home page customizations will be replaced. Use scripts and styles in webapp.conf for custom JavaScript and CSS.")
			return result, nil
		}
	}
	for _, name := range references(template) {
		if _, ok := files[name]; !ok {
			return result, fmt.Errorf("webapp.zip is missing %s referenced by index.html", name)
		}
	}
	files["index.html"] = []byte(brand(template, old, o))
	if err := install(root, files, previousAssets); err != nil {
		return result, fmt.Errorf("installing webapp: %w", err)
	}
	result.Synced = true
	return result, nil
}

func install(root *os.Root, files map[string][]byte, previousAssets []string) error {
	// Preflight every destination, including files that would be removed.
	var updates []string
	for name := range files {
		if name == "index.html" {
			continue
		}
		exists, err := webfiles.Exists(root, name)
		if err != nil {
			return err
		}
		if !exists || hashed.MatchString(name) {
			updates = append(updates, name)
		}
	}
	stale := make(map[string]bool)
	for _, name := range previousAssets {
		if !stockReference.MatchString(name) {
			continue
		}
		if _, ok := files[name]; ok {
			continue
		}
		for _, candidate := range []string{name, name + ".map"} {
			if _, ok := files[candidate]; ok {
				continue
			}
			exists, err := webfiles.Exists(root, candidate)
			if err != nil {
				return err
			}
			if exists {
				stale[candidate] = true
			}
		}
	}
	for _, name := range updates {
		if err := webfiles.Replace(root, name, files[name]); err != nil {
			return err
		}
	}
	if err := webfiles.Replace(root, "index.html", files["index.html"]); err != nil {
		return err
	}
	for name := range stale {
		if err := root.Remove("web/" + name); err != nil {
			return err
		}
	}
	return nil
}
