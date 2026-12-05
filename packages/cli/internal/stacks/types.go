// Package stacks holds one adapter per framework. An adapter is mostly declarative: how
// to run the official scaffolder, which fixups its output needs, and fragments (lint
// rules, knip workspace, Docker spec, skills) that steps aggregate into root files.
//
// The invariant: adapters only ever write inside AppCtx.AppDir. Root-level files belong
// to steps. Adding a stack should mean one adapter file plus an entry in all.go; a step
// that special-cases a framework means the fragment contract is missing a field.
package stacks

import (
	"context"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
)

// Tooling is what an adapter contributes to root-level files (aggregated by steps).
type Tooling struct {
	OxlintPlugins []string
	// OxlintRules are merged into the generated .oxlintrc.json "rules" object.
	OxlintRules *jsonx.Object
	// OxlintOverrides are appended to the generated .oxlintrc.json "overrides" array.
	OxlintOverrides []*jsonx.Object
	// KnipWorkspace is merged into knip.json under workspaces["apps/<dir>"]. Every app
	// gets that entry; nil and an empty object both mean "plugins auto-detect" ({}).
	KnipWorkspace *jsonx.Object
	// HoistedLinker: Metro/Expo needs a flat node_modules; forces bunfig linker = "hoisted".
	HoistedLinker bool
	Gitignore     []string
	// FormatExtensions are extra file extensions oxfmt covers in lint-staged (e.g. "vue").
	FormatExtensions []string
	// AgentsMd lines are appended to the root AGENTS.md "Conventions" list.
	AgentsMd []string
}

// DockerDev says how this framework's dev server behaves inside the compose.dev.yaml
// container. A dev server bound to 127.0.0.1 is unreachable through a published port,
// and every framework spells "listen on all interfaces" differently.
type DockerDev struct {
	// Args are appended to `bun run dev`. Only safe for single-command dev scripts — bun
	// hands a compound script to the shell, which swallows trailing args (use Env there).
	Args []string
	Env  []KV
}

// DockerSpec describes the app's container.
type DockerSpec struct {
	// Template is a filename inside templates/docker/.
	Template      string
	ContainerPort int
	HostPort      int
	HealthPath    string
	Vars          map[string]string
	Dev           *DockerDev
}

// KV is one ordered key/value pair (scripts, env).
type KV struct{ Key, Value string }

// SkillRef is one installable skill: a directory with a SKILL.md in a public GitHub repo.
type SkillRef struct {
	// Source is owner/repo on GitHub, exactly as the skills CLI takes it.
	Source string
	// Name is the directory name (= SKILL.md name); must match upstream byte for byte.
	Name string
	// By is who maintains it — surfaced in AGENTS.md so a reader can judge trust.
	By string
	// About is one line for AGENTS.md: what it covers and when to load it.
	About string
}

// AppCtx is what an adapter may touch.
type AppCtx struct {
	Cfg config.Config
	// Root is the repo root (= Cfg.TargetDir). Adapters must never write outside AppDir.
	Root   string
	AppDir string
	// RelDir is the POSIX-style path relative to Root, e.g. "apps/web".
	RelDir  string
	PkgName string
	Verbose bool
	Report  report.Reporter
}

// Adapter is one framework.
type Adapter struct {
	ID config.StackID
	// Kind is "web", "mobile" or "api".
	Kind    string
	Label   string
	DirName string
	// DevPort is 0 when the app has no dev server port (manifest null).
	DevPort int
	// ScaffolderPin is the exact-pinned official scaffolder (e.g. "create-next-app@16");
	// empty means an internal template.
	ScaffolderPin string
	// MinNode is the minimum Node this framework's own CLI needs at dev/build time.
	// Framework binaries run under node via their bin shebang — NOT under bun — so bun's
	// version says nothing about whether `nuxt build` works. A plain floor rather than an
	// upstream semver range: floors only rise, so a stale value errs toward letting a
	// build through. Declaring one also marks the stack as needing a real node on PATH.
	MinNode string
	// Scaffold materializes AppDir by running the official scaffolder (or copying the
	// internal template).
	Scaffold func(ctx context.Context, a *AppCtx) error
	// PostProcess applies framework-specific fixups, AFTER the step-owned cleanup. Optional.
	PostProcess func(ctx context.Context, a *AppCtx) error
	// Scripts are ensured (added only if missing) in the app's package.json, in order.
	Scripts []KV
	Tooling Tooling
	// Skills are installed by agent-skills when the "stack" pack is selected. Prefer the
	// framework's own (or its author's) repo; say so in By when it is a community skill.
	Skills []SkillRef
	// Docker is nil when the app gets no container (e.g. Expo).
	Docker *DockerSpec
}
