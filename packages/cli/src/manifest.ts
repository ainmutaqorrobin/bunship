import type { AgentId, ProjectConfig, SkillPackId, StackId } from './config/schema';

export interface ManifestApp {
  stack: StackId;
  kind: 'web' | 'mobile' | 'api';
  dir: string;
  pkgName: string;
  devPort: number | null;
  dockerfile: string | null;
}

export interface Manifest {
  ok: boolean;
  version: string;
  dryRun: boolean;
  projectName: string;
  root: string;
  apps: ManifestApp[];
  tooling: {
    linter: 'bun lint';
    formatter: 'bun fmt';
    knip: true;
    husky: boolean;
    bunLinker: 'isolated' | 'hoisted';
  };
  scripts: Record<string, string>;
  docker: { compose: string; composeDev: string; services: string[] } | null;
  cicd: { workflows: string[]; requiredSecrets: string[]; environments: string[] } | null;
  /** After-edit lint/format hooks written for coding agents; null = none requested. */
  agentHooks: { agents: AgentId[]; script: string; files: string[] } | null;
  /**
   * SKILL.md packs for those agents; null = none requested. A skill that could not be
   * fetched (repo gone, renamed upstream, offline) lands in `failed` instead of failing
   * the run — the rest of the repo is still complete and usable.
   */
  agentSkills: {
    packs: SkillPackId[];
    installed: Array<{ name: string; source: string }>;
    failed: Array<{ name: string; source: string; reason: string }>;
    /** Root-relative directories the copies were written to (one per agent family). */
    dirs: string[];
    lock: string;
  } | null;
  git: { initialized: boolean; committed: boolean };
  nextSteps: string[];
  /**
   * Wall-clock per pipeline step and per scaffolded app, so slowness can be attributed
   * (upstream scaffolder vs install vs our own work). agent-skills runs alongside other
   * steps, so the step times can add up to more than totalMs. Absent on --dry-run.
   */
  timings?: Timings;
  error?: { step: string; message: string; hint?: string; tail?: string[] };
}

export interface Timings {
  totalMs: number;
  steps: Array<{ id: string; ms: number }>;
  apps: Array<{ stack: StackId; ms: number }>;
}

export interface ManifestParts {
  apps: ManifestApp[];
  scripts: Record<string, string>;
  bunLinker: 'isolated' | 'hoisted';
  docker: Manifest['docker'];
  cicd: Manifest['cicd'];
  agentHooks: Manifest['agentHooks'];
  agentSkills: Manifest['agentSkills'];
  git: Manifest['git'];
  timings?: Timings;
}

export function buildManifest(
  cfg: ProjectConfig,
  version: string,
  parts: ManifestParts,
  ok: boolean,
  error?: Manifest['error'],
): Manifest {
  const nextSteps: string[] = [`cd ${cfg.targetDir}`];
  if (!cfg.install) nextSteps.push('bun install');
  nextSteps.push('bun run dev            # all dev servers (see dev:* for one app)');
  nextSteps.push('bun run check          # lint + format + typecheck + knip');
  if (cfg.docker) {
    nextSteps.push('bun run docker:dev     # every app in Docker, hot reload');
    nextSteps.push('bun run docker:prod    # local prod-parity run');
  }
  if (cfg.cicd) {
    nextSteps.push(
      'Push to GitHub and set the deploy secrets listed under `cicd.requiredSecrets` (see deploy/README.md)',
    );
  }
  return {
    ok,
    version,
    dryRun: cfg.dryRun,
    projectName: cfg.projectName,
    root: cfg.targetDir,
    apps: parts.apps,
    tooling: {
      linter: 'bun lint',
      formatter: 'bun fmt',
      knip: true,
      husky: cfg.git,
      bunLinker: parts.bunLinker,
    },
    scripts: parts.scripts,
    docker: parts.docker,
    cicd: parts.cicd,
    agentHooks: parts.agentHooks,
    agentSkills: parts.agentSkills,
    git: parts.git,
    nextSteps,
    ...(parts.timings ? { timings: parts.timings } : {}),
    ...(error ? { error } : {}),
  };
}
