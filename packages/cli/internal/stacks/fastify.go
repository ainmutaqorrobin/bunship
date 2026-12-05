package stacks

import (
	"context"
	"path/filepath"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

// 8.0.1 is unusable (fastify/fastify-cli#908 bumped chalk/pkg-up to ESM-only majors under
// CJS call sites: `generate` dies on `colors[level] is not a function`, `fastify start` on
// `pkgUp is not a function`). 8.0.2 fixed both, so the major pin is safe again — but the
// generated app's `fastify-cli` dependency below gets an explicit floor so a resolver can
// never land on 8.0.1.
const (
	fastifyPin   = "fastify-cli@8"
	fastifyFloor = "^8.0.2"
)

const fastifyHealthRoute = `import type { FastifyPluginAsync } from 'fastify';

const health: FastifyPluginAsync = async (fastify): Promise<void> => {
  fastify.get('/health', async () => ({ status: 'ok' }));
};

export default health;
`

var fastify = &Adapter{
	ID:            "fastify",
	Kind:          "api",
	Label:         "Fastify",
	DirName:       "api",
	DevPort:       3001,
	ScaffolderPin: fastifyPin,
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// fastify generate writes files only: no git init, no install.
		return Bunx(ctx, a, filepath.Join(a.Root, "apps"),
			ResolvePin(fastifyPin), "generate", "api", "--lang=ts")
	},
	PostProcess: func(_ context.Context, a *AppCtx) error {
		if err := fastifyFixPackageJSON(a.AppDir); err != nil {
			return err
		}
		if err := fastifyPatchTsconfigsForTS6(a.AppDir); err != nil {
			return err
		}
		return fsx.WriteFileLF(filepath.Join(a.AppDir, "src", "routes", "health.ts"), fastifyHealthRoute)
	},
	Skills: []SkillRef{{
		Source: "mcollina/skills",
		Name:   "fastify-best-practices",
		By:     "Matteo Collina (Fastify author)",
		About:  "Fastify plugins, routes, JSON Schema validation, hooks, error handling, Pino logging, TypeScript. Load before writing Fastify code.",
	}},
	Tooling: Tooling{
		OxlintOverrides: []*jsonx.Object{
			// Fastify handlers idiomatically declare (request, reply) without using both.
			jsonx.O(
				"files", []any{"apps/api/**/*.ts"},
				"rules", jsonx.O("no-unused-vars", []any{"error", jsonx.O("args", "none")}),
			),
		},
		KnipWorkspace: jsonx.O(
			// Plugin/route files are loaded dynamically via @fastify/autoload.
			"entry", []any{"src/app.ts", "src/plugins/**/*.ts", "src/routes/**/*.ts", "test/**/*.ts"},
		),
	},
	Docker: &DockerSpec{
		Dev:           &DockerDev{Env: []KV{{"FASTIFY_ADDRESS", "0.0.0.0"}}},
		Template:      "node-api.Dockerfile.tpl",
		ContainerPort: 3001,
		HostPort:      3001,
		HealthPath:    "/health",
		Vars:          map[string]string{"entry": "dist/app.js"},
	},
}

func fastifyFixPackageJSON(appDir string) error {
	// The generated scripts are npm/concurrently-centric; replace them with a
	// bun-friendly, PORT-pinned set (fastify start serves the built dist/app.js).
	pkgPath := filepath.Join(appDir, "package.json")
	pkg, err := fsx.ReadJSONObject(pkgPath)
	if err != nil {
		return err
	}
	pkg.EnsureObj("scripts").
		Set("dev", "bun run build && fastify start -w -l info -p 3001 dist/app.js").
		Set("start", "fastify start -l info -p 3001 -a 0.0.0.0 dist/app.js").
		Set("build", "tsc").
		Set("typecheck", "tsc --noEmit")
	// concurrently only served the replaced dev script.
	if dev := pkg.Obj("devDependencies"); dev != nil {
		dev.Delete("concurrently")
	}
	// Older templates ship `fastify-cli: ^8.0.0`, which can resolve to the broken 8.0.1 and
	// take dev/start/Docker down with it (see fastifyPin). `bun run check` and `build` stay
	// green either way, so nothing in the generated gate catches this — it has to be
	// floored here.
	if deps := pkg.Obj("dependencies"); deps != nil && deps.Str("fastify-cli") != "" {
		deps.Set("fastify-cli", fastifyFloor)
	}
	// Workspace apps are not published; the template's main points at a non-existent path.
	pkg.Delete("main")
	return fsx.WriteJSON(pkgPath, pkg)
}

// fastifyPatchTsconfigsForTS6 adapts the template's tsconfigs to TypeScript 6:
// fastify-cli 8.0.2 bumped the template's `typescript` to ~6.0 without touching them. TS 6
// no longer infers `rootDir` (TS5011 on `tsc`, so `build`/`typecheck` fail outright), no
// longer auto-includes `@types/*` (ts-node then can't see `node:test`), and errors on the
// deprecated `baseUrl` the test tsconfig sets (TS5101). All four patches are no-ops under
// TS 5.
func fastifyPatchTsconfigsForTS6(appDir string) error {
	appPath := filepath.Join(appDir, "tsconfig.json")
	app, err := fsx.ReadJSONObject(appPath)
	if err != nil {
		return err
	}
	app.EnsureObj("compilerOptions").
		Set("rootDir", "src").
		Set("types", []any{"node"})
	if err := fsx.WriteJSON(appPath, app); err != nil {
		return err
	}

	// test/tsconfig.json extends the app one and includes ../src, so it needs its own rootDir.
	testPath := filepath.Join(appDir, "test", "tsconfig.json")
	if !fsx.PathExists(testPath) {
		return nil
	}
	test, err := fsx.ReadJSONObject(testPath)
	if err != nil {
		return err
	}
	opts := test.EnsureObj("compilerOptions")
	opts.Delete("baseUrl")
	opts.Set("rootDir", "..")
	return fsx.WriteJSON(testPath, test)
}
