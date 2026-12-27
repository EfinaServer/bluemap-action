package mapcheck

import (
	"os"
	"testing"
)

func TestParse(t *testing.T) {
	// Includes the ConfigManager.loadConfig probes against BlueMap 5.31.
	for _, tc := range []struct {
		src, world, dimension string
	}{
		{"", "", ""},
		{"name: test", "", ""},
		{"# world: ignored\nname: test", "", ""},
		{"world: null", "", ""},
		{"world = abc # comment", "abc", ""},
		{"world: .", ".", ""},
		{"world: e", "e", ""},
		{`"world" : "a#b//c" // comment`, "a#b//c", ""},
		{"world: 'world'", "'world'", ""},
		{`world: "${name}"`, "${name}", ""},
		{"dimension: the_nether", "", "the_nether"},
		{`{world:"abc",dimension:"minecraft:the_end"}`, "abc", "minecraft:the_end"},
		{`{"wo\u0072ld": "a\"b\\c", "dimension": null}`, "a\"b\\c", ""},
		{"// ignored\r\nworld = backup/world\r\ndimension: the_end", "backup/world", "the_end"},
		{`world: "null", name: """world: "x"
		}""", a: [{world: nested, dimension: no}, {world: null}]`, "null", ""},
		{"marker-sets { a: { world: bad } }\nworld: yes", "yes", ""},
	} {
		cfg, ok := parse([]byte(tc.src), false)
		if !ok || cfg.world != tc.world || cfg.hasWorld != (tc.world != "") || cfg.dimension != tc.dimension {
			t.Errorf("parse(%q) = %+v, %v", tc.src, cfg, ok)
		}
	}
	if cfg, ok := parse([]byte(`world: ""`), false); !ok || cfg.world != "" || !cfg.hasWorld {
		t.Errorf("empty path = %+v, %v", cfg, ok)
	}
}

func TestUnknown(t *testing.T) {
	for _, src := range []string{
		"world:", "world: my world", "world: [a,b]", "world: abc\nworld: xyz",
		"name: abc\nworld: ${name}/foo", "world: ${?NO_SUCH_PROBE_VARIABLE}",
		`include "base.conf"`, `include file("base.conf")`, `include required(file("confprobe/base.conf"))`,
		"dimension: minecraft:the_nether", `world: "abc"suffix`, `world: """test"""`,
		`dimension: """the_end"""`, `world += "abc"`, "world.test: abc",
		`"world".name: abc`, "dimension.other = 2", "a: { x: 2, x: 3 }",
		"world: \"\"\nextra: [}", "world: abc\na: {", "{world: abc} trailing",
		`world: "" # end` + "\nworld: \"unclosed", `world: "\q"`, `name: """oops`,
		"world: abc\nname: ${name}", "world: abc\nname: a b", "world: abc\na: [1,,2]",
		"world: abc\na: @", "world: abc\n\xff", "world: abc\n}", "world: abc\nextra: {include \"x\"}",
		"world: abc\n\"world\": null", "world: abc\ndimension: x\ndimension: null",
		"world: 001", "world: 1e5", "world: abc\ndimension: 1.00",
	} {
		if cfg, ok := parse([]byte(src), false); ok {
			t.Errorf("accepted ambiguous %q as %+v", src, cfg)
		}
	}
}

func TestJSON(t *testing.T) {
	for _, src := range []string{
		`{"world": "", "wo\u0072ld": null}`, `{"a":{"x":1,"x":2}}`, `{"world":[]}`,
		`{"world":23}`, `{"dimension":true}`, `{"world":"w",}`, `{world:"w"}`,
		`{"world":"w"}{}`, `["world"]`, `null`,
	} {
		if _, ok := parse([]byte(src), true); ok {
			t.Errorf("accepted %q", src)
		}
	}
	cfg, ok := parse([]byte(`{"world":"w","dimension":"sky:deep","nested":[{"world":"x"},1.2e+3]}`), true)
	if !ok || !cfg.hasWorld || cfg.world != "w" || cfg.dimension != "sky:deep" {
		t.Errorf("JSON = %+v, %v", cfg, ok)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{`{"world":"w","dimension":"minecraft:overworld"}`, "world: a\ndimension: the_end", `world: ${name}`, `world: """abc"""`, "world: \"a\\\"b\" # }"} {
		f.Add([]byte(s))
	}
	data, err := os.ReadFile("testdata/markers/overworld.conf")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		parse(data, false)
		parse(data, true)
	})
}
