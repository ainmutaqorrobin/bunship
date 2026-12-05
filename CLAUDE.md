# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`create-bunship` is a CLI that scaffolds Bun monorepos. It drives each framework's **official
scaffolder** non-interactively (`create-next-app`, `nest new`, `create-vite`, …), then layers a
shared root toolchain on top. The core principle: **this repo does not maintain framework
boilerplate.** App code always comes from upstream, so generated output matches whatever the
framework ships today. Express is the one exception (`ScaffolderPin: ""`, an internal template
under `templates/stacks/express`) because there is no official Express scaffolder. Resist adding
more.

The CLI is a **Go binary** (module at `packages/cli`, `go.work` at the root) shipped through npm.
`packages/cli/bin/create-bunship.mjs` is a small node launcher that finds the platform package
`create-bunship-<os>-<arch>` and runs its binary. The repo dogfoods the exact toolchain it
generates (oxlint/oxfmt/knip/husky) for its TypeScript (launcher, scripts, e2e), plus
golangci-lint for the Go.

## Commands

```sh
bun install
bun run dev -- --help          # go run ./packages/cli/cmd/create-bunship
bun run check                  # oxlint + oxfmt --check + tsc + knip + golangci-lint — the gate
bun run build                  # host binary → packages/cli/dist/create-bunship, then --selftest
bun run go:test                # go test -race ./... (unit tests live next to the Go code)
bun test                       # e2e smoke through the npm launcher
bun run bench                  # hyperfine benchmark → packages/cli/bench/results/
```

The gate needs `go` and `golangci-lint` on PATH. `bun test` drives the **built** binary through
`bin/create-bunship.mjs` under node (the npx path), so build first. Locally a missing binary
skips the e2e; with `CI` set it fails, so a broken build cannot pass as green.

Single Go test: `cd packages/cli && go test ./internal/steps -run TestRunStages`.

Generating a scratch repo to inspect output (the fastest real-world check):

```sh
node packages/cli/bin/create-bunship.mjs /tmp/demo --web next --api nest --docker --cicd --json
SCAFFOLDER_CANARY=1 node packages/cli/bin/create-bunship.mjs /tmp/demo --web next --api nest --json
```

Releases are tag-driven and split in two. `bun run release` (also `release:minor`,
`release:major`, `release:dry`) enforces clean-tree/branch/gate preconditions, cross-compiles
every target as a check, then bumps, commits, tags and pushes, and stops there. Pushing the
`v*` tag triggers `.github/workflows/release.yml`. It re-runs the gate, runs
`scripts/build.ts --all --pin` (six platform packages under `packages/cli/npm/`, pinned into
`package.json` as exact `optionalDependencies` for that publish only), publishes the platform
packages first and then the launcher package, all with `npm publish --provenance`. Auth is npm
**trusted publishing** (OIDC): there is no `NPM_TOKEN` secret, so a publish can only ever come
from that workflow on a `v*` tag. Never bump the version, tag, or publish by hand.

The platform packages are not in the committed `package.json` on purpose: in the workspace,
`bun install` would fetch the previous release's binaries, and the launcher prefers
`dist/` over them anyway so a checkout always runs the binary under development.

## Architecture

All paths below are under `packages/cli/`.

### Stages of steps over a shared context

`internal/steps/pipeline.go` runs ordered **stages**. The steps in one stage run concurrently:

```
preflight → scaffold-root → [scaffold-apps ∥ agent-skills] → post-process → tooling → agent-hooks → docker → cicd → finalize
```

Almost all of a run's wall-clock goes to child processes (npm downloads, upstream scaffolders,
skills git clones, `bun install`), so overlapping independent ones is where the speed is. Inside
`scaffold-apps`, every adapter's scaffolder also runs concurrently: each writes only its own
`apps/<dir>`. A failure cancels the stage's context, which kills the siblings' process trees,
and the **first** error is the one reported. `--verbose` runs everything sequentially because
it streams child output to the terminal.

Each `Step` has `Enabled(cfg)` and `Run(ctx, rc, task)`. They fill a single `RunContext`
(`internal/steps/context.go`), and `app.Run` turns it into the manifest. **A step that produces a
user-visible artifact must record it on `rc`**, or it won't reach the manifest. Per-step and
per-app wall-clock is recorded too (`timings` in the manifest).

Ordering matters in non-obvious ways:

- `tooling` runs _after_ `post-process` so it can read each app's final `package.json` (that's how
  knip's `ignoreDependencies` get filtered against real deps).
- `agent-skills` may overlap `scaffold-apps` only because it reads nothing they produce. It
  must finish before `tooling`, which writes AGENTS.md and the ignores from what landed.
- `finalize` runs `git init` before `bun install` because husky's `prepare` needs `.git`.

### Stack adapters are declarative fragments, not imperative code

`internal/stacks/types.go` defines `Adapter`; `all.go` lists them, and `registry.go` returns the
selected ones in web → mobile → api order. An adapter contributes:

