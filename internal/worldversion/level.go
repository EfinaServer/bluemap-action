package worldversion

import (
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
)

var (
	ErrNotFound  = errors.New("level.dat not found")
	ErrMalformed = errors.New("invalid level.dat")
	ErrLimit     = errors.New("level.dat exceeds read limit")
)

const (
	maxCompressed   = 16 << 20
	maxUncompressed = 64 << 20
)

type Level struct {
	Name        string
	DataVersion int32
	Snapshot    bool
}

// ReadLevel reads a regular gzip-compressed Java Edition level.dat file.
func ReadLevel(path string) (Level, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Level{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	if err != nil {
		return Level{}, err
	}
	if !info.Mode().IsRegular() {
		return Level{}, fmt.Errorf("%s: %w: expected regular file", path, ErrMalformed)
	}
	if info.Size() > maxCompressed {
		return Level{}, fmt.Errorf("%s: %w: compressed size", path, ErrLimit)
	}
	f, err := os.Open(path)
	if err != nil {
		return Level{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return Level{}, err
	}
	if !os.SameFile(info, opened) {
		return Level{}, fmt.Errorf("%s: %w: file changed while opening", path, ErrMalformed)
	}
	level, err := readCompressed(f)
	if err != nil {
		if errors.Is(err, ErrLimit) {
			return Level{}, fmt.Errorf("%s: %w", path, err)
		}
		return Level{}, fmt.Errorf("%s: %w: %w", path, ErrMalformed, err)
	}
	return level, nil
}

func readCompressed(r io.Reader) (Level, error) {
	compressed := &io.LimitedReader{R: r, N: maxCompressed + 1}
	input := bufio.NewReader(compressed)
	gz, err := gzip.NewReader(input)
	if err != nil {
		return Level{}, err
	}
	defer gz.Close()
	gz.Multistream(false)
	raw := &io.LimitedReader{R: gz, N: maxUncompressed + 1}
	level, err := readNBT(raw)
	if compressed.N == 0 || raw.N == 0 {
		return Level{}, fmt.Errorf("%w: byte budget", ErrLimit)
	}
	if err != nil {
		return Level{}, err
	}
	// A second gzip member (even an empty one) is trailing data.
	if err := expectEOF(input); err != nil {
		return Level{}, err
	}
	return level, nil
}

func expectEOF(r io.ByteReader) error {
	_, err := r.ReadByte()
	if err == io.EOF {
		return nil
	}
	if err == nil {
		return errors.New("unexpected trailing data")
	}
	return err
}
