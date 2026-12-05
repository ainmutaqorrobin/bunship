import { abortRun, type RunContext } from '../context';
import { toScaffoldError, UsageError } from '../errors';
import type { TaskHandle } from '../reporter/types';
import { agentHooks } from './agent-hooks';
import { agentSkills } from './agent-skills';
import { cicd } from './cicd';
import { configs } from './configs';
import { docker } from './docker';
import { finalize } from './finalize';
import { install } from './install';
import { postProcess } from './post-process';
import { preflight } from './preflight';
import { scaffoldApps } from './scaffold-apps';
import { scaffoldRoot } from './scaffold-root';
import { tooling } from './tooling';
import type { Step } from './types';

/**
 * A stage runs `steps` in order. Its `background` step, if any, starts with the stage and
 * runs alongside all of them; the next stage starts once both are done.
 */
export interface Stage {
  steps: Step[];
  background?: Step;
}

/**
 * Almost all of a run's wall-clock is spent in child processes (npm downloads, upstream
 * scaffolders, git clones, bun install), so overlapping independent ones is where the
 * speed is, not in this process's own code.
 */
const STAGES: Stage[] = [
  { steps: [preflight, scaffoldRoot] },
  {
    // agent-skills (git clones, usually the longest step) only needs the target dir and
    // writes outside apps/ (.agents/, .claude/, skills-lock.json), and nothing in this
    // stage reads those. So the clones overlap the scaffolders' downloads AND bun install.
    // The skills CLI only runs git inside its own temp clones, so `git init` here is safe.
    background: agentSkills,
    steps: [scaffoldApps, postProcess, tooling, agentHooks, docker, cicd, install],
  },
  // configs writes AGENTS.md and the oxlint/oxfmt/knip ignores from what agent-skills
  // actually installed, and finalize formats and commits everything: both wait for it.
  { steps: [configs, finalize] },
];

export async function runPipeline(rc: RunContext): Promise<void> {
  await runStages(rc, STAGES);
}

/** Exported for tests, which drive it with fake steps. */
export async function runStages(rc: RunContext, stages: Stage[]): Promise<void> {
  for (const stage of stages) {
    const steps = stage.steps.filter((s) => s.enabled(rc.cfg));
    const background = stage.background?.enabled(rc.cfg) ? stage.background : undefined;
    if (!background) {
      await runInOrder(rc, steps);
    } else if (rc.cfg.verbose) {
      // --verbose streams every child's output to the terminal; interleaving the skills
      // CLI with a scaffolder or bun install would make that output useless.
      await runInOrder(rc, [background, ...steps]);
    } else {
      await runWithBackground(rc, background, steps);
    }
  }
}

async function runStep(rc: RunContext, step: Step, task: TaskHandle): Promise<void> {
  const started = performance.now();
  try {
    await step.run(rc, task);
  } catch (err) {
    if (err instanceof UsageError) throw err;
    throw toScaffoldError(err, step.id);
  } finally {
    rc.timings.steps.push({ id: step.id, ms: Math.round(performance.now() - started) });
  }
}

async function runInOrder(rc: RunContext, steps: Step[]): Promise<void> {
  for (const step of steps) {
    const task = rc.report.task(step.title);
    try {
      await runStep(rc, step, task);
      task.succeed();
    } catch (err) {
      task.fail();
      throw err;
    }
  }
}

async function runWithBackground(rc: RunContext, background: Step, steps: Step[]): Promise<void> {
  // clack animates one spinner at a time, and while the foreground steps run it is theirs.
  // The background step's progress is kept, and gets its own spinner once they are done.
  let bgTask: TaskHandle | undefined;
  let bgMessage: string | undefined;
  const bgHandle: TaskHandle = {
    update(message) {
      bgMessage = message;
      bgTask?.update(message);
    },
    succeed: () => {},
    fail: () => {},
  };
  // Whether the run failed because of the background step itself, rather than the step
  // winding down after a foreground failure aborted the run.
  let bgFailedFirst = false;
  const bg = runStep(rc, background, bgHandle).catch((err: unknown) => {
    if (!rc.abort.signal.aborted) bgFailedFirst = true;
    abortRun(rc, err);
  });

  for (const step of steps) {
    // The background step failed between two foreground steps: start nothing new.
    if (rc.abort.signal.aborted) break;
    const task = rc.report.task(step.title);
    try {
      await runStep(rc, step, task);
      task.succeed();
    } catch (err) {
      task.fail();
      abortRun(rc, err);
      break;
    }
  }

  if (rc.abort.signal.aborted && !bgFailedFirst) {
    // A foreground step failed. Wait for the background step to wind down, so nothing is
    // still writing into the target dir when the failure cleanup removes it.
    await bg;
    throw rc.abort.signal.reason;
  }
  bgTask = rc.report.task(background.title);
  if (bgMessage !== undefined) bgTask.update(bgMessage);
  await bg;
  if (rc.abort.signal.aborted) {
    bgTask.fail();
    throw rc.abort.signal.reason;
  }
  bgTask.succeed();
}
