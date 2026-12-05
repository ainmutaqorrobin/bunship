# bunship

A CLI that scaffolds production-ready **Bun monorepos** by orchestrating each framework's
**official scaffolder** non-interactively, then layering an opinionated root toolchain on
top:

- **Bun**: package manager + workspaces (`bun --filter '*' dev`)
- **oxc**: `oxlint` (linting) + `oxfmt` (formatting)
- **knip**: unused files, exports, and dependencies
- **husky + lint-staged**: pre-commit format/lint, pre-push full check
- optional **Docker**: prod-parity `compose.yaml` plus a hot-reload dev stack (`bun run docker:dev`)
- optional **GitHub Actions CI/CD**: VPS deploy (image → registry → SSH → compose → Nginx/TLS)
- optional **AI-agent hooks**: every file Claude Code / Cursor / Copilot / Codex / Gemini / Windsurf edits is oxlint-fixed + oxfmt'd on the spot
- optional **agent skills**: official/author-maintained `SKILL.md` playbooks for each selected framework (Vercel, Expo, Hono, Fastify, …) installed where those agents read them, wired into `AGENTS.md`

Because apps come from official scaffolders, generated code always matches upstream, and AI
coding agents can bootstrap projects without burning tokens on boilerplate (`--json` agent mode).

Scaffold it, ship it: `bun create bunship`, then push.

## Supported frameworks

| Slot   | Options                           | Scaffolded with                                                        |
| ------ | --------------------------------- | ---------------------------------------------------------------------- |
| Web    | Next.js · React + Vite · Nuxt     | `create-next-app` · `create-vite` · `create-nuxt`                      |
| Mobile | Expo                              | `create-expo-app`                                                      |
| API    | NestJS · Express · Hono · Fastify | `nest new` · built-in TS template · `create-hono` · `fastify generate` |

Every slot is optional. Each app is patched into the workspace (package name, ports,
`/health` endpoint on APIs) and normalized with oxfmt, so `bun run check` and
`bun run build` pass from the first commit.

## What a run produces

```
my-startup/
├── apps/{web,mobile,api}    official scaffolder output, workspace-wired
├── package.json             bun workspaces · dev / dev:<app> / build / check scripts
├── .oxlintrc.json · .oxfmtrc.json · knip.json
├── .husky/ · .vscode/ · AGENTS.md · CLAUDE.md · .env.example
├── scripts/agent-format.ts + .claude/settings.json …  (--agents)
├── .agents/skills/ · .claude/skills/ · skills-lock.json  (--skills)
├── compose.yaml · compose.dev.yaml · Dockerfiles      (--docker)
├── .github/workflows/{ci,deploy}.yml                  (--cicd)
└── deploy/                  VPS bundle: compose, nginx + TLS, bootstrap guide
```

Finishes with `git init` → `bun install` → oxfmt pass → first commit. Full flag reference
and details: [packages/cli/README.md](packages/cli/README.md).

With `--docker` you get two stacks: `bun run docker:prod` (the images CI deploys) and
`bun run docker:dev`, which runs every app's dev server in a container. Hot reload goes
through Compose Watch rather than bind mounts, so edits land on Windows and macOS hosts too.

## Performance

After 1.0.0 the CLI was rewritten from TypeScript (bundled, run on Node) to Go. Independent child
processes also run concurrently now: the official scaffolders run in parallel with each other,
and the agent-skills install runs in parallel with them. Measured with
`bun run bench` on an Apple M3 with a warm bun/npm cache (median of 5–30 runs,
[raw results](packages/cli/bench/results/)):

| Scenario                                                   | v1.0.0 (TS) |        Go binary | Go via npm launcher |
| ---------------------------------------------------------- | ----------: | ---------------: | ------------------: |
| Start-up (`--version`)                                     |       34 ms |   **2 ms** (15×) |        29 ms (1.2×) |
| Express only, no install/git (the CLI's own work)          |       64 ms | **23 ms** (2.8×) |        50 ms (1.3×) |
| Express + Docker + CI/CD + hooks, with git + `bun install` |      937 ms |  1.08 s (0.86×)¹ |      870 ms (1.08×) |
| `--yes` (Next.js + NestJS + Docker + CI/CD + skills)       |      5.39 s |   5.22 s (1.03×) |      5.28 s (1.02×) |
| Next.js + NestJS, 2 agents, 3 skill packs                  |      7.63 s |   7.15 s (1.07×) |      7.26 s (1.05×) |

¹ Noise from `bun install`: the Go runs ranged from 0.80 s to 1.70 s, and the fastest of them
was the fastest run of any variant.

Peak memory at start-up drops from 52 MiB to 7 MiB.

What the numbers say:

- **The CLI's own work is 2.8–15× faster**, but that work was never the bottleneck. A full
  scaffold spends its time in tools the CLI drives. The manifest's `timings` field shows it
  per step. For the `--yes` run, skills git clones take about 3.7 s, `bun install` about
  1.4 s, and the scaffolders about 0.3 s once cached. Templates and configs take a few
  milliseconds; most of the rest is preflight's tool version checks (about 30 ms).
- **End-to-end, a scaffold is about 2–7% faster**, which is within one standard deviation
  on network-bound runs (±0.2–0.7 s). An earlier full run measured 5–15%, and v1.0.0's own
  `--yes` median moved by 0.4 s between the two runs, more than any variant differed from it.
  The TypeScript build with the same parallelism landed in the same range (5.29 s on `--yes`).
  Expect the parallel scaffolders to matter more on a cold cache, when each one is a real npm
  download.
- **Through `npx` / `bunx` the launcher still starts Node**, so start-up is 29 ms rather than
  2 ms. Run the platform binary directly to get the native start-up.
- Only macOS was measured. Windows, where the nightly CI scaffold takes about 2 minutes, is
  the platform with the most process-start overhead to win back, but it is not measured here.

Reproduce or compare against another build:

```sh
bun run build
bun run bench -- --variant v1.0.0=npm:create-bunship@1.0.0 \
  --variant go=packages/cli/dist/create-bunship \
  --variant go-npm='node packages/cli/bin/create-bunship.mjs'
```

## Repo layout

| Path                     | What                                                         |
| ------------------------ | ------------------------------------------------------------ |
| `packages/cli/cmd`       | The Go entrypoint (`create-bunship`)                         |
| `packages/cli/internal`  | Pipeline steps, stack adapters, prompts, reporters, manifest |
| `packages/cli/templates` | Files the CLI writes, embedded into the binary               |
| `packages/cli/bin`       | The npm launcher that picks the platform binary              |
| `packages/cli/scripts`   | Build (host + cross-compile), release, benchmark             |

The CLI is a Go binary published to npm as `create-bunship` (a small launcher) plus one
package per platform, `create-bunship-<os>-<arch>`, the way esbuild and oxlint ship. This repo
dogfoods the exact root toolchain the CLI generates. The product name lives in one place:
`packages/cli/internal/branding`.

## Development

Needs Bun ≥ 1.3, Go (version in `packages/cli/go.mod`), and golangci-lint for the gate.

```sh
bun install
bun run dev -- --help        # run the CLI from source (go run)
bun run check                # oxlint + oxfmt + tsc + knip + golangci-lint
bun run build                # host binary → packages/cli/dist + selftest
bun run go:test              # Go unit tests, race detector on
bun test                     # e2e smoke through the npm launcher (needs a prior build)
bun run bench                # benchmark against other builds (needs hyperfine)
```
