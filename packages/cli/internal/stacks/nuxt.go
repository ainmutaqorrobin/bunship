package stacks

import (
	"context"
	"path/filepath"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

const nuxtPin = "create-nuxt@3"

var nuxt = &Adapter{
	ID:            "nuxt",
	Kind:          "web",
	Label:         "Nuxt",
	DirName:       "web",
	DevPort:       3000,
	ScaffolderPin: nuxtPin,
	// Nuxt 4.6 engines: ^22.22.3 || ^24.15.0 || >=26.0.0.
	MinNode: "22.22.3",
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// --template is REQUIRED in non-interactive terminals ("minimal" = Nuxt 4 starter).
		return Bunx(ctx, a, filepath.Join(a.Root, "apps"),
			ResolvePin(nuxtPin),
			"web",
			"--template",
			"minimal",
			"--packageManager",
			"bun",
			"--gitInit=false",
			"--no-install",
			"--no-modules",
		)
	},
	PostProcess: func(_ context.Context, a *AppCtx) error {
		// `nuxt typecheck` needs vue-tsc + typescript, which the minimal starter omits.
		pkgPath := filepath.Join(a.AppDir, "package.json")
		pkg, err := fsx.ReadJSONObject(pkgPath)
		if err != nil {
			return err
		}
		pkg.EnsureObj("devDependencies").
			Set("typescript", "^5.9.0").
			Set("vue-tsc", "^3.0.0")
		return fsx.WriteJSON(pkgPath, pkg)
	},
	Scripts: []KV{
		{"typecheck", "nuxt typecheck"},
	},
	// antfu/skills is generated from the official Vue/Nuxt docs by a core-team member —
	// the closest thing to first-party until nuxt/* ships framework skills of its own.
	Skills: []SkillRef{
		{
			Source: "antfu/skills",
			Name:   "nuxt",
			By:     "Anthony Fu (Vue/Nuxt core)",
			About:  "Nuxt 4: file-based routing, server routes, middleware, modules, config. Load before writing Nuxt code.",
		},
		{
			Source: "antfu/skills",
			Name:   "vue",
			By:     "Anthony Fu (Vue/Nuxt core)",
			About:  "Vue 3 reactivity, Composition API, components and composables.",
		},
	},
	Tooling: Tooling{
		FormatExtensions: []string{"vue"},
		Gitignore:        []string{".nuxt/", ".output/"},
		KnipWorkspace: jsonx.O(
			// Wired up by the Nuxt runtime/CLI (auto-imports, `nuxt typecheck`) — invisible
			// to knip's static analysis.
			"ignoreDependencies", []any{"vue", "vue-router", "vue-tsc"},
		),
	},
	Docker: &DockerSpec{
		Dev:           &DockerDev{Args: []string{"--host", "0.0.0.0"}},
		Template:      "nuxt.Dockerfile.tpl",
		ContainerPort: 3000,
		HostPort:      3000,
		HealthPath:    "/",
	},
}
