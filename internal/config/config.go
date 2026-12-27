package config

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"
)

const (
	// ServerTypeVanilla is the pre-26.1 layout for vanilla and modded servers.
	ServerTypeVanilla = "vanilla"
	// ServerTypePlugin is the separate-world layout for Spigot (including
	// 26.1+) and pre-26.1 Paper and its derivatives.
	ServerTypePlugin = "plugin"
	// ServerTypeUnified is the 26.1+ layout for vanilla, modded servers,
	// Paper, and its derivatives.
	ServerTypeUnified = "unified"

	// DownloadMode constants control how the backup is downloaded.
	DownloadModeAuto     = "auto"     // Probe the server and choose the best mode.
	DownloadModeParallel = "parallel" // Force parallel multi-connection download.
	DownloadModeSingle   = "single"   // Force single-connection streaming download.

	VersionCheckStrict = "strict"
	VersionCheckOff    = "off"
	WebSyncAuto        = "auto"
	WebSyncOff         = "off"
)

var blueMapVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$`)

// WebConfig holds optional overrides for the generated web page metadata.
// Nil fields leave the corresponding value unspecified.
type WebConfig struct {
	Title       *string `toml:"title"`
	Description *string `toml:"description"`
}

// ServerConfig represents the TOML config for a single server directory.
type ServerConfig struct {
	ServerID            string    `toml:"server_id"`
	ServerType          string    `toml:"server_type"`
	WorldName           string    `toml:"world_name"`
	Name                string    `toml:"name"`
	MinecraftVersion    string    `toml:"mc_version"`
	BlueMapVersion      string    `toml:"bluemap_version"`
	DownloadMode        string    `toml:"download_mode"`        // "auto" (default) | "parallel" | "single"
	DownloadConnections int       `toml:"download_connections"` // 0 = auto (scale by file size) | 1-32 = fixed count
	VersionCheck        string    `toml:"version_check"`
	WebSync             string    `toml:"web_sync"`
	Web                 WebConfig `toml:"web"`
}

// ResolveDownloadMode returns the effective download mode, defaulting to
// DownloadModeAuto when the field is not set in config.toml.
func (c *ServerConfig) ResolveDownloadMode() string {
	if c.DownloadMode == "" {
		return DownloadModeAuto
	}
	return c.DownloadMode
}

// ResolveDownloadConnections returns the configured number of download
// connections. A value of 0 means automatic (scale by file size).
func (c *ServerConfig) ResolveDownloadConnections() int {
	return c.DownloadConnections
}

// ResolveVersionCheck returns the effective version check mode.
func (c *ServerConfig) ResolveVersionCheck() string {
	if c.VersionCheck == "" {
		return VersionCheckStrict
	}
	return c.VersionCheck
}

// ResolveWebSync returns the effective web sync mode.
func (c *ServerConfig) ResolveWebSync() string {
	if c.WebSync == "" {
		return WebSyncAuto
	}
	return c.WebSync
}

// ResolveWorlds returns the list of world folder names to extract from the
// backup, derived from ServerType and WorldName.
//
// The vanilla layout stores dimensions under a single world folder
// (world/DIM-1, world/DIM1).
//
// The plugin layout keeps separate folders (world, world_nether, world_the_end).
// Spigot 26.1+ still uses these folders, with dimensions/ paths inside them.
//
// The unified layout stores every dimension under a single folder at
// world/dimensions/<namespace>/<dimension> (e.g.
// world/dimensions/minecraft/the_nether).
func (c *ServerConfig) ResolveWorlds() []string {
	name := c.WorldName
	if name == "" {
		name = "world"
	}

	switch c.ServerType {
	case ServerTypeVanilla, ServerTypeUnified:
		return []string{name}
	case ServerTypePlugin:
		return []string{
			name,
			name + "_nether",
			name + "_the_end",
		}
	default:
		return []string{name}
	}
}

// LoadedServer holds a parsed config, its directory path, and any warnings.
type LoadedServer struct {
	Dir      string
	Config   ServerConfig
	Warnings []string
}

// Load reads and validates a single config.toml from the given directory.
func Load(dir string) (LoadedServer, error) {
	configPath := filepath.Join(dir, "config.toml")

	cfg := ServerConfig{
		VersionCheck: VersionCheckStrict,
		WebSync:      WebSyncAuto,
	}
	metadata, err := toml.DecodeFile(configPath, &cfg)
	if err != nil {
		return LoadedServer{}, fmt.Errorf("parsing %s: %w", configPath, err)
	}

	if strings.TrimSpace(cfg.ServerID) == "" {
		return LoadedServer{}, fmt.Errorf("%s: server_id is required", configPath)
	}
	if cfg.ServerID == "." || cfg.ServerID == ".." ||
		strings.ContainsAny(cfg.ServerID, `/\%?#`) || strings.ContainsFunc(cfg.ServerID, unicode.IsControl) {
		return LoadedServer{}, fmt.Errorf("%s: server_id must be a single URL path segment, got %q", configPath, cfg.ServerID)
	}
	if cfg.ServerType == "" {
		return LoadedServer{}, fmt.Errorf("%s: server_type is required (\"vanilla\", \"plugin\", or \"unified\")", configPath)
	}
	if cfg.ServerType != ServerTypeVanilla && cfg.ServerType != ServerTypePlugin && cfg.ServerType != ServerTypeUnified {
		return LoadedServer{}, fmt.Errorf("%s: server_type must be \"vanilla\", \"plugin\", or \"unified\", got %q", configPath, cfg.ServerType)
	}
	if cfg.WorldName == "" {
		return LoadedServer{}, fmt.Errorf("%s: world_name is required", configPath)
	}
	if !validWorldName(cfg.WorldName) {
		return LoadedServer{}, fmt.Errorf("%s: world_name must be a relative path without dot components, backslashes, or control characters, got %q",
			configPath, cfg.WorldName)
	}
	cfg.WorldName = strings.TrimRight(cfg.WorldName, "/")
	if strings.TrimSpace(cfg.MinecraftVersion) == "" {
		return LoadedServer{}, fmt.Errorf("%s: mc_version is required", configPath)
	}
	if strings.ContainsFunc(cfg.MinecraftVersion, unicode.IsControl) {
		return LoadedServer{}, fmt.Errorf("%s: mc_version must not contain control characters, got %q", configPath, cfg.MinecraftVersion)
	}
	if cfg.BlueMapVersion == "" {
		return LoadedServer{}, fmt.Errorf("%s: bluemap_version is required", configPath)
	}
	blueMapVersion := strings.TrimPrefix(cfg.BlueMapVersion, "v")
	if !blueMapVersionPattern.MatchString(blueMapVersion) {
		return LoadedServer{}, fmt.Errorf("%s: invalid bluemap_version %q", configPath, cfg.BlueMapVersion)
	}
	cfg.BlueMapVersion = blueMapVersion
	if cfg.DownloadMode != "" &&
		cfg.DownloadMode != DownloadModeAuto &&
		cfg.DownloadMode != DownloadModeParallel &&
		cfg.DownloadMode != DownloadModeSingle {
		return LoadedServer{}, fmt.Errorf(
			"%s: download_mode must be %q, %q, or %q, got %q",
			configPath, DownloadModeAuto, DownloadModeParallel, DownloadModeSingle, cfg.DownloadMode)
	}
	if cfg.DownloadConnections < 0 || cfg.DownloadConnections > 32 {
		return LoadedServer{}, fmt.Errorf(
			"%s: download_connections must be between 0 and 32, got %d",
			configPath, cfg.DownloadConnections)
	}
	if cfg.VersionCheck != VersionCheckStrict && cfg.VersionCheck != VersionCheckOff {
		return LoadedServer{}, fmt.Errorf("%s: version_check must be %q or %q, got %q",
			configPath, VersionCheckStrict, VersionCheckOff, cfg.VersionCheck)
	}
	if cfg.WebSync != WebSyncAuto && cfg.WebSync != WebSyncOff {
		return LoadedServer{}, fmt.Errorf("%s: web_sync must be %q or %q, got %q",
			configPath, WebSyncAuto, WebSyncOff, cfg.WebSync)
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return LoadedServer{}, fmt.Errorf("resolving path %s: %w", dir, err)
	}

	var warnings []string
	for _, key := range metadata.Undecoded() {
		warnings = append(warnings, fmt.Sprintf("unknown config key %s", key))
	}

	return LoadedServer{Dir: absDir, Config: cfg, Warnings: warnings}, nil
}

func validWorldName(name string) bool {
	// World paths use forward slashes, regardless of the host OS.
	hasDrive := len(name) >= 2 && name[1] == ':' &&
		('A' <= name[0] && name[0] <= 'Z' || 'a' <= name[0] && name[0] <= 'z')
	if path.IsAbs(name) || hasDrive || strings.ContainsRune(name, '\\') || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	for component := range strings.SplitSeq(name, "/") {
		if component == "." || component == ".." {
			return false
		}
	}
	return true
}

// LoadAll scans the given base directory for subdirectories containing a
// config.toml and returns all parsed configs.
func LoadAll(baseDir string) ([]LoadedServer, error) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return nil, fmt.Errorf("reading base directory %s: %w", baseDir, err)
	}

	var servers []LoadedServer
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		configPath := filepath.Join(baseDir, entry.Name(), "config.toml")
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			continue
		}

		srv, err := Load(filepath.Join(baseDir, entry.Name()))
		if err != nil {
			return nil, err
		}

		servers = append(servers, srv)
	}

	if len(servers) == 0 {
		return nil, fmt.Errorf("no config.toml found in any subdirectory of %s", baseDir)
	}

	return servers, nil
}
