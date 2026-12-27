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

	maxDepth  = 512
	maxString = 65535
)

var scalarWidth = [...]int64{0, 1, 2, 4, 8, 4, 8}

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
	r       *bufio.Reader
	seen    map[string]bool
	level   Level
	id      int32
	scratch [maxString]byte
}

func readNBT(r io.Reader) (Level, error) {
	d := decoder{r: bufio.NewReader(r), seen: make(map[string]bool)}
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
	if _, err := io.ReadFull(d.r, d.scratch[:n]); err != nil {
		return nil, err
	}
	return d.scratch[:n], nil
}

func (d *decoder) int32() (int32, error) {
	_, err := io.ReadFull(d.r, d.scratch[:4])
	return int32(binary.BigEndian.Uint32(d.scratch[:4])), err
}

func (d *decoder) readCompound(parent string, depth int) error {
	for {
		kind, err := d.r.ReadByte()
		if err != nil || kind == tagEnd {
			return err
		}
		name, err := d.text()
		if err != nil {
			return err
		}
		var key string
		if want, ok := fields[location{parent, string(name)}]; ok {
			key = string(name)
			if d.seen[key] {
				return fmt.Errorf("duplicate %s.%s", parent, key)
			}
			if kind != want {
				return fmt.Errorf("wrong type for %s.%s: got %d, want %d", parent, key, kind, want)
			}
			d.seen[key] = true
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
		if n < 0 {
			return fmt.Errorf("negative element count %d", n)
		}
		if n > 0 && element >= tagByte && element <= tagDouble {
			if depth == maxDepth {
				return fmt.Errorf("%w: NBT depth", ErrLimit)
			}
			return d.skipFixed(n, scalarWidth[element])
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
		if n < 0 {
			return fmt.Errorf("negative element count %d", n)
		}
		width := [...]int64{tagByteArray: 1, tagIntArray: 4, tagLongArray: 8}
		return d.skipFixed(n, width[kind])
	case tagByte, tagShort, tagInt, tagLong, tagFloat, tagDouble:
		_, err := d.r.Discard(int(scalarWidth[kind]))
		return err
	default:
		return fmt.Errorf("unknown tag type %d", kind)
	}
}

// Array and scalar list counts are signed 32-bit values and element widths
// are at most eight bytes. Multiply in int64 and discard bounded chunks to
// avoid overflow on 32-bit hosts or allocating from an untrusted count.
func (d *decoder) skipFixed(n int32, width int64) error {
	for remaining := int64(n) * width; remaining > 0; {
		chunk := int(min(remaining, maxUncompressed))
		if _, err := d.r.Discard(chunk); err != nil {
			return err
		}
		remaining -= int64(chunk)
	}
	return nil
}
