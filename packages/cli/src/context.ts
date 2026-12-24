import { join } from 'node:path';

import type { ProjectConfig } from './config/schema';
import { killActiveChildren } from './exec';
import type { Manifest, ManifestApp, Timings } from './manifest';
import type { Reporter } from './reporter/types';
import type { AppCtx, StackAdapter } from './stacks/types';

export interface RunContext {
  cfg: ProjectConfig;
  report: Reporter;
  version: string;
  /** Whether the pipeline created targetDir (drives the on-error cleanup policy). */
  createdTargetDir: boolean;
  apps: ManifestApp[];
  rootScripts: Record<string, string>;
  bunLinker: 'isolated' | 'hoisted';
  /** Non-script extensions `bun fmt` formats in this repo (set by tooling; agent-hooks mirrors it). */
  formatExtensions: string[];
  docker: Manifest['docker'];
  cicd: Manifest['cicd'];
  agentHooks: Manifest['agentHooks'];
  agentSkills: Manifest['agentSkills'];
  git: { initialized: boolean; committed: boolean };
  /** Filled by the pipeline (steps) and scaffold-apps (apps); totalMs is set by run(). */
  timings: Timings;
  /** Aborted (via abortRun) once the run is failing or interrupted. Its reason is the first error. */
  abort: AbortController;
}

export function createRunContext(
  cfg: ProjectConfig,
  report: Reporter,
  version: string,
): RunContext {
  return {
    cfg,
    report,
    version,
    createdTargetDir: false,
    apps: [],
    rootScripts: {},
    bunLinker: 'isolated',
    formatExtensions: [],
    docker: null,
    cicd: null,
    agentHooks: null,
    agentSkills: null,
    git: { initialized: false, committed: false },
    timings: { totalMs: 0, steps: [], apps: [] },
    abort: new AbortController(),
  };
}

/**
 * Fail the run fast: kill every running child, and mark the run aborted so a step that is
 * still going (agent-skills runs alongside other steps and loops over sources) starts
 * nothing new. Only the first reason is kept: the siblings killed after it fail too, and
 * their errors must not be the one reported.
 */
export function abortRun(rc: RunContext, reason: unknown): void {
  if (!rc.abort.signal.aborted) rc.abort.abort(reason);
  killActiveChildren();
}

export function makeAppCtx(rc: RunContext, adapter: StackAdapter): AppCtx {
  return {
    cfg: rc.cfg,
    root: rc.cfg.targetDir,
    appDir: join(rc.cfg.targetDir, 'apps', adapter.dirName),
    relDir: `apps/${adapter.dirName}`,
    pkgName: `@${rc.cfg.projectName}/${adapter.dirName}`,
    verbose: rc.cfg.verbose,
    report: rc.report,
  };
}
