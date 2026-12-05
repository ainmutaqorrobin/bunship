package stacks

import (
	"context"
	"path/filepath"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

const reactVitePin = "create-vite@9"

var reactVite = &Adapter{
	ID:            "react-vite",
	Kind:          "web",
	Label:         "React + Vite",
	DirName:       "web",
	DevPort:       5173,
	ScaffolderPin: reactVitePin,
	MinNode:       "20.19.0",
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// create-vite sanitizes absolute Windows paths into a folder NAME — always pass
		// a relative dir with cwd=apps/.
		return Bunx(ctx, a, filepath.Join(a.Root, "apps"),
			ResolvePin(reactVitePin), "web", "--template", "react-ts", "--no-interactive")
	},
	Scripts: []KV{
		{"typecheck", "tsc -b"},
	},
	Skills: []SkillRef{
		{
			Source: "vercel-labs/agent-skills",
			Name:   "vercel-react-best-practices",
			By:     "Vercel",
			About:  "React performance rules (bundle size, re-renders, async patterns). Load before writing or reviewing React code; the `server-*` rules are Next.js-only and do not apply here.",
		},
		{
			Source: "vercel-labs/agent-skills",
			Name:   "vercel-composition-patterns",
			By:     "Vercel",
			About:  "React composition patterns (compound components, context, render props) that keep a growing SPA free of prop drilling and boolean-prop sprawl.",
		},
	},
	Tooling: Tooling{
		OxlintPlugins: []string{"react", "jsx-a11y"},
		OxlintRules: jsonx.O(
			"react/react-in-jsx-scope", "off",
			"import/no-unassigned-import", "off",
		),
	},
	Docker: &DockerSpec{
		// Vite binds 127.0.0.1 by default and reads no HOST env — the flag is the only way.
		Dev:           &DockerDev{Args: []string{"--host", "0.0.0.0"}},
		Template:      "vite-nginx.Dockerfile.tpl",
		ContainerPort: 80,
		HostPort:      3000,
		HealthPath:    "/",
	},
}
