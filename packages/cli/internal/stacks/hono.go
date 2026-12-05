package stacks

import (
	"context"
	"path/filepath"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
)

const honoPin = "create-hono@0.19"

var hono = &Adapter{
	ID:            "hono",
	Kind:          "api",
	Label:         "Hono",
	DirName:       "api",
	DevPort:       3001,
	ScaffolderPin: honoPin,
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// --install is required for non-interactive use: without it create-hono prompts
		// ("install dependencies?") and, with closed stdin, exits 0 leaving an EMPTY dir.
		// The universal cleanup removes the app-level node_modules/bun.lock it produces.
		return Bunx(ctx, a, filepath.Join(a.Root, "apps"),
			ResolvePin(honoPin), "api", "--template", "bun", "--pm", "bun", "--install")
	},
	PostProcess: func(_ context.Context, a *AppCtx) error {
		// PORT-aware entry with a /health route (template hardcodes nothing useful here).
		if err := tmpl.Copy("stacks/hono/index.ts", filepath.Join(a.AppDir, "src", "index.ts"), nil); err != nil {
			return err
		}
		// The template omits skipLibCheck, surfacing bun-types/@types/node lib clashes.
		tsconfigPath := filepath.Join(a.AppDir, "tsconfig.json")
		tsconfig, err := fsx.ReadJSONObject(tsconfigPath)
		if err != nil {
			return err
		}
		tsconfig.EnsureObj("compilerOptions").Set("skipLibCheck", true)
		return fsx.WriteJSON(tsconfigPath, tsconfig)
	},
	Scripts: []KV{
		{"start", "bun src/index.ts"},
		{"typecheck", "tsc --noEmit"},
	},
	Skills: []SkillRef{{
		Source: "honojs/skills",
		Name:   "hono",
		By:     "Hono",
		About:  "Hono routing, middleware, validators, RPC client and runtime adapters. Load before writing Hono code.",
	}},
	Docker: &DockerSpec{
		Template:      "bun-api.Dockerfile.tpl",
		ContainerPort: 3001,
		HostPort:      3001,
		HealthPath:    "/health",
	},
}
