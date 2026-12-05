package jsonx

import (
	"bytes"
	"math"
	"os/exec"
	"strings"
	"testing"
)

// numbersJSON is parsed by both jsonx.Parse and JSON.parse: number text JS cannot
// represent verbatim (1.0, 1e3, -0, past 2^53, out of range) must come back the way
// JSON.stringify writes the float64 it parsed.
const numbersJSON = `{"i": 1, "f": 1.5, "neg": -2, "zero": 0, "negzero": -0, "exp": 1e3,
	"big": 1e21, "small": 1e-7, "edge": 0.000001, "frac": 1.0, "trail": 2.50,
	"long": 12345678901234567890, "upper": 1E+2, "pi": 3.141592653589793, "huge": 1e400,
	"tiny": -1e-400}`

type sample struct {
	Name   string   `json:"name"`
	Hint   string   `json:"hint,omitempty"`
	Tail   []string `json:"tail,omitempty"`
	Port   *int     `json:"port"`
	Ptr    *int     `json:"ptr,omitempty"`
	Skip   string   `json:"-"`
	NoTag  bool
	hidden int
}

type stringifyCase struct {
	name  string
	value func(t *testing.T) any
	// js is the equivalent JavaScript value; want is what node prints for
	// JSON.stringify(js, null, 2) (see TestStringifyCasesMatchNode).
	js   string
	want string
}

func stringifyCases() []stringifyCase {
	port := 3
	return []stringifyCase{
		{
			name: "nested objects and arrays",
			value: func(*testing.T) any {
				return O("a", 1, "b", []any{1, "x", O("c", true, "d", nil)},
					"e", O("f", O("g", []any{[]any{}, O()})))
			},
			js: `{a: 1, b: [1, "x", {c: true, d: null}], e: {f: {g: [[], {}]}}}`,
			want: `{
  "a": 1,
  "b": [
    1,
    "x",
    {
      "c": true,
      "d": null
    }
  ],
  "e": {
    "f": {
      "g": [
        [],
        {}
      ]
    }
  }
}`,
		},
		{
			name: "empty containers and falsy scalars",
			value: func(*testing.T) any {
				return O("o", NewObject(), "a", []string{}, "s", "", "n", 0, "f", false)
			},
			js: `{o: {}, a: [], s: "", n: 0, f: false}`,
			want: `{
  "o": {},
  "a": [],
  "s": "",
  "n": 0,
  "f": false
}`,
		},
		{name: "empty object at top level", value: func(*testing.T) any { return NewObject() }, js: `{}`, want: `{}`},
		{name: "empty array at top level", value: func(*testing.T) any { return []any{} }, js: `[]`, want: `[]`},
		{
			name: "set on an existing key keeps its position",
			value: func(*testing.T) any {
				o := O("a", 1, "b", 2, "c", 3)
				o.Set("a", 4)
				o.Set("d", 5)
				return o
			},
			js: `(() => { const o = {a: 1, b: 2, c: 3}; o.a = 4; o.d = 5; return o; })()`,
			want: `{
  "a": 4,
  "b": 2,
  "c": 3,
  "d": 5
}`,
		},
		{
			name: "delete then re-add appends at the end",
			value: func(*testing.T) any {
				o := O("a", 1, "b", 2, "c", 3)
				o.Delete("b")
				o.Set("b", 6)
				return o
			},
			js: `(() => { const o = {a: 1, b: 2, c: 3}; delete o.b; o.b = 6; return o; })()`,
			want: `{
  "a": 1,
  "c": 3,
  "b": 6
}`,
		},
		{
			name: "string escaping",
			value: func(*testing.T) any {
				return O(
					"q", `say "hi"`,
					"bs", `C:\path\to`,
					"nl", "a\nb",
					"tab", "a\tb",
					"cr", "a\rb",
					"ctl", "\x00\x01\x1f\x7f\b\f",
					"html", "<script>&amp;</script>",
					"seps", "a\u2028b\u2029c",
					"emoji", "🚀 ünïcødé",
					"keyq", O(`"k"`, 1),
				)
			},
			js: `{q: 'say "hi"', bs: 'C:\\path\\to', nl: "a\nb", tab: "a\tb", cr: "a\rb",
				ctl: "\u0000\u0001\u001f\u007f\b\f", html: "<script>&amp;</script>",
				seps: "a\u2028b\u2029c", emoji: "🚀 ünïcødé", keyq: {'"k"': 1}}`,
			want: "{\n" +
				`  "q": "say \"hi\"",` + "\n" +
				`  "bs": "C:\\path\\to",` + "\n" +
				`  "nl": "a\nb",` + "\n" +
				`  "tab": "a\tb",` + "\n" +
				`  "cr": "a\rb",` + "\n" +
				`  "ctl": "\u0000\u0001\u001f` + "\x7f" + `\b\f",` + "\n" +
				`  "html": "<script>&amp;</script>",` + "\n" +
				"  \"seps\": \"a\u2028b\u2029c\",\n" +
				"  \"emoji\": \"🚀 ünïcødé\",\n" +
				"  \"keyq\": {\n" +
				`    "\"k\"": 1` + "\n" +
				"  }\n" +
				"}",
		},
		{name: "nil", value: func(*testing.T) any { return nil }, js: `null`, want: `null`},
		{
			name:  "nil pointer, slice and map are null",
			value: func(*testing.T) any { return []any{(*int)(nil), []string(nil), map[string]int(nil), true} },
			js:    `[null, null, null, true]`,
			want:  "[\n  null,\n  null,\n  null,\n  true\n]",
		},
		{
			name: "numbers survive a Parse round trip as JS re-renders them",
			value: func(t *testing.T) any {
				v, err := Parse([]byte(numbersJSON))
				if err != nil {
					t.Fatalf("Parse(numbersJSON) error = %v", err)
				}
				return v
			},
			js: "JSON.parse(`" + numbersJSON + "`)",
			want: `{
  "i": 1,
  "f": 1.5,
  "neg": -2,
  "zero": 0,
  "negzero": 0,
  "exp": 1000,
  "big": 1e+21,
  "small": 1e-7,
  "edge": 0.000001,
  "frac": 1,
  "trail": 2.5,
  "long": 12345678901234567000,
  "upper": 100,
  "pi": 3.141592653589793,
  "huge": null,
  "tiny": 0
}`,
		},
		{
			name: "Go floats",
			value: func(*testing.T) any {
				return []any{0.1, 1e21, 1e-7, math.Copysign(0, -1), math.NaN(), math.Inf(1), 123456789012345680000.0}
			},
			js:   `[0.1, 1e21, 1e-7, -0, NaN, Infinity, 123456789012345680000]`,
			want: "[\n  0.1,\n  1e+21,\n  1e-7,\n  0,\n  null,\n  null,\n  123456789012345680000\n]",
		},
		{
			name: "struct fields: tags, omitempty, json:\"-\" and unexported",
			value: func(*testing.T) any {
				return []sample{
					{Name: "x", Skip: "s", hidden: 1},
					{Name: "y", Hint: "h", Tail: []string{"a"}, Port: &port, Ptr: &port, NoTag: true},
				}
			},
			js: `[{name: "x", port: null, NoTag: false},
				{name: "y", hint: "h", tail: ["a"], port: 3, ptr: 3, NoTag: true}]`,
			want: `[
  {
    "name": "x",
    "port": null,
    "NoTag": false
  },
  {
    "name": "y",
    "hint": "h",
    "tail": [
      "a"
    ],
    "port": 3,
    "ptr": 3,
    "NoTag": true
  }
]`,
		},
	}
}

