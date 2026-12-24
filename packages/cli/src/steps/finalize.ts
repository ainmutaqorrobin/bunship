import { BIN_NAME } from '../branding';
import { exec } from '../exec';
import type { Step } from './types';

export const finalize: Step = {
  id: 'finalize',
  title: 'Finalizing (format, first commit)',
  enabled: () => true,
  async run(rc, task) {
    const { cfg } = rc;
    const cwd = cfg.targetDir;

    // With --no-install the install step (which owns `git init`) did not run.
    if (cfg.git && !rc.git.initialized) {
      task.update('git init');
      await exec('git', ['init', '-b', 'main'], { cwd });
      rc.git.initialized = true;
    }

    if (cfg.install) {
      // Scaffolders ship their own formatting style; normalize once so the repo
      // passes `bun run check` from its very first commit.
      task.update('formatting (bun fmt)');
      try {
        await exec('bun', ['run', 'format'], { cwd });
      } catch {
        rc.report.warn('bun fmt failed — run `bun run format` manually.');
      }
    } else {
      rc.report.warn('--no-install: run `bun install && bun run format` before the first commit.');
    }

    if (cfg.git) {
      task.update('initial commit');
      await exec('git', ['add', '-A'], { cwd });
      try {
        // --no-verify: the initial commit must be verbatim scaffolder output; hooks
        // guard the user's own commits from here on.
        await exec(
          'git',
          ['commit', '--no-verify', '-m', `chore: scaffold ${cfg.projectName} with ${BIN_NAME}`],
          { cwd },
        );
        rc.git.committed = true;
      } catch {
        rc.report.warn(
          'Could not create the initial commit (is your git user.name/user.email configured?). Files are staged — commit manually.',
        );
      }
    }
  },
};
