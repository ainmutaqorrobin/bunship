import { describe, expect, test } from 'bun:test';

import type { ProjectConfig } from '../../src/config/schema';
import { createRunContext } from '../../src/context';
import { ScaffoldError } from '../../src/errors';
import type { Reporter } from '../../src/reporter/types';
import { runStages, type Stage } from '../../src/steps/pipeline';
import type { Step } from '../../src/steps/types';

const cfg = (verbose = false): ProjectConfig => ({
  projectName: 'demo',
  targetDir: '/tmp/demo',
  stacks: { web: null, mobile: null, api: 'express' },
  docker: false,
  cicd: false,
  agents: [],
  skills: [],
  git: false,
  install: false,
  output: 'json',
  dryRun: false,
  force: false,
  keepOnError: false,
  verbose,
});

function recordingReporter(): Reporter & { tasks: string[]; events: string[] } {
  const tasks: string[] = [];
  const events: string[] = [];
  return {
    tasks,
    events,
    intro: () => {},
    task: (title) => {
      tasks.push(title);
      return {
        update: (m) => events.push(`update:${title}:${m}`),
        succeed: () => events.push(`ok:${title}`),
        fail: () => events.push(`fail:${title}`),
      };
    },
    info: () => {},
    warn: () => {},
    outro: () => {},
  };
}

const sleep = (ms: number): Promise<void> => new Promise((r) => setTimeout(r, ms));

function step(id: string, body: () => Promise<void>, log?: string[]): Step {
  return {
    id,
    title: `title:${id}`,
    enabled: () => true,
    async run() {
      log?.push(`start:${id}`);
      await body();
      log?.push(`end:${id}`);
    },
  };
}

describe('runStages', () => {
  test('a background step overlaps every foreground step; the next stage waits for both', async () => {
    const log: string[] = [];
    const report = recordingReporter();
    const rc = createRunContext(cfg(), report, '0.0.0');
    const stages: Stage[] = [
      {
        background: step('bg', () => sleep(40), log),
        steps: [step('a', () => sleep(5), log), step('b', () => sleep(5), log)],
      },
      { steps: [step('c', () => Promise.resolve(), log)] },
    ];
    await runStages(rc, stages);
    // a and b ran (in order) while bg was still going, and c only after bg.
    expect(log.indexOf('end:a')).toBeLessThan(log.indexOf('start:b'));
    expect(log.indexOf('end:b')).toBeLessThan(log.indexOf('end:bg'));
    expect(log.indexOf('start:c')).toBeGreaterThan(log.indexOf('end:bg'));
    // One spinner at a time: the background step's comes after the foreground steps'.
    expect(report.tasks).toEqual(['title:a', 'title:b', 'title:bg', 'title:c']);
    expect(rc.timings.steps.map((s) => s.id).toSorted()).toEqual(['a', 'b', 'bg', 'c']);
  });

  test("the background step's progress is replayed on its own spinner", async () => {
    const report = recordingReporter();
    const rc = createRunContext(cfg(), report, '0.0.0');
    const bg: Step = {
      ...step('bg', () => sleep(20)),
      async run(_rc, task) {
        task.update('cloning');
        await sleep(20);
      },
    };
    await runStages(rc, [{ background: bg, steps: [step('a', () => sleep(1))] }]);
    // Nothing from bg leaks into a's spinner; it shows once bg's spinner exists.
    expect(report.events).toEqual(['ok:title:a', 'update:title:bg:cloning', 'ok:title:bg']);
  });

  test('--verbose runs the background step first, then the rest in order', async () => {
    const log: string[] = [];
    const rc = createRunContext(cfg(true), recordingReporter(), '0.0.0');
    await runStages(rc, [
      { background: step('bg', () => sleep(20), log), steps: [step('a', () => sleep(1), log)] },
    ]);
    expect(log).toEqual(['start:bg', 'end:bg', 'start:a', 'end:a']);
  });

  test('a foreground failure aborts the background step and is the error reported', async () => {
    const report = recordingReporter();
    const rc = createRunContext(cfg(), report, '0.0.0');
    let bgSawAbort = false;
    const bg = step('bg', async () => {
      await sleep(30);
      bgSawAbort = rc.abort.signal.aborted;
      rc.abort.signal.throwIfAborted();
    });
    const err = await runStages(rc, [
      {
        background: bg,
        steps: [
          step('a', async () => {
            await sleep(5);
            throw new Error('boom');
          }),
          step('never', () => Promise.reject(new Error('must not run'))),
        ],
      },
      { steps: [step('later', () => Promise.reject(new Error('must not run')))] },
    ]).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ScaffoldError);
    expect((err as ScaffoldError).message).toBe('boom');
    expect((err as ScaffoldError).meta.step).toBe('a');
    expect(bgSawAbort).toBe(true);
    // The failure is a's; the background step winding down is not shown as a failure.
    expect(report.tasks).toEqual(['title:a']);
    expect(rc.timings.steps.map((s) => s.id).toSorted()).toEqual(['a', 'bg']);
  });

  test('a background failure stops the foreground at the next step and is reported', async () => {
    const report = recordingReporter();
    const rc = createRunContext(cfg(), report, '0.0.0');
    const err = await runStages(rc, [
      {
        background: step('bg', async () => {
          await sleep(5);
          throw new Error('bg broke');
        }),
        steps: [
          step('a', () => sleep(20)),
          step('never', () => Promise.reject(new Error('must not run'))),
        ],
      },
    ]).catch((e: unknown) => e);
    expect((err as ScaffoldError).message).toBe('bg broke');
    expect((err as ScaffoldError).meta.step).toBe('bg');
    expect(report.events).toEqual(['ok:title:a', 'fail:title:bg']);
  });

  test('a disabled background step leaves a plain sequence', async () => {
    const log: string[] = [];
    const report = recordingReporter();
    const rc = createRunContext(cfg(), report, '0.0.0');
    const bg = { ...step('bg', () => Promise.resolve(), log), enabled: () => false };
    await runStages(rc, [{ background: bg, steps: [step('a', () => Promise.resolve(), log)] }]);
    expect(log).toEqual(['start:a', 'end:a']);
    expect(report.tasks).toEqual(['title:a']);
  });
});