func TestStringify(t *testing.T) {
	t.Parallel()
	for _, tt := range stringifyCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Stringify(tt.value(t))
			if err != nil {
				t.Fatalf("Stringify(%s) error = %v", tt.js, err)
			}
			if got != tt.want {
				t.Errorf("Stringify(%s) =\n%s\nwant (JSON.stringify):\n%s", tt.js, got, tt.want)
			}
		})
	}
}

// TestStringifyCasesMatchNode keeps the hard-coded wants honest: each is what node
// prints for the case's JS value. Skipped where node is not installed.
func TestStringifyCasesMatchNode(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not on PATH")
	}
	const sep = "\x00--case--\x00"
	cases := stringifyCases()
	var script strings.Builder
	script.WriteString("const out = [];\n")
	for _, tt := range cases {
		script.WriteString("out.push(JSON.stringify(" + tt.js + ", null, 2));\n")
	}
	script.WriteString("process.stdout.write(out.join(" + "'\\x00--case--\\x00'" + "));\n")
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(script.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node failed: %v\n%s", err, stderr.String())
	}
	got := strings.Split(string(out), sep)
	if len(got) != len(cases) {
		t.Fatalf("node printed %d values, want %d", len(got), len(cases))
	}
	for i, tt := range cases {
		if got[i] != tt.want {
			t.Errorf("%s: JSON.stringify(%s) =\n%s\nwant (hard-coded):\n%s", tt.name, tt.js, got[i], tt.want)
		}
	}
}

func TestParseKeepsKeyOrderAndNumberText(t *testing.T) {
	t.Parallel()
	o, err := ParseObject([]byte(`{"z": 1, "a": {"y": 1.50, "b": [2]}, "m": null}`))
	if err != nil {
		t.Fatalf("ParseObject() error = %v", err)
	}
	if got, want := strings.Join(o.Keys(), ","), "z,a,m"; got != want {
		t.Errorf("ParseObject() keys = %s, want %s", got, want)
	}
	if got, want := strings.Join(o.Obj("a").Keys(), ","), "y,b"; got != want {
		t.Errorf("ParseObject() nested keys = %s, want %s", got, want)
	}
	if v, _ := o.Obj("a").Get("y"); v.(interface{ String() string }).String() != "1.50" {
		t.Errorf(`ParseObject() a.y text = %v, want "1.50" (callers may compare the text)`, v)
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`{"a": 1} {"b": 2}`, `{"a": }`, `[1, 2`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("Parse(%q) error = nil, want an error", in)
		}
	}
	if _, err := ParseObject([]byte(`[1]`)); err == nil {
		t.Errorf("ParseObject(`[1]`) error = nil, want an error for a non-object")
	}
}
