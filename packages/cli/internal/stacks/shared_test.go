package stacks

import (
	"os"
	"path/filepath"
	"testing"
)

// Every want below is what String.prototype.replace returns for the same input in JS.
func TestPatternReplace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		pattern Pattern
		content string
		to      string
		want    string
	}{
		{
			name:    "literal replaces first occurrence only",
			pattern: Literal("a"),
			content: "a-b-a",
			to:      "X",
			want:    "X-b-a",
		},
		{
			name:    "literal without match leaves content alone",
			pattern: Literal("z"),
			content: "a-b-a",
			to:      "X",
			want:    "a-b-a",
		},
		{
			name:    "literal treats regex metacharacters verbatim",
			pattern: Literal("controllers: [AppController]"),
			content: "  controllers: [AppController],\n",
			to:      "controllers: [AppController, HealthController]",
			want:    "  controllers: [AppController, HealthController],\n",
		},
		{
			name:    "literal keeps $1 verbatim because a string pattern has no groups",
			pattern: Literal("o"),
			content: "foo",
			to:      "[$1]",
			want:    "f[$1]o",
		},
		{
			name:    "literal expands $& $$ $` and $'",
			pattern: Literal("b"),
			content: "abc",
			to:      "<$&|$$|$`|$'>",
			want:    "a<b|$|a|c>c",
		},
		{
			name:    "regex replaces first match only",
			pattern: Re(`\d`),
			content: "a1b2",
			to:      "#",
			want:    "a#b2",
		},
		{
			name:    "global regex replaces every match",
			pattern: ReAll(`\d`),
			content: "a1b2",
			to:      "#",
			want:    "a#b#",
		},
		{
			name:    "regex without match leaves content alone",
			pattern: Re(`\d`),
			content: "abc",
			to:      "#",
			want:    "abc",
		},
		{
			name:    "numbered groups",
			pattern: Re(`(\w+) (\w+)`),
			content: "hello world",
			to:      "$2 $1",
			want:    "world hello",
		},
		{
			name:    "global regex expands groups per match",
			pattern: ReAll(`(\w)=(\d)`),
			content: "a=1, b=2",
			to:      "$2:$1",
			want:    "1:a, 2:b",
		},
		{
			name:    "$12 with one group is $1 followed by 2",
			pattern: Re(`(a)`),
			content: "xa",
			to:      "$12",
			want:    "xa2",
		},
		{
			name:    "$12 with twelve groups is group 12",
			pattern: Re(`(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)(k)(l)`),
			content: "abcdefghijkl",
			to:      "[$12|$1]",
			want:    "[l|a]",
		},
		{
			name:    "$10 with one group is $1 followed by 0",
			pattern: Re(`(a)`),
			content: "a",
			to:      "$10",
			want:    "a0",
		},
		{
			name:    "$01 is group 1",
			pattern: Re(`(a)`),
			content: "a",
			to:      "[$01]",
			want:    "[a]",
		},
		{
			name:    "$0 and $00 stay literal",
			pattern: Re(`(a)`),
			content: "a",
			to:      "$0|$00",
			want:    "$0|$00",
		},
		{
			name:    "reference past the last group stays literal",
			pattern: Re(`(a)`),
			content: "a",
			to:      "$2",
			want:    "$2",
		},
		{
			name:    "unmatched optional group expands to nothing",
			pattern: Re(`(a)?b`),
			content: "b",
			to:      "[$1]",
			want:    "[]",
		},
		{
			name:    "$& is the whole match",
			pattern: Re(`b+`),
			content: "abbc",
			to:      "<$&>",
			want:    "a<bb>c",
		},
		{
			name:    "$$ is a literal dollar",
			pattern: Re(`(b)`),
			content: "abc",
			to:      "$$1",
			want:    "a$1c",
		},
		{
			name:    "$` and $' are the text before and after the match",
			pattern: Re(`b`),
			content: "abc",
			to:      "[$`|$']",
			want:    "a[a|c]c",
		},
		{
			name:    "lone and unknown dollar sequences stay literal",
			pattern: Re(`b`),
			content: "abc",
			to:      "$x$",
			want:    "a$x$c",
		},
		{
			name:    "backticks without a dollar are plain text",
			pattern: Re(`(\{\n)`),
			content: "x = {\n};",
			to:      "$1  // `next dev`\n",
			want:    "x = {\n  // `next dev`\n};",
		},
		{
			name:    "(?m) anchors at line starts, first match only",
			pattern: Re(`(?m)^b`),
			content: "a\nb\nb",
			to:      "X",
			want:    "a\nX\nb",
		},
		{
			name:    "(?m) global anchors at every line start",
			pattern: ReAll(`(?m)^b`),
			content: "a\nb\nb",
			to:      "X",
			want:    "a\nX\nX",
		},
		{
			name:    "without (?m) ^ anchors at the start of input only",
			pattern: Re(`^b`),
			content: "a\nb",
			to:      "X",
			want:    "a\nb",
		},
		{
			name:    "next.config.ts import patch tolerates CRLF",
			pattern: Re(`(?m)^(import type \{ NextConfig \} from ["']next["'];?\r?\n)`),
			content: "import type { NextConfig } from \"next\";\r\n\r\nconst x = 1;\r\n",
			to:      "import path from 'node:path';\n$1\nconst monorepoRoot = path.join(__dirname, '../..');\n",
			want: "import path from 'node:path';\nimport type { NextConfig } from \"next\";\r\n\n" +
				"const monorepoRoot = path.join(__dirname, '../..');\n\r\nconst x = 1;\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.pattern.Replace(tt.content, tt.to); got != tt.want {
				t.Errorf("Replace(%q, %q) = %q, want %q", tt.content, tt.to, got, tt.want)
			}
		})
	}
}

