// Package mapcheck checks BlueMap map sources against the extracted worlds
// and the region directories recorded while reading the entire backup.
package mapcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// RegionDir identifies a directory containing non-empty region files.
// Path is the slash-separated parent of region/ relative to the backup root.
type RegionDir struct {
	Path      string
	Extracted bool
}

type Input struct {
	ServerDir  string // Absolute working directory of the BlueMap CLI.
	WorldName  string
	ServerType string
	RegionDirs []RegionDir
	OnlyMaps   []string // Empty selects all maps.
}

type Status int

const (
	Renderable Status = iota
	Static            // No world configured.
	Unknown           // Cannot confidently determine the map source.
	Empty             // No regions and no evidence of a misplaced dimension.
	Broken
)

type Map struct {
	ID, File         string // File is relative to ServerDir.
	World, Dimension string // Effective world root and namespaced dimension.
	Status           Status
	MissingRoot      bool // An absent world without evidence of a misplaced dimension.
	Message          string
}

type Report struct {
	Maps     []Map
	Warnings []string
	Errors   []string
}

// Java's default \w is ASCII, like Go's.
var nonWord = regexp.MustCompile(`\W`)

func discover(serverDir string) ([]Map, error) {
	dir := filepath.Join("config", "maps")
	entries, err := os.ReadDir(filepath.Join(serverDir, dir))
	if err != nil {
		return nil, fmt.Errorf("read BlueMap map directory: %w", err)
	}
	var maps []Map
	seen := make(map[string]string)
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		if entry.IsDir() || (ext != ".conf" && ext != ".json") {
			continue
		}
		id := nonWord.ReplaceAllString(strings.TrimSuffix(name, ext), "_")
		if first, exists := seen[id]; exists {
			return nil, fmt.Errorf("duplicate BlueMap map ID %q from %q and %q", id, first, name)
		}
		seen[id] = name
		maps = append(maps, Map{ID: id, File: filepath.Join(dir, name)})
	}
	return maps, nil
}

func ids(maps []Map) []string {
	names := make([]string, len(maps))
	for i, m := range maps {
		names[i] = m.ID
	}
	return names
}

// ListIDs discovers map IDs without reading map configurations.
func ListIDs(serverDir string) ([]string, error) {
	maps, err := discover(serverDir)
	if err != nil {
		return nil, err
	}
	return ids(maps), nil
}

// ValidateIDs checks the exact IDs that will be passed to BlueMap.
func ValidateIDs(available, requested []string) error {
	seen := make(map[string]bool)
	for _, id := range requested {
		var problem string
		switch {
		case strings.TrimSpace(id) == "":
			problem = "empty"
		case seen[id]:
			problem = "duplicate"
		case !slices.Contains(available, id):
			problem = "unknown"
		default:
			seen[id] = true
			continue
		}
		return fmt.Errorf("%s map ID %q (available map IDs: %s)", problem, id, strings.Join(available, ", "))
	}
	return nil
}

// Check returns directory, selection and file read failures as errors.
// Individual map problems are collected in the report, including all
// confirmed failures in Report.Errors.
func Check(in Input) (Report, error) {
	maps, err := discover(in.ServerDir)
	if err != nil {
		return Report{}, err
	}
	if err := ValidateIDs(ids(maps), in.OnlyMaps); err != nil {
		return Report{}, err
	}
	var r Report
	if len(maps) == 0 {
		r.Warnings = append(r.Warnings, "No BlueMap .conf or .json files found in config/maps")
	}
	for _, m := range maps {
		if len(in.OnlyMaps) > 0 && !slices.Contains(in.OnlyMaps, m.ID) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(in.ServerDir, m.File))
		if err != nil {
			return Report{}, fmt.Errorf("read BlueMap map configuration: %w", err)
		}
		m.Status, m.Message = m.inspect(in, data)
		r.Maps = append(r.Maps, m)
		switch m.Status {
		case Empty, Unknown:
			r.Warnings = append(r.Warnings, m.Message)
		case Broken:
			r.Errors = append(r.Errors, m.Message)
		}
	}
	return r, nil
}

const keepTiles = "To stop updating this map, remove `world`. Existing tiles will be preserved."

func (m *Map) inspect(in Input, data []byte) (Status, string) {
	cfg, ok := parse(data, filepath.Ext(m.File) == ".json")
	if !ok {
		return Unknown, fmt.Sprintf("%s: cannot determine world and dimension from this configuration. Check BlueMap's output.", m.File)
	}
	if !cfg.hasWorld {
		return Static, fmt.Sprintf("%s: no world configured. BlueMap will display this map without updating it.", m.File)
	}
	if cfg.world == "" {
		return Broken, fmt.Sprintf("%s: empty world path resolves to %q. Set world to the intended world directory. %s", m.File, in.ServerDir, keepTiles)
	}
	m.World, m.Dimension = resolve(cfg)
	status, message := m.checkRegions(in, filepath.IsAbs(cfg.world))
	if status == Empty {
		root := m.World
		if !filepath.IsAbs(root) {
			root = filepath.Join(in.ServerDir, root)
		}
		_, err := os.Stat(root)
		m.MissingRoot = os.IsNotExist(err)
	}
	return status, message
}

// ExplainEmpty applies the same checks when BlueMap skips a map at render
// time. A render mask can exclude even a map with valid region files.
func ExplainEmpty(in Input, mapID string) (broken bool, message string) {
	in.OnlyMaps = []string{mapID}
	r, err := Check(in)
	if err != nil {
		return false, fmt.Sprintf("BlueMap found no regions for map %q. Cannot verify its source: %v", mapID, err)
	}
	m := r.Maps[0]
	if m.Status == Renderable {
		return false, fmt.Sprintf("%s: BlueMap found no regions for map %q despite existing region files. Check the render mask.", m.File, mapID)
	}
	return m.Status == Broken, m.Message
}
