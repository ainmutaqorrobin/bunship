package stacks

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/proc"
)

// ResolvePin strips the version pin under SCAFFOLDER_CANARY=1: the nightly drift canary
// runs the whole matrix against @latest scaffolders so flag changes are caught before
// users hit them.
func ResolvePin(pin string) string {
	if os.Getenv("SCAFFOLDER_CANARY") != "1" {
		return pin
	}
	if at := strings.LastIndex(pin, "@"); at > 0 {
		return pin[:at]
	}
	return pin
}

// Bunx runs `bunx <args>` in dir, streaming output when the run is verbose.
func Bunx(ctx context.Context, a *AppCtx, dir string, args ...string) error {
	_, err := proc.Run(ctx, "bunx", args, proc.Options{Dir: dir, Verbose: a.Verbose})
	return err
}

// junk is scaffolder residue that must never survive inside a workspace app.
var junk = []string{
	".git", "node_modules", ".claude",
	"package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb",
	".eslintrc", ".eslintrc.json", ".eslintrc.js", ".eslintrc.cjs", ".eslintrc.yml",
	".eslintrc.yaml", ".eslintignore",
	"eslint.config.js", "eslint.config.mjs", "eslint.config.cjs", "eslint.config.ts",
	".prettierrc", ".prettierrc.json", ".prettierrc.js", ".prettierrc.cjs", ".prettierrc.yml",
	".prettierrc.yaml", ".prettierignore", "prettier.config.js", "prettier.config.mjs",
	"biome.json", "biome.jsonc",
	// Some scaffolders (e.g. create-vite@9) now ship oxc configs themselves; the root
	// config must stay the single source of truth (oxlint is nearest-config-wins).
	".oxlintrc.json", ".oxlintrc.jsonc", ".oxfmtrc.json", ".oxfmtrc.jsonc",
	"oxlint.config.ts", "oxlint.config.mts",
	"AGENTS.md", "CLAUDE.md",
}

func isLintFormatDep(dep string) bool {
	switch dep {
	case "eslint", "prettier", "oxlint", "oxfmt", "typescript-eslint",
		"globals", // only ever present for ESLint configs in scaffolded apps
		"@next/eslint-plugin-next":
		return true
	}
	// oxlint-tsgolint: the type-aware companion @nestjs/schematics >=12.0.2 ships next to
	// oxlint. Only `oxlint --type-aware` references it, so once the per-app lint script
	// goes it is an orphan that knip fails the generated repo on.
	for _, prefix := range []string{
		"oxlint-", "eslint-", "prettier-", "@eslint/", "@eslint-community/",
		"@typescript-eslint/", "@biomejs/",
	} {
		if strings.HasPrefix(dep, prefix) {
			return true
		}
	}
	return false
}

// UniversalCleanup is the step-owned cleanup applied to every scaffolded app (the root
// oxc toolchain replaces per-app linters).
func UniversalCleanup(a *AppCtx) error {
	for _, name := range junk {
		target := filepath.Join(a.AppDir, name)
		if fsx.PathExists(target) {
			if err := fsx.RemoveAll(target); err != nil {
				return err
			}
		}
	}
	return nil
}

var lintScriptRe = regexp.MustCompile(`\b(?:eslint|prettier|biome|oxlint|oxfmt)\b`)

// EnsureAppPackageJSON renames the app to @project/<dir>, ensures the adapter's scripts,
// and strips per-app lint/format scripts and deps.
func EnsureAppPackageJSON(a *AppCtx, ad *Adapter) error {
	pkgPath := filepath.Join(a.AppDir, "package.json")
	pkg, err := fsx.ReadJSONObject(pkgPath)
	if err != nil {
		return err
	}
	pkg.Set("name", a.PkgName)
	pkg.Set("private", true)
	scripts := pkg.Obj("scripts")
	if scripts == nil {
		scripts = jsonx.NewObject()
		pkg.Set("scripts", scripts)
	}
	// Per-app lint/format scripts are replaced by the root oxc toolchain. Scaffolders now
	// ship oxlint/oxfmt scripts too (nest 12, create-vite 9), and those would break once
	// their per-app deps are stripped — `oxlint --type-aware` needs oxlint-tsgolint.
	for _, key := range scripts.Keys() {
		command := scripts.Str(key)
		if lintScriptRe.MatchString(command) {
			scripts.Delete(key)
			continue
		}
		// Bun-first repos: scripts must not depend on npm being present.
		if strings.Contains(command, "npm run ") {
			scripts.Set(key, strings.ReplaceAll(command, "npm run ", "bun run "))
		}
	}
	for _, kv := range ad.Scripts {
		scripts.SetIfAbsent(kv.Key, kv.Value)
	}
	for _, field := range []string{"dependencies", "devDependencies"} {
		deps := pkg.Obj(field)
		if deps == nil {
			continue
		}
		for _, dep := range deps.Keys() {
			if isLintFormatDep(dep) {
				deps.Delete(dep)
			}
		}
		if deps.Len() == 0 {
			pkg.Delete(field)
		}
	}
	return fsx.WriteJSON(pkgPath, pkg)
}

