package mapcheck

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	overworld = "minecraft:overworld"
	nether    = "minecraft:the_nether"
	end       = "minecraft:the_end"
)

// BlueMapService.loadMap infers a dimension only if none was configured.
func resolve(cfg settings) (string, string) {
	world := filepath.Clean(cfg.world)
	if cfg.dimension != "" {
		if strings.IndexByte(cfg.dimension, ':') <= 0 {
			return world, "minecraft:" + cfg.dimension
		}
		return world, cfg.dimension
	}
	switch filepath.Base(world) {
	case "DIM-1":
		return filepath.Dir(world), nether
	case "DIM1":
		return filepath.Dir(world), end
	}
	// Java Path.subpath uses name elements only, dropping an absolute root.
	relative := strings.TrimPrefix(world, filepath.VolumeName(world))
	names := strings.Split(strings.TrimPrefix(filepath.ToSlash(relative), "/"), "/")
	n := len(names)
	if n > 3 && names[n-3] == "dimensions" {
		return filepath.Join(names[:n-3]...), names[n-2] + ":" + names[n-1]
	}
	return world, overworld
}

var legacyDirs = map[string]string{overworld: ".", nether: "DIM-1", end: "DIM1"}

func isDir(dir string) (bool, error) {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// MCAWorld.resolveDimensionFolder prefers even an empty modern directory.
// If neither layout exists, BlueMap still returns the modern path.
func selectFolder(root, modern, legacy string) (string, error) {
	dir := filepath.Join(root, modern)
	if exists, err := isDir(dir); err != nil || exists || legacy == "" {
		return dir, err
	}
	old := filepath.Join(root, legacy)
	if exists, err := isDir(filepath.Join(old, "region")); err != nil || exists {
		return old, err
	}
	return dir, nil
}

var regionPattern = regexp.MustCompile(`^r\.-?[0-9]+\.-?[0-9]+\.mca$`)

func hasRegions(folder string) (bool, error) {
	entries, err := os.ReadDir(filepath.Join(folder, "region"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if !regionPattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return false, err
		}
		if info.Mode().IsRegular() && info.Size() > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (m Map) checkRegions(in Input, absolute bool) (Status, string) {
	ns, key, _ := strings.Cut(m.Dimension, ":")
	if !filepath.IsLocal(ns) || strings.ContainsAny(ns, "/\\") || !filepath.IsLocal(key) ||
		path.Clean(key) != key || key == "." || ns == "." {
		return Unknown, fmt.Sprintf("%s: cannot verify dimension path %q", m.File, m.Dimension)
	}
	root := m.World
	if !filepath.IsAbs(root) {
		root = filepath.Join(in.ServerDir, root)
	}
	modern := path.Join("dimensions", ns, key)
	legacy := legacyDirs[m.Dimension]
	folder, err := selectFolder(root, modern, legacy)
	if err == nil {
		var found bool
		found, err = hasRegions(folder)
		if found {
			return Renderable, ""
		}
	}
	if err != nil {
		return Unknown, fmt.Sprintf("%s: cannot inspect region files: %v", m.File, err)
	}
	message := fmt.Sprintf("%s: no non-empty region files for %q in %q.", m.File, m.Dimension, filepath.Join(folder, "region"))
	if !absolute {
		if hint := m.alternative(in, folder); hint != "" {
			return Broken, message + " " + hint + " " + keepTiles
		}
	}
	return Empty, message + " This dimension may be disabled or unvisited."
}

// Identify the dimension relative to a known world root. Do not interpret
// arbitrary subtrees (such as archive/world/DIM1) as world data.
func backupDimension(root, dir string) string {
	if dir == root {
		return overworld
	}
	rel, ok := strings.CutPrefix(dir, root+"/")
	if !ok {
		return ""
	}
	switch rel {
	case "DIM-1":
		return nether
	case "DIM1":
		return end
	}
	if rest, ok := strings.CutPrefix(rel, "dimensions/"); ok {
		ns, key, ok := strings.Cut(rest, "/")
		if ok && ns != "" && key != "" {
			return ns + ":" + key
		}
	}
	return ""
}

func (m Map) alternative(in Input, folder string) string {
	world := filepath.ToSlash(m.World)
	// A directly named but unextracted world is a problem even if the
	// backup only has regions for another dimension of that world.
	var hint string
	for _, dir := range in.RegionDirs {
		dim := backupDimension(world, dir.Path)
		if dim == "" {
			continue
		}
		if dim != m.Dimension {
			if !dir.Extracted && hint == "" {
				hint = suggestion(in, dir, world, dim)
			}
			continue
		}
		if !dir.Extracted {
			return suggestion(in, dir, world, dim)
		}
		legacy, ok := legacyDirs[dim]
		if ok && dir.Path == path.Join(world, legacy) && filepath.Join(in.ServerDir, dir.Path) != folder {
			if exists, _ := isDir(folder); exists {
				return suggestion(in, dir, world, dim) + " The empty dimensions directory shadows the legacy region files."
			}
		}
	}
	if hint != "" {
		return hint
	}

	// Other roots must be siblings of world_name and contain this exact
	// dimension. An extracted world is preferable to an unrelated backup.
	parent := path.Dir(in.WorldName)
	for _, dir := range in.RegionDirs {
		rel := dir.Path
		if parent != "." {
			var ok bool
			rel, ok = strings.CutPrefix(dir.Path, parent+"/")
			if !ok {
				continue
			}
		}
		name, _, _ := strings.Cut(rel, "/")
		root := path.Join(parent, name)
		if root == world || backupDimension(root, dir.Path) != m.Dimension {
			continue
		}
		if dir.Extracted {
			return suggestion(in, dir, root, m.Dimension)
		}
		if hint == "" || root == in.WorldName+"_nether" || root == in.WorldName+"_the_end" {
			hint = suggestion(in, dir, root, m.Dimension)
		}
	}
	return hint
}

func suggestion(in Input, dir RegionDir, root, dim string) string {
	hint := fmt.Sprintf("The backup has data in %q.", dir.Path+"/region")
	if !dir.Extracted {
		hint += " This world was not extracted."
		if in.ServerType != "plugin" && (root == in.WorldName+"_nether" || root == in.WorldName+"_the_end") {
			hint += ` Set server_type = "plugin" in config.toml.`
		} else {
			hint += fmt.Sprintf(" Ensure %q is extracted before rendering.", root)
		}
	}
	return hint + fmt.Sprintf(" To render that data, use world: %q and dimension: %q.", root, dim)
}
