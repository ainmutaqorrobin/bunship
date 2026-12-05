package steps

import (
	"context"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/agents"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/skills"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/versions"
)

var baseGitignore = []string{
	"node_modules/",
	"dist/",
	"coverage/",
	"*.log",
	".env",
	".env.*",
	"!.env.example",
	".DS_Store",
}

var (
	baseOxlintPlugins    = []string{"import", "typescript", "unicorn"}
	baseFormatExtensions = []string{"json", "jsonc", "md", "yml", "yaml", "css"}
)

// orderedSet is a JS Set of strings: deduplicated, iterated in insertion order.
type orderedSet struct {
	items []string
	seen  map[string]bool
}

func newOrderedSet(items ...string) *orderedSet {
	s := &orderedSet{seen: map[string]bool{}}
	s.add(items...)
	return s
}

func (s *orderedSet) add(items ...string) {
	for _, it := range items {
		if !s.seen[it] {
			s.seen[it] = true
			s.items = append(s.items, it)
		}
	}
}

// sorted returns a sorted copy, as `[...set].toSorted()`.
func (s *orderedSet) sorted() []string {
	out := append([]string(nil), s.items...)
	sort.Strings(out)
	return out
}

// pruneIgnoredDeps keeps only the ignoreDependencies the app actually depends on.
// Adapters declare them against the pinned scaffolder's output. When a newer scaffolder
// drops one of those packages the stale entry is harmless to knip's exit code, but it
// surfaces as a configuration hint in every generated repo.
func pruneIgnoredDeps(root, dirName string, workspace *jsonx.Object) (*jsonx.Object, error) {
	raw, _ := workspace.Get("ignoreDependencies")
	var ignored []any
	switch v := raw.(type) {
	case []any:
		ignored = v
	case []string:
		for _, s := range v {
			ignored = append(ignored, s)
		}
	default:
		return workspace, nil
	}
	pkg, err := fsx.ReadJSONObject(filepath.Join(root, "apps", dirName, "package.json"))
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, field := range []string{"dependencies", "devDependencies"} {
		if deps := pkg.Obj(field); deps != nil {
			for _, k := range deps.Keys() {
				present[k] = true
			}
		}
	}
	kept := []string{}
	for _, dep := range ignored {
		if s, ok := dep.(string); ok && present[s] {
			kept = append(kept, s)
		}
	}
	if len(kept) == len(ignored) {
		return workspace, nil
	}
	rest := workspace.Clone()
	rest.Delete("ignoreDependencies")
	if len(kept) > 0 {
		rest.Set("ignoreDependencies", kept)
	}
	return rest, nil
}

var scriptFileRe = regexp.MustCompile(`(?i)\.(?:[cm]?js|[cm]?ts|jsx|tsx)$`)

// containsScripts reports whether a skill tree bundles any script. Most are pure
// Markdown, and knip reports an `ignore` entry that matches nothing as a configuration
// hint in every run — so the ignore is only written for directories that would otherwise
// surface unused files.
func containsScripts(dir string) (bool, error) {
	found := false
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && scriptFileRe.MatchString(d.Name()) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}

// Tooling writes the root toolchain: package.json, oxc/knip configs, git hygiene, README
// and AGENTS.md, aggregated from every selected adapter's tooling fragment.
var Tooling = Step{
	ID:      "tooling",
	Title:   "Wiring root toolchain (bun, oxc, knip, husky)",
	Enabled: always,
	Run:     runTooling,
}