// Every want below is byte-for-byte what the TypeScript ensureAppPackageJson writes for
// the same input: JSON.stringify(pkg, null, 2) plus a trailing newline, with JS object key
// order (an assigned existing key keeps its position, a new key goes last).
func TestEnsureAppPackageJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		scripts []KV
		input   string
		want    string
	}{
		{
			name:    "strips lint scripts and deps, rewrites npm run, keeps key order",
			scripts: []KV{{"dev", "next dev"}, {"typecheck", "tsc --noEmit"}},
			input: `{
  "name": "web",
  "version": "0.1.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "lint": "eslint .",
    "format": "prettier --write .",
    "check": "biome check",
    "oxc": "oxlint --type-aware",
    "fmt": "oxfmt",
    "build": "npm run clean && npm run compile",
    "gen": "node eslintrc-gen.js",
    "test": "vitest"
  },
  "dependencies": {
    "react": "^19.0.0",
    "globals": "^16.0.0"
  },
  "devDependencies": {
    "eslint": "^9.0.0",
    "@eslint/js": "^9.0.0",
    "typescript": "~5.9.0",
    "oxlint-tsgolint": "^0.2.0",
    "@biomejs/biome": "2.0.0",
    "@typescript-eslint/parser": "^8.0.0",
    "eslint-plugin-react": "^7.0.0",
    "prettier-plugin-tailwindcss": "^0.6.0",
    "@next/eslint-plugin-next": "^16.0.0",
    "typescript-eslint": "^8.0.0",
    "@eslint-community/regexpp": "^4.0.0",
    "oxfmt": "0.1.0",
    "prettier": "^3.0.0",
    "oxlint": "^1.0.0"
  }
}
`,
			want: `{
  "name": "@demo/web",
  "version": "0.1.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "bun run clean && bun run compile",
    "gen": "node eslintrc-gen.js",
    "test": "vitest",
    "typecheck": "tsc --noEmit"
  },
  "dependencies": {
    "react": "^19.0.0"
  },
  "devDependencies": {
    "typescript": "~5.9.0"
  },
  "private": true
}
`,
		},
		{
			name:    "creates scripts last and drops dependency fields left empty",
			scripts: []KV{{"start", "bun src/index.ts"}, {"typecheck", "tsc --noEmit"}},
			input:   `{"name":"api","private":false,"dependencies":{"eslint":"^9.0.0"},"main":"index.js"}`,
			want: `{
  "name": "@demo/web",
  "private": true,
  "main": "index.js",
  "scripts": {
    "start": "bun src/index.ts",
    "typecheck": "tsc --noEmit"
  }
}
`,
		},
		{
			name:    "appends a missing name after existing keys",
			scripts: nil,
			input:   `{"version":"1.0.0","scripts":{"start":"node index.js"}}`,
			want: `{
  "version": "1.0.0",
  "scripts": {
    "start": "node index.js"
  },
  "name": "@demo/web",
  "private": true
}
`,
		},
		{
			name:    "null scripts is replaced in place",
			scripts: []KV{{"dev", "expo start"}, {"build", "expo export --platform web"}},
			input:   `{"name":"mobile","scripts":null,"license":"MIT"}`,
			want: `{
  "name": "@demo/web",
  "scripts": {
    "dev": "expo start",
    "build": "expo export --platform web"
  },
  "license": "MIT",
  "private": true
}
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			pkgPath := filepath.Join(dir, "package.json")
			if err := os.WriteFile(pkgPath, []byte(tt.input), 0o644); err != nil {
				t.Fatalf("writing package.json: %v", err)
			}
			a := &AppCtx{AppDir: dir, RelDir: "apps/web", PkgName: "@demo/web"}
			if err := EnsureAppPackageJSON(a, &Adapter{Scripts: tt.scripts}); err != nil {
				t.Fatalf("EnsureAppPackageJSON() error = %v", err)
			}
			got, err := os.ReadFile(pkgPath)
			if err != nil {
				t.Fatalf("reading package.json: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("EnsureAppPackageJSON(%s) wrote:\n%s\nwant:\n%s", tt.input, got, tt.want)
			}
		})
	}
}
