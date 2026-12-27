package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
	"github.com/EfinaServer/bluemap-action/internal/worldversion"
)

type tileKind int

const (
	noTiles tileKind = iota
	lowresTiles
	hiresTiles
)

// FileGridStorage splits each coordinate after every digit.
var (
	hiresPath  = regexp.MustCompile(`^0/x-?\d(/\d)*/z-?\d(/\d)*\.prbm(\.(gz|deflate|zst|lz4))?$`)
	lowresPath = regexp.MustCompile(`^[1-9]\d*/x-?\d(/\d)*/z-?\d(/\d)*\.png$`)
)

// WalkDir visits level 0 first. Old BlueMap versions can leave low-resolution
// PNGs behind after deleting every 3D tile. Only use PNGs for PNG-only maps.
func findTiles(dir, id string) (tileKind, error) {
	root := filepath.Join(dir, "web", "maps", id, "tiles")
	kind := noTiles
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(name, root+string(filepath.Separator)))
		switch {
		case hiresPath.MatchString(rel):
			kind = hiresTiles
		case lowresPath.MatchString(rel):
			kind = lowresTiles
		default:
			return nil
		}
		return fs.SkipAll
	})
	return kind, err
}

type mapTiles struct {
	id   string
	kind tileKind
}

type tileSnapshot []mapTiles

// Partial renders still publish the entire site. Unselected maps depend on
// previous output, but their configuration errors must not block repairs.
func checkUnselected(dir string, report *mapcheck.Report) {
	var cold []string
	for _, m := range report.Unselected {
		switch m.Status {
		case mapcheck.Static:
			checkStatic(dir, m.ID, report)
			continue
		case mapcheck.Renderable, mapcheck.Unknown:
		default:
			continue
		}
		kind, err := findTiles(dir, m.ID)
		if err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("Cannot check tiles for unselected map %q: %v", m.ID, err))
		} else if kind == noTiles {
			if m.Status == mapcheck.Renderable {
				cold = append(cold, m.ID)
			} else {
				report.Warnings = append(report.Warnings, fmt.Sprintf("Unselected map %q has no local tiles and its source could not be verified. It may be missing from the site.", m.ID))
			}
		}
	}
	if len(cold) > 0 {
		report.Errors = append(report.Errors, fmt.Sprintf("Unselected maps have no local tiles: %s. Run a normal build first or include these maps in -force-maps.", strings.Join(cold, ", ")))
	}
}

// Display-only maps may use local files other than rendered tiles.
func checkStatic(dir, id string, report *mapcheck.Report) {
	found := false
	err := filepath.WalkDir(filepath.Join(dir, "web", "maps", id), func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		report.Warnings = append(report.Warnings, fmt.Sprintf("Cannot check display-only map %q: %v", id, err))
	} else if !found {
		report.Warnings = append(report.Warnings, fmt.Sprintf("Display-only map %q has no local data in web/maps/%s. Keep a persistent backup because BlueMap cannot rebuild it after the cache expires.", id, id))
	}
}

func guardTiles(dir, version string, report *mapcheck.Report) tileSnapshot {
	checkUnselected(dir, report)
	current, err := worldversion.ParseBlueMap(version)
	fixed, _ := worldversion.ParseBlueMap("5.23")
	order, _ := worldversion.Compare(current, fixed)
	legacy := err == nil && order < 0
	var before tileSnapshot
	for _, m := range report.Maps {
		if m.Status == mapcheck.Static {
			checkStatic(dir, m.ID, report)
			continue
		}
		if m.Status == mapcheck.Broken || m.MissingRoot {
			continue
		}
		kind, err := findTiles(dir, m.ID)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("checking tiles for map %q: %v", m.ID, err))
			continue
		}
		if kind == noTiles {
			continue
		}
		before = append(before, mapTiles{m.ID, kind})
		if !legacy {
			continue
		}
		const advice = "Upgrade to BlueMap 5.23 or later, or remove `world` to preserve existing tiles."
		switch m.Status {
		case mapcheck.Empty:
			if kind == lowresTiles {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s: only PNG tiles remain for map %q and no region files were found. %s", m.File, m.ID, advice))
				continue
			}
			report.Errors = append(report.Errors, fmt.Sprintf("%s: BlueMap %s will delete the entire map %q because there are no region files. %s", m.File, version, m.ID, advice))
		case mapcheck.Unknown:
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s: BlueMap %s may delete the entire map %q if it finds no region files. %s", m.File, version, m.ID, advice))
		}
	}
	return before
}

func (before tileSnapshot) verify(dir string) error {
	var problems []error
	for _, m := range before {
		kind, err := findTiles(dir, m.id)
		if err != nil {
			problems = append(problems, fmt.Errorf("checking tiles for map %q: %w", m.id, err))
		} else if kind < m.kind {
			problems = append(problems, fmt.Errorf("map %q lost all its tiles during rendering. Check the world and dimension and restore the previous tiles before retrying. If intentional, delete web/maps/%s (or the map cache in GitHub Actions) and rerun", m.id, m.id))
		}
	}
	return errors.Join(problems...)
}