// Pattern is what PatchFileOrWarn looks for, with String.prototype.replace semantics: a
// literal or a non-global regex replaces the first match, a global regex every match.
type Pattern struct {
	literal string
	re      *regexp.Regexp
	global  bool
}

// Literal matches s verbatim (first occurrence).
func Literal(s string) Pattern { return Pattern{literal: s} }

// Re matches the first occurrence of the regular expression.
func Re(expr string) Pattern { return Pattern{re: regexp.MustCompile(expr)} }

// ReAll matches every occurrence of the regular expression (a JS /g regex). One known
// difference from JS: Go skips an empty match directly after a non-empty one (`a*` on
// "baaac"), so keep global patterns non-empty — every current one is.
func ReAll(expr string) Pattern { return Pattern{re: regexp.MustCompile(expr), global: true} }

// Matches reports whether p occurs in content.
func (p Pattern) Matches(content string) bool {
	if p.re == nil {
		return strings.Contains(content, p.literal)
	}
	return p.re.MatchString(content)
}

// Replace applies p to content. The replacement understands JS's $1…$99, $&, $$, $` and
// $' — note that Go's own $1x means group "1x", which is why this is not ReplaceAllString.
func (p Pattern) Replace(content, to string) string {
	if p.re == nil {
		i := strings.Index(content, p.literal)
		if i < 0 {
			return content
		}
		m := []int{i, i + len(p.literal)}
		return content[:i] + expandJS(to, content, m, 0) + content[m[1]:]
	}
	limit := 1
	if p.global {
		limit = -1
	}
	matches := p.re.FindAllStringSubmatchIndex(content, limit)
	if len(matches) == 0 {
		return content
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		b.WriteString(content[last:m[0]])
		b.WriteString(expandJS(to, content, m, p.re.NumSubexp()))
		last = m[1]
	}
	b.WriteString(content[last:])
	return b.String()
}

// expandJS expands a JS replacement template for one match (m as from FindSubmatchIndex).
func expandJS(tpl, src string, m []int, groups int) string {
	var b strings.Builder
	for i := 0; i < len(tpl); i++ {
		c := tpl[i]
		if c != '$' || i+1 >= len(tpl) {
			b.WriteByte(c)
			continue
		}
		n := tpl[i+1]
		switch {
		case n == '$':
			b.WriteByte('$')
			i++
		case n == '&':
			b.WriteString(src[m[0]:m[1]])
			i++
		case n == '`':
			b.WriteString(src[:m[0]])
			i++
		case n == '\'':
			b.WriteString(src[m[1]:])
			i++
		case n >= '0' && n <= '9':
			idx, width := int(n-'0'), 1
			if i+2 < len(tpl) && tpl[i+2] >= '0' && tpl[i+2] <= '9' {
				if two := idx*10 + int(tpl[i+2]-'0'); two >= 1 && two <= groups {
					idx, width = two, 2
				}
			}
			if idx < 1 || idx > groups {
				b.WriteByte(c) // not a group reference: JS keeps it literally
				continue
			}
			if s, e := m[2*idx], m[2*idx+1]; s >= 0 {
				b.WriteString(src[s:e])
			}
			i += width
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// PatchFileOrWarn is a targeted content patch against pinned scaffolder output. It warns
// instead of failing when the file or pattern is missing, so an upstream tweak does not
// hard-fail a run — which also means a missed patch can silently produce a broken repo:
// prefer patterns that tolerate plausible upstream variants.
func PatchFileOrWarn(a *AppCtx, relFile string, p Pattern, to, what string) (bool, error) {
	path := filepath.Join(a.AppDir, filepath.FromSlash(relFile))
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			a.Report.Warn(a.RelDir + "/" + relFile + " not found — skipped: " + what)
			return false, nil
		}
		return false, err
	}
	content := string(data)
	patched := p.Replace(content, to)
	if patched == content {
		a.Report.Warn("Pattern not found in " + a.RelDir + "/" + relFile + " — skipped: " + what)
		return false, nil
	}
	return true, fsx.WriteFileLF(path, patched)
}