- `Scaffold(ctx, a)`: run the official scaffolder (or copy an internal template)
- `PostProcess(ctx, a)`: framework-specific fixups, run _after_ step-owned `UniversalCleanup`
- `Scripts`: merged into the app's package.json only if missing
- `Tooling`: fragments (`OxlintRules`, `KnipWorkspace`, `Gitignore`, …) that the `tooling` step
  **aggregates across all selected adapters** into the root configs
- `Docker`: a `DockerSpec` (template, ports, health path, plus a `Dev` fragment saying how that
  framework's dev server binds `0.0.0.0` inside a container)

**The adapter/step boundary is the important invariant: adapters only ever write inside
`a.AppDir`. Root-level files belong to steps.** It is also what makes concurrent scaffolding
safe. Adding a stack should mean adding one adapter file plus an `all.go` entry. If you find
yourself editing a step to special-case a framework, the fragment contract is probably missing
a field. Add the field instead.

### Version pinning and the drift canary

Adapters pin their scaffolder (`ScaffolderPin: "create-next-app@16"`). `stacks.ResolvePin`
strips the pin when `SCAFFOLDER_CANARY=1`, which is how the nightly workflow
(`.github/workflows/nightly.yml`) runs the whole matrix against `@latest` to catch upstream drift
before users hit it. **A red canary job is the system working**, not a flake: it means an
upstream scaffolder changed its output and an adapter needs to adapt.

`stacks.PatchFileOrWarn` deliberately warns instead of failing when its pattern doesn't match.
That keeps a scaffolder tweak from hard-failing a run, but it also means **a missed patch can
silently produce a broken repo** (a real Nest 12 case: the import patch missed while the
registration patch landed, generating a reference to an unimported name). Patterns use JS
`String.prototype.replace` semantics on purpose: `stacks.Literal` / `Re` replace the first
match, `ReAll` every match, and replacements use `$1`, which is not Go's `${1}`. When adding a
patch, prefer a regex that tolerates plausible upstream variants, and verify the generated repo
actually passes its own `bun run check`, not just that the CLI exited 0.

### Node vs Bun is a real distinction here

The binary itself needs neither, but nearly everything it drives runs on node. Framework CLIs
(`next`, `nuxt`, `vite`, `nest`) and the skills CLI execute under **node via their bin shebang,
not under bun**, so the node on PATH is what actually builds the generated repo. The npm
launcher also runs under node (or bun). `stacks.CLIMinNode` (22.20, the skills CLI's floor; a
unit test keeps it equal to `engines.node`) is the baseline. Adapters declare `MinNode` floors
that can only raise it, and `preflight` fails fast with the version it found. A _missing_ node
is fatal only when a selected adapter declares `MinNode`: `bun run` aliases `node` to bun when
none is on PATH, so Bun-only machines still work for floorless stacks. An _old_ node is always
fatal, because its presence switches that alias off. Floors are plain minimums rather than
upstream semver ranges because floors only rise.

### Child processes

Everything goes through `internal/proc.Run(ctx, …)`. It runs without a shell, rewrites
`bunx` to `bun x`, keeps the last 40 output lines for the failure manifest, and ties the child to
the context. Each child gets its own process group (`Setpgid`). Cancelling kills the **whole
group**, because `bun x` runs the scaffolder under a node grandchild that a plain kill would
orphan. On Windows it uses `taskkill /T /F` instead, and hunts for a real `bun.exe`, since
spawning without a shell can't run `.cmd` shims. Ctrl+C cancels the root context
(`signal.NotifyContext`): children die, the target dir is removed if this run created it, and
the exit code is 130.

### Agent format-on-edit hooks

`internal/agents` is a registry of coding agents (`AgentID`) → the hook config file each one
reads, all pointing at one shared `scripts/agent-format.ts` in the generated repo (templated from
`templates/agent-hooks/`). The `agent-hooks` step writes them. `tooling` runs first because it
owns two things the hooks depend on: the oxfmt extension list the script mirrors
(`rc.FormatExtensions`) and the knip `entry` for the script (nothing imports it, so knip would
otherwise flag it as an unused file and break the generated repo's own gate).

The script deliberately does **not** branch per agent. Every agent pipes a JSON description of
the edit on stdin in its own shape (`tool_input.file_path`, `file_path`, `tool_info.file_path`,
Copilot's `toolArgs` as a JSON _string_, Codex's apply_patch body). The script walks the whole
payload for path-like keys and parses `*** Update File:` lines, so a new agent is a registry
entry, not a code change. Contract: run under bun, exit 0 always, write nothing to stdout
(several agents parse stdout as JSON). Adding an agent means verifying its documented hook event
and stdin shape first. Kiro and OpenCode were left out because their docs could not be pinned
down, not because they are unsupported in principle.

### Agent skills

`internal/skills` is the counterpart of `agents` for [Agent Skills](https://agentskills.io).
Each adapter declares `Skills []SkillRef` (source repo + exact upstream name), and `ExtraPacks`
holds the two stack-independent packs. The `agent-skills` step drives Vercel's `skills` CLI
(`skills.CLIPin = "skills@1"`, canary-stripped like scaffolders) once per source repo with
`--copy`. **`--copy` is load-bearing**: in default symlink mode the CLI exits 0 on Windows
without Developer Mode while writing nothing for Claude Code/Windsurf. Sources stay sequential
within the step because each call read-modify-writes `skills-lock.json`. The step verifies every
expected `<dir>/<name>/SKILL.md` exists afterwards, because the CLI also drops a renamed skill
among valid ones with exit 0. Failures degrade to a warning plus `agentSkills.failed` in the
manifest, never a failed run.

`tooling` writes the `AGENTS.md` skills table and the oxfmt/oxlint/knip ignores from
`rc.AgentSkills` (what landed, not the plan). The knip `ignore` is only written for skill dirs
that actually contain scripts, or knip reports the entry as a stale hint in every run. Adapters
can also append lines to `AGENTS.md` via `Tooling.AgentsMd`. Next uses it to point at
`node_modules/next/dist/docs/` while `next.config.ts` sets `agentRules: false`; otherwise
`next dev` (≥16.3) upserts its own `AGENTS.md`/`CLAUDE.md` into `apps/web` and dirties the tree.

### Interactive prompts

`internal/prompts` supports **Esc = back one question, Ctrl+C = quit (exit 0, nothing
written)**. `flow.go` is the question flow as a state machine with no terminal I/O: prefilled
questions are skipped (also when stepping back), and earlier answers seed the prompt. It is
unit-tested directly. `tty.go` renders each question as a small bubbletea program in the style of
@clack/prompts (shared glyphs and boxes in `internal/clack`). huh was rejected because it maps
Esc and Ctrl+C to the same abort.

### Output contract

`report.Reporter` has two implementations: `pretty.go` (clack-style, animated only on a TTY)
and `json.go` (agent mode). Both must be safe for concurrent use, since steps in one stage report
from separate goroutines. In `--json` mode **`Outro` is the only thing ever written to stdout**:
exactly one JSON manifest. Every progress message goes to stderr. Exit codes are part of the
API: `0` ok, `1` pipeline failure (`errs.ScaffoldError`), `2` usage error (`errs.UsageError`,
including flag-parse errors), `130` interrupted. Failure still emits a full manifest, with an
`error` block naming the step. Never write to `os.Stdout` from the pipeline.

### Templates

`templates/` is embedded into the binary (`templates.go`, `//go:embed all:templates`; `all:` is
needed or dotfiles are silently dropped) and read through `internal/tmpl`, so the binary has no
files beside it to find. Files ending `.tpl` get `{{var}}` substitution and lose the suffix on
copy.

## Conventions

- **Write files with `fsx.WriteFileLF` / `fsx.WriteJSON`**, never `os.WriteFile`. Generated repos
  are LF-only with a trailing newline and no BOM (they also get `.gitattributes` with
  `* text=auto eol=lf`), which is what keeps `oxfmt --check` green on Windows.
- **JSON goes through `internal/jsonx`**, never `encoding/json` or Go maps. `jsonx.Object` keeps
  insertion order and `Stringify` is byte-identical to `JSON.stringify(v, null, 2)` (no HTML
  escaping, JS number formatting). Generated configs and the manifest are diffed and
  format-checked, so key order and escaping are user-visible.
- **Windows is a first-class target**, not an afterthought. CI builds and tests on
  `windows-latest`. Scaffolders misbehave differently there (create-vite mangles absolute paths,
  so it gets a relative dir plus `Dir`); those workarounds are load-bearing and commented as such.
- `oxfmt` is **exact-pinned** (not `^`) in both this repo and `internal/versions` for generated
  repos: it's beta, and formatting churn between versions would break `format:check` on
  untouched repos. Bump with `bun update oxfmt && bun run format`.
- Generated-repo dependency versions live in `internal/versions`, not scattered across steps.
- The product name lives only in `internal/branding`.
- Go style follows the skills in `.claude/skills/` (go-error-handling, go-concurrency,
  go-testing, golang-cli, …): wrap errors with `%w`, return errors and let `main` pick the
  exit code, and pass `context.Context` into anything that spawns a process.
- Comments in this codebase explain _why_: upstream bug numbers, platform quirks, ordering
  constraints. Match that when touching adapter/step code. A comment that restates the code is
  noise; one that records why an upstream forced your hand is the point.

## Other agent configs

There's an OpenAI Codex config at `~/.codex/config.toml`. If you want its user-level items
(MCP servers, slash commands, subagents, skills, instructions) available in Claude Code, reply
`/import` to scan and list what's importable, then `/import --yes=<digest>` (the scan output names
the digest) to apply. If `/import` isn't available on this surface, run `claude import` from a
terminal instead.
