package worldversion

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nbtString(s string) string {
	return string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s
}
func integer(n int32) string                  { return string(binary.BigEndian.AppendUint32(nil, uint32(n))) }
func tag(kind byte, name, data string) string { return string(kind) + nbtString(name) + data }
func compound(name, fields string) string     { return tag(10, name, fields+"\x00") }
func versionFields(l Level) string {
	snapshot := "\x00"
	if l.Snapshot {
		snapshot = "\x01"
	}
	return tag(1, "Snapshot", snapshot) + tag(3, "Id", integer(l.DataVersion)) + tag(8, "Name", nbtString(l.Name))
}
func levelData(l Level) string {
	return tag(3, "DataVersion", integer(l.DataVersion)) + compound("Version", versionFields(l))
}
func root(data string) string { return compound("", compound("Data", data)) }
func compress(t testing.TB, raw string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func readFixture(t *testing.T, b []byte) (Level, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "level.dat")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadLevel(path)
	if err != nil && !strings.Contains(err.Error(), path) {
		t.Errorf("missing path in %v", err)
	}
	return got, err
}

func TestReadLevel(t *testing.T) {
	for _, want := range []Level{
		{"1.21.11", 4671, false}, {"26.1", 4786, false}, {"26.3", 5023, false}, {"26.4", 5136, false}, {"26.4.1", 5141, false},
		{"25w46a", 4662, true}, {"1.21.11 Pre-Release 1", 4663, true}, {"1.21.11 Release Candidate 1", 4668, true},
		{"26.4 Snapshot 10", 5130, true}, {"26.4 Pre-Release 1", 5131, true}, {"26.4.1 Release Candidate 4", 5140, true},
	} {
		t.Run(want.Name, func(t *testing.T) {
			got, err := readFixture(t, compress(t, root(levelData(want))))
			if err != nil || got != want {
				t.Fatalf("ReadLevel = %+v, %v, want %+v", got, err, want)
			}
		})
	}
}

func TestSkipUnrelatedTags(t *testing.T) {
	want := Level{"26.4.1", 5141, false}
	decoy := levelData(Level{"26.4", 5136, false})
	fields := tag(8, "Bukkit.Version", nbtString("無關\xc0\x80")) + tag(3, "version", integer(19133)) +
		compound("other", decoy) + tag(9, "list", "\x0a"+integer(1)+decoy+"\x00") +
		tag(9, "empty", "\x00"+integer(0)) + tag(9, "nested", "\x09"+integer(1)+"\x01"+integer(2)+"ab") +
		tag(7, "bytes", integer(500000)+strings.Repeat("x", 500000)) +
		tag(11, "ints", integer(2)+"12345678") + tag(12, "longs", integer(1)+"12345678") +
		tag(2, "short", "12") + tag(4, "long", "12345678") + tag(5, "float", "1234") + tag(6, "double", "12345678") +
		compound("Version", tag(8, "Series", nbtString("main"))+versionFields(want)) + tag(3, "DataVersion", integer(5141))
	raw := compound("世界", decoy+compound("Data", fields))
	if got, err := readFixture(t, compress(t, raw)); err != nil || got != want {
		t.Fatalf("ReadLevel = %+v, %v", got, err)
	}
}

func TestMalformedLevel(t *testing.T) {
	l := Level{"26.4", 5136, false}
	data := levelData(l)
	valid := root(data)
	for key, field := range map[string]string{
		"Snapshot": tag(1, "Snapshot", "\x00"), "Id": tag(3, "Id", integer(5136)),
		"Name": tag(8, "Name", nbtString("26.4")), "DataVersion": tag(3, "DataVersion", integer(5136)),
		"Version": compound("Version", versionFields(l)), "Data": compound("Data", data),
	} {
		for _, replacement := range []string{"", field + field, tag(2, key, "ab")} {
			raw := strings.Replace(valid, field, replacement, 1)
			if _, err := readFixture(t, compress(t, raw)); !errors.Is(err, ErrMalformed) {
				t.Errorf("replacing %q with %q: %v", field, replacement, err)
			}
		}
	}
	for reason, raw := range map[string]string{
		"wrong root":            compound("Data", data),
		"not compound":          tag(1, "", "\x00"),
		"extra data":            valid + "\x00",
		"truncated NBT":         valid[:len(valid)-1],
		"wrong series":          strings.Replace(valid, versionFields(l), versionFields(l)+tag(8, "Series", nbtString("other")), 1),
		"conflicting ID":        strings.Replace(valid, integer(5136), integer(5141), 1),
		"unknown name":          strings.Replace(valid, "26.4", "test", 1),
		"invalid boolean":       strings.Replace(valid, "Snapshot\x00", "Snapshot\x02", 1),
		"release snapshot":      strings.Replace(valid, "Snapshot\x00", "Snapshot\x01", 1),
		"missing snapshot flag": root(levelData(Level{"25w46a", 4662, false})),
		"dotted name":           root(tag(8, "Version.Name", nbtString("26.4")) + strings.Replace(data, tag(8, "Name", nbtString("26.4")), "", 1)),
		"unknown type":          root(data + tag(13, "x", "")),
		"negative array":        root(data + tag(7, "x", integer(-1))),
		"negative list":         root(data + tag(9, "x", "\x01"+integer(-1))),
		"end list":              root(data + tag(9, "x", "\x00"+integer(1))),
		"unknown list":          root(data + tag(9, "x", "\xff"+integer(0))),
	} {
		t.Run(reason, func(t *testing.T) {
			if _, err := readFixture(t, compress(t, raw)); !errors.Is(err, ErrMalformed) {
				t.Fatalf("got %v", err)
			}
		})
	}
	gz := compress(t, valid)
	corrupt := bytes.Clone(gz)
	corrupt[len(corrupt)-8] ^= 1
	for _, bad := range [][]byte{nil, []byte(valid), gz[:len(gz)-1], corrupt, append(bytes.Clone(gz), 0), append(bytes.Clone(gz), compress(t, "")...)} {
		if _, err := readFixture(t, bad); !errors.Is(err, ErrMalformed) {
			t.Errorf("bad gzip: %v", err)
		}
	}
}

