# bunship

A CLI that scaffolds production-ready **Bun monorepos** by orchestrating each framework's
**official scaffolder** non-interactively, then layering an opinionated root toolchain on
top:

- **Bun**: package manager + workspaces (`bun --filter '*' dev`)
- **`bun lint` + `bun fmt`**: Bun's built-in linter and formatter, so there is no ESLint, Prettier or oxc package to install
- **knip**: unused files, exports, and dependencies
- **husky**: pre-commit lint/format on staged files (`--staged`), pre-push full check
- optional **Docker**: prod-parity `compose.yaml` plus a hot-reload dev stack (`bun run docker:dev`)
- optional **GitHub Actions CI/CD**: VPS deploy (image → registry → SSH → compose → Nginx/TLS)
- optional **AI-agent hooks**: every file Claude Code / Cursor / Copilot / Codex / Gemini / Windsurf edits is lint-fixed + formatted on the spot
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
`/health` endpoint on APIs) and normalized with `bun fmt`, so `bun run check` and
`bun run build` pass from the first commit.

## What a run produces

```
my-startup/
├── apps/{web,mobile,api}    official scaffolder output, workspace-wired
├── package.json             bun workspaces · dev / dev:<app> / build / check scripts
├── bunfig.toml · .prettierrc · knip.json
├── .husky/ · .vscode/ · AGENTS.md · CLAUDE.md · .env.example
├── scripts/agent-format.ts + .claude/settings.json …  (--agents)
├── .agents/skills/ · .claude/skills/ · skills-lock.json  (--skills)
├── compose.yaml · compose.dev.yaml · Dockerfiles      (--docker)
├── .github/workflows/{ci,deploy}.yml                  (--cicd)
└── deploy/                  VPS bundle: compose, nginx + TLS, bootstrap guide
```

Finishes with `git init` → `bun install` → `bun fmt` pass → first commit. Full flag reference
and details: [packages/cli/README.md](packages/cli/README.md).

With `--docker` you get two stacks: `bun run docker:prod` (the images CI deploys) and
`bun run docker:dev`, which runs every app's dev server in a container. Hot reload goes
through Compose Watch rather than bind mounts, so edits land on Windows and macOS hosts too.

## Performance

A run spends almost all of its time in the tools it drives: the official scaffolders, the skills
CLI's git clones and `bun install`. The CLI's own work takes a few milliseconds. So the CLI runs
independent tools at the same time. The selected scaffolders run in parallel, and the skills
install, usually the longest step, runs alongside the scaffolders and `bun install`.

Measured with `bun run bench` on an Apple M3 with a warm bun/npm cache, median of 10 runs
([raw results](packages/cli/bench/results/)):

| Scenario                                                          | v1.0.0 |                Now |
| ----------------------------------------------------------------- | -----: | -----------------: |
| `--yes` (Next.js + NestJS + Docker + CI/CD + stack skills)        | 5.83 s | **4.72 s** (1.24×) |
| Next.js + NestJS, 2 agents, 3 skill packs                         | 7.97 s | **6.78 s** (1.18×) |
| Express + Docker + CI/CD + hooks, no skills (git + `bun install`) | 925 ms | 984 ms (no change) |
| Start-up (`--version`)                                            |  31 ms |              32 ms |

- The gain comes from overlapping the skills install with the rest. Without skills there is
  nothing to overlap, and the Express row is within noise (±0.3 s).
- With a cold cache (a first `npx` run), the scaffolders and `bun install` download for real, so
  more time overlaps. That case is not measured here.
- A Go rewrite was measured as well. Start-up fell from 31 ms to 2 ms, but full scaffolds did not
  change beyond noise, so it was not adopted.

Reproduce (needs [hyperfine](https://github.com/sharkdp/hyperfine)):

```sh
bun run build
bun run bench -- --variant v1.0.0=npm:create-bunship@1.0.0 \
  --variant dev='node packages/cli/dist/index.mjs'
```

## Repo layout

| Path           | What                                                                              |
| -------------- | --------------------------------------------------------------------------------- |
| `packages/cli` | The published `create-bunship` package (CLI, stack adapters, pipeline, templates) |

This repo dogfoods the exact root toolchain the CLI generates. The product name lives in
one place: `packages/cli/src/branding.ts`.

## Development

```sh
bun install
bun run dev -- --help        # run the CLI from source
bun run check                # lint + format:check + typecheck + knip
bun run build                # bundle with tsdown + selftest
bun test                     # unit tests + smoke e2e (needs a prior build)
bun run bench                # hyperfine: latest npm release vs this checkout
```
