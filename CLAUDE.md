# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`create-bunship` — a CLI that scaffolds Bun monorepos by driving each framework's **official
scaffolder** non-interactively (`create-next-app`, `nest new`, `create-vite`, …), then layering a
shared root toolchain on top. The core principle: **this repo does not maintain framework
boilerplate.** App code always comes from upstream, so generated output matches whatever the
framework ships today. Express is the sole exception (`scaffolderPin: null`, an internal template
under `templates/stacks/express`) because there is no official Express scaffolder — resist adding
more.

`packages/cli` is the only package; the root is a private workspace. The repo dogfoods the exact
toolchain it generates (`bun lint`/`bun fmt`/knip/husky), so the root `bun run check` and the generated
repo's `bun run check` are the same shape.

## Commands

```sh
bun install
bun run dev -- --help          # run the CLI from source (bun packages/cli/src/index.ts)
bun run check                  # lint + format:check + typecheck + knip — the gate
bun run build                  # tsdown bundle + selftest (writes packages/cli/dist/index.mjs)
bun test                       # unit + e2e
bun run bench                  # hyperfine: latest npm release vs this checkout (see below)
```

`bun test` requires a **prior `bun run build`**: the e2e smoke test spawns `node dist/index.mjs`
to exercise the real npx consumer path. Locally it skips when `dist` is missing (so a green
`bun test` with no build means the e2e never ran); with `CI` set it fails instead.

Single test file / single test:

```sh
bun test packages/cli/test/unit/manifest.test.ts
bun test -t "carries the agent-relevant facts"
```

Generating a scratch repo to inspect output (the fastest real-world check):

```sh
node packages/cli/dist/index.mjs /tmp/demo --web next --api nest --docker --cicd --json
SCAFFOLDER_CANARY=1 node packages/cli/dist/index.mjs /tmp/demo --web next --api nest --json
```

`bun run bench -- --variant name=<command> --variant name=npm:<spec> [--only a,b]` compares
builds with hyperfine against a warm cache and writes `packages/cli/bench/results/`. Use it
before claiming a speed change. A full scaffold is dominated by child processes, and the
noise between runs (±0.3–0.9 s) is bigger than most changes to this process's own code.

Releases are tag-driven and split in two. `bun run release` (also `release:minor`,
`release:major`, `release:dry`) enforces clean-tree/branch/gate preconditions, then bumps,
commits, tags and pushes — and stops there. Pushing the `v*` tag triggers
`.github/workflows/release.yml`, which re-runs the gate, checks the tag matches
`package.json`, and publishes to npm with `npm publish --provenance`. Auth is npm **trusted
publishing** (OIDC): there is no `NPM_TOKEN` secret, so a publish can only ever come from that
workflow on a `v*` tag. Never bump the version, tag, or publish by hand.

## Architecture

### Pipeline of steps over a shared context

`src/steps/pipeline.ts` runs ordered **stages**. A stage runs its steps in order, and its
optional `background` step runs alongside all of them:

```
preflight → scaffold-root
→ [ scaffold-apps → post-process → tooling → agent-hooks → docker → cicd → install ]
    with agent-skills in the background
→ configs → finalize
```

Almost all of a run's wall-clock is child processes (scaffolder downloads, skills git clones,
`bun install`), so overlapping independent ones is where the speed is. `agent-skills` (usually
the longest step) writes only `.agents/`, `.claude/` and `skills-lock.json`, which nothing in
its stage reads, so its clones overlap the scaffolders and `bun install`. `scaffold-apps` also
runs the selected scaffolders concurrently (each writes only its own `apps/<dir>`).
`--verbose` runs everything in order, because it streams child output to the terminal.

Each `Step` has `enabled(cfg)` and `run(rc, task)`. They mutate a single `RunContext`
(`src/context.ts`) which accumulates `apps`, `rootScripts`, `bunLinker`, `docker`, `cicd`, `git`
and per-step/per-app `timings`. At the end `buildManifest` turns that context into the JSON
manifest. **A step that produces a user-visible artifact must record it on `rc`**, or it won't
reach the manifest.

Order matters in non-obvious ways:

- `tooling` runs _after_ `post-process`, and writes only what `bun install` reads (root
  `package.json`, `bunfig.toml`) plus git hygiene and the README.
- `configs` writes the lint/format/knip configs and `AGENTS.md`. It reads each app's final
  `package.json` (that's how knip's `ignoreDependencies` get filtered against real deps), and
  it describes the skills that actually landed, so it waits for `agent-skills`.
- `install` runs `git init` before `bun install` because husky's `prepare` needs `.git`.
  `finalize` formats with the configs and makes the initial commit, so it runs last.
- A failing step calls `abortRun(rc, err)`: the first error is the one reported, every child
  is killed, and `agent-skills` starts no further clone (`rc.abort`). A foreground failure
  waits for the background step to stop before the cleanup removes the target dir.