func runTooling(_ context.Context, rc *RunContext, task report.Task) error {
	cfg := rc.Cfg
	root := cfg.TargetDir
	adapters := stacks.Selected(cfg.Stacks)
	hooks := agents.Selected(cfg.Agents)
	// What agent-skills actually installed (it runs first), joined back to the plan for
	// the maintainer/about columns the AGENTS.md table shows.
	installed := map[string]bool{}
	if rc.AgentSkills != nil {
		for _, s := range rc.AgentSkills.Installed {
			installed[s.Name] = true
		}
	}
	var landed []stacks.SkillRef
	for _, s := range skills.Planned(cfg) {
		if installed[s.Name] {
			landed = append(landed, s)
		}
	}
	// Third-party SKILL.md trees are upstream content: formatting or linting them would
	// dirty the copies the lock file hashes, and knip would flag any bundled script as
	// an unused file. Keep every tool out of those directories.
	var skillIgnores []string
	if len(landed) > 0 {
		for _, d := range skills.Dirs(cfg.Agents) {
			skillIgnores = append(skillIgnores, d+"/")
		}
	}
	var knipSkillIgnores []string
	for _, d := range skillIgnores {
		has, err := containsScripts(filepath.Join(root, d))
		if err != nil {
			return err
		}
		if has {
			knipSkillIgnores = append(knipSkillIgnores, d+"**")
		}
	}

	// Aggregate adapter fragments.
	oxlintPlugins := newOrderedSet(baseOxlintPlugins...)
	oxlintRules := jsonx.NewObject()
	var oxlintOverrides []*jsonx.Object
	formatExtensions := newOrderedSet(baseFormatExtensions...)
	var gitignoreExtra, agentsMdExtra []string
	knipWorkspaces := jsonx.O(".", jsonx.NewObject())
	for _, a := range adapters {
		t := a.Tooling
		oxlintPlugins.add(t.OxlintPlugins...)
		agentsMdExtra = append(agentsMdExtra, t.AgentsMd...)
		oxlintRules.Merge(t.OxlintRules)
		oxlintOverrides = append(oxlintOverrides, t.OxlintOverrides...)
		formatExtensions.add(t.FormatExtensions...)
		gitignoreExtra = append(gitignoreExtra, t.Gitignore...)
		workspace := t.KnipWorkspace
		if workspace == nil {
			workspace = jsonx.NewObject()
		}
		pruned, err := pruneIgnoredDeps(root, a.DirName, workspace)
		if err != nil {
			return err
		}
		knipWorkspaces.Set("apps/"+a.DirName, pruned)
	}
	// v1: always hoist, whatever Tooling.HoistedLinker says. Bun >=1.3.2 defaults new
	// workspaces to the isolated linker, but framework toolchains still assume a flat
	// node_modules (verified: Turbopack builds fail under isolated on Windows; Metro
	// requires flat). Revisit per-stack later.
	rc.BunLinker = "hoisted"
	rc.FormatExtensions = formatExtensions.sorted()
	for _, h := range hooks {
		gitignoreExtra = append(gitignoreExtra, h.Gitignore...)
	}

	// Root package.json
	task.Update("package.json")
	scripts := &manifest.OrderedStrings{}
	scripts.Set("dev", "bun --filter '*' dev")
	for _, a := range adapters {
		scripts.Set("dev:"+a.DirName, "bun --filter '@"+cfg.ProjectName+"/"+a.DirName+"' dev")
	}
	scripts.Set("build", "bun --filter '*' build")
	scripts.Set("typecheck", "bun --filter '*' typecheck")
	scripts.Set("lint", "oxlint")
	scripts.Set("lint:fix", "oxlint --fix")
	scripts.Set("format", "oxfmt")
	scripts.Set("format:check", "oxfmt --check")
	scripts.Set("knip", "knip")
	scripts.Set("check", "bun run lint && bun run format:check && bun run typecheck && bun run knip")
	if cfg.Docker {
		scripts.Set("docker:dev", "docker compose -f compose.dev.yaml up --watch")
		scripts.Set("docker:prod", "docker compose up --build")
	}
	if cfg.Git {
		scripts.Set("prepare", "husky")
	}
	rc.RootScripts = scripts

	deps := append([]versions.KV(nil), versions.GeneratedDevDeps...)
	if cfg.Git {
		deps = append(deps, versions.GeneratedGitDevDeps...)
	}
	// Byte order. The TS used localeCompare, which agrees for lowercase npm names (all
	// names in versions.go); it would differ only for an uppercase name, which npm forbids.
	sort.SliceStable(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	devDependencies := jsonx.NewObject()
	for _, d := range deps {
		devDependencies.Set(d.Name, d.Version)
	}

	fmtGlob := "**/*.{" + strings.Join(rc.FormatExtensions, ",") + "}"
	pkg := jsonx.O(
		"name", cfg.ProjectName,
		"private", true,
		"type", "module",
		"workspaces", []string{"apps/*"},
		"engines", jsonx.O("bun", versions.BunEngines),
		"scripts", scripts.Object(),
		"devDependencies", devDependencies,
	)
	if cfg.Git {
		pkg.Set("lint-staged", jsonx.O(
			"**/*.{ts,tsx,js,jsx,mjs,cjs}", []string{"oxlint --fix", "oxfmt"},
			fmtGlob, []string{"oxfmt"},
		))
	}
	w := &rootWriter{root: root}
	w.json("package.json", pkg)

	// Lint / format / knip configs
	task.Update("oxc + knip configs")
	oxlintrc := jsonx.O(
		"$schema", "./node_modules/oxlint/configuration_schema.json",
		"plugins", oxlintPlugins.sorted(),
		"categories", jsonx.O("correctness", "error", "suspicious", "warn"),
	)
	if oxlintRules.Len() > 0 {
		oxlintrc.Set("rules", oxlintRules)
	}
	if len(oxlintOverrides) > 0 {
		oxlintrc.Set("overrides", oxlintOverrides)
	}
	oxlintrc.Set("env", jsonx.O("browser", true, "node", true))
	oxlintrc.Set("ignorePatterns", append([]string{
		"**/dist",
		"**/node_modules",
		"**/.next",
		"**/.nuxt",
		"**/.output",
		"**/.expo",
	}, skillIgnores...))
	w.json(".oxlintrc.json", oxlintrc)

	oxfmtrc := jsonx.O(
		"$schema", "./node_modules/oxfmt/configuration_schema.json",
		"printWidth", 100,
		"singleQuote", true,
	)
	if len(skillIgnores) > 0 {
		// skills-lock.json is rewritten by `bunx skills update` in its own style.
		oxfmtrc.Set("ignorePatterns", append(append([]string(nil), skillIgnores...), skills.LockFile))
	}
	w.json(".oxfmtrc.json", oxfmtrc)

	if len(hooks) > 0 {
		// The hook script is only ever spawned by agent configs, which knip cannot see.
		knipWorkspaces.Set(".", jsonx.O("entry", []string{agents.FormatScript}))
	}
	knip := jsonx.O("$schema", "https://unpkg.com/knip@6/schema.json")
	if len(knipSkillIgnores) > 0 {
		knip.Set("ignore", knipSkillIgnores)
	}
	knip.Set("workspaces", knipWorkspaces)
	w.json("knip.json", knip)

	w.text("bunfig.toml", strings.Join([]string{
		"[install]",
		"# Framework toolchains (Turbopack, Metro) still assume a flat node_modules,",
		"# so we opt out of Bun's isolated-linker default for new workspaces.",
		`linker = "hoisted"`,
	}, "\n"))

	// Git hygiene + hooks + editor setup
	task.Update("git hygiene and hooks")
	w.text(".gitignore", strings.Join(append(append([]string(nil), baseGitignore...), gitignoreExtra...), "\n"))
	w.text(".gitattributes", "* text=auto eol=lf")
	if cfg.Git {
		w.text(".husky/pre-commit", "bunx lint-staged")
		w.text(".husky/pre-push", "bun run check")
	}
	w.json(".vscode/extensions.json", jsonx.O("recommendations", []string{"oxc.oxc-vscode"}))
	w.json(".vscode/settings.json", jsonx.O(
		"editor.defaultFormatter", "oxc.oxc-vscode",
		"editor.formatOnSave", true,
	))

	task.Update("README")
	w.text("README.md", readme(rc, adapters, hooks))

	// Agent guide: lets coding agents work in the repo without re-deriving conventions.
	task.Update("AGENTS.md")
	w.text("AGENTS.md", agentsGuide(rc, adapters, hooks, agentsMdExtra, landed))
	w.text("CLAUDE.md", "@AGENTS.md")
	return w.err
}

// rootWriter writes generated files under root and keeps the first failure, so a step
// can lay out a dozen files without an error check after each one; once a write fails,
// the rest are skipped and the step returns that error.
type rootWriter struct {
	root string
	err  error
}

func (w *rootWriter) path(rel string) string {
	return filepath.Join(w.root, filepath.FromSlash(rel))
}

func (w *rootWriter) text(rel, content string) {
	if w.err == nil {
		w.err = fsx.WriteFileLF(w.path(rel), content)
	}
}

func (w *rootWriter) json(rel string, v any) {
	if w.err == nil {
		w.err = fsx.WriteJSON(w.path(rel), v)
	}
}

// template copies a template (rendering .tpl sources with vars) to rel.
func (w *rootWriter) template(src, rel string, vars tmpl.Vars) {
	if w.err == nil {
		w.err = tmpl.Copy(src, w.path(rel), vars)
	}
}

func readme(rc *RunContext, adapters []*stacks.Adapter, hooks []agents.Hook) string {
	cfg := rc.Cfg
	lines := []string{
		"# " + cfg.ProjectName,
		"",
		"Bun monorepo scaffolded with " + branding.BinName + ".",
		"",
		"## Apps",
		"",
		"| App | Stack | Dev URL |",
		"| --- | --- | --- |",
	}
	for _, a := range adapters {
		url := "—"
		if a.DevPort != 0 {
			url = "http://localhost:" + strconv.Itoa(a.DevPort)
		}
		lines = append(lines, "| `apps/"+a.DirName+"` | "+a.Label+" | "+url+" |")
	}
	lines = append(lines,
		"",
		"## Commands",
		"",
		"```sh",
		"bun install",
		"bun run dev            # all dev servers in parallel (bun --filter)",
	)
	for _, a := range adapters {
		lines = append(lines, "bun run dev:"+a.DirName+"     # only "+a.Label)
	}
	lines = append(lines,
		"bun run build          # build all apps",
		"bun run check          # oxlint + oxfmt + typecheck + knip",
		"bun run lint:fix       # autofix lint findings",
		"bun run format         # format the whole repo (oxfmt)",
	)
	if cfg.Docker {
		lines = append(lines,
			"bun run docker:dev     # every app in Docker, hot reload",
			"bun run docker:prod    # local prod-parity run",
		)
	}
	lines = append(lines, "```")
	if cfg.Docker {
		lines = append(lines,
			"",
			"## Docker",
			"",
			"| File | Purpose |",
			"| --- | --- |",
			"| `compose.yaml` | production images, the same ones CI deploys |",
			"| `compose.dev.yaml` | dev servers for every app, hot reload |",
			"",
			"`docker:dev` runs `docker compose ... up --watch`. Don't drop `--watch`.",
			"Compose syncs your edits into the containers and rebuilds an image when a",
			"`package.json` or `bun.lock` changes. Plain `up` boots the same stack with the",
			"source frozen at build time.",
		)
	}
	if len(hooks) > 0 {
		labels := make([]string, len(hooks))
		for i, h := range hooks {
			labels[i] = h.Label
		}
		lines = append(lines,
			"",
			"## AI agent hooks",
			"",
			"Every edit made by "+strings.Join(labels, ", ")+" is run through",
			"`oxlint --fix` + `oxfmt` automatically (`"+agents.FormatScript+"`, same rules as",
			"lint-staged), so agent output is already clean before you review it.",
			"",
			"| Agent | Hook |",
			"| --- | --- |",
		)
		for _, h := range hooks {
			lines = append(lines, "| "+h.Label+" | `"+h.Files[0].Path+"` |")
		}
	}
	lines = append(lines,
		"",
		"## Toolchain",
		"",
		"- **Bun workspaces**: package management + task running (`bun --filter`)",
		"- **oxlint / oxfmt**: linting and formatting (VS Code: `oxc.oxc-vscode`)",
		"  - `oxfmt` is pinned exactly while in beta. Bump with `bun update oxfmt && bun run format`",
		"- **knip**: unused files, exports and dependencies",
	)
	if cfg.Git {
		lines = append(lines, "- **husky + lint-staged**: pre-commit format/lint, pre-push `bun run check`")
	}
	return strings.Join(lines, "\n")
}

func agentsGuide(
	rc *RunContext,
	adapters []*stacks.Adapter,
	hooks []agents.Hook,
	extra []string,
	installed []stacks.SkillRef,
) string {
	cfg := rc.Cfg
	lines := []string{
		"# " + cfg.ProjectName + " — agent guide",
		"",
		"Bun monorepo generated by " + branding.BinName + ". Everything below is enforced by tooling.",
		"",
		"## Layout",
		"",
	}
	for _, a := range adapters {
		port := ""
		if a.DevPort != 0 {
			port = " (dev port " + strconv.Itoa(a.DevPort) + ")"
		}
		lines = append(lines, "- `apps/"+a.DirName+"` — "+a.Label+port)
	}
	lines = append(lines,
		"",
		"## Commands (always from the repo root)",
		"",
		"```sh",
		"bun install            # bun is the ONLY package manager here",
		"bun run dev            # all dev servers; dev:<app> for one",
		"bun run build",
		"bun run check          # oxlint + oxfmt --check + typecheck + knip — must pass before pushing",
		"bun run lint:fix       # autofix lint",
		"bun run format         # oxfmt writes",
		"```",
		"",
		"## Conventions",
		"",
		"- Lint/format configs live at the ROOT ONLY (`.oxlintrc.json`, `.oxfmtrc.json`).",
		"  Never add per-app ESLint/Prettier/oxc configs.",
		"- `knip.json` governs unused-code detection; add intentional exceptions there.",
		"- `bunfig.toml` pins the hoisted linker — do not remove it (Turbopack/Metro need it).",
	)
	if cfg.Stacks.API != "" {
		lines = append(lines, "- The API serves `GET /health` and reads `PORT` (default 3001).")
	}
	if cfg.Docker {
		lines = append(lines,
			"- `compose.yaml` is the production stack; `compose.dev.yaml` (via `bun run docker:dev`)",
			"  is the dev stack. The dev stack has NO bind mounts — `up --watch` syncs source in,",
			"  so a plain `up` will not pick up edits.",
		)
	}
	if cfg.Git {
		lines = append(lines,
			"- Pre-commit runs lint-staged (oxlint --fix + oxfmt on staged files); pre-push runs `bun run check`.")
	}
	if len(hooks) > 0 {
		hints := make([]string, len(hooks))
		for i, h := range hooks {
			hints[i] = h.Hint
		}
		lines = append(lines,
			"- Your after-edit hook ("+strings.Join(hints, "; ")+") already runs",
			"  `"+agents.FormatScript+"` on every file you touch — do not re-run oxfmt/oxlint by hand.",
		)
	}
	lines = append(lines, extra...)
	if len(installed) > 0 {
		dirs := skills.Dirs(cfg.Agents)
		quoted := make([]string, len(dirs))
		for i, d := range dirs {
			quoted[i] = "`" + d + "/`"
		}
		lines = append(lines,
			"",
			"## Skills",
			"",
			"Best-practice skills live under "+strings.Join(quoted, ", ")+" (`<name>/SKILL.md`).",
			"Load the matching one BEFORE writing code for that framework: they encode conventions",
			"and pitfalls that are not visible from the scaffolded code.",
			"",
			"| Skill | Maintained by | Use it for |",
			"| --- | --- | --- |",
		)
		for _, s := range installed {
			lines = append(lines, "| `"+s.Name+"` | "+s.By+" | "+s.About+" |")
		}
		lines = append(lines,
			"",
			"- Pinned in `"+skills.LockFile+"`; refresh with `bunx skills update`, find more at https://skills.sh.",
			"- Skill directories are excluded from oxlint/oxfmt/knip — never edit or format them by hand.",
		)
	}
	return strings.Join(lines, "\n")
}
