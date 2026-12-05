import { join } from 'node:path';

import type { RunContext } from '../context';
import { abortRun, makeAppCtx } from '../context';
import { ScaffoldError, toScaffoldError } from '../errors';
import { pathExists } from '../fsx';
import { selectedAdapters } from '../stacks/registry';
import { resolvePin } from '../stacks/shared';
import type { StackAdapter } from '../stacks/types';
import type { Step } from './types';

// resolvePin: under SCAFFOLDER_CANARY the pin is stripped, and the log must say so —
// a canary failure attributed to "@nestjs/cli@11" sends the reader to the wrong version.
const describe = (adapter: StackAdapter): string =>
  adapter.scaffolderPin ? `${adapter.label} (${resolvePin(adapter.scaffolderPin)})` : adapter.label;

async function scaffoldOne(rc: RunContext, adapter: StackAdapter): Promise<void> {
  const started = performance.now();
  const ctx = makeAppCtx(rc, adapter);
  try {
    await adapter.scaffold(ctx);
  } catch (err) {
    throw toScaffoldError(err, 'scaffold-apps', adapter.id);
  } finally {
    rc.timings.apps.push({ stack: adapter.id, ms: Math.round(performance.now() - started) });
  }
  // Some scaffolders exit 0 without producing output (e.g. a swallowed prompt).
  // Fail loudly here instead of with a confusing ENOENT later.
  if (!(await pathExists(join(ctx.appDir, 'package.json')))) {
    throw new ScaffoldError(
      `${adapter.label} scaffolder exited successfully but produced no app in ${ctx.relDir}.`,
      {
        step: 'scaffold-apps',
        stackId: adapter.id,
        hint: `The ${adapter.scaffolderPin ?? adapter.id} flags may have drifted — rerun with --verbose to see its output.`,
      },
    );
  }
}

export const scaffoldApps: Step = {
  id: 'scaffold-apps',
  title: 'Running official scaffolders',
  enabled: () => true,
  async run(rc, task) {
    const adapters = selectedAdapters(rc.cfg);
    // --verbose streams each scaffolder's output to the terminal; run them one at a time
    // so those logs stay readable.
    if (rc.cfg.verbose) {
      for (const adapter of adapters) {
        task.update(describe(adapter));
        await scaffoldOne(rc, adapter);
      }
      return;
    }

    // Each app lands in its own apps/<dir>, and adapters never write outside it, so the
    // official scaffolders (each mostly an npm download plus a node process) can overlap.
    const running = new Set(adapters);
    const progress = (): void => task.update([...running].map(describe).join(', '));
    progress();
    let first: unknown;
    const settled = await Promise.allSettled(
      adapters.map((adapter) =>
        scaffoldOne(rc, adapter)
          .catch((err: unknown) => {
            // Report the scaffolder that actually broke, not the siblings killed after it.
            // Any scaffolder failing fails the run, so stop agent-skills (running alongside)
            // too, before it mistakes the kill for an unreachable skills source.
            if (first === undefined) {
              first = err;
              abortRun(rc, err);
            }
            throw err;
          })
          .finally(() => {
            running.delete(adapter);
            if (running.size > 0) progress();
          }),
      ),
    );
    if (settled.some((s) => s.status === 'rejected')) throw first;
  },
};
