package stacks

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

const nestPin = "@nestjs/cli@11"

const nestHealthController = `import { Controller, Get } from '@nestjs/common';

@Controller('health')
export class HealthController {
  @Get()
  check(): { status: string } {
    return { status: 'ok' };
  }
}
`

var nest = &Adapter{
	ID:            "nest",
	Kind:          "api",
	Label:         "NestJS",
	DirName:       "api",
	DevPort:       3001,
	ScaffolderPin: nestPin,
	MinNode:       "20.0.0",
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// `nest new` has no --directory flag: the name positional doubles as the target dir,
		// so run it inside apps/. Bun is not an accepted --package-manager value
		// (nest-cli#2223); --skip-install + the root `bun install` covers dependencies anyway.
		apps := filepath.Join(a.Root, "apps")
		if err := fsx.EnsureDir(apps); err != nil {
			return err
		}
		name := a.AppDir[strings.LastIndexAny(a.AppDir, `\/`)+1:]
		return Bunx(ctx, a, apps,
			ResolvePin(nestPin),
			"new",
			name,
			"--skip-git",
			"--skip-install",
			"--package-manager",
			"npm",
			"--language",
			"ts",
			"--strict",
		)
	},
	PostProcess: func(_ context.Context, a *AppCtx) error {
		ext, err := nestFixPackageJSON(a.AppDir)
		if err != nil {
			return err
		}
		if _, err := PatchFileOrWarn(a, "src/main.ts",
			Literal("process.env.PORT ?? 3000"),
			"process.env.PORT ?? 3001",
			"set the API port to 3001",
		); err != nil {
			return err
		}
		if err := fsx.WriteFileLF(filepath.Join(a.AppDir, "src", "health.controller.ts"), nestHealthController); err != nil {
			return err
		}
		if _, err := PatchFileOrWarn(a, "src/app.module.ts",
			Re(`import \{ AppController \} from '\./app\.controller(?:\.js)?';`),
			"import { AppController } from './app.controller"+ext+"';\n"+
				"import { HealthController } from './health.controller"+ext+"';",
			"import HealthController",
		); err != nil {
			return err
		}
		if _, err := PatchFileOrWarn(a, "src/app.module.ts",
			Literal("controllers: [AppController]"),
			"controllers: [AppController, HealthController]",
			"register HealthController",
		); err != nil {
			return err
		}
		// `supertest/types` is types-only — it has no runtime counterpart, and under Nest
		// 12's nodenext/ESM tsconfig the extensionless specifier does not resolve at all.
		// The template never notices: `nest build` excludes test/, and the test runner
		// never typechecks. Our `typecheck` script does cover test/, so it has to resolve
		// there.
		_, err = PatchFileOrWarn(a, "test/app.e2e-spec.ts",
			Re(`import (?:type )?\{ App \} from 'supertest/types(?:\.js)?';`),
			"import type { App } from 'supertest/types"+ext+"';",
			"make the supertest type import resolvable",
		)
		return err
	},
	Scripts: []KV{
		{"dev", "nest start --watch"},
		{"build", "nest build"},
		{"start", "node dist/main.js"},
		{"typecheck", "tsc --noEmit"},
	},
	// No first-party NestJS skill exists; this is the most-installed community one and is
	// structured like Vercel's (40 rules, 10 categories). Swap it the day nestjs/* ships one.
	Skills: []SkillRef{{
		Source: "kadajett/agent-nestjs-skills",
		Name:   "nestjs-best-practices",
		By:     "community (kadajett)",
		About:  "NestJS modules, DI, controllers/services, guards/pipes/interceptors, error handling, testing. Load before writing Nest code.",
	}},
	Tooling: Tooling{
		OxlintRules: jsonx.O(
			// Empty @Module() classes are the Nest idiom.
			"typescript/no-extraneous-class", []any{"error", jsonx.O("allowWithDecorator", true)},
		),
		KnipWorkspace: jsonx.O(
			// Setting `entry` replaces knip's defaults, so main.ts must be listed too.
			// The e2e suite runs from its own config (jest on 11, vitest on 12), which
			// knip can't trace back to these files.
			"entry", []any{"src/main.ts", "test/**/*.e2e-spec.ts"},
			// Used through Nest's framework indirection (platform-express typings, sourcemap
			// support at runtime, webpack-mode builds) — invisible to static analysis.
			// Filtered against the app's real dependencies before knip.json is written, so
			// entries that a newer Nest drops (ts-loader on 12) don't linger as config hints.
			"ignoreDependencies", []any{"@types/express", "source-map-support", "ts-loader"},
			// @nestjs/cli >=12.0.15 wires @nestjs/observe in with
			// `export const { ObserveModule, ObserveInstrument } = createObserveModule()`.
			// main.ts imports the instrument, but ObserveModule is only consumed by
			// AppModule's own `imports`, so knip fails the generated repo on an unused export.
			// knip's `ignoreExportsUsedInFile` can't be narrowed to cover it (destructured
			// exports are typed `unknown`, which the per-kind form skips; only `true` works,
			// and that would loosen the whole app). Scoping to this one file leaves upstream
			// code untouched, and knip raises no hint for the entry on older output that has
			// no Observe wiring.
			"ignoreIssues", jsonx.O("src/app.module.ts", []any{"exports"}),
		),
	},
	Docker: &DockerSpec{
		Template:      "node-api.Dockerfile.tpl",
		ContainerPort: 3001,
		HostPort:      3001,
		HealthPath:    "/health",
		Vars:          map[string]string{"entry": "dist/main.js"},
	},
}

// nestFixPackageJSON rewrites the scaffolded package.json for the monorepo and returns
// the relative-import extension the app's module system needs.
func nestFixPackageJSON(appDir string) (string, error) {
	// Monorepo convention: app-level `start` is the PRODUCTION start (the Docker CMD
	// runs `node --run start`); the template's `nest start` needs the dev-only CLI.
	pkgPath := filepath.Join(appDir, "package.json")
	pkg, err := fsx.ReadJSONObject(pkgPath)
	if err != nil {
		return "", err
	}
	scripts := pkg.EnsureObj("scripts")
	scripts.Set("start", "node dist/main.js")
	// Nest 12 ships `nest deploy` + @nestjs/mau for Nest's own cloud. This repo brings
	// its own Docker/VPS pipeline, so the pair is dead weight — and knip fails the
	// generated repo on the unreferenced dependency.
	scripts.Delete("deploy")
	if dev := pkg.Obj("devDependencies"); dev != nil {
		dev.Delete("@nestjs/mau")
	}
	if err := fsx.WriteJSON(pkgPath, pkg); err != nil {
		return "", err
	}
	// Nest 12 emits ESM (`"type": "module"`) with explicit .js specifiers; Nest 11 is
	// CommonJS and extensionless. Every patch has to land on either shape.
	if pkg.Str("type") == "module" {
		return ".js", nil
	}
	return "", nil
}