### Stack adapters are declarative fragments, not imperative code

`src/stacks/types.ts` defines `StackAdapter`; `registry.ts` maps `StackId → adapter` and returns
them in web → mobile → api order. An adapter contributes:

- `scaffold(ctx)` — run the official scaffolder (or copy an internal template)
- `postProcess(ctx)` — framework-specific fixups, run _after_ step-owned `universalCleanup`
- `scripts` — merged into the app's package.json only if missing
- `tooling` — fragments (`lintRules`, `knipWorkspace`, `gitignore`, …) that the `tooling` step
  **aggregates across all selected adapters** into the root configs
- `docker` — `DockerSpec` (template, ports, health path, plus a `dev` fragment saying how that
  framework's dev server binds `0.0.0.0` inside a container)

**The adapter/step boundary is the important invariant: adapters only ever write inside
`ctx.appDir`. Root-level files belong to steps.** Adding a stack should mean adding one adapter
file plus a registry entry — if you find yourself editing a step to special-case a framework, the
fragment contract is probably missing a field. Add the field instead.

### Version pinning and the drift canary

Adapters pin their scaffolder (`scaffolderPin = 'create-next-app@16'`). `resolvePin()` in
`stacks/shared.ts` strips the pin when `SCAFFOLDER_CANARY=1`, which is how the nightly workflow
(`.github/workflows/nightly.yml`) runs the whole matrix against `@latest` to catch upstream drift
before users hit it. **A red canary job is the system working**, not a flake — it means an
upstream scaffolder changed its output and an adapter needs to adapt.

`patchFileOrWarn` deliberately warns instead of throwing when its pattern doesn't match. That
keeps a scaffolder tweak from hard-failing a run, but it also means **a missed patch can silently
produce a broken repo** (a real Nest 12 case: the import patch missed while the registration patch
landed, generating a reference to an unimported name). When adding a patch, prefer a regex that
tolerates plausible upstream variants, and verify the generated repo actually passes its own
`bun run check` — not just that the CLI exited 0.

### Node vs Bun is a real distinction here

The CLI itself needs Node ≥ 22.20 (`CLI_MIN_NODE` in `stacks/registry.ts`, mirrored in
`engines` by a unit test and pinned exactly in `ci.yml`). That is the skills CLI's floor, and
Node 20 is EOL. Framework CLIs (`next`, `nuxt`, `vite`, `nest`) execute under **node via their
bin shebang, not under bun**, so the node on PATH is what actually builds the generated repo.
Adapters declare `minNode` floors that can only raise the CLI's, and `preflight` fails fast
with the version it found. A _missing_ node is fatal only when a selected adapter declares
`minNode`: `bun run` aliases `node` to bun when none is on PATH, so Bun-only machines still work
for floorless stacks. An _old_ node is always fatal, because its presence switches that alias
off. Floors are plain minimums rather than upstream
semver ranges on purpose: this package ships **zero runtime dependencies** (tsdown bundles
everything via `deps.alwaysBundle`), so there's no semver library to lean on.

### Agent format-on-edit hooks

`src/agents.ts` is a registry of coding agents (`AgentId`) → the hook config file each one
reads, all pointing at one shared `scripts/agent-format.ts` (templated from
`templates/agent-hooks/`). The `agent-hooks` step writes them. `tooling` runs first because
it sets the format extension list the script mirrors (`rc.formatExtensions`), and `configs`
writes the knip `entry` for the script (nothing imports it, so knip would otherwise flag it as
an unused file and break the generated repo's own gate).

The script deliberately does **not** branch per agent. Every agent pipes a JSON description
of the edit on stdin in its own shape (`tool_input.file_path`, `file_path`,
`tool_info.file_path`, Copilot's `toolArgs` as a JSON _string_, Codex's apply_patch body);
it walks the whole payload for path-like keys and parses `*** Update File:` lines, so a new
agent is a registry entry, not a code change. Contract: run under bun, exit 0 always, write
nothing to stdout (several agents parse stdout as JSON). Adding an agent means verifying its
documented hook event and stdin shape first — Kiro and OpenCode were left out because
their docs could not be pinned down, not because they are unsupported in principle.

### Agent skills

`src/skills.ts` is the counterpart of `agents.ts` for [Agent Skills](https://agentskills.io):
each `StackAdapter` declares `skills: SkillRef[]` (source repo + exact upstream name), and
`EXTRA_SKILL_PACKS` holds the two stack-independent packs. The `agent-skills` step drives
Vercel's `skills` CLI (`SKILLS_CLI_PIN = 'skills@1'`, canary-stripped like scaffolders) once
per source repo with `--copy` — **`--copy` is load-bearing**: in default symlink mode the CLI
exits 0 on Windows without Developer Mode while writing nothing for Claude Code/Windsurf.
The step verifies every expected `<dir>/<name>/SKILL.md` exists afterwards because the CLI
also drops a renamed skill among valid ones with exit 0. Failures degrade to a warning plus
`agentSkills.failed` in the manifest, never a failed run.

Ordering: `agent-skills` runs in the background and finishes **before** `configs`, which
writes the `AGENTS.md` skills table and the lint/format/knip ignores from `rc.agentSkills`
(what landed, not the plan).
The knip `ignore` is only written for skill dirs that actually contain scripts, or knip
reports the entry as a stale hint in every run. Adapters can also append lines to
`AGENTS.md` via `tooling.agentsMd` — Next uses it to point at `node_modules/next/dist/docs/`
while `next.config.ts` sets `agentRules: false`, otherwise `next dev` (≥16.3) upserts its
own `AGENTS.md`/`CLAUDE.md` into `apps/web` and dirties the tree.

Interactive prompts (`prompts.ts`) support **Esc = back one question**: clack maps Esc and
Ctrl+C to the same cancel symbol, so the module records the last stdin `keypress` name to
tell them apart. `ask()` takes a thunk so the reset happens before the prompt exists.

### Output contract

`Reporter` has two implementations (`reporter/clack.ts` pretty, `reporter/json.ts` agent mode).
In `--json` mode **`outro` is the only thing ever written to stdout** — exactly one JSON manifest;
every progress message goes to stderr. Exit codes are part of the API: `0` ok, `1` pipeline
failure (`ScaffoldError`), `2` usage error (`UsageError`). Failure still emits a full manifest,
with an `error` block naming the step. Don't add `console.log` to the pipeline.

### Child processes

Everything goes through `exec()` in `src/exec.ts`: no shell, `bunx` rewritten to `bun x`, the
last 40 output lines kept for the failure manifest. On Unix each child leads its own process
group (`detached`), and a kill is `SIGKILL` to the whole group. The group kill is needed
because `bun x` runs the tool under a node grandchild. SIGKILL is needed because the skills
CLI ignores SIGTERM and SIGINT and finishes its clone. On Windows the kill is
`taskkill /T /F`. Because the children are detached, a terminal Ctrl+C no longer reaches them
directly. The SIGINT handler in `run.ts` aborts the run instead, kills every child, removes the
target dir if this run created it, and exits 130.

### Templates

`src/template.ts` resolves `templatesRoot` relative to `import.meta.url` so it works from both
`src/` and the published `dist/` — **never use `process.cwd()` for template lookup**. Files ending
`.tpl` get `{{var}}` substitution and lose the suffix on copy.

## Conventions

- **Write files with `writeFileLf`/`writeJson` from `fsx.ts`**, never raw `fs.writeFile`. Generated
  repos are LF-only with a trailing newline and no BOM (they also get `.gitattributes` with
  `* text=auto eol=lf`), which is what keeps `bun fmt --check` green on Windows.
- **Windows is a first-class target**, not an afterthought — CI builds and tests on
  `windows-latest`. `exec.ts` hunts for a real `bun.exe` because `spawn(shell:false)` can't run
  `.cmd` shims. Scaffolders misbehave differently there (create-vite mangles absolute paths, so it
  gets a relative dir plus `cwd`); those workarounds are load-bearing and commented as such.
- **Lint and format come from Bun itself** (`bun lint`, `bun fmt`, both with `--staged`), here and
  in generated repos. Don't add oxlint, oxfmt, ESLint, Prettier or lint-staged back. Lint rules
  live in `bunfig.toml` `[lint]`; format options live in `.prettierrc` rather than `[fmt]`,
  because Bun has no language server and that file is what the VS Code Prettier extension reads.
- The Bun version now decides formatter output, so generated CI and Docker images track one minor
  (`BUN_LINE` in `versions.ts`). Bump it together with `bun-version` in `.github/workflows/`, then
  run `bun run format`. `BUN_MIN` is the floor preflight enforces.
- `typecheck` deliberately stays on each framework's own `tsc`/`vue-tsc`: `bun check` follows
  TypeScript 7.1, while templates pin 5.x/6.x and still need that `typescript` to build.
- Generated-repo dependency versions live in `src/versions.ts`, not scattered across steps.
- The product name lives only in `src/branding.ts`.
- Comments in this codebase explain _why_ — upstream bug numbers, platform quirks, ordering
  constraints. Match that when touching adapter/step code; a comment that restates the code is
  noise, one that records why an upstream forced your hand is the point.

## Other agent configs

There's an OpenAI Codex config at `~/.codex/config.toml`. If you want its user-level items
(MCP servers, slash commands, subagents, skills, instructions) available in Claude Code, reply
`/import` to scan and list what's importable, then `/import --yes=<digest>` (the scan output names
the digest) to apply. If `/import` isn't available on this surface, run `claude import` from a
terminal instead.
