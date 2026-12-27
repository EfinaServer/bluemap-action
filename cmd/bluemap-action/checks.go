package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/EfinaServer/bluemap-action/internal/compat"
	"github.com/EfinaServer/bluemap-action/internal/config"
	"github.com/EfinaServer/bluemap-action/internal/extractor"
	"github.com/EfinaServer/bluemap-action/internal/notice"
	"github.com/EfinaServer/bluemap-action/internal/worldversion"
)

func checkWorldVersions(cfg config.ServerConfig, worlds []extractor.WorldResult, notices *notice.Collector) error {
	var problems []error
	configured, parseErr := worldversion.Parse(cfg.MinecraftVersion)
	for i, w := range worlds {
		if w.Files == 0 {
			continue
		}
		file := filepath.Join(w.Dir, "level.dat")
		level, err := worldversion.ReadLevel(file)
		var order int
		if err == nil {
			err = parseErr
			if err == nil {
				// ReadLevel has already validated the version name.
				saved, _ := worldversion.Parse(level.Name)
				order, err = worldversion.Compare(saved, configured)
			}
		}
		var problem error
		switch {
		case err != nil:
			problem = fmt.Errorf("cannot verify %s against mc_version = %q: %w", file, cfg.MinecraftVersion, err)
		case order > 0:
			minimum, ok := compat.MinimumBlueMap(level.Name)
			if !ok {
				minimum = "unknown"
			}
			problem = fmt.Errorf("%s: world version %q is newer than mc_version = %q. Set mc_version = %q and check bluemap_version (minimum BlueMap: %s)", file, level.Name, cfg.MinecraftVersion, cliVersion(level.Name), minimum)
		case order < 0:
			notices.Warning("World version", fmt.Sprintf("%s: world version %q is older than mc_version = %q", file, level.Name, cfg.MinecraftVersion))
			continue
		default:
			continue
		}
		if cfg.ResolveVersionCheck() == config.VersionCheckOff || (i > 0 && err != nil) {
			notices.Warning("World version", problem.Error())
		} else {
			problems = append(problems, problem)
		}
	}
	return errors.Join(problems...)
}

// Save names use spaces. Mojang added a separator before pre/rc
// numbers when switching from 1.x to year-based versions.
func cliVersion(name string) string {
	sep := "-"
	if strings.HasPrefix(name, "1.") {
		sep = ""
	}
	return strings.NewReplacer(" Snapshot ", "-snapshot-", " Pre-Release ", "-pre"+sep, " Release Candidate ", "-rc"+sep).Replace(name)
}

// An overworld by itself distinguishes modern and legacy storage, but
// cannot tell us whether the other dimensions have their own roots.
func suggestLayout(cfg config.ServerConfig, regions []extractor.RegionDir) []string {
	root := cfg.WorldName
	var splitLegacy, splitModern, modern, legacy, shared bool
	for _, r := range regions {
		switch r.Path {
		case root + "_nether/DIM-1", root + "_the_end/DIM1":
			splitLegacy = true
		case root + "_nether/dimensions/minecraft/the_nether", root + "_the_end/dimensions/minecraft/the_end":
			splitModern = true
		case root:
			legacy = true
		case root + "/DIM-1", root + "/DIM1":
			legacy, shared = true, true
		case root + "/dimensions/minecraft/overworld":
			modern = true
		case root + "/dimensions/minecraft/the_nether", root + "/dimensions/minecraft/the_end":
			modern, shared = true, true
		}
	}
	split := splitLegacy || splitModern
	mixed := (legacy || splitLegacy) && (modern || splitModern)
	if !legacy && !modern && !split {
		return nil
	}
	var candidates []string
	if !split || shared || mixed {
		if legacy || (!modern && mixed) {
			candidates = append(candidates, config.ServerTypeVanilla)
		}
		if modern || (!legacy && mixed) {
			candidates = append(candidates, config.ServerTypeUnified)
		}
	}
	if split || !shared {
		candidates = append(candidates, config.ServerTypePlugin)
	}
	if !mixed && !(split && shared) && slices.Contains(candidates, cfg.ServerType) {
		return nil
	}
	return candidates
}
