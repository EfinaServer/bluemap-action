// Package webfiles handles the files shared by webapp sync and compression.
package webfiles

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Exists checks the file and all parent directories below the server root.
// Even symlinks pointing back into the root are not valid web targets.
func Exists(root *os.Root, name string) (bool, error) {
	var path string
	for part := range strings.SplitSeq("web/"+name, "/") {
		path = filepath.Join(path, part)
		info, err := root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("refusing symlink %s", path)
		}
		if path == filepath.Join("web", name) {
			if !info.Mode().IsRegular() {
				return false, fmt.Errorf("expected regular file %s", path)
			}
		} else if !info.IsDir() {
			return false, fmt.Errorf("expected directory %s", path)
		}
	}
	return true, nil
}

// Read reads an existing regular file below web/.
func Read(root *os.Root, name string) ([]byte, error) {
	if _, err := Exists(root, name); err != nil {
		return nil, err
	}
	return root.ReadFile("web/" + name)
}

// Replace atomically installs a file after the caller has checked its path.
func Replace(root *os.Root, name string, data []byte) error {
	path := filepath.Join("web", name)
	dir := filepath.Dir(path)
	if err := root.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".webapp-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, path)
}
