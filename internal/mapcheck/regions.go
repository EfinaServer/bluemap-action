package mapcheck

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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

func (m *Map) checkRegions(in Input, absolute bool) (Status, string) {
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
	var related, unrelated alternateRoot
	var sameGroup bool
	if !absolute {
		related, unrelated, sameGroup = m.alternateRoots(in, ns, key)
	}
	if err == nil {
		var found bool
		found, err = hasRegions(folder)
		if found {
			if sameGroup && related.root != "" {
				return Renderable, fmt.Sprintf("%s: rendering %q from %q. The backup also has this dimension in %q. Check which copy you intend to render.",
					m.File, m.Dimension, filepath.Join(folder, "region"), related.dir.Path+"/region")
			}
			return Renderable, ""
		}
	}
	if err != nil {
		return Unknown, fmt.Sprintf("%s: cannot inspect region files: %v", m.File, err)
	}
	message := fmt.Sprintf("%s: no non-empty region files for %q in %q.", m.File, m.Dimension, filepath.Join(folder, "region"))
	if !absolute {
		if hint := m.backupHint(in, folder, related); hint != "" {
			return Broken, message + " " + hint + " " + keepTiles
		}
	}
	exists, err := isDir(root)
	if err != nil {
		return Unknown, fmt.Sprintf("%s: cannot inspect world directory: %v", m.File, err)
	}
	if !exists && absolute {
		message += fmt.Sprintf(" The absolute world path %q does not exist. Check the path on the machine running BlueMap.", root)
	} else if !exists {
		m.MissingRoot = true
		message += fmt.Sprintf(" World directory %q does not exist. BlueMap will skip this map. Remove `world` to silence this warning and preserve existing tiles.", root)
	} else {
		message += " This dimension may be disabled or unvisited."
	}
	if unrelated.root != "" {
		message += fmt.Sprintf(" The backup has this dimension in a different world at %q.", unrelated.dir.Path+"/region")
	}
	return Empty, message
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

// ExplainEmpty uses the source resolved by BlueMap for configurations the
// preflight could not interpret. Do not read files on the log reader.
func (m Map) ExplainEmpty(in Input, world, dimension string) (broken bool, message string) {
	switch m.Status {
	case Renderable:
		return false, fmt.Sprintf("%s: BlueMap found no regions for map %q despite existing region files. Check the render mask.", m.File, m.ID)
	case Unknown:
		m.World, m.Dimension = filepath.Clean(world), dimension
		message = fmt.Sprintf("%s: map %q was not updated because BlueMap found no regions in %q for %q.", m.File, m.ID, world, dimension)
		if !filepath.IsAbs(world) {
			ns, key, _ := strings.Cut(dimension, ":")
			related, _, _ := m.alternateRoots(in, ns, key)
			if hint := m.backupHint(in, "", related); hint != "" {
				return true, message + " " + hint + " " + keepTiles
			}
		}
		return false, message
	default:
		// Empty maps were already reported by the preflight.
		return false, ""
	}
}

func (m Map) backupHint(in Input, folder string, related alternateRoot) string {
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
		if folder != "" && ok && dir.Path == path.Join(world, legacy) && filepath.Join(in.ServerDir, dir.Path) != folder {
			if exists, _ := isDir(folder); exists {
				return suggestion(in, dir, world, dim) + " The empty dimensions directory shadows the legacy region files."
			}
		}
	}
	if hint == "" && related.root != "" {
		hint = suggestion(in, related.dir, related.root, m.Dimension)
	}
	return hint
}

type alternateRoot struct {
	root string
	dir  RegionDir
}

func (m Map) alternateRoots(in Input, namespace, key string) (related, unrelated alternateRoot, sameGroup bool) {
	if in.WorldName == "" {
		return related, unrelated, false
	}
	base := path.Clean(in.WorldName)
	group := []string{base, base + "_nether", base + "_the_end"}
	if _, standard := legacyDirs[m.Dimension]; !standard {
		// Bukkit appends the namespace and key to the level name. The
		// key may itself contain slashes.
		group = append(group, base+"_"+namespace+"_"+key)
	}
	world := filepath.ToSlash(m.World)
	sameGroup = slices.Contains(group, world)
	parent := path.Dir(base)
	for _, dir := range in.RegionDirs {
		for _, root := range group {
			if root != world && backupDimension(root, dir.Path) == m.Dimension &&
				(related.root == "" || (!related.dir.Extracted && dir.Extracted)) {
				related = alternateRoot{root, dir}
			}
		}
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
		if unrelated.root == "" && root != world && backupDimension(root, dir.Path) == m.Dimension {
			unrelated = alternateRoot{root, dir}
		}
	}
	return related, unrelated, sameGroup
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