func TestLargeModArray(t *testing.T) {
	want := Level{"26.4", 5136, false}
	extra := tag(7, "mod", integer(2<<20)+strings.Repeat("x", 2<<20))
	if got, err := readFixture(t, compress(t, root(extra+levelData(want)))); err != nil || got != want {
		t.Fatalf("large mod array: %+v, %v", got, err)
	}
}

func TestLargeNBTValues(t *testing.T) {
	want := Level{"26.4", 5136, false}
	const registryEntry = "\x08\x00\x01K\x00\x03key\x03\x00\x01V\x00\x00\x00\x01\x00"
	for _, tc := range []struct{ name, extra string }{
		{"40,000 byte string", tag(tagString, "mod", nbtString(strings.Repeat("x", 40000)))},
		{"65,535 byte name and string", tag(tagString, strings.Repeat("x", 65535), nbtString(strings.Repeat("x", 65535)))},
		{"350,000 entry registry", tag(tagList, "registry", "\x0a"+integer(350000)+strings.Repeat(registryEntry, 350000))},
		{"depth 200", strings.Repeat("\x0a\x00\x00", 198) + strings.Repeat("\x00", 198)},
		{"depth 512", strings.Repeat("\x0a\x00\x00", 510) + strings.Repeat("\x00", 510)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := readFixture(t, compress(t, root(tc.extra+levelData(want)))); err != nil || got != want {
				t.Fatalf("ReadLevel = %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func TestLevelLimits(t *testing.T) {
	extra := strings.Repeat("\x0a\x00\x00", 511) + strings.Repeat("\x00", 511)
	if _, err := readFixture(t, compress(t, root(extra))); !errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "depth") {
		t.Errorf("depth limit: %v", err)
	}
	for name, extra := range map[string]string{
		"byte list":  tag(tagList, "list", "\x01"+integer(2147483647)),
		"long array": tag(tagLongArray, "array", integer(2147483647)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readFixture(t, compress(t, root(extra))); !errors.Is(err, ErrMalformed) {
				t.Errorf("truncated oversized payload: %v", err)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "level.dat")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 16<<20+1); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLevel(path); !errors.Is(err, ErrLimit) {
		t.Fatalf("compressed size: %v", err)
	}
	// Exceed the decompressed byte budget using valid tags.
	var compressed bytes.Buffer
	w := gzip.NewWriter(&compressed)
	if _, err := w.Write([]byte(tag(10, "", ""))); err != nil {
		t.Fatal(err)
	}
	field := []byte(tag(8, "", nbtString(strings.Repeat("x", 32767))))
	for range 2049 {
		if _, err := w.Write(field); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readFixture(t, compressed.Bytes()); !errors.Is(err, ErrLimit) {
		t.Fatalf("decompressed size: %v", err)
	}
}

func TestLevelFileType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "level.dat")
	if _, err := ReadLevel(path); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}
	if _, err := ReadLevel(dir); !errors.Is(err, ErrMalformed) {
		t.Fatalf("directory: %v", err)
	}
	target := filepath.Join(dir, "file")
	if err := os.WriteFile(target, compress(t, root(levelData(Level{"26.4", 5136, false}))), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skip(err)
	}
	if _, err := ReadLevel(path); !errors.Is(err, ErrMalformed) {
		t.Fatalf("symlink: %v", err)
	}
}

func FuzzReadLevel(f *testing.F) {
	valid := root(levelData(Level{"26.4", 5136, false}))
	f.Add([]byte(valid))
	f.Add(compress(f, valid))
	f.Add([]byte(root(tag(9, "list", "\x0a"+integer(3)))))
	f.Fuzz(func(t *testing.T, b []byte) {
		if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
			_, _ = readCompressed(bytes.NewReader(b))
		} else {
			_, _ = readNBT(bytes.NewReader(b))
		}
	})
}
