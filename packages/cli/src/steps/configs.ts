import { readdir } from 'node:fs/promises';
import { join } from 'node:path';

import { AGENT_FORMAT_SCRIPT, selectedAgentHooks } from '../agents';
import { BIN_NAME } from '../branding';
import { readJson, writeFileLf, writeJson } from '../fsx';
import { plannedSkills, SKILLS_LOCK_FILE, skillDirs } from '../skills';
import { selectedAdapters } from '../stacks/registry';
import type { Step } from './types';

const BASE_OXLINT_PLUGINS = ['import', 'typescript', 'unicorn'];

/**
 * Adapters declare `ignoreDependencies` against the pinned scaffolder's output. When a
 * newer scaffolder drops one of those packages the stale entry is harmless to knip's
 * exit code, but it surfaces as a configuration hint in every generated repo — so keep
 * only the entries the app actually depends on.
 */
async function pruneIgnoredDeps(
  root: string,
  dirName: string,
  workspace: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const ignored = workspace.ignoreDependencies;
  if (!Array.isArray(ignored)) return workspace;
  const pkg = await readJson<{
    dependencies?: Record<string, string>;
    devDependencies?: Record<string, string>;
  }>(join(root, 'apps', dirName, 'package.json'));
  const present = new Set([
    ...Object.keys(pkg.dependencies ?? {}),
    ...Object.keys(pkg.devDependencies ?? {}),
  ]);
  const kept = (ignored as unknown[]).filter(
    (dep): dep is string => typeof dep === 'string' && present.has(dep),
  );
  if (kept.length === ignored.length) return workspace;
  const { ignoreDependencies: _dropped, ...rest } = workspace;
  return kept.length > 0 ? { ...rest, ignoreDependencies: kept } : rest;
}

const SCRIPT_FILE_RE = /\.(?:[cm]?js|[cm]?ts|jsx|tsx)$/i;

/**
 * Whether a skill tree bundles any script. Most are pure Markdown, and knip reports an
 * `ignore` entry that matches nothing as a configuration hint in every run — so the
 * ignore is only written for directories that would otherwise surface unused files.
 */
async function containsScripts(dir: string): Promise<boolean> {
  const entries = await readdir(dir, { withFileTypes: true, recursive: true });
  return entries.some((e) => e.isFile() && SCRIPT_FILE_RE.test(e.name));
}

/**
 * The oxlint/oxfmt/knip configs and AGENTS.md. Split from `tooling` because they describe
 * what agent-skills installed, and that step runs in the background until here (see
 * pipeline.ts). `finalize` formats with these configs, so it runs after this.
 */
