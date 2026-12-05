package stacks

import (
	"context"
	"path/filepath"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

const expoPin = "create-expo-app@4"

const expoCSSShim = "// The Expo template imports CSS (web support); plain `tsc --noEmit` needs these shims.\n" +
	"declare module '*.module.css' {\n" +
	"  const styles: Record<string, string>;\n" +
	"  export default styles;\n" +
	"}\n" +
	"declare module '*.css';\n"

var expo = &Adapter{
	ID:            "expo",
	Kind:          "mobile",
	Label:         "Expo",
	DirName:       "mobile",
	DevPort:       8081,
	ScaffolderPin: expoPin,
	Scaffold: func(ctx context.Context, a *AppCtx) error {
		// NOTE: create-expo-app has no skip-git flag; the universal cleanup deletes the
		// nested .git it always creates.
		return Bunx(ctx, a, filepath.Join(a.Root, "apps"),
			ResolvePin(expoPin),
			"mobile",
			"--template",
			"default",
			"--yes",
			"--no-install",
			"--no-agents-md",
		)
	},
	PostProcess: func(_ context.Context, a *AppCtx) error {
		return fsx.WriteFileLF(filepath.Join(a.AppDir, "css.d.ts"), expoCSSShim)
	},
	Scripts: []KV{
		{"dev", "expo start"},
		{"build", "expo export --platform web"},
		{"typecheck", "tsc --noEmit"},
	},
	Skills: []SkillRef{
		{
			Source: "expo/skills",
			Name:   "expo-project-structure",
			By:     "Expo",
			About:  "Folder layout for an Expo app: `src/`, routes-only `app/`, where shared code lives.",
		},
		{
			Source: "expo/skills",
			Name:   "expo-router",
			By:     "Expo",
			About:  "Expo Router navigation: file-based routes, links, native stacks, modals, sheets.",
		},
		{
			Source: "expo/skills",
			Name:   "expo-native-ui",
			By:     "Expo",
			About:  "Native-feeling screens: semantic colours, controls, icons, media, platform conventions.",
		},
		{
			Source: "expo/skills",
			Name:   "expo-data-fetching",
			By:     "Expo",
			About:  "API calls, React Query/SWR, caching, offline support and route data loaders.",
		},
	},
	Tooling: Tooling{
		OxlintPlugins: []string{"react", "jsx-a11y"},
		OxlintRules: jsonx.O(
			"react/react-in-jsx-scope", "off",
			"import/no-unassigned-import", "off",
		),
		OxlintOverrides: []*jsonx.Object{
			// The upstream template forwards props selectively (unused destructured params).
			jsonx.O(
				"files", []any{"apps/mobile/**/*.{ts,tsx}"},
				"rules", jsonx.O("no-unused-vars", []any{"error", jsonx.O("args", "none")}),
			),
		},
		Gitignore:     []string{".expo/"},
		HoistedLinker: true,
		KnipWorkspace: jsonx.O(
			// Template deps referenced from native config / kept for parity with upstream,
			// plus expo-updates which app.json mentions without listing as a dependency.
			"ignoreDependencies", []any{"@expo/ui", "expo-glass-effect", "expo-status-bar", "expo-updates"},
		),
	},
	// No container — mobile apps ship via EAS, not the VPS pipeline.
}
