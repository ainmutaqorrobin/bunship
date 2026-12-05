import { join } from 'node:path';

import { AGENT_FORMAT_SCRIPT, selectedAgentHooks } from '../agents';
import { BIN_NAME } from '../branding';
import { writeFileLf, writeJson } from '../fsx';
import { selectedAdapters } from '../stacks/registry';
import { BUN_ENGINES, GENERATED_DEV_DEPS, GENERATED_GIT_DEV_DEPS } from '../versions';
import type { Step } from './types';

const BASE_GITIGNORE = [
  'node_modules/',
  'dist/',
  'coverage/',
  '*.log',
  '.env',
  '.env.*',
  '!.env.example',
  '.DS_Store',
];

const BASE_FORMAT_EXTENSIONS = ['json', 'jsonc', 'md', 'yml', 'yaml', 'css'];

/**
 * The root workspace: everything `bun install` reads (package.json, bunfig.toml) plus git
 * hygiene, editor setup and the README. The lint/format/knip configs and AGENTS.md come
 * later, from `configs`, because they describe which agent skills landed, and the skills
 * install is still running while this step and `install` run.
 */
export const tooling: Step = {
  id: 'tooling',
  title: 'Wiring root workspace (bun, husky, README)',
  enabled: () => true,
  async run(rc, task) {
    const { cfg } = rc;
    const root = cfg.targetDir;
    const adapters = selectedAdapters(cfg);
    const agentHooks = selectedAgentHooks(cfg.agents);

    // Aggregate adapter fragments.
    const formatExtensions = new Set(BASE_FORMAT_EXTENSIONS);
    const gitignoreExtra: string[] = [];
    let hoisted = false;
    for (const a of adapters) {
      for (const e of a.tooling.formatExtensions ?? []) formatExtensions.add(e);
      for (const g of a.tooling.gitignore ?? []) gitignoreExtra.push(g);
      if (a.tooling.hoistedLinker) hoisted = true;
    }
    // v1: always hoist. Bun >=1.3.2 defaults new workspaces to the isolated linker, but
    // framework toolchains still assume a flat node_modules (verified: Turbopack builds
    // fail under isolated on Windows; Metro requires flat). Revisit per-stack later.
    hoisted = true;
    rc.bunLinker = hoisted ? 'hoisted' : 'isolated';
    rc.formatExtensions = [...formatExtensions].toSorted();
    for (const h of agentHooks) gitignoreExtra.push(...(h.gitignore ?? []));

    // Root package.json
    task.update('package.json');
    const scripts: Record<string, string> = { dev: "bun --filter '*' dev" };
    for (const a of adapters) {
      scripts[`dev:${a.dirName}`] = `bun --filter '@${cfg.projectName}/${a.dirName}' dev`;
    }
    Object.assign(scripts, {
      build: "bun --filter '*' build",
      typecheck: "bun --filter '*' typecheck",
      lint: 'oxlint',
      'lint:fix': 'oxlint --fix',
      format: 'oxfmt',
      'format:check': 'oxfmt --check',
      knip: 'knip',
      check: 'bun run lint && bun run format:check && bun run typecheck && bun run knip',
    });
    if (cfg.docker) {
      scripts['docker:dev'] = 'docker compose -f compose.dev.yaml up --watch';
      scripts['docker:prod'] = 'docker compose up --build';
    }
    if (cfg.git) scripts.prepare = 'husky';
    rc.rootScripts = scripts;

    const devDependencies = Object.fromEntries(
      Object.entries({
        ...GENERATED_DEV_DEPS,
        ...(cfg.git ? GENERATED_GIT_DEV_DEPS : {}),
      }).toSorted(([a], [b]) => a.localeCompare(b)),
    );

    const fmtGlob = `**/*.{${[...formatExtensions].toSorted().join(',')}}`;
    await writeJson(join(root, 'package.json'), {
      name: cfg.projectName,
      private: true,
      type: 'module',
      workspaces: ['apps/*'],
      engines: { bun: BUN_ENGINES },
      scripts,
      devDependencies,
      ...(cfg.git
        ? {
            'lint-staged': {
              '**/*.{ts,tsx,js,jsx,mjs,cjs}': ['oxlint --fix', 'oxfmt'],
              [fmtGlob]: ['oxfmt'],
            },
          }
        : {}),
    });

    if (hoisted) {
      await writeFileLf(
        join(root, 'bunfig.toml'),
        [
          '[install]',
          '# Framework toolchains (Turbopack, Metro) still assume a flat node_modules,',
          "# so we opt out of Bun's isolated-linker default for new workspaces.",
          'linker = "hoisted"',
        ].join('\n'),
      );
    }

    // Git hygiene + hooks + editor setup
    task.update('git hygiene and hooks');
    await writeFileLf(join(root, '.gitignore'), [...BASE_GITIGNORE, ...gitignoreExtra].join('\n'));
    await writeFileLf(join(root, '.gitattributes'), '* text=auto eol=lf');
    if (cfg.git) {
      await writeFileLf(join(root, '.husky', 'pre-commit'), 'bunx lint-staged');
      await writeFileLf(join(root, '.husky', 'pre-push'), 'bun run check');
    }
    await writeJson(join(root, '.vscode', 'extensions.json'), {
      recommendations: ['oxc.oxc-vscode'],
    });
    await writeJson(join(root, '.vscode', 'settings.json'), {
      'editor.defaultFormatter': 'oxc.oxc-vscode',
      'editor.formatOnSave': true,
    });

    // README
    task.update('README');
    const appRows = adapters.map(
      (a) =>
        `| \`apps/${a.dirName}\` | ${a.label} | ${a.devPort === null ? '—' : `http://localhost:${String(a.devPort)}`} |`,
    );
    const readme = [
      `# ${cfg.projectName}`,
      '',
      `Bun monorepo scaffolded with ${BIN_NAME}.`,
      '',
      '## Apps',
      '',
      '| App | Stack | Dev URL |',
      '| --- | --- | --- |',
      ...appRows,
      '',
      '## Commands',
      '',
      '```sh',
      'bun install',
      'bun run dev            # all dev servers in parallel (bun --filter)',
      ...adapters.map((a) => `bun run dev:${a.dirName}     # only ${a.label}`),
      'bun run build          # build all apps',
      'bun run check          # oxlint + oxfmt + typecheck + knip',
      'bun run lint:fix       # autofix lint findings',
      'bun run format         # format the whole repo (oxfmt)',
      ...(cfg.docker
        ? [
            'bun run docker:dev     # every app in Docker, hot reload',
            'bun run docker:prod    # local prod-parity run',
          ]
        : []),
      '```',
      ...(cfg.docker
        ? [
            '',
            '## Docker',
            '',
            '| File | Purpose |',
            '| --- | --- |',
            '| `compose.yaml` | production images, the same ones CI deploys |',
            '| `compose.dev.yaml` | dev servers for every app, hot reload |',
            '',
            "`docker:dev` runs `docker compose ... up --watch`. Don't drop `--watch`.",
            'Compose syncs your edits into the containers and rebuilds an image when a',
            '`package.json` or `bun.lock` changes. Plain `up` boots the same stack with the',
            'source frozen at build time.',
          ]
        : []),
      ...(agentHooks.length > 0
        ? [
            '',
            '## AI agent hooks',
            '',
            `Every edit made by ${agentHooks.map((h) => h.label).join(', ')} is run through`,
            `\`oxlint --fix\` + \`oxfmt\` automatically (\`${AGENT_FORMAT_SCRIPT}\`, same rules as`,
            'lint-staged), so agent output is already clean before you review it.',
            '',
            '| Agent | Hook |',
            '| --- | --- |',
            ...agentHooks.map((h) => `| ${h.label} | \`${h.files[0]!.path}\` |`),
          ]
        : []),
      '',
      '## Toolchain',
      '',
      '- **Bun workspaces**: package management + task running (`bun --filter`)',
      '- **oxlint / oxfmt**: linting and formatting (VS Code: `oxc.oxc-vscode`)',
      '  - `oxfmt` is pinned exactly while in beta. Bump with `bun update oxfmt && bun run format`',
      '- **knip**: unused files, exports and dependencies',
      ...(cfg.git
        ? ['- **husky + lint-staged**: pre-commit format/lint, pre-push `bun run check`']
        : []),
    ].join('\n');
    await writeFileLf(join(root, 'README.md'), readme);
  },
};