export const configs: Step = {
  id: 'configs',
  title: 'Writing oxc + knip configs and AGENTS.md',
  enabled: () => true,
  async run(rc, task) {
    const { cfg } = rc;
    const root = cfg.targetDir;
    const adapters = selectedAdapters(cfg);
    const agentHooks = selectedAgentHooks(cfg.agents);
    // What agent-skills actually installed (it has finished by now), joined back to the
    // plan for the maintainer/about columns the AGENTS.md table shows.
    const installed = new Set(rc.agentSkills?.installed.map((s) => s.name) ?? []);
    const skills = plannedSkills(cfg).filter((s) => installed.has(s.name));
    // Third-party SKILL.md trees are upstream content: formatting or linting them would
    // dirty the copies the lock file hashes, and knip would flag any bundled script as
    // an unused file. Keep every tool out of those directories.
    const skillIgnores = skills.length > 0 ? skillDirs(cfg.agents).map((d) => `${d}/`) : [];
    const knipSkillIgnores: string[] = [];
    for (const d of skillIgnores) {
      if (await containsScripts(join(root, d))) knipSkillIgnores.push(`${d}**`);
    }

    // Aggregate adapter fragments.
    const oxlintPlugins = new Set(BASE_OXLINT_PLUGINS);
    const oxlintRules: Record<string, unknown> = {};
    const oxlintOverrides: Array<Record<string, unknown>> = [];
    const agentsMdExtra: string[] = [];
    const knipWorkspaces: Record<string, unknown> = { '.': {} };
    for (const a of adapters) {
      for (const p of a.tooling.oxlintPlugins ?? []) oxlintPlugins.add(p);
      agentsMdExtra.push(...(a.tooling.agentsMd ?? []));
      Object.assign(oxlintRules, a.tooling.oxlintRules ?? {});
      oxlintOverrides.push(...(a.tooling.oxlintOverrides ?? []));
      knipWorkspaces[`apps/${a.dirName}`] = await pruneIgnoredDeps(
        root,
        a.dirName,
        a.tooling.knipWorkspace ?? {},
      );
    }

    // Lint / format / knip configs
    task.update('oxc + knip configs');
    await writeJson(join(root, '.oxlintrc.json'), {
      $schema: './node_modules/oxlint/configuration_schema.json',
      plugins: [...oxlintPlugins].toSorted(),
      categories: { correctness: 'error', suspicious: 'warn' },
      ...(Object.keys(oxlintRules).length > 0 ? { rules: oxlintRules } : {}),
      ...(oxlintOverrides.length > 0 ? { overrides: oxlintOverrides } : {}),
      env: { browser: true, node: true },
      ignorePatterns: [
        '**/dist',
        '**/node_modules',
        '**/.next',
        '**/.nuxt',
        '**/.output',
        '**/.expo',
        ...skillIgnores,
      ],
    });
    await writeJson(join(root, '.oxfmtrc.json'), {
      $schema: './node_modules/oxfmt/configuration_schema.json',
      printWidth: 100,
      singleQuote: true,
      // skills-lock.json is rewritten by `bunx skills update` in its own style.
      ...(skillIgnores.length > 0 ? { ignorePatterns: [...skillIgnores, SKILLS_LOCK_FILE] } : {}),
    });
    if (agentHooks.length > 0) {
      // The hook script is only ever spawned by agent configs, which knip cannot see.
      knipWorkspaces['.'] = { entry: [AGENT_FORMAT_SCRIPT] };
    }
    await writeJson(join(root, 'knip.json'), {
      $schema: 'https://unpkg.com/knip@6/schema.json',
      ...(knipSkillIgnores.length > 0 ? { ignore: knipSkillIgnores } : {}),
      workspaces: knipWorkspaces,
    });

    // Agent guide: lets coding agents work in the repo without re-deriving conventions.
    task.update('AGENTS.md');
    const agentsMd = [
      `# ${cfg.projectName} — agent guide`,
      '',
      `Bun monorepo generated by ${BIN_NAME}. Everything below is enforced by tooling.`,
      '',
      '## Layout',
      '',
      ...adapters.map(
        (a) =>
          `- \`apps/${a.dirName}\` — ${a.label}${a.devPort === null ? '' : ` (dev port ${String(a.devPort)})`}`,
      ),
      '',
      '## Commands (always from the repo root)',
      '',
      '```sh',
      'bun install            # bun is the ONLY package manager here',
      'bun run dev            # all dev servers; dev:<app> for one',
      'bun run build',
      'bun run check          # oxlint + oxfmt --check + typecheck + knip — must pass before pushing',
      'bun run lint:fix       # autofix lint',
      'bun run format         # oxfmt writes',
      '```',
      '',
      '## Conventions',
      '',
      '- Lint/format configs live at the ROOT ONLY (`.oxlintrc.json`, `.oxfmtrc.json`).',
      '  Never add per-app ESLint/Prettier/oxc configs.',
      '- `knip.json` governs unused-code detection; add intentional exceptions there.',
      '- `bunfig.toml` pins the hoisted linker — do not remove it (Turbopack/Metro need it).',
      ...(cfg.stacks.api
        ? ['- The API serves `GET /health` and reads `PORT` (default 3001).']
        : []),
      ...(cfg.docker
        ? [
            '- `compose.yaml` is the production stack; `compose.dev.yaml` (via `bun run docker:dev`)',
            '  is the dev stack. The dev stack has NO bind mounts — `up --watch` syncs source in,',
            '  so a plain `up` will not pick up edits.',
          ]
        : []),
      ...(cfg.git
        ? [
            '- Pre-commit runs lint-staged (oxlint --fix + oxfmt on staged files); pre-push runs `bun run check`.',
          ]
        : []),
      ...(agentHooks.length > 0
        ? [
            `- Your after-edit hook (${agentHooks.map((h) => h.hint).join('; ')}) already runs`,
            `  \`${AGENT_FORMAT_SCRIPT}\` on every file you touch — do not re-run oxfmt/oxlint by hand.`,
          ]
        : []),
      ...agentsMdExtra,
      ...(skills.length > 0
        ? [
            '',
            '## Skills',
            '',
            `Best-practice skills live under ${skillDirs(cfg.agents)
              .map((d) => `\`${d}/\``)
              .join(', ')} (\`<name>/SKILL.md\`).`,
            'Load the matching one BEFORE writing code for that framework: they encode conventions',
            'and pitfalls that are not visible from the scaffolded code.',
            '',
            '| Skill | Maintained by | Use it for |',
            '| --- | --- | --- |',
            ...skills.map((s) => `| \`${s.name}\` | ${s.by} | ${s.about} |`),
            '',
            `- Pinned in \`${SKILLS_LOCK_FILE}\`; refresh with \`bunx skills update\`, find more at https://skills.sh.`,
            '- Skill directories are excluded from oxlint/oxfmt/knip — never edit or format them by hand.',
          ]
        : []),
    ].join('\n');
    await writeFileLf(join(root, 'AGENTS.md'), agentsMd);
    await writeFileLf(join(root, 'CLAUDE.md'), '@AGENTS.md');
  },
};
