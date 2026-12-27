package worldversion

import (
	"testing"
)

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.21.11", "26.1", -1}, {"1.21.10", "1.21.8", 1},
		{"26.1", "26.4", -1}, {"26.4", "26.4.1", -1}, {"26.4.0", "26.4", 0},
		{"26.4-snapshot-10", "26.4 Snapshot 10", 0},
		{"26.4-snapshot-9", "26.4-snapshot-10", -1},
		{"26.4 Snapshot 10", "26.4-pre-1", -1},
		{"26.4-pre-1", "26.4 Pre-Release 1", 0},
		{"1.21.11-pre1", "1.21.11-rc1", -1},
		{"1.21.11-rc1", "1.21.11 Release Candidate 1", 0},
		{"26.4.1-rc-4", "26.4.1", -1}, {"26.4.1-rc-4", "26.4", 1},
		{"25w46a", "25w46a", 0},
	} {
		a, ea := Parse(tc.a)
		b, eb := Parse(tc.b)
		if ea != nil || eb != nil || a.String() != tc.a || b.String() != tc.b {
			t.Fatalf("Parse(%q, %q): %v %v", tc.a, tc.b, ea, eb)
		}
		got, err := Compare(a, b)
		reverse, rerr := Compare(b, a)
		if err != nil || rerr != nil || got != tc.want || reverse != -tc.want {
			t.Errorf("Compare(%s, %s) = %d, %v (reverse %d, %v), want %d", a, b, got, err, reverse, rerr, tc.want)
		}
	}
	weekly, _ := Parse("25w46a")
	for _, s := range []string{"25w46b", "26.4"} {
		other, _ := Parse(s)
		if _, err := Compare(weekly, other); err == nil {
			t.Errorf("compared weekly snapshot with %q", s)
		}
	}
	if _, err := Compare(Version{}, Version{}); err == nil {
		t.Error("compared uninitialized versions")
	}
}

func TestInvalidVersion(t *testing.T) {
	for _, s := range []string{"", " ", ".1", "1.", "1..1", "1.-2", "+1.2", "1.2 ", "1.2+foo", "1.2-rc", "1.2-pre--1", "1.2 Pre-Release", "1.2-foo1", "26.4.9999999999999999999999", "26.4-snapshot-99999999999999999999999", "25w46", "25w46A", "25w99a", "v5.31"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) succeeded", s)
		}
	}
}

func TestBlueMapPrerelease(t *testing.T) {
	beta, err := ParseBlueMap("5.32-beta.1")
	if err != nil {
		t.Fatal(err)
	}
	stable, _ := ParseBlueMap("5.32")
	if order, err := Compare(beta, stable); err != nil || order != -1 {
		t.Fatalf("beta vs stable: %d, %v", order, err)
	}
	other, _ := ParseBlueMap("5.32-rc1")
	if _, err := Compare(beta, other); err == nil {
		t.Error("ordered arbitrary BlueMap prereleases")
	}
}
