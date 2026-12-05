import { exec } from '../exec';
import type { Step } from './types';

const INSTALL_TIMEOUT_MS = 15 * 60 * 1000;

/**
 * `git init` + `bun install`, split out of finalize so the install runs while agent-skills
 * is still cloning (see pipeline.ts). It needs only what the steps before it wrote: every
 * app's package.json, the root package.json and bunfig.toml (tooling), and .git.
 */
export const install: Step = {
  id: 'install',
  title: 'Installing dependencies (bun install)',
  enabled: (cfg) => cfg.install,
  async run(rc, task) {
    const { cfg } = rc;
    const cwd = cfg.targetDir;

    // Order matters: husky's `prepare` script (run by bun install) requires .git to exist.
    if (cfg.git) {
      task.update('git init');
      await exec('git', ['init', '-b', 'main'], { cwd });
      rc.git.initialized = true;
    }

    task.update('bun install (first install can take a minute)');
    await exec('bun', ['install'], { cwd, verbose: cfg.verbose, timeoutMs: INSTALL_TIMEOUT_MS });
  },
};
