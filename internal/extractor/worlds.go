package extractor

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Result describes selected worlds and region data anywhere in the backup.
type Result struct {
	Worlds     []WorldResult
	RegionDirs []RegionDir
}

// WorldResult follows the configured order, including missing worlds.
type WorldResult struct {
	Name        string
	Dir         string
	Files       int
	HasLevelDat bool
}

// RegionDir identifies the parent of a populated region/ directory in the archive.
type RegionDir struct {
	Path      string
	Extracted bool
}

const marker = ".bluemap-action"

var regionFile = regexp.MustCompile(`^r\.-?[0-9]+\.-?[0-9]+\.mca$`)

// Check every target before removing any previous extraction.
func prepareWorlds(outputDir string, names []string) ([]WorldResult, error) {
	if len(names) == 0 {
		return nil, errors.New("no worlds configured")
	}
	base, err := filepath.Abs(outputDir)
	if err != nil {
		return nil, err
	}
	var worlds []WorldResult
	var remove []string
	for _, name := range names {
		if !filepath.IsLocal(name) || strings.Contains(name, "\\") || path.Clean(name) == "." || strings.Contains("/"+name+"/", "/../") {
			return nil, fmt.Errorf("invalid world path %q", name)
		}
		dir := filepath.Join(base, filepath.FromSlash(name))
		for _, w := range worlds {
			if pathsOverlap(name, w.Name) {
				return nil, fmt.Errorf("overlapping world paths %q and %q", w.Name, name)
			}
		}
		worlds = append(worlds, WorldResult{Name: name, Dir: dir})
		exists, err := checkWorld(base, path.Clean(name))
		if err != nil {
			return nil, err
		}
		if exists {
			remove = append(remove, dir)
		}
	}
	baseWorld := path.Clean(names[0])
	for _, name := range []string{baseWorld + "_nether", baseWorld + "_the_end"} {
		if slices.ContainsFunc(worlds, func(w WorldResult) bool {
			return pathsOverlap(name, w.Name)
		}) {
			continue
		}
		// An unselected directory is optional. Leave it alone unless its
		// ownership marker can be verified by the same check as selected roots.
		if owned, _ := checkWorld(base, name); owned {
			remove = append(remove, filepath.Join(base, filepath.FromSlash(name)))
		}
	}
	for _, dir := range remove {
		if err := os.RemoveAll(dir); err != nil {
			return nil, fmt.Errorf("cleaning world %s: %w", dir, err)
		}
	}
	return worlds, nil
}

func pathsOverlap(a, b string) bool {
	a, b = path.Clean(a)+"/", path.Clean(b)+"/"
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func checkWorld(base, name string) (bool, error) {
	dir := base
	for part := range strings.SplitSeq(name, "/") {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() {
			return false, fmt.Errorf("refusing to replace %s: expected a directory, found a file or symlink; move it aside before retrying", dir)
		}
	}
	info, err := os.Lstat(filepath.Join(dir, marker))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		return false, fmt.Errorf("refusing to delete %s: missing or invalid %s ownership marker; back up and move this directory aside before retrying", dir, marker)
	}
	return true, nil
}

// Create roots lazily so absent dimensions stay absent. Mark the directory
// before writing any archive contents so an interrupted run can be cleaned up.
func createWorld(dir string) (*os.Root, error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if err := writeFile(root, marker, strings.NewReader("")); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return root, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func extractWorlds(ctx context.Context, r io.Reader, result *Result) (err error) {
	gz, err := gzip.NewReader(contextReader{ctx, r})
	if err != nil {
		return fmt.Errorf("creating gzip reader: %w", err)
	}
	defer func() { err = errors.Join(err, gz.Close()) }()
	tr := tar.NewReader(gz)
	roots := make(map[string]*os.Root)
	defer func() {
		for _, root := range roots {
			err = errors.Join(err, root.Close())
		}
	}()
	seen := make(map[string]bool)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return fmt.Errorf("reading tar entry: %w", err)
		}
		// Apply our selection rules even when tar reports ErrInsecurePath
		// alongside a header. Unrelated entries must not abort extraction.
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeDir {
			continue
		}
		if path.IsAbs(header.Name) || strings.ContainsAny(header.Name, "\\\x00") || strings.Contains("/"+header.Name+"/", "/../") {
			if touchesWorld(header.Name, result.Worlds) {
				return fmt.Errorf("invalid archive path %q", header.Name)
			}
			continue
		}
		name := path.Clean(header.Name)
		world, rel := matchWorld(name, result.Worlds)
		local := filepath.FromSlash(rel)
		if world != nil && !filepath.IsLocal(local) {
			return fmt.Errorf("invalid path %q", name)
		}
		if world == nil && !filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}
		if header.Typeflag == tar.TypeReg && header.Size > 0 && path.Base(path.Dir(name)) == "region" && regionFile.MatchString(path.Base(name)) {
			parent := path.Dir(path.Dir(name))
			if !seen[parent] {
				result.RegionDirs = append(result.RegionDirs, RegionDir{Path: parent, Extracted: world != nil})
				seen[parent] = true
			}
		}
		if world == nil {
			continue
		}
		if rel == "." {
			if header.Typeflag != tar.TypeDir {
				return fmt.Errorf("world root %q is not a directory", name)
			}
			continue
		}
		if rel == marker {
			continue
		}
		root := roots[world.Name]
		if root == nil {
			root, err = createWorld(world.Dir)
			if err != nil {
				return fmt.Errorf("creating world %s: %w", world.Dir, err)
			}
			roots[world.Name] = root
		}
		if header.Typeflag == tar.TypeDir {
			if err := root.MkdirAll(local, 0o755); err != nil {
				return fmt.Errorf("creating directory %s: %w", name, err)
			}
			continue
		}
		if header.Size > 10<<30 {
			return fmt.Errorf("file %s exceeds 10 GiB", name)
		}
		if err := root.MkdirAll(filepath.Dir(local), 0o755); err != nil {
			return fmt.Errorf("creating parent of %s: %w", name, err)
		}
		if err := writeFile(root, local, tr); err != nil {
			return fmt.Errorf("writing file %s: %w", name, err)
		}
		world.Files++
		if rel == "level.dat" {
			world.HasLevelDat = true
		}
	}
	// Tar EOF can precede the gzip checksum and trailer.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return fmt.Errorf("verifying gzip archive: %w", err)
	}
	if result.Worlds[0].Files == 0 {
		return fmt.Errorf("no files found for primary world %q in backup", result.Worlds[0].Name)
	}
	for _, w := range result.Worlds {
		if w.Files > 0 {
			fmt.Printf("  ✔  extracted %d files for world %q\n", w.Files, w.Name)
		}
	}
	return nil
}

// Check invalid paths only for selection, never for extraction. Reject
// traversal both into and out of a selected root, even with mixed separators.
func touchesWorld(name string, worlds []WorldResult) bool {
	dir := "/"
	for part := range strings.SplitSeq(strings.ReplaceAll(name, "\\", "/"), "/") {
		dir = path.Join(dir, part)
		if w, _ := matchWorld(dir[1:], worlds); w != nil {
			return true
		}
	}
	return false
}

func matchWorld(name string, worlds []WorldResult) (*WorldResult, string) {
	for i, w := range worlds {
		base := path.Clean(w.Name)
		if name == base {
			return &worlds[i], "."
		}
		if rel, ok := strings.CutPrefix(name, base+"/"); ok {
			return &worlds[i], rel
		}
	}
	return nil, ""
}

func writeFile(root *os.Root, name string, r io.Reader) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}
