package worldversion

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
)

const (
	tagEnd byte = iota
	tagByte
	tagShort
	tagInt
	tagLong
	tagFloat
	tagDouble
	tagByteArray
	tagString
	tagList
	tagCompound
	tagIntArray
	tagLongArray

	maxDepth = 128
	// Even byte array elements count, each occupying at least one byte.
	maxElements = maxUncompressed
	maxString   = 32767
)

// Only known compounds advance the path. Unrelated subtrees (including
// list entries) stay outside the schema, even if their keys look familiar.
type location struct{ parent, name string }

var fields = map[location]byte{
	{"root", "Data"}:        tagCompound,
	{"Data", "Version"}:     tagCompound,
	{"Data", "DataVersion"}: tagInt,
	{"Version", "Id"}:       tagInt,
	{"Version", "Snapshot"}: tagByte,
	{"Version", "Name"}:     tagString,
	{"Version", "Series"}:   tagString,
}

type decoder struct {
	r         *bufio.Reader
	remaining int32
	seen      map[string]bool
	level     Level
	id        int32
	scratch   [maxString]byte
}

func readNBT(r io.Reader) (Level, error) {
	d := decoder{r: bufio.NewReader(r), remaining: maxElements, seen: make(map[string]bool)}
	kind, err := d.r.ReadByte()
	if err != nil {
		return Level{}, err
	}
	if kind != tagCompound {
		return Level{}, fmt.Errorf("expected compound root, got tag %d", kind)
	}
	if _, err := d.text(); err != nil {
		return Level{}, err
	}
	if err := d.readCompound("root", 1); err != nil {
		return Level{}, err
	}
	// Reading through EOF also verifies the gzip checksum and original size.
	if err := expectEOF(d.r); err != nil {
		return Level{}, err
	}
	for _, key := range []string{"Data", "Version", "DataVersion", "Name", "Id", "Snapshot"} {
		if !d.seen[key] {
			return Level{}, fmt.Errorf("missing %s", key)
		}
	}
	if d.id != d.level.DataVersion {
		return Level{}, fmt.Errorf("Version.Id %d conflicts with DataVersion %d", d.id, d.level.DataVersion)
	}
	v, err := Parse(d.level.Name)
	if err != nil {
		return Level{}, err
	}
	if d.level.Snapshot != (v.stage != release) {
		return Level{}, fmt.Errorf("inconsistent Snapshot flag for Version.Name %q", v)
	}
	return d.level, nil
}

// NBT uses byte lengths and modified UTF-8. Only the ASCII keys and
// version strings are interpreted. Storage is independent of wire lengths.
func (d *decoder) text() ([]byte, error) {
	if _, err := io.ReadFull(d.r, d.scratch[:2]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint16(d.scratch[:2])
	if n > maxString {
		return nil, fmt.Errorf("%w: string length %d", ErrLimit, n)
	}
	if _, err := io.ReadFull(d.r, d.scratch[:n]); err != nil {
		return nil, err
	}
	return d.scratch[:n], nil
}

func (d *decoder) int32() (int32, error) {
	_, err := io.ReadFull(d.r, d.scratch[:4])
	return int32(binary.BigEndian.Uint32(d.scratch[:4])), err
}

func (d *decoder) count(n int32) error {
	if n < 0 {
		return fmt.Errorf("negative element count %d", n)
	}
	if n > d.remaining {
		return fmt.Errorf("%w: element count", ErrLimit)
	}
	d.remaining -= n
	return nil
}

func (d *decoder) readCompound(parent string, depth int) error {
	for {
		kind, err := d.r.ReadByte()
		if err != nil || kind == tagEnd {
			return err
		}
		if err := d.count(1); err != nil {
			return err
		}
		name, err := d.text()
		if err != nil {
			return err
		}
		key := string(name)
		if want, ok := fields[location{parent, key}]; ok {
			if d.seen[key] {
				return fmt.Errorf("duplicate %s.%s", parent, key)
			}
			if kind != want {
				return fmt.Errorf("wrong type for %s.%s: got %d, want %d", parent, key, kind, want)
			}
			d.seen[key] = true
		} else {
			key = ""
		}
		if err := d.payload(kind, key, depth+1); err != nil {
			return err
		}
	}
}

func (d *decoder) payload(kind byte, key string, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("%w: NBT depth", ErrLimit)
	}
	switch key {
	case "Name":
		s, err := d.text()
		d.level.Name = string(s)
		return err
	case "Series":
		s, err := d.text()
		if err != nil {
			return err
		}
		if string(s) != "main" {
			return fmt.Errorf("unknown Version.Series %q", s)
		}
		return nil
	case "Id", "DataVersion":
		n, err := d.int32()
		if key == "Id" {
			d.id = n
		} else {
			d.level.DataVersion = n
		}
		return err
	case "Snapshot":
		b, err := d.r.ReadByte()
		if err != nil {
			return err
		}
		if b > 1 {
			return fmt.Errorf("invalid Snapshot byte %d", b)
		}
		d.level.Snapshot = b == 1
		return nil
	}
	switch kind {
	case tagCompound:
		return d.readCompound(key, depth)
	case tagList:
		element, err := d.r.ReadByte()
		if err != nil {
			return err
		}
		n, err := d.int32()
		if err != nil {
			return err
		}
		if element > tagLongArray || (element == tagEnd && n != 0) {
			return fmt.Errorf("invalid list element type %d", element)
		}
		if err := d.count(n); err != nil {
			return err
		}
		for range n {
			if err := d.payload(element, "", depth+1); err != nil {
				return err
			}
		}
		return nil
	case tagString:
		_, err := d.text()
		return err
	case tagByteArray, tagIntArray, tagLongArray:
		n, err := d.int32()
		if err != nil {
			return err
		}
		if err := d.count(n); err != nil {
			return err
		}
		// n is bounded by maxElements before multiplying in 64 bits.
		width := [...]int64{tagByteArray: 1, tagIntArray: 4, tagLongArray: 8}
		_, err = io.CopyN(io.Discard, d.r, int64(n)*width[kind])
		return err
	case tagByte, tagShort, tagInt, tagLong, tagFloat, tagDouble:
		width := [...]int{0, 1, 2, 4, 8, 4, 8}
		_, err := d.r.Discard(width[kind])
		return err
	default:
		return fmt.Errorf("unknown tag type %d", kind)
	}
}
