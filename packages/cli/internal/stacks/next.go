package stacks

import (
	"context"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

const nextPin = "create-next-app@16"

const nextConfigKeys = "  // Standalone server output for the Docker image, traced from the monorepo root so\n" +
	"  // workspace dependencies land in the bundle.\n" +
	"  output: 'standalone',\n" +
	"  outputFileTracingRoot: monorepoRoot,\n" +
	"  // Next >=16.3 otherwise upserts its own AGENTS.md/CLAUDE.md into this app the first time\n" +
	"  // `next dev` runs under a coding agent. The root AGENTS.md is the single agent guide for\n" +
	"  // this monorepo and already points at the bundled docs, so keep the tree clean.\n" +
	"  agentRules: false,\n"

var nextTurbopackRe = regexp.MustCompile(`\bturbopack: \{`)

var next = &Adapter{
	ID:            "next",
	Kind:          "web",
	Label:         "Next.js",
	DirName:       "web",
	DevPort:       3000,
	ScaffolderPin: nextPin,
	MinNode:       "20.9.0",
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// Relative dir + cwd=apps/: some scaffolders mis-handle absolute Windows paths.
		return Bunx(ctx, a, filepath.Join(a.Root, "apps"),
			ResolvePin(nextPin),
			"web",
			"--ts",
			"--tailwind",
			"--app",
			"--src-dir",
			"--import-alias",
			"@/*",
			"--no-linter",
			"--turbopack",
			"--use-bun",
			"--disable-git",
			"--skip-install",
			"--no-agents-md",
			"--yes",
		)
	},
	PostProcess: func(_ context.Context, a *AppCtx) error {
		// Patch upstream's next.config.ts rather than replacing it: since 16.4 it carries the
		// Tailwind wiring (a Turbopack `*.css` loader for @tailwindcss/turbopack — there is no
		// postcss.config.mjs any more) plus defaults like cacheComponents. Overwriting it
		// shipped apps with unprocessed Tailwind and an unused dep that failed knip.
		if _, err := PatchFileOrWarn(a, "next.config.ts",
			Re(`(?m)^(import type \{ NextConfig \} from ["']next["'];?\r?\n)`),
			"import path from 'node:path';\n$1\nconst monorepoRoot = path.join(__dirname, '../..');\n",
			"resolve the monorepo root",
		); err != nil {
			return err
		}
		if _, err := PatchFileOrWarn(a, "next.config.ts",
			Re(`(const nextConfig: NextConfig = \{\r?\n)`),
			"$1"+nextConfigKeys,
			"standalone output + monorepo file tracing (Docker image) and agentRules off",
		); err != nil {
			return err
		}
		// Turbopack must be rooted at the monorepo so workspace deps resolve. Merge into
		// upstream's block when it has one (16.4+); older 16.x configs have none.
		hasTurbopack, err := nextHasTurbopack(filepath.Join(a.AppDir, "next.config.ts"))
		if err != nil {
			return err
		}
		pattern, to := Re(`(\n {2}agentRules: false,\n)`), "$1  turbopack: { root: monorepoRoot },\n"
		if hasTurbopack {
			pattern, to = Re(`(\bturbopack: \{\r?\n)`), "$1    root: monorepoRoot,\n"
		}
		_, err = PatchFileOrWarn(a, "next.config.ts", pattern, to, "root Turbopack at the monorepo")
		return err
	},
	Scripts: []KV{
		{"dev", "next dev --turbopack"},
		{"build", "next build"},
		{"start", "next start"},
		// `next typegen` first: since 16.3 the scaffolded layout.tsx uses the global
		// LayoutProps helper, which only exists after `next dev`/`build`/`typegen` writes
		// .next/types. Plain `tsc --noEmit` on a fresh clone would fail with TS2304.
		{"typecheck", "next typegen && tsc --noEmit"},
	},
	Skills: []SkillRef{{
		Source: "vercel-labs/agent-skills",
		Name:   "vercel-react-best-practices",
		By:     "Vercel",
		About:  "React/Next.js performance rules (waterfalls, bundle size, re-renders, server components). Load before writing or reviewing React code.",
	}},
	Tooling: Tooling{
		OxlintPlugins: []string{"react", "jsx-a11y", "nextjs"},
		OxlintRules: jsonx.O(
			// Modern JSX transform — React does not need to be in scope.
			"react/react-in-jsx-scope", "off",
			// Side-effect CSS imports (globals.css) are idiomatic in Next.js.
			"import/no-unassigned-import", "off",
		),
		Gitignore: []string{".next/", "next-env.d.ts"},
		// The one line Next's own managed AGENTS.md block exists to deliver (agentRules is
		// off in next.config.ts so it does not fight the root guide): version-matched docs
		// ship in the package, and agents measurably do better reading them than guessing
		// from memory.
		AgentsMd: []string{
			"- Next.js docs matching the installed version are bundled at `node_modules/next/dist/docs/`.",
			"  Read the relevant guide there before writing Next code — APIs and conventions may differ",
			"  from your training data. `apps/web` has `agentRules: false`; this file is the agent guide.",
		},
	},
	Docker: &DockerSpec{
		Dev:           &DockerDev{Args: []string{"-H", "0.0.0.0"}},
		Template:      "next.Dockerfile.tpl",
		ContainerPort: 3000,
		HostPort:      3000,
		HealthPath:    "/",
	},
}

// nextHasTurbopack reports whether next.config.ts already has a turbopack block; a
// missing file is not an error (the patch after it warns instead).
func nextHasTurbopack(configPath string) (bool, error) {
	if !fsx.PathExists(configPath) {
		return false, nil
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false, err
	}
	return nextTurbopackRe.Match(data), nil
}
